package tdoc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// sheetLink 在线表格的链接路径：/sheet/ID、/desktop/mydoc/sheet/ID，以及不分文档类型的通用分享路径 /aio/ID
	// （/aio/ 链接是不是表格要由调用方拿元数据里的类型判定）。
	sheetLink = regexp.MustCompile(`docs\.qq\.com/(?:[\w-]+/)*(?:sheet|aio)/([A-Za-z0-9]+)`)
	// otherLink 确定不是在线表格的文档类型。
	otherLink = regexp.MustCompile(`docs\.qq\.com/(?:[\w-]+/)*(?:doc|slide|pdf|form|mind|flowchart|smartchart|board)/[A-Za-z0-9]+`)
	// bareID 直接给出的文档 ID。
	bareID = regexp.MustCompile(`^[A-Za-z0-9]{12,}$`)
)

// ParseLink 从文档链接里取出文档 ID；也接受直接给出的 ID。/aio/ 链接是否为在线表格，以 Meta 返回的类型为准。
func ParseLink(link string) (string, error) {
	s := strings.TrimSpace(link)
	if m := sheetLink.FindStringSubmatch(s); m != nil {
		return m[1], nil
	}
	if otherLink.MatchString(s) {
		return "", errors.New("链接指向的不是在线表格，无法同步")
	}
	if bareID.MatchString(s) {
		return s, nil
	}
	return "", errors.New("无法识别的腾讯文档链接")
}

// FileMeta 文档的基本信息。
type FileMeta struct {
	ID           string
	Title        string
	Type         string
	URL          string
	LastModified time.Time // 最后修改时间；接口没给时为零值
}

