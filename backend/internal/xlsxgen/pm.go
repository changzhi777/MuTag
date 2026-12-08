// pm.go 项目管理报表（0010 Phase 5）：排版版三 sheet（项目台账 / 进度跟踪 / 费用明细）。
// 列口径与《公司项目梳理台账》模板一致，枚举写中文显示名；金额数值型 0.00。
package xlsxgen

import (
	"strconv"
	"time"

	"github.com/xuri/excelize/v2"

	"mutag/backend/internal/domain"
)

// PMPlainWorkbook 排版版：三 sheet 工作簿（冻结表头、金额数值型、列宽自适应）。
func PMPlainWorkbook(projects []domain.PmProject, milestones []domain.PmMilestone,
	expenses []domain.PmExpense, deptLabel, ptypeLabel, categoryLabel, payLabel func(string) string) (*excelize.File, error) {
	// ---- Sheet 1：项目总台账（24 列，口径与模板一致） ----
	projCols := []Column{
		{Name: "序号"}, {Name: "项目编号"}, {Name: "项目名称"}, {Name: "所属部门"}, {Name: "项目类型"},
		{Name: "负责人"}, {Name: "优先级"}, {Name: "立项日期"}, {Name: "计划开始"}, {Name: "计划完成"},
		{Name: "实际完成日"}, {Name: "项目状态"}, {Name: "当前阶段"}, {Name: "进度(%)"},
		{Name: "计划工期(天)"}, {Name: "总预算(¥)", Money: true}, {Name: "累计支出(¥)", Money: true},
		{Name: "剩余预算(¥)", Money: true}, {Name: "预算执行率"}, {Name: "风险等级"},
		{Name: "主要风险与问题"}, {Name: "下一步行动"}, {Name: "备注"}, {Name: "更新日期"},
	}
	projRows := make([][]any, 0, len(projects))
	for i := range projects {
		p := &projects[i]
		budget := float64(p.BudgetCents) / 100
		spent := float64(p.SpentCents) / 100
		rate := ""
		if p.BudgetCents > 0 {
			rate = pctText(float64(p.SpentCents) / float64(p.BudgetCents) * 100)
		}
		projRows = append(projRows, []any{
			i + 1, p.Code, p.Name, deptLabel(p.Dept), ptypeLabel(p.Ptype), p.OwnerName,
			domain.PmPriorityText[p.Priority], p.ApproveDate, p.PlanStart, p.PlanEnd, datePtr(p.ActualEnd),
			domain.PmStatusText[p.Status], textPtr(p.Stage), pctText(float64(p.Progress)),
			planDays(p.PlanStart, p.PlanEnd),
			budget, spent, budget - spent, rate,
			domain.PmRiskText[p.RiskLevel], textPtr(p.Risks), textPtr(p.NextAction), textPtr(p.Remark),
			p.UpdatedAt.Format("2006-01-02"),
		})
	}
	projHeader := make([]string, len(projCols))
	for i, c := range projCols {
		projHeader[i] = c.Name
	}
	f, _, err := BuildWorkbook("项目总台账", "公司项目总台账（一行一个项目）", nil, projCols, projHeader, projRows)
	if err != nil {
		return nil, err
	}

	// ---- Sheet 2：进度跟踪（14 列） ----
	msHeader := []string{"序号", "项目编号", "项目名称", "里程碑/阶段", "计划开始", "计划完成", "实际完成",
		"责任人", "完成状态", "完成率", "偏差天数", "交付物/成果", "延期原因与说明", "备注"}
	msCols := make([]Column, len(msHeader))
	for i, h := range msHeader {
		msCols[i] = Column{Name: h}
	}
	msRows := make([][]any, 0, len(milestones))
	for i := range milestones {
		m := &milestones[i]
		msRows = append(msRows, []any{
			i + 1, projectCodeOf(projects, m.ProjectID), projectNameOf(projects, m.ProjectID), m.Name,
			m.PlanStart, m.PlanEnd, datePtr(m.ActualEnd), textPtr(m.Responsible),
			domain.PmMsStatusText[m.Status], pctText(float64(m.Progress)), deviationText(m.PlanEnd, m.ActualEnd),
			textPtr(m.Deliverable), textPtr(m.DelayReason), textPtr(m.Remark),
		})
	}
	if _, err := AppendSheet(f, "进度跟踪", "项目进度跟踪（一行一个里程碑 / 阶段）", nil, msCols, msHeader, msRows); err != nil {
		return nil, err
	}

	// ---- Sheet 3：费用明细（13 列） ----
	expHeader := []string{"序号", "支出日期", "项目编号", "项目名称", "费用科目", "费用说明", "供应商/收款方",
		"合同/凭证号", "金额(¥)", "支付方式", "发票状态", "经办人", "备注"}
	expCols := make([]Column, len(expHeader))
	for i, h := range expHeader {
		expCols[i] = Column{Name: h, Money: h == "金额(¥)"}
	}
	expRows := make([][]any, 0, len(expenses))
	for i := range expenses {
		e := &expenses[i]
		expRows = append(expRows, []any{
			i + 1, e.SpentDate, projectCodeOf(projects, e.ProjectID), projectNameOf(projects, e.ProjectID),
			categoryLabel(e.Category), textPtr(e.Description), textPtr(e.Vendor), textPtr(e.VoucherNo),
			float64(e.AmountCents) / 100, payLabel(e.PayMethod),
			domain.PmInvoiceText[e.InvoiceStatus], textPtr(e.Handler), textPtr(e.Remark),
		})
	}
	if _, err := AppendSheet(f, "费用明细", "项目费用明细（一行一笔支出）", nil, expCols, expHeader, expRows); err != nil {
		return nil, err
	}
	return f, nil
}

func projectCodeOf(projects []domain.PmProject, id int64) string {
	for i := range projects {
		if projects[i].ID == id {
			return projects[i].Code
		}
	}
	return ""
}

func projectNameOf(projects []domain.PmProject, id int64) string {
	for i := range projects {
		if projects[i].ID == id {
			return projects[i].Name
		}
	}
	return ""
}

func datePtr(d *string) string {
	if d == nil {
		return ""
	}
	return *d
}

func textPtr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func planDays(start, end string) int {
	s, e := parseDay(start), parseDay(end)
	if s.IsZero() || e.IsZero() {
		return 0
	}
	return int(e.Sub(s).Hours()/24) + 1
}

// deviationText 里程碑偏差天数（模板口径）：有实际完成=实际−计划；否则 MAX(0, 今天−计划)。
func deviationText(planEnd string, actualEnd *string) string {
	p := parseDay(planEnd)
	if p.IsZero() {
		return "0"
	}
	var end time.Time
	if actualEnd != nil && *actualEnd != "" {
		end = parseDay(*actualEnd)
	} else {
		end = time.Now()
	}
	if end.IsZero() {
		return "0"
	}
	d := int(end.Sub(p).Hours() / 24)
	if d < 0 {
		d = 0
	}
	return strconv.Itoa(d)
}

// pctText 59 → "59%"，59.5 → "59.5%"。
func pctText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "%"
}

func parseDay(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}
