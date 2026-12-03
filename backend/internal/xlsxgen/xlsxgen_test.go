package xlsxgen

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

// TestBuildWorkbookRoundTrip 生成 → 读回：结构（标题合并/表头/冻结）与数据值断言。
func TestBuildWorkbookRoundTrip(t *testing.T) {
	cols := []Column{
		{Name: "码号"}, {Name: "资产名称"}, {Name: "原值", Money: true},
	}
	header := []string{"码号", "资产名称", "原值"}
	rows := [][]any{
		{"MT-2026-000001", "希捷4TB移动硬盘", 1234.5},
		{"MT-2026-000002", "MacBook Air", 6789.0},
	}

	buf, headerRow, err := BuildWorkbookBytes("资产导出", "用友U8固定资产卡片", nil, cols, header, rows)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	f, err := excelize.OpenReader(bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = f.Close() }()

	sheet := "资产导出"
	if got := f.GetSheetName(f.GetActiveSheetIndex()); got != sheet {
		t.Fatalf("active sheet = %q, want %q", got, sheet)
	}
	// 标题在 A1 且合并 A1:C1
	if v, _ := f.GetCellValue(sheet, "A1"); v != "用友U8固定资产卡片" {
		t.Fatalf("title = %q", v)
	}
	merges, _ := f.GetMergeCells(sheet)
	if len(merges) != 1 || merges[0].GetStartAxis() != "A1" || merges[0].GetEndAxis() != "C1" {
		t.Fatalf("merge = %+v, want A1:C1", merges)
	}
	// 表头行号 = 2（标题占 1 行）
	if headerRow != 2 {
		t.Fatalf("headerRow = %d, want 2", headerRow)
	}
	if v, _ := f.GetCellValue(sheet, "B2"); v != "资产名称" {
		t.Fatalf("header B2 = %q", v)
	}
	// 数据行值
	if v, _ := f.GetCellValue(sheet, "A3"); v != "MT-2026-000001" {
		t.Fatalf("A3 = %q", v)
	}
	if v, _ := f.GetCellValue(sheet, "C3"); v != "1234.50" {
		t.Fatalf("C3 金额 = %q, want 1234.50", v)
	}
	// 冻结窗格：YSplit=2（标题+表头）
	panes, _ := f.GetPanes(sheet)
	if !panes.Freeze || panes.YSplit != 2 {
		t.Fatalf("panes freeze=%v ysplit=%d, want freeze=true ysplit=2", panes.Freeze, panes.YSplit)
	}
}

// TestBuildWorkbookNoTitle 无标题：表头即第 1 行，数据从第 2 行起。
func TestBuildWorkbookNoTitle(t *testing.T) {
	cols := []Column{{Name: "名称"}}
	buf, headerRow, err := BuildWorkbookBytes("Sheet", "", nil, cols, []string{"名称"}, [][]any{{"X"}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if headerRow != 1 {
		t.Fatalf("headerRow = %d, want 1", headerRow)
	}
	f, err := excelize.OpenReader(bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = f.Close() }()
	if v, _ := f.GetCellValue("Sheet", "A2"); v != "X" {
		t.Fatalf("A2 = %q, want X", v)
	}
}

// TestBuildWorkbookPreRows 标题 + 表头附加行：附加行占位、表头行号后移、冻结含附加行。
func TestBuildWorkbookPreRows(t *testing.T) {
	cols := []Column{{Name: "甲"}, {Name: "乙"}}
	preRows := [][]string{{"单位名称：", "", "账套日期：", ""}}
	buf, headerRow, err := BuildWorkbookBytes("Sheet", "抬头", preRows, cols, []string{"甲", "乙"}, [][]any{{"1", "2"}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if headerRow != 3 { // 标题 1 行 + 附加行 1 行 → 表头第 3 行
		t.Fatalf("headerRow = %d, want 3", headerRow)
	}
	f, err := excelize.OpenReader(bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = f.Close() }()
	if v, _ := f.GetCellValue("Sheet", "A2"); v != "单位名称：" {
		t.Fatalf("A2 = %q, want 单位名称：", v)
	}
	if v, _ := f.GetCellValue("Sheet", "A4"); v != "1" {
		t.Fatalf("A4 = %q, want 1", v)
	}
	panes, _ := f.GetPanes("Sheet")
	if !panes.Freeze || panes.YSplit != 3 {
		t.Fatalf("panes freeze=%v ysplit=%d, want freeze=true ysplit=3", panes.Freeze, panes.YSplit)
	}
}

// TestSanitizeSheetName 非法字符与超长截断。
func TestSanitizeSheetName(t *testing.T) {
	if got := SanitizeSheetName(`a/b\c:d?e*f[g]`); got != "a_b_c_d_e_f_g_" {
		t.Fatalf("sanitize = %q", got)
	}
	long := make([]rune, 40)
	for i := range long {
		long[i] = '长'
	}
	if got := SanitizeSheetName(string(long)); len([]rune(got)) != 31 {
		t.Fatalf("len = %d, want 31", len([]rune(got)))
	}
	if SanitizeSheetName("") != "Sheet" {
		t.Fatalf("empty should fallback Sheet")
	}
}
