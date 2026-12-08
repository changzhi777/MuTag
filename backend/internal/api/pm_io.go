// pm_io.go 项目导入导出 API（0010 Phase 5）。
// 导出：GET /pm/export.xlsx?mode=plain|template（排版版 / 母版保真；全员可读）。
// 导入：POST /pm/import/preview → POST /pm/import/batches/:id/confirm → rollback（仅管理员，
// 与「仅管理员可新建项目」同口径）；纪律：示例行跳过、编号已存在跳过、错误行拦截确认、
// 回滚 = 取消本次新增项目（编号保留不回池）+ 删除本次新增里程碑/费用。
// 导入行接受中文显示名或码值（模板原文即中文），后端统一转码校验。
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/pmtemplate"
	"mutag/backend/internal/repo"
	"mutag/backend/internal/xlsxgen"
)

// nowTextText 兼容别名：批次表 SQL 直插的时间戳（与 repo.nowText 同格式：UTC 毫秒 +00:00）。
func nowText() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000+00:00")
}

// ---------------------------------------------------------------------------
// 导出
// ---------------------------------------------------------------------------

// pmExportXLSX GET /api/admin/pm/export.xlsx?mode=plain|template
func (d Deps) pmExportXLSX(c *gin.Context) {
	ctx := c.Request.Context()
	projects, err := d.Store.PmProjects().ListAll(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	milestones, err := d.Store.PmMilestones().ListAll(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	expenses, _, err := d.Store.PmExpenses().List(ctx, repo.PmExpenseFilter{})
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	dicts, err := d.Store.PmDicts().ListAll(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	deptMap, ptypeMap, catMap, payMap := dictLabelMaps(dicts)
	labels := pmtemplate.Labels{
		Dept: deptMap, Ptype: ptypeMap, Category: catMap, PayMethod: payMap,
	}
	name := "MuTag项目台账_" + time.Now().Format("2006-01-02") + ".xlsx"
	disposition := `attachment; filename="pm_export.xlsx"; filename*=UTF-8''` + strings.ReplaceAll(name, " ", "_")

	switch c.Query("mode") {
	case "template":
		ov, _, err := d.pmCompute(ctx, pmToday())
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		c.Header("Content-Disposition", disposition)
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		if err := pmtemplate.Write(c.Writer, projects, milestones, expenses, labels, d.pmOverviewFill(dicts, ov)); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
		}
	default:
		f, err := xlsxgen.PMPlainWorkbook(projects, milestones, expenses,
			func(v string) string { return labelOf(deptMap, v) },
			func(v string) string { return labelOf(ptypeMap, v) },
			func(v string) string { return labelOf(catMap, v) },
			func(v string) string { return labelOf(payMap, v) })
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		c.Header("Content-Disposition", disposition)
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		if err := f.Write(c.Writer); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
		}
	}
}

// pmOverviewFill 把 pmCompute 结果填进模板看板缓存结构（部门行按模板固定六行）。
func (d Deps) pmOverviewFill(dicts []domain.PmDict, ov *pmOverviewData) pmtemplate.Overview {
	k := ov.Kpis
	out := pmtemplate.Overview{
		Total: k.Total, Ongoing: k.Ongoing, Accepted: k.Accepted,
		AvgProgress: k.AvgProgress / 100,
		Budget:      float64(k.BudgetCents) / 100,
		Spent:       float64(k.SpentCents) / 100,
		Overspend:   k.OverspendCount,
	}
	if k.ExecRate != nil {
		out.ExecRate = *k.ExecRate
	} else {
		out.ExecRate = ""
	}
	byStatus := map[string]pmStatusRow{}
	for _, r := range ov.ByStatus {
		byStatus[string(r.Status)] = r
	}
	for i, st := range domain.PmStatuses {
		if r, ok := byStatus[string(st)]; ok {
			out.StatusRows[i] = [3]any{r.Count, float64(r.BudgetCents) / 100, float64(r.SpentCents) / 100}
		} else {
			out.StatusRows[i] = [3]any{0, float64(0), float64(0)}
		}
	}
	byDept := map[string]pmDeptRow{}
	for _, r := range ov.ByDept {
		byDept[r.Dept] = r
	}
	deptLabels := []string{"研发部", "市场部", "销售部", "运营部", "财务部", "行政部"}
	valueByLabel := map[string]string{}
	for _, it := range dicts {
		if it.DictType == domain.PmDictDept {
			valueByLabel[it.Label] = it.Value
		}
	}
	for i, name := range deptLabels {
		if v, ok := valueByLabel[name]; ok {
			if r, ok2 := byDept[v]; ok2 && r.Count > 0 {
				rate := any("")
				if r.ExecRate != nil {
					rate = *r.ExecRate
				}
				out.DeptRows[i] = [5]any{r.Count, float64(r.BudgetCents) / 100, float64(r.SpentCents) / 100, rate, r.OverspendCount}
				continue
			}
		}
		out.DeptRows[i] = [5]any{0, float64(0), float64(0), "", 0}
	}
	return out
}

func dictLabelMaps(dicts []domain.PmDict) (dept, ptype, category, pay map[string]string) {
	dept, ptype, category, pay = map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	for _, it := range dicts {
		switch it.DictType {
		case domain.PmDictDept:
			dept[it.Value] = it.Label
		case domain.PmDictPtype:
			ptype[it.Value] = it.Label
		case domain.PmDictExpenseCategory:
			category[it.Value] = it.Label
		case domain.PmDictPayMethod:
			pay[it.Value] = it.Label
		}
	}
	return dept, ptype, category, pay
}

func labelOf(m map[string]string, code string) string {
	if v, ok := m[code]; ok {
		return v
	}
	return code
}

// ---------------------------------------------------------------------------
// 导入：预览 → 确认 → 回滚
// ---------------------------------------------------------------------------

// pmImportRow 导入行（前端按表头名解析后提交；值可中文或码；日期 YYYY-MM-DD；金额元）。
type pmImportRow map[string]any

type pmImportReq struct {
	FileName   string        `json:"file_name"`
	Projects   []pmImportRow `json:"projects"`
	Milestones []pmImportRow `json:"milestones"`
	Expenses   []pmImportRow `json:"expenses"`
}

type pmImportError struct {
	Sheet string `json:"sheet"`
	Row   int    `json:"row"`
	Field string `json:"field"`
	Filed string `json:"message"`
}

// pmImportPreview POST /api/admin/pm/import/preview —— 校验 + 计数，落 pending 批次（不插业务表）。
func (d Deps) pmImportPreview(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可导入项目")
		return
	}
	var req pmImportReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	dicts, err := d.Store.PmDicts().ListAll(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	dec := newPmImportDecoder(dicts)

	// 既有项目编号集合 + 管理员名册（负责人显示名/用户名 → id）
	existing := map[string]bool{}
	existingIDs, _, err := d.Store.PmProjects().List(ctx, repo.PmProjectFilter{ShowCancelled: true, Size: 0})
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	for _, p := range existingIDs {
		existing[p.Code] = true
	}
	adminRows, err := d.Store.DB.QueryContext(ctx, `SELECT id, username, display_name FROM admins`)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer adminRows.Close()
	ownerByName := map[string]int64{}
	for adminRows.Next() {
		var id int64
		var username string
		var display sql.NullString
		if err := adminRows.Scan(&id, &username, &display); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		ownerByName[username] = id
		if display.Valid && display.String != "" {
			ownerByName[display.String] = id
		}
	}

	errs := []pmImportError{}
	skipped := []pmImportError{}
	errAt := func(sheet string, row int, field, msg string) {
		errs = append(errs, pmImportError{Sheet: sheet, Row: row, Field: field, Filed: msg})
	}
	skipAt := func(sheet string, row int, msg string) {
		skipped = append(skipped, pmImportError{Sheet: sheet, Row: row, Filed: msg})
	}

	// ---- 项目 ----
	createProjects := []map[string]any{}
	pendingCodes := map[string]bool{}
	for i, row := range req.Projects {
		line := i + 1
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("项目", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "编号"))
		name := strings.TrimSpace(rowText(row, "名称"))
		switch {
		case name == "":
			errAt("项目", line, "名称", "项目名称必填")
			continue
		case code != "" && existing[code]:
			skipAt("项目", line, "编号已存在，默认跳过")
			continue
		case code != "" && pendingCodes[code]:
			errAt("项目", line, "编号", "本次导入内编号重复："+code)
			continue
		}
		p, msg := dec.project(ctx, d, row, ownerByName)
		if msg != "" {
			errAt("项目", line, "校验", msg)
			continue
		}
		if code != "" {
			p["code"] = code
			pendingCodes[code] = true
		}
		createProjects = append(createProjects, p)
	}

	// ---- 里程碑 / 费用：项目编号须已存在或在本次导入 ----
	known := func(code string) bool { return existing[code] || pendingCodes[code] }
	createMilestones := []map[string]any{}
	for i, row := range req.Milestones {
		line := i + 1
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("里程碑", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "项目编号"))
		if !known(code) {
			errAt("里程碑", line, "项目编号", "项目编号不存在："+code)
			continue
		}
		m, msg := dec.milestone(row)
		if msg != "" {
			errAt("里程碑", line, "校验", msg)
			continue
		}
		m["project_code"] = code
		createMilestones = append(createMilestones, m)
	}
	createExpenses := []map[string]any{}
	for i, row := range req.Expenses {
		line := i + 1
		if strings.Contains(rowText(row, "备注"), "【示例】") {
			skipAt("费用", line, "示例行")
			continue
		}
		code := strings.TrimSpace(rowText(row, "项目编号"))
		if !known(code) {
			errAt("费用", line, "项目编号", "项目编号不存在："+code)
			continue
		}
		e, msg := dec.expense(row)
		if msg != "" {
			errAt("费用", line, "校验", msg)
			continue
		}
		e["project_code"] = code
		createExpenses = append(createExpenses, e)
	}

	batchID := "pmi" + strconv.FormatInt(time.Now().UnixNano(), 36)
	items := map[string]any{
		"projects": createProjects, "milestones": createMilestones, "expenses": createExpenses,
	}
	itemsJSON, _ := json.Marshal(items)
	summary := map[string]any{
		"projects_total": len(req.Projects), "milestones_total": len(req.Milestones),
		"expenses_total": len(req.Expenses), "errors": errs, "skipped": skipped,
		"projects_create": len(createProjects), "projects_skip": len(req.Projects) - len(createProjects) - countErrs(errs, "项目"),
		"milestones_create": len(createMilestones), "expenses_create": len(createExpenses),
	}
	summaryJSON, _ := json.Marshal(summary)
	_, err = d.Store.DB.ExecContext(ctx,
		`INSERT INTO pm_import_batches (batch_id, kind, file_name, summary, items, status, actor, created_at)
		 VALUES (?, 'full', ?, ?, ?, 'pending', ?, ?)`,
		batchID, req.FileName, string(summaryJSON), string(itemsJSON), actorOf(c), nowText())
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{
		"batch_id": batchID, "errors": errs, "skipped": skipped,
		"projects_create": len(createProjects), "projects_skip": summary["projects_skip"],
		"milestones_create": len(createMilestones), "milestones_skip": len(req.Milestones) - len(createMilestones) - countErrs(errs, "里程碑"),
		"expenses_create": len(createExpenses), "expenses_skip": len(req.Expenses) - len(createExpenses) - countErrs(errs, "费用"),
	})
}

