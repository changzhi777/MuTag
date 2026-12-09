package tdoc

// 链接解析、接口响应解析、单元格归一化与分块读取的测试。夹具取自官方文档的响应示例。

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseLink(t *testing.T) {
	cases := []struct {
		in, want, wantErr string
	}{
		{"https://docs.qq.com/sheet/DZHFwYkpqSmlid2RW?tab=BB08J2", "DZHFwYkpqSmlid2RW", ""},
		{"  https://docs.qq.com/sheet/DZHFwYkpqSmlid2RW  ", "DZHFwYkpqSmlid2RW", ""},
		{"https://docs.qq.com/desktop/mydoc/sheet/DZHFwYkpqSmlid2RW", "DZHFwYkpqSmlid2RW", ""},
		{"DZHFwYkpqSmlid2RW", "DZHFwYkpqSmlid2RW", ""},
		{"  DZHFwYkpqSmlid2RW  ", "DZHFwYkpqSmlid2RW", ""},
		{"https://docs.qq.com/doc/DZHFwYkpqSmlid2RW", "", "不是在线表格"},
		// /aio/ 是通用分享路径：不在这里猜文档类型，由调用方拿元数据里的类型判定
		{"https://docs.qq.com/aio/DUGRDUUZCQ2Z6bUVJ", "DUGRDUUZCQ2Z6bUVJ", ""},
		{"https://docs.qq.com/slide/DZHFwYkpqSmlid2RW", "", "不是在线表格"},
		{"https://docs.qq.com/sheet/", "", "无法识别"},
		{"hello", "", "无法识别"},
		{"", "", "无法识别"},
	}
	for _, tc := range cases {
		got, err := ParseLink(tc.in)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%q：got %v, want 错误含 %q", tc.in, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%q：got %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestRangeA1(t *testing.T) {
	cases := []struct {
		rng  Range
		want string
	}{
		{Range{0, 0, 1, 1}, "A1:A1"},
		{Range{0, 0, 5, 2}, "A1:B5"},
		{Range{1, 3, 3, 26}, "D2:Z3"},
		{Range{0, 26, 1, 28}, "AA1:AB1"},
		{Range{202, 23, 203, 24}, "X203:X203"},
	}
	for _, tc := range cases {
		if got := tc.rng.A1(); got != tc.want {
			t.Errorf("%+v.A1() = %q, want %q", tc.rng, got, tc.want)
		}
	}
}

func TestMetaConvertIDAndSheets(t *testing.T) {
	c := newFakeClient(nil)
	c.fake().reply = func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A1")
		}
		switch r.URL.Path {
		case "/openapi/drive/v2/util/converter":
			return 200, `{"ret":0,"msg":"Succeed","data":{"fileID":"300000000$AAAAAAAAAAAA"}}`
		case "/openapi/sheetbook/v2/300000000$AAAAAAAAAAAA/sheets-info":
			return 200, `{"ret":0,"msg":"Succeed","data":{"getSheet":[{"isVibile":true,"sheetID":"7oqnw2",` +
				`"title":"工作表 1","rowCount":3,"columnCount":2},{"isVibile":true,"sheetID":"5oeb48",` +
				`"title":"工作表 2","rowCount":12,"columnCount":2}]}}`
		}
		return 200, metaOK
	}
	ctx := context.Background()

	fileID, err := c.ConvertID(ctx, "DABC")
	if err != nil || fileID != "300000000$AAAAAAAAAAAA" {
		t.Fatalf("ConvertID = %q, %v", fileID, err)
	}
	if q := c.fake().requestsTo("/openapi/drive/v2/util/converter")[0].URL.Query(); q.Get("type") != "2" || q.Get("value") != "DABC" {
		t.Fatalf("转换接口的查询参数 = %v", q)
	}

	sheets, err := c.Sheets(ctx, "300000000$AAAAAAAAAAAA")
	wantSheets := []SheetInfo{
		{ID: "7oqnw2", Title: "工作表 1", RowCount: 3, ColumnCount: 2},
		{ID: "5oeb48", Title: "工作表 2", RowCount: 12, ColumnCount: 2},
	}
	if err != nil || !reflect.DeepEqual(sheets, wantSheets) {
		t.Fatalf("Sheets = %+v, %v", sheets, err)
	}

	meta, err := c.Meta(ctx, "300000000$A")
	wantMeta := &FileMeta{
		ID: "300000000$A", Title: "公司项目梳理台账", Type: "sheet",
		URL: "https://docs.qq.com/sheet/DABC", LastModified: time.Unix(1700000000, 0),
	}
	if err != nil || !reflect.DeepEqual(meta, wantMeta) {
		t.Fatalf("Meta = %+v, %v", meta, err)
	}
}

