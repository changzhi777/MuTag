// Package xlsxgen 服务端 xlsx 报表生成（excelize v2 薄封装）。
// 统一样式规范（ui-relayout / xlsx-export 方案）：
//   标题区（可选）：合并整行、居中、加粗 14pt
//   表头行：加粗 + 浅灰底 + 全边框 + 冻结窗格（滚动时表头常驻）
//   数据行：金额列数值型 + "0.00" 右对齐（财务软件可计算），其余文本
//   列宽：按内容字符宽度自适应（CJK 记 2），钳 [8, 42]
package xlsxgen

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Column 列定义：Name 表头文字；Money 为金额列（数值型右对齐）。
type Column struct {
	Name  string
	Money bool
}

const (
	headerFill   = "E9ECEF" // 表头浅灰
	moneyNumFmt  = "0.00"   // 金额两位小数
	minColWidth  = 8.0
	maxColWidth  = 42.0
	headerHeight = 22.0
)

// BuildWorkbook 生成单 sheet 工作簿：title 可空（空则无标题区）；preRows 为表头上方附加行
// （财务模板的「单位名称：__」等对位行，纯文本不合并）。header 与 cols 等长；
// rows 为已格式化的行（string 文本 / float64 金额）。返回表头行号（1 起）。
func BuildWorkbook(sheet, title string, preRows [][]string, cols []Column, header []string, rows [][]any) (*excelize.File, int, error) {
	f := excelize.NewFile()
	if _, err := f.NewSheet(sheet); err != nil {
		return nil, 0, err
	}
	if err := f.DeleteSheet("Sheet1"); err != nil {
		return nil, 0, err
	}

	titleStyle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 14},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return nil, 0, err
	}
	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{headerFill}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center"},
		Border: []excelize.Border{
			// Style 为索引枚举（styles.go styleBorders）：1 = thin
			{Type: "left", Style: 1, Color: "D1D5DB"},
			{Type: "right", Style: 1, Color: "D1D5DB"},
			{Type: "top", Style: 1, Color: "D1D5DB"},
			{Type: "bottom", Style: 1, Color: "D1D5DB"},
		},
	})
	if err != nil {
		return nil, 0, err
	}
	moneyStyle, err := f.NewStyle(&excelize.Style{
		CustomNumFmt: strPtr(moneyNumFmt),
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	})
	if err != nil {
		return nil, 0, err
	}

	// 标题区：合并整行居中
	cur := 1
	if title != "" {
		endCol := colName(len(cols))
		if err := f.SetCellValue(sheet, "A1", title); err != nil {
			return nil, 0, err
		}
		if err := f.MergeCell(sheet, "A1", endCol+"1"); err != nil {
			return nil, 0, err
		}
		if err := f.SetCellStyle(sheet, "A1", endCol+"1", titleStyle); err != nil {
			return nil, 0, err
		}
		if err := f.SetRowHeight(sheet, 1, 28); err != nil {
			return nil, 0, err
		}
		cur = 2
	}

	// 表头上方附加行（模板对位行，如「单位名称：__」）
	for _, pre := range preRows {
		for i, v := range pre {
			cell := fmt.Sprintf("%s%d", colName(i+1), cur)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return nil, 0, err
			}
		}
		cur++
	}

	// 表头行
	headerRow := cur
	for i, h := range header {
		cell := fmt.Sprintf("%s%d", colName(i+1), headerRow)
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return nil, 0, err
		}
		if err := f.SetCellStyle(sheet, cell, cell, headerStyle); err != nil {
			return nil, 0, err
		}
	}
	if err := f.SetRowHeight(sheet, headerRow, headerHeight); err != nil {
		return nil, 0, err
	}

	// 冻结表头：标题行 + 表头行一起冻结
	if err := f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		XSplit:      0,
		YSplit:      headerRow,
		TopLeftCell: fmt.Sprintf("A%d", headerRow+1),
		ActivePane:  "bottomLeft",
	}); err != nil {
		return nil, 0, err
	}

	// 数据行
	widths := make([]float64, len(cols))
	for i := range widths {
		widths[i] = displayWidth(cols[i].Name)
		if widths[i] < minColWidth {
			widths[i] = minColWidth
		}
	}
	for r, row := range rows {
		rowNo := headerRow + 1 + r
		for i, v := range row {
			cell := fmt.Sprintf("%s%d", colName(i+1), rowNo)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return nil, 0, err
			}
			if cols[i].Money {
				if _, ok := v.(float64); ok {
					if err := f.SetCellStyle(sheet, cell, cell, moneyStyle); err != nil {
						return nil, 0, err
					}
				}
			}
			w := displayWidth(cellText(v))
			if w > widths[i] {
				widths[i] = w
			}
		}
	}

	// 列宽自适应（钳位）
	for i, w := range widths {
		if w > maxColWidth {
			w = maxColWidth
		}
		if err := f.SetColWidth(sheet, colName(i+1), colName(i+1), w+2); err != nil {
			return nil, 0, err
		}
	}
	return f, headerRow, nil
}

// colName 1 起序号 → Excel 列名（1=A，27=AA）。覆盖报表规模足够。
func colName(n int) string {
	name := ""
	for n > 0 {
		n--
		name = string(rune('A'+n%26)) + name
		n /= 26
	}
	return name
}

// displayWidth 展示宽度：CJK 记 2，其余记 1。
func displayWidth(s string) float64 {
	w := 0.0
	for _, r := range s {
		if r > 127 {
			w += 2
		} else {
			w++
		}
	}
	return w
}

// cellText 单元格值 → 宽度估算文本（float64 按两位小数估）。
func cellText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return fmt.Sprintf("%.2f", t)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func strPtr(s string) *string { return &s }

// BuildWorkbookBytes 便捷出口：生成 → xlsx 字节流。
func BuildWorkbookBytes(sheet, title string, preRows [][]string, cols []Column, header []string, rows [][]any) ([]byte, int, error) {
	f, headerRow, err := BuildWorkbook(sheet, title, preRows, cols, header, rows)
	if err != nil {
		return nil, 0, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), headerRow, nil
}

// SanitizeSheetName sheet 名非法字符兜底（: \ / ? * [ ]），超长截断 31。
func SanitizeSheetName(s string) string {
	repl := strings.NewReplacer(":", "_", "\\", "_", "/", "_", "?", "_", "*", "_", "[", "_", "]", "_")
	out := repl.Replace(s)
	if utf8.RuneCountInString(out) > 31 {
		r := []rune(out)
		out = string(r[:31])
	}
	if out == "" {
		out = "Sheet"
	}
	return out
}
