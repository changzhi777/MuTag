package tdoc

import (
	"fmt"
	"strings"
)

// headerScanRows 表头最多允许离第一行多远（模板的标题与填写说明占了前几行）。
const headerScanRows = 10

// Row 一行数据：No 是工作表里的行号（rowOffset 为 1 时从 1 起），Values 只含非空的已知列。
type Row struct {
	No     int
	Values map[string]any
}

// Table 按表头解析后的一张工作表。
type Table struct {
	HeaderRow int      // 表头所在的工作表行号
	Headers   []string // 实际找到的已知表头，按调用方给出的次序
	Rows      []Row
}

// column 一个已知表头在工作表里所在的列。
type column struct {
	key string
	at  int
}

// RowsFromGrid 把一张工作表的网格转成行对象，只保留 headerKeys 里列出的列。
// 表头行在前 10 行里按内容定位：至少命中 3 个已知表头（已知表头不足 3 个时须全部命中）。
// 已知列全空的行不算数据——模板会在空白区预置序号，不能按「整行为空」判断。
func RowsFromGrid(grid [][]Cell, headerKeys []string, rowOffset int) (*Table, error) {
	if len(headerKeys) == 0 {
		return nil, fmt.Errorf("%w: 没有指定要同步的表头", ErrLayout)
	}
	need := min(3, len(headerKeys))

	headerRow, colOf := -1, map[int]int{}
	for i, row := range grid {
		if i >= headerScanRows {
			break
		}
		colOf = locateHeaders(row, headerKeys)
		if len(colOf) >= need {
			headerRow = i
			break
		}
	}
	if headerRow < 0 {
		return nil, fmt.Errorf("%w: 前 %d 行里认不出的表头不足，需要 %d 个", ErrLayout, min(headerScanRows, len(grid)), need)
	}

	cols := make([]column, 0, len(colOf))
	for k, key := range headerKeys {
		if at, ok := colOf[k]; ok {
			cols = append(cols, column{key: key, at: at})
		}
	}

	tb := &Table{HeaderRow: headerRow + rowOffset, Headers: make([]string, 0, len(cols))}
	for _, c := range cols {
		tb.Headers = append(tb.Headers, c.key)
	}
	for i := headerRow + 1; i < len(grid); i++ {
		values := make(map[string]any, len(cols))
		for _, c := range cols {
			if c.at >= len(grid[i]) {
				continue
			}
			if cell := grid[i][c.at]; !isBlank(cell) {
				values[c.key] = cell
			}
		}
		if len(values) > 0 {
			tb.Rows = append(tb.Rows, Row{No: i + rowOffset, Values: values})
		}
	}
	return tb, nil
}

// locateHeaders 找出一行里落在已知表头上的列：表头在 headerKeys 里的下标 → 列号，重复表头只取第一列。
func locateHeaders(row []Cell, headerKeys []string) map[int]int {
	found := make(map[int]int)
	for col, cell := range row {
		text, ok := cell.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		for k, key := range headerKeys {
			if key != text {
				continue
			}
			if _, dup := found[k]; !dup {
				found[k] = col
			}
			break
		}
	}
	return found
}

// isBlank 单元格是否算空：nil、空串或纯空白都算。
func isBlank(cell Cell) bool {
	switch v := cell.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	}
	return false
}