// v3Cells 官方「获取范围内的表格信息」的响应形态：每个 cellValue 只用一种类型字段。
const v3Cells = `{"ret":0,"msg":"Succeed","data":{"gridData":{"columnMetadata":[],"rowMetadata":[],"rows":[
 {"values":[
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{"text":"项目编号"}},
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{"text":"官网改版"}}]},
 {"values":[
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{"number":260000}},
   {"cellFormat":null,"dataType":"TIME","cellValue":{"time":{"year":2026,"month":1,"day":5}}}]},
 {"values":[
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{"link":{"url":"https://example.com","text":"链接文字"}}},
   {"cellFormat":null,"dataType":"LOCATION","cellValue":{"location":{"name":"深圳市宝安人民医院","latitude":"22.5"}}}]},
 {"values":[
   {"cellFormat":null,"dataType":"SELECT","cellValue":{"select":{"multiple":true,"value":["b"],"options":[{"id":"a","text":"甲"},{"id":"b","text":"乙"}]}}},
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{}}]},
 {"values":[
   {"cellFormat":null,"dataType":"DATA_TYPE_UNSPECIFIED","cellValue":{"text":"72%","number":0.72}},
   {"cellFormat":null,"dataType":"TIME","cellValue":{"time":{"hour":9,"minute":30}}}]},
 {"values":[
   {"cellFormat":null,"dataType":"SELECT","cellValue":{"select":{"multiple":true,"value":["a","c"],"options":[{"id":"a","text":"甲"},{"id":"b","text":"乙"},{"id":"c","text":"丙"}]}}},
   {"cellFormat":null,"dataType":"NUMBER","cellValue":{"number":"260000"}}]}
]}}}`

func TestRangeV3NormalizesCellsByTypePriority(t *testing.T) {
	c := newFakeClient(apiReply(200, v3Cells))
	grid, err := c.RangeV3(context.Background(), "F1", "S1", Range{0, 0, 6, 2})
	if err != nil {
		t.Fatalf("RangeV3: %v", err)
	}
	if got := c.fake().requestsTo("/openapi/spreadsheet/v3/files/F1/S1/A1:B6"); len(got) != 1 {
		t.Fatalf("应请求 v3 范围接口 A1:B6，实际请求 %+v", c.fake().reqs)
	}
	want := [][]Cell{
		{"项目编号", "官网改版"},
		{float64(260000), "2026-01-05"},
		{"链接文字", "深圳市宝安人民医院"},
		{"乙", nil},
		{"72%", ""},              // 文本优先于数值；只有时分秒的时间不构成日期
		{"甲、丙", float64(260000)}, // 多选按选项顺序取文字；数字以字符串返回时同样转成数值
	}
	if !reflect.DeepEqual(grid, want) {
		t.Fatalf("网格不符:\n got %#v\nwant %#v", grid, want)
	}
}

func TestRangeV3AcceptsTopLevelGridData(t *testing.T) {
	// 文档的响应表把 gridData 列在顶层；两种形态都要能读
	body := `{"ret":0,"msg":"Succeed","gridData":{"rows":[{"values":[{"cellValue":{"text":"X"}}]}]}}`
	grid, err := newFakeClient(apiReply(200, body)).RangeV3(context.Background(), "F1", "S1", Range{0, 0, 1, 1})
	if err != nil || !reflect.DeepEqual(grid, [][]Cell{{"X"}}) {
		t.Fatalf("grid = %#v, %v", grid, err)
	}
}

