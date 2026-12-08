// Package pmtemplate 母版保真导出（0010 Phase 5）：以《公司项目梳理台账》原模板为母版，
// excelize 只写值不改样式，保留全部公式 / 条件格式 / 下拉 / 看板图表。
// 写入规则（Phase 0 验证结论）：
//   - 日期写 Excel 序列号（UTC 数学，1899-12-30 基准）
//   - 公式单元格：先 SetCellValue 写缓存值，再 SetCellFormula 恢复原公式（顺序反了会删公式）
//   - FullCalcOnLoad：Excel / WPS 打开时全量重算，缓存值供不重算的预览器显示
//   - 示例区只清手工列的值（公式列保留，打开重算后自然归零）
//   - 模板下拉与公式全部按中文值匹配（进行中/研发部/人力成本…），因此枚举一律写显示名：
//     状态/优先级/风险/里程碑状态/发票走 domain 固定映射，部门/类型/科目/支付方式走调用方传入的字典映射
package pmtemplate

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"time"

	"github.com/xuri/excelize/v2"

	"mutag/backend/internal/domain"
)

//go:embed template.xlsx
var templateXLSX []byte

// excelEpoch 序列号基准（Excel 1900 日期系统）。
var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// excelSerial YYYY-MM-DD → Excel 序列号；非法日期返回 0（模板显示为空）。
func excelSerial(day string) float64 {
	t, err := time.ParseInLocation("2006-01-02", day, time.UTC)
	if err != nil {
		return 0
	}
	return t.Sub(excelEpoch).Hours() / 24
}

// Labels 字典码 → 中文显示名（模板下拉值；缺映射时写码值兜底）。
type Labels struct {
	Dept, Ptype, Category, PayMethod map[string]string
}

// Overview 看板缓存值（与 API 层 pmCompute 同口径，由调用方填充）。
// 部门行按模板固定顺序（F12:F17 研发/市场/销售/运营/财务/行政；模板无「其他」行，超出部门不上看板）。
type Overview struct {
	Total       int
	Ongoing     int
	Accepted    int
	AvgProgress float64   // 小数（0.59）
	Budget      float64   // 元
	Spent       float64   // 元
	ExecRate    any       // 小数；总预算为 0 → ""
	Overspend   int       //
	StatusRows  [5][3]any // 行 12~16（未启动/进行中/已暂停/已验收/已取消）：{count, budget元, spent元}
	DeptRows    [6][5]any // 行 12~17（研发/市场/销售/运营/财务/行政）：{count, budget, spent, rate, overspend}
}

const (
	sheetBoard = "项目看板"
	sheetProj  = "项目总台账"
	sheetMs    = "进度跟踪"
	sheetExp   = "费用明细"
)

// 手工列清单（示例区清值用；公式列不清——公式保留，打开重算自然归零）
var (
	projManualCols = []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N", "P", "T", "U", "V", "W", "X"}
	msManualCols   = []string{"A", "B", "D", "E", "F", "G", "H", "I", "J", "L", "M", "N"} // C 名称带出、K 偏差 为公式列
	expManualCols  = []string{"A", "B", "C", "E", "F", "G", "H", "I", "J", "K", "L", "M"} // D 名称带出 为公式列
)

