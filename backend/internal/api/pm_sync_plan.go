// pm_sync_plan.go 同步比对：腾讯文档三张表 → 同步计划（新建 / 更新 / 明细增改 / 错误 / 跳过）。
// 比对值一律用系统码与原始数值（展示层的字典翻译由前端做——与变更履历同一约定）。
// 匹配规则（讨论稿 §14.6）：项目按编号；里程碑按「编号+名称」且要看到已作废记录（只作废→跳过）；
// 费用按组合键计数补差额（只增）。
package api

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/repo"
	"mutag/backend/internal/tdoc"
)

// 同步的三张表（模板表名）与各自要认的表头（模板原文；列名带别名时经 alias 归一到解码键）。
const (
	pmSyncSheetProjects = "项目总台账"
	pmSyncSheetMs       = "进度跟踪"
	pmSyncSheetExpenses = "费用明细"
	pmSyncMaxRows       = 1000 // 单表最多读取的行数
)

var pmSyncProjKeys = []string{"项目编号", "项目名称", "所属部门", "项目类型", "负责人", "优先级", "立项日期",
	"计划开始", "计划完成", "实际完成日", "项目状态", "当前阶段", "进度(%)", "总预算(¥)", "风险等级",
	"主要风险与问题", "下一步行动", "备注"}
var pmSyncProjAliases = map[string]string{
	"项目编号": "编号", "项目名称": "名称", "进度(%)": "进度", "总预算(¥)": "总预算",
}

var pmSyncMsKeys = []string{"项目编号", "里程碑/阶段", "计划开始", "计划完成", "实际完成", "责任人",
	"完成状态", "完成率", "交付物/成果", "延期原因与说明", "备注"}
var pmSyncMsAliases = map[string]string{
	"里程碑/阶段": "里程碑", "交付物/成果": "交付物", "延期原因与说明": "延期原因",
}

var pmSyncExpKeys = []string{"支出日期", "项目编号", "费用科目", "费用说明", "供应商/收款方", "合同/凭证号",
	"金额(¥)", "支付方式", "发票状态", "经办人", "备注"}
var pmSyncExpAliases = map[string]string{
	"供应商/收款方": "供应商", "合同/凭证号": "凭证号", "金额(¥)": "金额",
}

// pmSyncFieldDef 一个可同步字段：key（比对与写入）、label（前端展示）。
type pmSyncFieldDef struct{ Key, Label string }

var pmSyncProjectFieldDefs = []pmSyncFieldDef{
	{"name", "项目名称"}, {"dept", "所属部门"}, {"ptype", "项目类型"}, {"owner", "负责人"},
	{"priority", "优先级"}, {"approve_date", "立项日期"}, {"plan_start", "计划开始"},
	{"plan_end", "计划完成"}, {"actual_end", "实际完成日"}, {"status", "项目状态"},
	{"stage", "当前阶段"}, {"progress", "进度"}, {"budget_cents", "总预算"}, {"risk_level", "风险等级"},
	{"risks", "主要风险与问题"}, {"next_action", "下一步行动"}, {"remark", "备注"},
}

var pmSyncMsFieldDefs = []pmSyncFieldDef{
	{"plan_start", "计划开始"}, {"plan_end", "计划完成"}, {"actual_end", "实际完成"},
	{"responsible", "责任人"}, {"status", "完成状态"}, {"progress", "完成率"},
	{"deliverable", "交付物"}, {"delay_reason", "延期原因"}, {"remark", "备注"},
}

// ---------------------------------------------------------------------------
// 行规整与比对原语
// ---------------------------------------------------------------------------

// pmSyncRenameRows 网格行对象 → 解码行：表头别名归一，带工作表行号（错误提示用）。
func pmSyncRenameRows(rows []tdoc.Row, aliases map[string]string) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		row := make(map[string]any, len(r.Values)+1)
		for k, v := range r.Values {
			if alias, ok := aliases[k]; ok {
				k = alias
			}
			row[k] = v
		}
		row["_row"] = r.No
		out = append(out, row)
	}
	return out
}

