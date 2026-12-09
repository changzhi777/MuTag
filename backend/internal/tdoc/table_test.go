package tdoc

// 网格转「表头名 → 值」行对象的测试：表头定位、只保留已知列、空行判定。

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRowsFromGridKeepsKnownColumnsAndSkipsBlankRows(t *testing.T) {
	// 形态取自台账模板：第 1 行标题、第 2 行填写说明、第 3 行表头、其后是数据与空白行
	grid := [][]Cell{
		{"公司项目总台账（一行一个项目）"},
		{"填写说明：第 4~8 行为【示例】数据"},
		{"序号", "项目编号", "项目名称", "所属部门", "进度(%)"},
		{"1", "P2026-001", "官网改版", "市场部", 0.6},
		{nil, nil, nil, nil, nil},
		{"2", "P2026-002", "设备采购", "行政部", 0.32},
		{"3"}, // 只有序号（模板在空白区预置了序号公式）：已知列全空，不算一行数据
		{"4", "P2026-042", "导入新项目", "研发部", 0.4},
	}
	keys := []string{"项目编号", "项目名称", "所属部门", "进度(%)"}

	tb, err := RowsFromGrid(grid, keys, 1)
	if err != nil {
		t.Fatalf("RowsFromGrid: %v", err)
	}
	want := &Table{
		HeaderRow: 3,
		Headers:   keys,
		Rows: []Row{
			{No: 4, Values: map[string]any{"项目编号": "P2026-001", "项目名称": "官网改版", "所属部门": "市场部", "进度(%)": 0.6}},
			{No: 6, Values: map[string]any{"项目编号": "P2026-002", "项目名称": "设备采购", "所属部门": "行政部", "进度(%)": 0.32}},
			{No: 8, Values: map[string]any{"项目编号": "P2026-042", "项目名称": "导入新项目", "所属部门": "研发部", "进度(%)": 0.4}},
		},
	}
	if !reflect.DeepEqual(tb, want) {
		t.Fatalf("结果不符:\n got %#v\nwant %#v", tb, want)
	}
}

func TestRowsFromGridTrimsHeadersAndIgnoresUnnamedOrDuplicateColumns(t *testing.T) {
	grid := [][]Cell{
		{" 项目编号 ", "项目名称", "", "项目编号", "备注"},
		{"P1", "甲", "无表头的列", "重复表头的列", "说明"},
		{"P2", "乙", "x", "y", ""}, // 空串等同于空单元格，不出现在行对象里
	}
	keys := []string{"项目编号", "项目名称", "备注"}

	tb, err := RowsFromGrid(grid, keys, 1)
	if err != nil {
		t.Fatalf("RowsFromGrid: %v", err)
	}
	if want := []string{"项目编号", "项目名称", "备注"}; !reflect.DeepEqual(tb.Headers, want) {
		t.Fatalf("Headers = %v, want %v", tb.Headers, want)
	}
	if want := map[string]any{"项目编号": "P1", "项目名称": "甲", "备注": "说明"}; !reflect.DeepEqual(tb.Rows[0].Values, want) {
		t.Fatalf("第 2 行 = %v, want %v", tb.Rows[0].Values, want)
	}
	if want := map[string]any{"项目编号": "P2", "项目名称": "乙"}; !reflect.DeepEqual(tb.Rows[1].Values, want) {
		t.Fatalf("第 3 行 = %v, want %v", tb.Rows[1].Values, want)
	}
}

func TestRowsFromGridDoesNotMistakeAPartialMatchForTheHeader(t *testing.T) {
	keys := []string{"项目编号", "项目名称", "所属部门"}
	grid := [][]Cell{
		{"项目编号与项目名称的填写规范见下表"},
		{"项目编号", "项目名称", "序号"},
		{"序号", "项目编号", "项目名称", "所属部门"},
		{"1", "P1", "甲", "研发部"},
	}
	// 第 2 行只命中 2 个已知表头：不足 3 个，不能当成表头
	tb, err := RowsFromGrid(grid, keys, 1)
	if err != nil || tb.HeaderRow != 3 || tb.Rows[0].Values["所属部门"] != "研发部" {
		t.Fatalf("只命中 2 个表头的行不能当表头：tb=%+v err=%v", tb, err)
	}

	// 一个表头都没指定：结构错误
	if _, err := RowsFromGrid(grid, nil, 1); !errors.Is(err, ErrLayout) {
		t.Fatalf("未指定表头应报结构错误，got %v", err)
	}
}

func TestRowsFromGridOrdersColumnsByTheRequestedHeaders(t *testing.T) {
	// 工作表里的列序与调用方给出的表头次序不同：结果按调用方的次序
	keys := []string{"项目编号", "项目名称", "所属部门"}
	grid := [][]Cell{{"所属部门", "项目编号", "项目名称"}, {"研发部", "P1", "甲"}}
	tb, err := RowsFromGrid(grid, keys, 1)
	want := map[string]any{"项目编号": "P1", "项目名称": "甲", "所属部门": "研发部"}
	if err != nil || !reflect.DeepEqual(tb.Headers, keys) || !reflect.DeepEqual(tb.Rows[0].Values, want) {
		t.Fatalf("列应按调用方的表头次序：tb=%+v err=%v", tb, err)
	}
}

func TestRowsFromGridOmitsHeadersMissingFromTheSheet(t *testing.T) {
	// 文档里被人删掉了一列：其余表头认得出就照常解析，缺的列不出现在结果里（由调用方提示）
	keys := []string{"项目编号", "项目名称", "所属部门", "备注"}
	grid := [][]Cell{{"项目编号", "项目名称", "备注"}, {"P1", "甲", "说明"}}
	tb, err := RowsFromGrid(grid, keys, 1)
	want := map[string]any{"项目编号": "P1", "项目名称": "甲", "备注": "说明"}
	if err != nil || !reflect.DeepEqual(tb.Headers, []string{"项目编号", "项目名称", "备注"}) || len(tb.Rows) != 1 || !reflect.DeepEqual(tb.Rows[0].Values, want) {
		t.Fatalf("缺少的列不应出现在表头里：tb=%+v err=%v", tb, err)
	}
}

func TestRowsFromGridRejectsUnrecognisedLayout(t *testing.T) {
	keys := []string{"项目编号", "项目名称", "所属部门"}

	// 表头被改名，只认得出 1 个
	_, err := RowsFromGrid([][]Cell{{"编号", "名称", "部门"}, {"1", "甲", "研发部"}}, keys, 1)
	if !errors.Is(err, ErrLayout) || !strings.Contains(UserMessage(err), "模板不一致") {
		t.Fatalf("表头认不出应报结构错误并提示表头，got %v / %q", err, UserMessage(err))
	}

	// 表头在第 12 行：超出前 10 行的查找范围
	grid := make([][]Cell, 12)
	grid[11] = []Cell{"项目编号", "项目名称", "所属部门"}
	if _, err := RowsFromGrid(grid, keys, 1); !errors.Is(err, ErrLayout) {
		t.Fatalf("表头过深应报结构错误，got %v", err)
	}

	// 只关心两列时，两个表头都命中即可
	grid2 := [][]Cell{{"序号", "项目编号", "项目名称"}, {"1", "P1", "甲"}}
	tb, err := RowsFromGrid(grid2, []string{"项目编号", "项目名称"}, 1)
	if err != nil || tb.HeaderRow != 1 || len(tb.Rows) != 1 || tb.Rows[0].Values["项目编号"] != "P1" {
		t.Fatalf("两个已知表头应能定位：tb=%+v err=%v", tb, err)
	}
}