// Render 以模板为母版渲染当前数据。
func Render(projects []domain.PmProject, milestones []domain.PmMilestone, expenses []domain.PmExpense,
	labels Labels, ov Overview) (*excelize.File, error) {
	f, err := excelize.OpenReader(bytes.NewReader(templateXLSX))
	if err != nil {
		return nil, fmt.Errorf("open embedded template: %w", err)
	}

	// ---- 1) 清示例区手工列的值（保样式保公式） ----
	for _, spec := range []struct {
		sheet string
		cols  []string
	}{
		{sheetProj, projManualCols}, {sheetMs, msManualCols}, {sheetExp, expManualCols},
	} {
		for r := 4; r <= 16; r++ {
			for _, c := range spec.cols {
				_ = f.SetCellValue(spec.sheet, c+itoa(r), "")
			}
		}
	}

	// ---- 2) 项目总台账（24 列，公式列 O/Q/R/S 写缓存值+恢复公式） ----
	for i := range projects {
		p := &projects[i]
		r := itoa(i + 4)
		put := func(col string, v any) { _ = f.SetCellValue(sheetProj, col+r, v) }
		put("A", i+1)
		put("B", p.Code)
		put("C", p.Name)
		put("D", label(labels.Dept, p.Dept))
		put("E", label(labels.Ptype, p.Ptype))
		put("F", p.OwnerName)
		put("G", domain.PmPriorityText[p.Priority])
		put("H", excelSerial(p.ApproveDate))
		put("I", excelSerial(p.PlanStart))
		put("J", excelSerial(p.PlanEnd))
		if p.ActualEnd != nil {
			put("K", excelSerial(*p.ActualEnd))
		}
		put("L", domain.PmStatusText[p.Status])
		put("M", deref(p.Stage))
		put("N", float64(p.Progress)/100)
		budget := float64(p.BudgetCents) / 100
		spent := float64(p.SpentCents) / 100
		rate := any("")
		if budget > 0 {
			rate = spent / budget
		}
		put("P", budget)
		setFormulaCell(f, sheetProj, "O"+r, float64(planDays(p.PlanStart, p.PlanEnd)))
		setFormulaCell(f, sheetProj, "Q"+r, spent)
		setFormulaCell(f, sheetProj, "R"+r, budget-spent)
		setFormulaCell(f, sheetProj, "S"+r, rate)
		put("T", domain.PmRiskText[p.RiskLevel])
		put("U", deref(p.Risks))
		put("V", deref(p.NextAction))
		put("W", deref(p.Remark))
		put("X", excelSerial(p.UpdatedAt.Format("2006-01-02")))
	}

	// ---- 3) 进度跟踪（14 列；C 名称带出、K 偏差天数 为公式列） ----
	for i := range milestones {
		m := &milestones[i]
		r := itoa(i + 4)
		put := func(col string, v any) { _ = f.SetCellValue(sheetMs, col+r, v) }
		put("A", i+1)
		put("B", projectCode(projects, m.ProjectID))
		setFormulaCellRaw(f, sheetMs, "C"+r)
		put("D", m.Name)
		put("E", excelSerial(m.PlanStart))
		put("F", excelSerial(m.PlanEnd))
		if m.ActualEnd != nil {
			put("G", excelSerial(*m.ActualEnd))
		}
		put("H", deref(m.Responsible))
		put("I", domain.PmMsStatusText[m.Status])
		put("J", float64(m.Progress)/100)
		setFormulaCell(f, sheetMs, "K"+r, msDeviation(m.PlanEnd, deref(m.ActualEnd)))
		put("L", deref(m.Deliverable))
		put("M", deref(m.DelayReason))
		put("N", deref(m.Remark))
	}

	// ---- 4) 费用明细（13 列；D 名称带出 为公式列） ----
	for i := range expenses {
		e := &expenses[i]
		r := itoa(i + 4)
		put := func(col string, v any) { _ = f.SetCellValue(sheetExp, col+r, v) }
		put("A", i+1)
		put("B", excelSerial(e.SpentDate))
		put("C", projectCode(projects, e.ProjectID))
		setFormulaCellRaw(f, sheetExp, "D"+r)
		put("E", label(labels.Category, e.Category))
		put("F", deref(e.Description))
		put("G", deref(e.Vendor))
		put("H", deref(e.VoucherNo))
		put("I", float64(e.AmountCents)/100)
		put("J", label(labels.PayMethod, e.PayMethod))
		put("K", domain.PmInvoiceText[e.InvoiceStatus])
		put("L", deref(e.Handler))
		put("M", deref(e.Remark))
	}

	// ---- 5) 看板缓存值（值→恢复公式→再写值：预览器见新值，Excel 打开重算后一致） ----
	board := map[string]any{
		"A5": ov.Total, "C5": ov.Ongoing, "E5": ov.Accepted, "G5": ov.AvgProgress,
		"A8": ov.Budget, "C8": ov.Spent, "E8": ov.ExecRate, "G8": ov.Overspend,
		"B17": ov.Total, "C17": ov.Budget, "D17": ov.Spent,
		"G18": ov.Total, "H18": ov.Budget, "I18": ov.Spent, "J18": ov.ExecRate, "K18": ov.Overspend,
	}
	for i, row := range []string{"12", "13", "14", "15", "16"} {
		rw := ov.StatusRows[i]
		board["A"+row] = domain.PmStatusText[domain.PmStatuses[i]]
		board["B"+row], board["C"+row], board["D"+row] = rw[0], rw[1], rw[2]
	}
	for i, row := range []string{"12", "13", "14", "15", "16", "17"} {
		dr := ov.DeptRows[i]
		board["G"+row], board["H"+row], board["I"+row], board["J"+row], board["K"+row] = dr[0], dr[1], dr[2], dr[3], dr[4]
	}
	// 部门名按模板行固定（F12:F17），保证公式 $F12 匹配
	for i, name := range []string{"研发部", "市场部", "销售部", "运营部", "财务部", "行政部"} {
		board["F"+[]string{"12", "13", "14", "15", "16", "17"}[i]] = name
	}
	// setFormulaCell 内部顺序即 Phase 0 结论：先读原公式 → SetCellValue 写缓存 → SetCellFormula 恢复
	// （SetCellValue 会删公式，所以公式必须先读；SetCellFormula 保留已写的 <v> 缓存）。
	for cell, v := range board {
		setFormulaCell(f, sheetBoard, cell, v)
	}

	// ---- 6) 打开时全量重算 ----
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: boolPtr(true)}); err != nil {
		return nil, err
	}
	return f, nil
}