// pmSyncProjectRaw 库内项目的比对值（owner = admin id；数值原生类型）。
func pmSyncProjectRaw(p *domain.PmProject) map[string]any {
	return map[string]any{
		"name": p.Name, "dept": p.Dept, "ptype": p.Ptype, "owner": p.OwnerAdminID,
		"priority": p.Priority, "approve_date": p.ApproveDate, "plan_start": p.PlanStart,
		"plan_end": p.PlanEnd, "actual_end": deref(p.ActualEnd), "status": string(p.Status),
		"stage": deref(p.Stage), "progress": p.Progress, "budget_cents": p.BudgetCents,
		"risk_level": p.RiskLevel, "risks": deref(p.Risks), "next_action": deref(p.NextAction),
		"remark": deref(p.Remark),
	}
}

// pmSyncRowValue 解码行里项目字段的比对值（与库内同型）。
func pmSyncRowValue(row map[string]any, key string) any {
	switch key {
	case "owner":
		return int64(num(row["owner_admin_id"]))
	case "progress":
		return int(num(row["progress"]))
	case "budget_cents":
		return int64(num(row["budget_cents"]))
	}
	return rowText(row, key)
}

// pmSyncMsRaw 库内里程碑的比对值。
func pmSyncMsRaw(m *domain.PmMilestone) map[string]any {
	return map[string]any{
		"plan_start": m.PlanStart, "plan_end": m.PlanEnd, "actual_end": deref(m.ActualEnd),
		"responsible": deref(m.Responsible), "status": string(m.Status), "progress": m.Progress,
		"deliverable": deref(m.Deliverable), "delay_reason": deref(m.DelayReason), "remark": deref(m.Remark),
	}
}

// pmSyncMsRowValue 解码行里里程碑字段的比对值。
func pmSyncMsRowValue(row map[string]any, key string) any {
	if key == "progress" {
		return int(num(row["progress"]))
	}
	return rowText(row, key)
}

// pmSyncRawValue 库内对象（项目或里程碑）某字段的比对值。
func pmSyncRawValue(p any, key string) any {
	switch t := p.(type) {
	case *domain.PmProject:
		return pmSyncProjectRaw(t)[key]
	case *domain.PmMilestone:
		return pmSyncMsRaw(t)[key]
	}
	return nil
}

// pmSyncTextOf 比对值转文本（nil 与空白归一为空串）。
func pmSyncTextOf(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	}
	return fmt.Sprintf("%v", v)
}

// pmSyncRawEqual 比对旧值：items 经 JSON 往返后整数成了 float64，数值键按数值比，其余按文本比。
func pmSyncRawEqual(key string, a, b any) bool {
	switch key {
	case "owner", "progress", "budget_cents":
		return num(a) == num(b)
	}
	return pmSyncTextOf(a) == pmSyncTextOf(b)
}

// pmSyncOptText 可空文本字段写入值（空 → nil）。
func pmSyncOptText(v any) *string {
	if s := pmSyncTextOf(v); s != "" {
		return &s
	}
	return nil
}

// pmSyncSetProjectField 把一个同步字段的值写到项目结构（确认写入与回滚恢复共用）。
func pmSyncSetProjectField(p *domain.PmProject, key string, v any) {
	switch key {
	case "name":
		p.Name = pmSyncTextOf(v)
	case "dept":
		p.Dept = pmSyncTextOf(v)
	case "ptype":
		p.Ptype = pmSyncTextOf(v)
	case "owner":
		p.OwnerAdminID = int64(num(v))
	case "priority":
		p.Priority = pmSyncTextOf(v)
	case "approve_date":
		p.ApproveDate = pmSyncTextOf(v)
	case "plan_start":
		p.PlanStart = pmSyncTextOf(v)
	case "plan_end":
		p.PlanEnd = pmSyncTextOf(v)
	case "actual_end":
		p.ActualEnd = pmSyncOptText(v)
	case "status":
		p.Status = domain.PmStatus(pmSyncTextOf(v))
	case "stage":
		p.Stage = pmSyncOptText(v)
	case "progress":
		p.Progress = int(num(v))
	case "budget_cents":
		p.BudgetCents = int64(num(v))
	case "risk_level":
		p.RiskLevel = pmSyncTextOf(v)
	case "risks":
		p.Risks = pmSyncOptText(v)
	case "next_action":
		p.NextAction = pmSyncOptText(v)
	case "remark":
		p.Remark = pmSyncOptText(v)
	}
}