func countErrs(errs []pmImportError, sheet string) int {
	n := 0
	for _, e := range errs {
		if e.Sheet == sheet {
			n++
		}
	}
	return n
}

// pmImportConfirm POST /api/admin/pm/import/batches/:batchID/confirm —— 事务插库（仅 pending 且无错误行）。
func (d Deps) pmImportConfirm(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可导入项目")
		return
	}
	batchID := c.Param("batchID")
	ctx := c.Request.Context()
	batch, err := d.loadBatch(ctx, batchID)
	if err != nil {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	if batch.Status != "pending" {
		c.JSON(400, gin.H{"error": "批次已处理"})
		return
	}
	if len(errsOf(batch)) > 0 {
		c.JSON(400, gin.H{"error": "预览存在错误行，请修正后重新导入"})
		return
	}
	a := pmActorOf(c)
	note := "Excel 导入批次 " + batchID

	// 事务外的读取一律先做完：SQLite 连接池只有 1 条连接，事务闭包内再走 Store.DB 会等自己释放
	// ① 已存在项目的 编号→id；② 负责人 id→显示名
	codeToID := map[string]int64{}
	ownerNames := map[int64]string{}
	for _, raw := range rowsOf(batch.Items, "projects") {
		if code := rowText(raw, "code"); code != "" {
			if p, err := d.Store.PmProjects().GetByCode(ctx, code); err == nil {
				codeToID[code] = p.ID
			}
		}
		if oid := int64(num(raw["owner_admin_id"])); oid > 0 && ownerNames[oid] == "" {
			ownerNames[oid] = d.pmAdminName(ctx, oid)
		}
	}
	for _, raw := range rowsOf(batch.Items, "milestones") {
		if code := rowText(raw, "project_code"); code != "" && codeToID[code] == 0 {
			if p, err := d.Store.PmProjects().GetByCode(ctx, code); err == nil {
				codeToID[code] = p.ID
			}
		}
	}
	for _, raw := range rowsOf(batch.Items, "expenses") {
		if code := rowText(raw, "project_code"); code != "" && codeToID[code] == 0 {
			if p, err := d.Store.PmProjects().GetByCode(ctx, code); err == nil {
				codeToID[code] = p.ID
			}
		}
	}

	newCodes := map[string]bool{}
	for _, raw := range rowsOf(batch.Items, "projects") {
		if code := rowText(raw, "code"); code != "" {
			newCodes[code] = true
		}
	}
	err = d.Store.PmTx(ctx, func(q repo.DBTx) error {
		ids := map[string]any{
			"project_ids": []int64{}, "milestone_ids": []int64{}, "expense_ids": []int64{},
			"external_milestone_ids": []int64{}, "external_expense_ids": []int64{},
		}
		// 项目
		for _, raw := range rowsOf(batch.Items, "projects") {
			code := rowText(raw, "code")
			if code == "" { // 无编号行系统取号
				next, err := d.Store.PmProjects().NextCode(ctx, q, pmNow().Year())
				if err != nil {
					return err
				}
				code = next
			}
			if codeToID[code] > 0 {
				return fmt.Errorf("编号 %s 已存在（导入期间被他人创建），请重新预览", code)
			}
			p := &domain.PmProject{
				Code: code, Name: rowText(raw, "name"), Dept: rowText(raw, "dept"), Ptype: rowText(raw, "ptype"),
				OwnerAdminID: int64(num(raw["owner_admin_id"])), Priority: rowText(raw, "priority"),
				ApproveDate: rowText(raw, "approve_date"), PlanStart: rowText(raw, "plan_start"),
				PlanEnd: rowText(raw, "plan_end"), Status: domain.PmStatus(rowText(raw, "status")),
				Progress: int(num(raw["progress"])), BudgetCents: int64(num(raw["budget_cents"])),
				RiskLevel: rowText(raw, "risk_level"),
			}
			p.Stage = optText(raw, "stage")
			p.ActualEnd = optText(raw, "actual_end")
			p.Risks = optText(raw, "risks")
			p.NextAction = optText(raw, "next_action")
			p.Remark = optText(raw, "remark")
			if p.Status == domain.PmAccepted && p.ActualEnd == nil {
				today := pmToday()
				p.ActualEnd = &today
			}
			p.OwnerName = ownerNames[p.OwnerAdminID]
			id, err := d.Store.PmProjects().Create(ctx, q, p)
			if err != nil {
				if repo.IsUniqueErr(err) {
					return fmt.Errorf("编号 %s 已存在（导入期间被他人创建），请重新预览", code)
				}
				return err
			}
			ids["project_ids"] = append(ids["project_ids"].([]int64), id)
			codeToID[code] = id
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, id, domain.PmEntityProject, id,
				domain.PmActionCreate, pmCreated(map[string]any{"code": p.Code, "name": p.Name}), note)); err != nil {
				return err
			}
		}
		// 里程碑
		for _, raw := range rowsOf(batch.Items, "milestones") {
			pid := codeToID[rowText(raw, "project_code")]
			m := &domain.PmMilestone{
				ProjectID: pid, Name: rowText(raw, "name"),
				PlanStart: rowText(raw, "plan_start"), PlanEnd: rowText(raw, "plan_end"),
				Status: domain.PmMsStatus(rowText(raw, "status")), Progress: int(num(raw["progress"])),
			}
			m.ActualEnd = optText(raw, "actual_end")
			m.Responsible = optText(raw, "responsible")
			m.Deliverable = optText(raw, "deliverable")
			m.DelayReason = optText(raw, "delay_reason")
			m.Remark = optText(raw, "remark")
			id, err := d.Store.PmMilestones().Create(ctx, q, m)
			if err != nil {
				return err
			}
			if newCodes[rowText(raw, "project_code")] {
				ids["milestone_ids"] = append(ids["milestone_ids"].([]int64), id)
			} else { // 挂已有项目的明细：回滚时保留（删除不可逆，误导的由管理员手动作废）
				ids["external_milestone_ids"] = append(ids["external_milestone_ids"].([]int64), id)
			}
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, pid, domain.PmEntityMilestone, id,
				domain.PmActionCreate, pmCreated(map[string]any{"name": m.Name, "status": string(m.Status)}), note)); err != nil {
				return err
			}
			if err := d.Store.PmProjects().Touch(ctx, q, pid); err != nil {
				return err
			}
		}
		// 费用
		for _, raw := range rowsOf(batch.Items, "expenses") {
			pid := codeToID[rowText(raw, "project_code")]
			e := &domain.PmExpense{
				ProjectID: pid, SpentDate: rowText(raw, "spent_date"), Category: rowText(raw, "category"),
				AmountCents: int64(num(raw["amount_cents"])), PayMethod: rowText(raw, "pay_method"),
				InvoiceStatus: rowText(raw, "invoice_status"), CreatedBy: a.ID,
			}
			e.Description = optText(raw, "description")
			e.Vendor = optText(raw, "vendor")
			e.VoucherNo = optText(raw, "voucher_no")
			e.Handler = optText(raw, "handler")
			e.Remark = optText(raw, "remark")
			id, err := d.Store.PmExpenses().Create(ctx, q, e)
			if err != nil {
				return err
			}
			if newCodes[rowText(raw, "project_code")] {
				ids["expense_ids"] = append(ids["expense_ids"].([]int64), id)
			} else {
				ids["external_expense_ids"] = append(ids["external_expense_ids"].([]int64), id)
			}
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, pid, domain.PmEntityExpense, id,
				domain.PmActionCreate, pmCreated(map[string]any{"amount_cents": e.AmountCents}), note)); err != nil {
				return err
			}
			if err := d.Store.PmProjects().Touch(ctx, q, pid); err != nil {
				return err
			}
		}
		// 批次：items 换成回滚所需 id，状态 confirmed
		idsJSON, _ := json.Marshal(ids)
		if _, err := q.ExecContext(ctx,
			`UPDATE pm_import_batches SET items=?, status='confirmed', confirmed_at=? WHERE batch_id=? AND status='pending'`,
			string(idsJSON), nowText(), batchID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// pmImportRollback POST /api/admin/pm/import/batches/:batchID/rollback —— 取消新增项目 + 删新增明细。
func (d Deps) pmImportRollback(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可操作导入批次")
		return
	}
	batchID := c.Param("batchID")
	ctx := c.Request.Context()
	batch, err := d.loadBatch(ctx, batchID)
	if err != nil {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	if batch.Status != "confirmed" {
		c.JSON(400, gin.H{"error": "仅已确认的批次可回滚"})
		return
	}
	items := batch.Items
	a := pmActorOf(c)
	// 事务外读旧状态（SQLite 单连接：事务内不得再走 Store.DB）
	oldStatus := map[int64]string{}
	for _, pid := range intIDs(items, "project_ids") {
		if p, err := d.Store.PmProjects().Get(ctx, pid); err == nil {
			oldStatus[pid] = string(p.Status)
		}
	}
	err = d.Store.PmTx(ctx, func(q repo.DBTx) error {
		for _, id := range intIDs(items, "expense_ids") {
			if _, err := q.ExecContext(ctx, `DELETE FROM pm_expenses WHERE id=?`, id); err != nil {
				return err
			}
		}
		for _, id := range intIDs(items, "milestone_ids") {
			if _, err := q.ExecContext(ctx, `DELETE FROM pm_milestones WHERE id=?`, id); err != nil {
				return err
			}
		}
		for _, pid := range intIDs(items, "project_ids") {
			if _, err := q.ExecContext(ctx,
				`UPDATE pm_projects SET status=?, remark=COALESCE(remark,''), updated_at=? WHERE id=?`,
				string(domain.PmCancelled), nowText(), pid); err != nil {
				return err
			}
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, pid, domain.PmEntityProject, pid,
				domain.PmActionUpdate,
				map[string]any{"status": map[string]any{"old": oldStatus[pid], "new": string(domain.PmCancelled)}},
				"导入批次回滚，项目取消归档（编号保留不回池）")); err != nil {
				return err
			}
		}
		if _, err := q.ExecContext(ctx,
			`UPDATE pm_import_batches SET status='rolled_back', rolled_back_at=? WHERE batch_id=?`,
			nowText(), batchID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// pmImportBatches GET /api/admin/pm/import/batches —— 批次列表（新→旧）。
func (d Deps) pmImportBatches(c *gin.Context) {
	rows, err := d.Store.DB.QueryContext(c.Request.Context(),
		`SELECT batch_id, file_name, summary, status, actor, created_at, confirmed_at, rolled_back_at
		 FROM pm_import_batches ORDER BY created_at DESC, batch_id DESC LIMIT 100`)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()
	items := []gin.H{}
	for rows.Next() {
		var batchID, status, actor, createdAt string
		var fileName, confirmedAt, rolledBackAt sql.NullString
		var summary string
		if err := rows.Scan(&batchID, &fileName, &summary, &status, &actor, &createdAt, &confirmedAt, &rolledBackAt); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		items = append(items, gin.H{
			"batch_id": batchID, "file_name": fileName.String, "summary": json.RawMessage(summary),
			"status": status, "actor": actor, "created_at": createdAt,
			"confirmed_at": confirmedAt.String, "rolled_back_at": rolledBackAt.String,
		})
	}
	c.JSON(200, gin.H{"items": items})
}

// pmBatch 已加载的导入批次。
type pmBatch struct {
	Status  string
	Summary map[string]any
	Items   map[string]any
}

// loadBatch 读批次（状态 + summary/items JSON）。
func (d Deps) loadBatch(ctx context.Context, batchID string) (*pmBatch, error) {
	var status, summary, items string
	err := d.Store.DB.QueryRowContext(ctx,
		`SELECT status, summary, items FROM pm_import_batches WHERE batch_id=?`, batchID).Scan(&status, &summary, &items)
	if err != nil {
		return nil, err
	}
	b := &pmBatch{Status: status, Summary: map[string]any{}, Items: map[string]any{}}
	_ = json.Unmarshal([]byte(summary), &b.Summary)
	_ = json.Unmarshal([]byte(items), &b.Items)
	return b, nil
}

func errsOf(b *pmBatch) []any {
	if v, ok := b.Summary["errors"].([]any); ok {
		return v
	}
	return nil
}

func rowsOf(m map[string]any, key string) []map[string]any {
	arr, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, v := range arr {
		if r, ok := v.(map[string]any); ok {
			out = append(out, r)
		}
	}
	return out
}

func intIDs(m map[string]any, key string) []int64 {
	arr, _ := m[key].([]any)
	out := []int64{}
	for _, v := range arr {
		out = append(out, int64(num(v)))
	}
	return out
}

func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case int:
		return float64(t)
	}
	return 0
}

func rowText(r map[string]any, key string) string {
	if v, ok := r[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func optText(r map[string]any, key string) *string {
	s := rowText(r, key)
	if s == "" {
		return nil
	}
	return &s
}

// ---------------------------------------------------------------------------
// 导入行解码：中文显示名/码值 → 系统码 + 校验
// ---------------------------------------------------------------------------

type pmImportDecoder struct {
	dept, ptype, category, pay map[string]string // 中文 → 码
}

func newPmImportDecoder(dicts []domain.PmDict) *pmImportDecoder {
	dec := &pmImportDecoder{
		dept: map[string]string{}, ptype: map[string]string{},
		category: map[string]string{}, pay: map[string]string{},
	}
	for _, it := range dicts {
		switch it.DictType {
		case domain.PmDictDept:
			dec.dept[it.Label] = it.Value
			dec.dept[it.Value] = it.Value
		case domain.PmDictPtype:
			dec.ptype[it.Label] = it.Value
			dec.ptype[it.Value] = it.Value
		case domain.PmDictExpenseCategory:
			dec.category[it.Label] = it.Value
			dec.category[it.Value] = it.Value
		case domain.PmDictPayMethod:
			dec.pay[it.Label] = it.Value
			dec.pay[it.Value] = it.Value
		}
	}
	return dec
}

// fixedRev 固定枚举的中文/码双向反查表。
func fixedRev(text map[string]string) map[string]string {
	m := map[string]string{}
	for code, zh := range text {
		m[zh] = code
		m[code] = code
	}
	return m
}

func (dec *pmImportDecoder) resolve(m map[string]string, raw, field string) (string, string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", field + "必填"
	}
	if code, ok := m[v]; ok {
		return code, ""
	}
	return "", field + "取值非法：" + v
}

// project 项目行 → 规范行（含校验）。
func (dec *pmImportDecoder) project(ctx context.Context, d Deps, row pmImportRow, ownerByName map[string]int64) (map[string]any, string) {
	statusRev := fixedRev(statusTextStrings())
	priorityRev := fixedRev(domain.PmPriorityText)
	riskRev := fixedRev(domain.PmRiskText)

	name := rowText(row, "名称")
	p := map[string]any{"name": name}
	if v, msg := dec.resolve(dec.dept, rowText(row, "所属部门"), "所属部门"); msg != "" {
		return nil, msg
	} else {
		p["dept"] = v
	}
	if v, msg := dec.resolve(dec.ptype, rowText(row, "项目类型"), "项目类型"); msg != "" {
		return nil, msg
	} else {
		p["ptype"] = v
	}
	owner := strings.TrimSpace(rowText(row, "负责人"))
	if owner == "" {
		return nil, "负责人必填"
	}
	id, ok := ownerByName[owner]
	if !ok {
		return nil, "负责人不在系统账号中，请先在管理员页创建：" + owner
	}
	p["owner_admin_id"] = id
	if v, msg := dec.resolve(priorityRev, rowText(row, "优先级"), "优先级"); msg != "" {
		return nil, msg
	} else {
		p["priority"] = v
	}
	for field, key := range map[string]string{"立项日期": "approve_date", "计划开始": "plan_start", "计划完成": "plan_end"} {
		v := rowText(row, field)
		if !pmValidDay(v) {
			return nil, field + "格式应为 YYYY-MM-DD：" + v
		}
		p[key] = v
	}
	if rowText(row, "plan_end") < rowText(row, "plan_start") {
		return nil, "计划完成不能早于计划开始"
	}
	if v := rowText(row, "实际完成日"); v != "" {
		if !pmValidDay(v) {
			return nil, "实际完成日格式应为 YYYY-MM-DD：" + v
		}
		p["actual_end"] = v
	}
	if v, msg := dec.resolve(statusRev, rowText(row, "项目状态"), "项目状态"); msg != "" {
		return nil, msg
	} else {
		p["status"] = v
	}
	p["stage"] = rowText(row, "当前阶段")
	progress, msg := decodePercent(row, "进度")
	if msg != "" {
		return nil, msg
	}
	p["progress"] = progress
	budget, msg2 := decodeAmount(row, "总预算")
	if msg2 != "" {
		return nil, msg2
	}
	p["budget_cents"] = budget
	if v, msg := dec.resolve(riskRev, rowText(row, "风险等级"), "风险等级"); msg != "" {
		return nil, msg
	} else {
		p["risk_level"] = v
	}
	p["risks"] = rowText(row, "主要风险与问题")
	p["next_action"] = rowText(row, "下一步行动")
	p["remark"] = rowText(row, "备注")
	return p, ""
}

func (dec *pmImportDecoder) milestone(row pmImportRow) (map[string]any, string) {
	statusRev := fixedRev(msStatusStrings())
	name := rowText(row, "里程碑")
	if name == "" {
		return nil, "里程碑名称必填"
	}
	m := map[string]any{"name": name}
	for field, key := range map[string]string{"计划开始": "plan_start", "计划完成": "plan_end"} {
		v := rowText(row, field)
		if !pmValidDay(v) {
			return nil, field + "格式应为 YYYY-MM-DD：" + v
		}
		m[key] = v
	}
	if rowText(row, "plan_end") < rowText(row, "plan_start") {
		return nil, "计划完成不能早于计划开始"
	}
	if v := rowText(row, "实际完成"); v != "" {
		if !pmValidDay(v) {
			return nil, "实际完成格式应为 YYYY-MM-DD：" + v
		}
		m["actual_end"] = v
	}
	if v, msg := dec.resolve(statusRev, rowText(row, "完成状态"), "完成状态"); msg != "" {
		return nil, msg
	} else {
		m["status"] = v
	}
	progress, msg := decodePercent(row, "完成率")
	if msg != "" {
		return nil, msg
	}
	m["progress"] = progress
	m["responsible"] = rowText(row, "责任人")
	m["deliverable"] = rowText(row, "交付物")
	m["delay_reason"] = rowText(row, "延期原因")
	m["remark"] = rowText(row, "备注")
	return m, ""
}

func (dec *pmImportDecoder) expense(row pmImportRow) (map[string]any, string) {
	invoiceRev := fixedRev(invoiceStrings())
	date := rowText(row, "支出日期")
	if !pmValidDay(date) {
		return nil, "支出日期格式应为 YYYY-MM-DD：" + date
	}
	if v, msg := dec.resolve(dec.category, rowText(row, "费用科目"), "费用科目"); msg != "" {
		return nil, msg
	} else {
		_ = v
	}
	amount, msg := decodeAmount(row, "金额")
	if msg != "" {
		return nil, msg
	}
	if amount <= 0 {
		return nil, "金额必须大于 0"
	}
	e := map[string]any{"spent_date": date, "amount_cents": amount}
	if v, msg := dec.resolve(dec.category, rowText(row, "费用科目"), "费用科目"); msg != "" {
		return nil, msg
	} else {
		e["category"] = v
	}
	if v, msg := dec.resolve(dec.pay, rowText(row, "支付方式"), "支付方式"); msg != "" {
		return nil, msg
	} else {
		e["pay_method"] = v
	}
	if v, msg := dec.resolve(invoiceRev, rowText(row, "发票状态"), "发票状态"); msg != "" {
		return nil, msg
	} else {
		e["invoice_status"] = v
	}
	e["description"] = rowText(row, "费用说明")
	e["vendor"] = rowText(row, "供应商")
	e["voucher_no"] = rowText(row, "凭证号")
	e["handler"] = rowText(row, "经办人")
	e["remark"] = rowText(row, "备注")
	return e, ""
}

func statusTextStrings() map[string]string {
	m := map[string]string{}
	for k, v := range domain.PmStatusText {
		m[string(k)] = v
	}
	return m
}

func msStatusStrings() map[string]string {
	m := map[string]string{}
	for k, v := range domain.PmMsStatusText {
		m[string(k)] = v
	}
	return m
}

func invoiceStrings() map[string]string {
	m := map[string]string{}
	for k, v := range domain.PmInvoiceText {
		m[k] = v
	}
	return m
}

// decodePercent 进度/完成率：支持 0~100 整数与小数（0.72=72%）。
func decodePercent(row pmImportRow, field string) (int, string) {
	v, ok := row[field]
	if !ok || v == nil {
		return 0, ""
	}
	n := num(v)
	if n >= 0 && n <= 1 {
		n *= 100
	}
	if n < 0 || n > 100 {
		return 0, field + "应在 0~100 之间"
	}
	return int(n), ""
}

// decodeAmount 金额（元，可小数）→ 分。
func decodeAmount(row pmImportRow, field string) (int64, string) {
	v, ok := row[field]
	if !ok || v == nil || num(v) == 0 {
		return 0, ""
	}
	return int64(num(v)*100 + 0.5), ""
}