func TestRangeV2KeepsTextAsIs(t *testing.T) {
	body := `{"ret":0,"msg":"Succeed","data":{"range":"S1!A1:B2","values":[["123",""],["test","72%"]]}}`
	grid, err := newFakeClient(apiReply(200, body)).RangeV2(context.Background(), "F1", "S1", Range{0, 0, 2, 2})
	if err != nil {
		t.Fatalf("RangeV2: %v", err)
	}
	want := [][]Cell{{"123", nil}, {"test", "72%"}} // 空串归一为空；「72%」保持文本，数值解析由调用方按字段决定
	c := newFakeClient(apiReply(200, body))
	if _, err := c.RangeV2(context.Background(), "F1", "S1", Range{0, 0, 2, 2}); err != nil {
		t.Fatalf("RangeV2: %v", err)
	}
	if path := c.fake().requestsTo("/openapi/sheetbook/v2/F1/values/S1!A1:B2"); len(path) != 1 {
		t.Fatalf("应请求 v2 区域接口 S1!A1:B2，实际请求 %+v", c.fake().reqs)
	}
	if !reflect.DeepEqual(grid, want) {
		t.Fatalf("grid = %#v, want %#v", grid, want)
	}
}

// parseA1 测试侧独立解析「A1:X200」（1 起始、两端包含），不复用被测代码。
func parseA1(t *testing.T, s string) (r1, c1, r2, c2 int) {
	t.Helper()
	m := regexp.MustCompile(`^([A-Z]+)(\d+):([A-Z]+)(\d+)$`).FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("无法解析范围 %q", s)
	}
	col := func(s string) int {
		n := 0
		for _, ch := range s {
			n = n*26 + int(ch-'A') + 1
		}
		return n
	}
	r1, _ = strconv.Atoi(m[2])
	r2, _ = strconv.Atoi(m[4])
	return r1 - 1, col(m[1]) - 1, r2, col(m[3])
}

// gridServer 按请求的范围返回 v3 网格：第 i 行第 j 列（均从 1 起）的值是 rijcij。
type gridServer struct {
	fake *fakeRT
	rngs []string
}

func newGridServer(t *testing.T, replyStatus func(r *http.Request) (int, string)) *gridServer {
	g := &gridServer{}
	g.fake = &fakeRT{reply: func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A1")
		}
		rng := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		g.rngs = append(g.rngs, rng)
		if replyStatus != nil {
			if status, body := replyStatus(r); status != 0 {
				return status, body
			}
		}
		r1, c1, r2, c2 := parseA1(t, rng)
		var rows []string
		for i := r1; i < r2; i++ {
			var cells []string
			for j := c1; j < c2; j++ {
				cells = append(cells, fmt.Sprintf(`{"cellValue":{"text":"r%dc%d"}}`, i+1, j+1))
			}
			rows = append(rows, `{"values":[`+strings.Join(cells, ",")+`]}`)
		}
		return 200, `{"ret":0,"msg":"Succeed","data":{"gridData":{"rows":[` + strings.Join(rows, ",") + `]}}}`
	}}
	return g
}

func (g *gridServer) client(mode Mode) *Client {
	return New(Config{ClientID: "cid", ClientSecret: "s", RefreshToken: "r", Mode: mode, HTTP: &http.Client{Transport: g.fake}})
}

func TestReadSheetSplitsIntoChunksUnderTheCellLimit(t *testing.T) {
	g := newGridServer(t, nil)
	grid, err := g.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 450, ColumnCount: 24}, 0)
	if err != nil {
		t.Fatalf("ReadSheet: %v", err)
	}
	// 每块 ≤ 10000 格、≤ 200 行：24 列时按 200 行一块
	if want := []string{"A1:X200", "A201:X400", "A401:X450"}; !reflect.DeepEqual(g.rngs, want) {
		t.Fatalf("分块范围 = %v, want %v", g.rngs, want)
	}
	if len(grid) != 450 {
		t.Fatalf("行数 = %d, want 450", len(grid))
	}
	for i, row := range grid {
		if len(row) != 24 {
			t.Fatalf("第 %d 行有 %d 列, want 24", i+1, len(row))
		}
	}
	if grid[0][0] != "r1c1" || grid[449][23] != "r450c24" || grid[200][0] != "r201c1" {
		t.Fatalf("拼接位置不符: %v %v %v", grid[0][0], grid[449][23], grid[200][0])
	}
}