// pmSyncSetMsField 把一个同步字段的值写到里程碑结构。
func pmSyncSetMsField(m *domain.PmMilestone, key string, v any) {
	switch key {
	case "plan_start":
		m.PlanStart = pmSyncTextOf(v)
	case "plan_end":
		m.PlanEnd = pmSyncTextOf(v)
	case "actual_end":
		m.ActualEnd = pmSyncOptText(v)
	case "responsible":
		m.Responsible = pmSyncOptText(v)
	case "status":
		m.Status = domain.PmMsStatus(pmSyncTextOf(v))
	case "progress":
		m.Progress = int(num(v))
	case "deliverable":
		m.Deliverable = pmSyncOptText(v)
	case "delay_reason":
		m.DelayReason = pmSyncOptText(v)
	case "remark":
		m.Remark = pmSyncOptText(v)
	}
}

// pmSyncExpenseKey 费用组合键：编号+支出日期+金额+凭证号+供应商+说明（去空白、不分大小写）。
func pmSyncExpenseKey(projectCode string, row map[string]any) string {
	norm := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
	}
	return strings.Join([]string{
		norm(projectCode), norm(rowText(row, "spent_date")),
		strconv.FormatInt(int64(num(row["amount_cents"])), 10),
		norm(rowText(row, "voucher_no")), norm(rowText(row, "vendor")), norm(rowText(row, "description")),
	}, "|")
}

// ---------------------------------------------------------------------------
// 计划构建
// ---------------------------------------------------------------------------