// Write 渲染并输出 xlsx 字节流。
func Write(w io.Writer, projects []domain.PmProject, milestones []domain.PmMilestone,
	expenses []domain.PmExpense, labels Labels, ov Overview) error {
	f, err := Render(projects, milestones, expenses, labels, ov)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Write(w)
}

// ---------------------------------------------------------------------------
// 内部件
// ---------------------------------------------------------------------------

// setFormulaCell 公式单元格：写缓存值 → 恢复原公式（模板同格；顺序反了会删公式）。
func setFormulaCell(f *excelize.File, sheet, cell string, cache any) {
	formula, _ := f.GetCellFormula(sheet, cell)
	_ = f.SetCellValue(sheet, cell, cache)
	if formula != "" {
		_ = f.SetCellFormula(sheet, cell, formula)
	}
}

// setFormulaCellRaw 公式单元格：只恢复公式（缓存值交给 FullCalcOnLoad 重算）。
func setFormulaCellRaw(f *excelize.File, sheet, cell string) {
	formula, _ := f.GetCellFormula(sheet, cell)
	if formula != "" {
		_ = f.SetCellFormula(sheet, cell, formula)
	}
}

func planDays(start, end string) int {
	s, e := parseDay(start), parseDay(end)
	if s.IsZero() || e.IsZero() {
		return 0
	}
	return int(e.Sub(s).Hours()/24) + 1
}

// msDeviation 里程碑偏差天数（模板口径）：有实际完成=实际−计划；否则 MAX(0, 今天−计划)。
func msDeviation(planEnd, actualEnd string) float64 {
	p, a := parseDay(planEnd), parseDay(actualEnd)
	if p.IsZero() {
		return 0
	}
	if a.IsZero() {
		today := excelSerial(time.Now().UTC().Format("2006-01-02"))
		return today - excelSerial(planEnd)
	}
	return excelSerial(actualEnd) - excelSerial(planEnd)
}

func parseDay(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

func projectCode(projects []domain.PmProject, id int64) string {
	for i := range projects {
		if projects[i].ID == id {
			return projects[i].Code
		}
	}
	return ""
}

func label(m map[string]string, code string) string {
	if v, ok := m[code]; ok && v != "" {
		return v
	}
	return code
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func boolPtr(b bool) *bool { return &b }