// Meta 读取文档信息。
func (c *Client) Meta(ctx context.Context, fileID string) (*FileMeta, error) {
	data, err := c.do(ctx, "/openapi/drive/v2/files/"+fileID+"/metadata", nil)
	if err != nil {
		return nil, err
	}
	var info struct {
		ID             string `json:"ID"`
		Title          string `json:"title"`
		Type           string `json:"type"`
		URL            string `json:"url"`
		LastModifyTime int64  `json:"lastModifyTime"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, badResponse("文档信息", err)
	}
	return &FileMeta{
		ID:           info.ID,
		Title:        info.Title,
		Type:         info.Type,
		URL:          info.URL,
		LastModified: time.Unix(info.LastModifyTime, 0),
	}, nil
}

// ConvertID 把链接里的 ID 换成接口用的文件 ID（形如 300000000$AAAAAAAAAAAA）。
func (c *Client) ConvertID(ctx context.Context, linkID string) (string, error) {
	data, err := c.do(ctx, "/openapi/drive/v2/util/converter", url.Values{"type": {"2"}, "value": {linkID}})
	if err != nil {
		return "", err
	}
	var out struct {
		FileID string `json:"fileID"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.FileID == "" {
		return "", badResponse("文件 ID 转换", err)
	}
	return out.FileID, nil
}

// SheetInfo 一张工作表。
type SheetInfo struct {
	ID          string // sheetID；读取范围时用它，不用标题
	Title       string
	RowCount    int
	ColumnCount int
}

// Sheets 列出在线表格里的全部工作表，按标题挑表由调用方决定。
func (c *Client) Sheets(ctx context.Context, fileID string) ([]SheetInfo, error) {
	data, err := c.do(ctx, "/openapi/sheetbook/v2/"+fileID+"/sheets-info", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		GetSheet []struct {
			SheetID     string `json:"sheetID"`
			Title       string `json:"title"`
			RowCount    int    `json:"rowCount"`
			ColumnCount int    `json:"columnCount"`
		} `json:"getSheet"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, badResponse("工作表列表", err)
	}
	sheets := make([]SheetInfo, 0, len(out.GetSheet))
	for _, s := range out.GetSheet {
		sheets = append(sheets, SheetInfo{ID: s.SheetID, Title: s.Title, RowCount: s.RowCount, ColumnCount: s.ColumnCount})
	}
	return sheets, nil
}

// Cell 归一后的单元格值：nil（空）、string 或 float64。
type Cell = any

// Range 读取范围：行列都从 0 起，右端不含。
type Range struct {
	R1, C1, R2, C2 int
}

// A1 换成接口用的 A1 记法（两端都包含）。
func (r Range) A1() string {
	return colName(r.C1) + strconv.Itoa(r.R1+1) + ":" + colName(r.C2-1) + strconv.Itoa(r.R2)
}

// RangeV3 按 v3 接口读取范围：单元格带类型，归一后返回。
func (c *Client) RangeV3(ctx context.Context, fileID, sheetID string, rng Range) ([][]Cell, error) {
	data, err := c.do(ctx, "/openapi/spreadsheet/v3/files/"+fileID+"/"+sheetID+"/"+rng.A1(), nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		GridData struct {
			Rows []struct {
				Values []struct {
					CellValue json.RawMessage `json:"cellValue"`
				} `json:"values"`
			} `json:"rows"`
		} `json:"gridData"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, badResponse("单元格内容", err)
	}
	grid := make([][]Cell, 0, len(payload.GridData.Rows))
	for _, row := range payload.GridData.Rows {
		cells := make([]Cell, 0, len(row.Values))
		for _, v := range row.Values {
			cells = append(cells, typedCell(v.CellValue))
		}
		grid = append(grid, cells)
	}
	return grid, nil
}

// RangeV2 按 v2 接口读取范围：单元格全是字符串，原样返回。
func (c *Client) RangeV2(ctx context.Context, fileID, sheetID string, rng Range) ([][]Cell, error) {
	data, err := c.do(ctx, "/openapi/sheetbook/v2/"+fileID+"/values/"+sheetID+"!"+rng.A1(), nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Values [][]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, badResponse("单元格内容", err)
	}
	grid := make([][]Cell, 0, len(payload.Values))
	for _, row := range payload.Values {
		cells := make([]Cell, 0, len(row))
		for _, raw := range row {
			cells = append(cells, plainCell(raw))
		}
		grid = append(grid, cells)
	}
	return grid, nil
}

// ReadSheet 分块读整张工作表，补齐缺的行列，返回 rows 行 × cols 列的网格。
// maxRows > 0 时只读前 maxRows 行。
func (c *Client) ReadSheet(ctx context.Context, fileID string, sheet SheetInfo, maxRows int) ([][]Cell, error) {
	rows, cols := sheet.RowCount, sheet.ColumnCount
	if maxRows > 0 && rows > maxRows {
		rows = maxRows
	}
	if cols <= 0 {
		cols = 26
	}
	if cols > maxCells {
		return nil, fmt.Errorf("工作表「%s」有 %d 列，超过单次读取的 %d 格上限", sheet.Title, cols, maxCells)
	}
	rowsPerChunk := maxCells / cols
	if rowsPerChunk > maxChunkRows {
		rowsPerChunk = maxChunkRows
	}
	read := c.RangeV3
	if c.mode == ModeV2 {
		read = c.RangeV2
	}

	grid := make([][]Cell, 0, rows)
	for r := 0; r < rows; r += rowsPerChunk {
		end := min(r+rowsPerChunk, rows)
		part, err := read(ctx, fileID, sheet.ID, Range{R1: r, R2: end, C2: cols})
		if err != nil {
			return nil, err
		}
		for i := r; i < end; i++ {
			row := make([]Cell, cols)
			if i-r < len(part) {
				copy(row, part[i-r])
			}
			grid = append(grid, row)
		}
	}
	return grid, nil
}

// typedCell 把 v3 的 cellValue 归一成 nil / string / float64。
// 同一个 cellValue 只应有一种类型字段，并存时按官方约定的先后取先出现的那种。
func typedCell(raw json.RawMessage) Cell {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var v struct {
		Text   *string         `json:"text"`
		Number json.RawMessage `json:"number"`
		Link   *struct {
			Text string `json:"text"`
		} `json:"link"`
		Time *struct {
			Year  int `json:"year"`
			Month int `json:"month"`
			Day   int `json:"day"`
		} `json:"time"`
		Location *struct {
			Name string `json:"name"`
		} `json:"location"`
		Select *struct {
			Value   []string       `json:"value"`
			Options []selectOption `json:"options"`
		} `json:"select"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	switch {
	case v.Text != nil:
		return *v.Text
	case len(v.Number) > 0 && !bytes.Equal(v.Number, []byte("null")):
		return numberCell(v.Number)
	case v.Link != nil:
		return v.Link.Text
	case v.Time != nil:
		if v.Time.Year <= 0 {
			return "" // 只有时分秒的时间不构成日期
		}
		return fmt.Sprintf("%04d-%02d-%02d", v.Time.Year, v.Time.Month, v.Time.Day)
	case v.Location != nil:
		return v.Location.Name
	case v.Select != nil:
		return selectText(v.Select.Value, v.Select.Options)
	}
	return nil
}

// numberCell 数值单元格：接口按 JSON 数字或数字字符串返回时都转成 float64，其余原样保留。
func numberCell(raw json.RawMessage) Cell {
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return n
		}
		return s
	}
	return string(raw)
}

// selectOption 下拉选项单元格里的一个选项。
type selectOption struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// selectText 下拉选项单元格：按选中的选项 ID 取文字；没有选中项时取全部选项。
func selectText(selected []string, options []selectOption) string {
	chosen := make(map[string]bool, len(selected))
	for _, id := range selected {
		chosen[id] = true
	}
	var texts []string
	for _, o := range options {
		if len(chosen) == 0 || chosen[o.ID] {
			texts = append(texts, o.Text)
		}
	}
	return strings.Join(texts, "、")
}

// plainCell v2 的单元格：空串归一为 nil，其余按字符串或数字保留。
func plainCell(raw json.RawMessage) Cell {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte(`""`)) {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return numberCell(raw)
}

// colName 列号换成字母：0 → A，25 → Z，26 → AA。
func colName(n int) string {
	name := ""
	for n >= 0 {
		name = string(rune('A'+n%26)) + name
		n = n/26 - 1
	}
	return name
}

// badResponse 接口应答不符合文档约定时的错误。
func badResponse(what string, err error) error {
	return fmt.Errorf("%s的应答无法解析: %w", what, err)
}