// pmSyncBuildPlan 三张表解码行 → 同步计划（items 落批次，out 返回给前端预览）。
func (d Deps) pmSyncBuildPlan(ctx context.Context, projRows, msRows, expRows []map[string]any) (map[string]any, gin.H, error) {
	dicts, err := d.Store.PmDicts().ListAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	dec := newPmImportDecoder(dicts)
	ownerByName, err := d.pmOwnerByName(ctx)
	if err != nil {
		return nil, nil, err
	}
	// 既有项目（含已取消）：编号 → 项目
	allProjects, _, err := d.Store.PmProjects().List(ctx, repo.PmProjectFilter{ShowCancelled: true, Size: 0})
	if err != nil {
		return nil, nil, err
	}
	projectByCode := map[string]*domain.PmProject{}
	codeByID := map[int64]string{}
	for i := range allProjects {
		p := &allProjects[i]
		projectByCode[p.Code] = p
		codeByID[p.ID] = p.Code
	}

	errs := []pmImportError{}
	skipped := []pmImportError{}
	errAt := func(sheet string, row int, msg string) {
		errs = append(errs, pmImportError{Sheet: sheet, Row: row, Filed: msg})
	}
	skipAt := func(sheet string, row int, msg string) {
		skipped = append(skipped, pmImportError{Sheet: sheet, Row: row, Filed: msg})
	}

	// ---- 项目：按编号分新建 / 更新（逐字段比对） ----
	createRows := []map[string]any{}
	updateItems := []map[string]any{}
	for _, row := range projRows {
		line := int(num(row["_row"]))
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("项目", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "编号"))
		norm, msg := dec.project(ctx, d, row, ownerByName)
		if msg != "" {
			errAt("项目", line, msg)
			continue
		}
		cur, exists := projectByCode[code]
		switch {
		case code == "" || !exists:
			if code != "" {
				norm["code"] = code
			}
			createRows = append(createRows, norm) // 无编号行确认时系统取号
		default:
			curRaw := pmSyncProjectRaw(cur)
			fields := []map[string]any{}
			oldRaw := map[string]any{}
			for _, def := range pmSyncProjectFieldDefs {
				nv := pmSyncRowValue(norm, def.Key)
				ov := curRaw[def.Key]
				if pmSyncRawEqual(def.Key, ov, nv) {
					continue
				}
				f := map[string]any{"key": def.Key, "label": def.Label, "old": ov, "new": nv}
				if def.Key == "owner" {
					f["old"] = d.pmAdminName(ctx, cur.OwnerAdminID)
					f["new"] = rowText(row, "负责人")
					f["owner_admin_id"] = nv
				}
				fields = append(fields, f)
				oldRaw[def.Key] = ov
			}
			if len(fields) > 0 {
				updateItems = append(updateItems, map[string]any{
					"code": code, "project_id": cur.ID,
					"fields": fields, "old_raw": oldRaw, "row": norm,
				})
			}
		}
	}

	knownCode := func(code string) bool {
		if _, ok := projectByCode[code]; ok {
			return true
		}
		for _, r := range createRows {
			if rowText(r, "code") == code {
				return true
			}
		}
		return false
	}

	// ---- 里程碑：按「编号+名称」在含已作废的记录里匹配 ----
	allMs, err := d.Store.PmMilestones().ListAllWithVoided(ctx)
	if err != nil {
		return nil, nil, err
	}
	msAdd := []map[string]any{}
	msUpdates := []map[string]any{}
	msSkipVoided := []map[string]any{}
	for _, row := range msRows {
		line := int(num(row["_row"]))
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("里程碑", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "项目编号"))
		if !knownCode(code) {
			errAt("里程碑", line, "项目编号不存在："+code)
			continue
		}
		norm, msg := dec.milestone(row)
		if msg != "" {
			errAt("里程碑", line, msg)
			continue
		}
		name := rowText(norm, "name")
		var active, voided *domain.PmMilestone
		for i := range allMs {
			m := &allMs[i]
			if codeByID[m.ProjectID] == code && m.Name == name {
				if m.VoidedAt == nil {
					active = m
				} else {
					voided = m
				}
			}
		}
		switch {
		case active != nil:
			curRaw := pmSyncMsRaw(active)
			fields := []map[string]any{}
			oldRaw := map[string]any{}
			for _, def := range pmSyncMsFieldDefs {
				nv := pmSyncMsRowValue(norm, def.Key)
				ov := curRaw[def.Key]
				if pmSyncRawEqual(def.Key, ov, nv) {
					continue
				}
				fields = append(fields, map[string]any{"key": def.Key, "label": def.Label, "old": ov, "new": nv})
				oldRaw[def.Key] = ov
			}
			if len(fields) > 0 {
				msUpdates = append(msUpdates, map[string]any{
					"code": code, "project_id": active.ProjectID, "milestone_id": active.ID, "name": name,
					"fields": fields, "old_raw": oldRaw, "row": norm,
				})
			}
		case voided != nil:
			msSkipVoided = append(msSkipVoided, map[string]any{
				"code": code, "name": name, "row": line,
				"msg": "同名里程碑已作废，不自动恢复；如需继续使用请在系统里重新创建",
			})
		default:
			norm["project_code"] = code
			msAdd = append(msAdd, norm)
		}
	}

	// ---- 费用：组合键计数补差额（只增不改） ----
	allExp, err := d.Store.PmExpenses().ListAllWithVoided(ctx)
	if err != nil {
		return nil, nil, err
	}
	muCount := map[string]int{}
	for i := range allExp {
		e := &allExp[i]
		muCount[pmSyncExpenseKey(codeByID[e.ProjectID], map[string]any{
			"spent_date": e.SpentDate, "amount_cents": e.AmountCents,
			"voucher_no": deref(e.VoucherNo), "vendor": deref(e.Vendor), "description": deref(e.Description),
		})]++
	}
	expAdd := []map[string]any{}
	sheetByKey := map[string][]map[string]any{}
	for _, row := range expRows {
		line := int(num(row["_row"]))
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("费用", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "项目编号"))
		if !knownCode(code) {
			errAt("费用", line, "项目编号不存在："+code)
			continue
		}
		norm, msg := dec.expense(row)
		if msg != "" {
			errAt("费用", line, msg)
			continue
		}
		norm["project_code"] = code
		key := pmSyncExpenseKey(code, norm)
		sheetByKey[key] = append(sheetByKey[key], norm)
	}
	for key, rowsForKey := range sheetByKey {
		if extra := len(rowsForKey) - muCount[key]; extra > 0 {
			expAdd = append(expAdd, rowsForKey[:extra]...)
		}
	}

	items := map[string]any{
		"create_projects": createRows, "update_projects": updateItems,
		"milestone_adds": msAdd, "milestone_updates": msUpdates, "expense_adds": expAdd,
	}
	out := gin.H{
		"create_projects": createRows, "update_projects": updateItems,
		"milestones": gin.H{"add": msAdd, "update": msUpdates, "skip_voided": msSkipVoided},
		"expenses":   gin.H{"add": expAdd},
		"errors":     errs, "skipped": skipped,
		"counts": gin.H{
			"create": len(createRows), "update": len(updateItems),
			"ms_add": len(msAdd), "ms_update": len(msUpdates), "ms_skip_voided": len(msSkipVoided),
			"exp_add": len(expAdd), "errors": len(errs), "skipped": len(skipped),
		},
	}
	return items, out, nil
}