func TestReadSheetHonoursMaxRowsAndNarrowSheets(t *testing.T) {
	// 10 万行的表只读前 1000 行；列很多时每块自动变小
	g := newGridServer(t, nil)
	grid, err := g.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 100000, ColumnCount: 24}, 1000)
	if err != nil || len(grid) != 1000 {
		t.Fatalf("grid 行数 = %d, %v; want 1000", len(grid), err)
	}
	if lastRange := g.rngs[len(g.rngs)-1]; lastRange != "A801:X1000" {
		t.Fatalf("最后一块 = %q, want A801:X1000", lastRange)
	}

	g2 := newGridServer(t, nil)
	if _, err := g2.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 300, ColumnCount: 120}, 0); err != nil {
		t.Fatal(err)
	}
	// 120 列：10000 ÷ 120 = 83 行一块 → 83 + 83 + 83 + 51；最后一列 DP 是第 120 列（CA=79…CZ=104，DA=105…DP=120）
	if want := []string{"A1:DP83", "A84:DP166", "A167:DP249", "A250:DP300"}; !reflect.DeepEqual(g2.rngs, want) {
		t.Fatalf("窄块范围 = %v, want %v", g2.rngs, want)
	}

	// 空表不发请求
	g3 := newGridServer(t, nil)
	grid3, err := g3.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 0, ColumnCount: 0}, 0)
	if err != nil || len(grid3) != 0 || len(g3.rngs) != 0 {
		t.Fatalf("空表应直接返回：grid=%v err=%v ranges=%v", grid3, err, g3.rngs)
	}
}

func TestReadSheetV2ModePadsMissingCells(t *testing.T) {
	// 接口只回了 1 行 1 列：缺的行与列都补成空单元格
	g := newGridServer(t, func(r *http.Request) (int, string) {
		if r.URL.Path == "/openapi/sheetbook/v2/F1/values/S1!A1:B2" {
			return 200, `{"ret":0,"msg":"Succeed","data":{"range":"S1!A1:B2","values":[["a"]]}}`
		}
		return 0, ""
	})
	grid, err := g.client(ModeV2).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 2, ColumnCount: 2}, 0)
	want := [][]Cell{{"a", nil}, {nil, nil}}
	if err != nil || !reflect.DeepEqual(grid, want) {
		t.Fatalf("grid = %#v, %v; want %#v", grid, err, want)
	}
	if want := []string{"S1!A1:B2"}; !reflect.DeepEqual(g.rngs, want) {
		t.Fatalf("v2 请求范围 = %v, want %v", g.rngs, want)
	}
}

func TestReadSheetDefaultsWidthAndRejectsTooWideSheets(t *testing.T) {
	// 接口没给列数：按 26 列读
	g := newGridServer(t, nil)
	grid, err := g.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 2}, 0)
	if err != nil || len(grid) != 2 || len(grid[1]) != 26 {
		t.Fatalf("缺省列数应按 26 列读：grid=%d 行 err=%v", len(grid), err)
	}
	if want := []string{"A1:Z2"}; !reflect.DeepEqual(g.rngs, want) {
		t.Fatalf("缺省列宽的请求范围 = %v, want %v", g.rngs, want)
	}

	// 列数多到一行都放不下 1 万格：报错，而不是无限等待
	_, err = newGridServer(t, nil).client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 5, ColumnCount: 20000}, 0)
	if err == nil {
		t.Fatal("列数超过单次读取上限应报错")
	}
}

func TestReadSheetPropagatesAPIErrors(t *testing.T) {
	g := newGridServer(t, func(r *http.Request) (int, string) {
		return 403, `{"code":400005,"message":"denied"}`
	})
	_, err := g.client(ModeV3).ReadSheet(context.Background(), "F1", SheetInfo{ID: "S1", RowCount: 5, ColumnCount: 2}, 0)
	if err == nil || !strings.Contains(UserMessage(err), "没有权限") {
		t.Fatalf("应把接口错误透传给调用方，got %v", err)
	}
}
