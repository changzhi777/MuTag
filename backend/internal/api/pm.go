// pm.go 项目管理 API（0010）：项目 / 里程碑 / 费用的增改作废与变更履历。
// 纪律：项目只能取消不能删；里程碑与费用只能作废；业务写入与履历写入同一事务；调预算必须填依据。
// 履历里的枚举与字典字段一律记取值（码），显示名由前端按字典翻译——与接口其余部分同一约定。
package api

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/repo"
)

// ---------------------------------------------------------------------------
// 公共件
// ---------------------------------------------------------------------------

// pmText 可空文本规整：nil 或纯空白 → nil，否则去首尾空白。
func pmText(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

// pmPage 取 page / size（缺省每页 20，上限 500；size=0 不分页）。
func pmPage(c *gin.Context) (page, size int) {
	page, size = 1, 20
	if n, err := strconv.Atoi(c.Query("page")); err == nil && n > 0 {
		page = n
	}
	if n, err := strconv.Atoi(c.Query("size")); err == nil && n >= 0 {
		size = n
	}
	if size > 500 {
		size = 500
	}
	return page, size
}

// pmCheckDict 取值须为该字典的启用项；沿用存量取值时豁免（字典停用不影响存量记录改其他字段）。
func (d Deps) pmCheckDict(ctx context.Context, dictType, value, label string, keep bool) string {
	if keep {
		return ""
	}
	if ok, err := d.Store.PmDicts().IsActive(ctx, dictType, value); err != nil || !ok {
		return label + "不在可选项中"
	}
	return ""
}

// pmLoadProject 按 id 取项目（查无 404 / 出错 500 时已写响应，返回 false）。
func (d Deps) pmLoadProject(c *gin.Context, id int64) (*domain.PmProject, bool) {
	p, err := d.Store.PmProjects().Get(c.Request.Context(), id)
	switch {
	case errors.Is(err, repo.ErrNotFound):
		c.JSON(404, gin.H{"error": "项目不存在"})
	case err != nil:
		c.JSON(500, gin.H{"error": err.Error()})
	default:
		return p, true
	}
	return nil, false
}

// pmRequireProject 取项目并校验权限（expense=false 跟随项目的编辑权，true 为费用权：
// 越权时已写 403，返回 nil）。
func (d Deps) pmRequireProject(c *gin.Context, id int64, expense bool) *domain.PmProject {
	p, ok := d.pmLoadProject(c, id)
	if !ok {
		return nil
	}
	a := pmActorOf(c)
	if expense && !pmCanEditExpense(a, p) {
		pmForbid(c, "仅项目管理员、财务或该项目负责人可登记费用")
		return nil
	}
	if !expense && !pmCanEditProject(a, p) {
		pmForbid(c, "仅项目管理员或该项目负责人可维护里程碑")
		return nil
	}
	return p
}

// pmNewEvent 构造履历（changes 为 nil 时记空对象）。
func pmNewEvent(a pmActor, projectID int64, entityType string, entityID int64, action string, changes map[string]any, note string) *domain.PmEvent {
	if changes == nil {
		changes = map[string]any{}
	}
	e := &domain.PmEvent{
		ProjectID: projectID, EntityType: entityType, EntityID: entityID, Action: action,
		ActorID: a.ID, Actor: a.Name, Changes: changes,
	}
	if note != "" {
		e.Note = &note
	}
	return e
}

// pmDiff 逐字段比较，返回 {字段: {old, new}}（只含变化的字段）。
func pmDiff(old, next map[string]any) map[string]any {
	changes := map[string]any{}
	for k, nv := range next {
		if ov, ok := old[k]; !ok || !reflect.DeepEqual(ov, nv) {
			changes[k] = map[string]any{"old": ov, "new": nv}
		}
	}
	return changes
}

// pmCreated 新建记录的履历：非空字段记为 {old: null, new: 值}。
func pmCreated(fields map[string]any) map[string]any {
	changes := map[string]any{}
	for k, v := range fields {
		if v == "" || v == 0 {
			continue
		}
		changes[k] = map[string]any{"old": nil, "new": v}
	}
	return changes
}

// pmWriteErr 写入失败统一出口（唯一约束冲突 → 409）。
func pmWriteErr(c *gin.Context, err error) {
	if repo.IsUniqueErr(err) {
		c.JSON(409, gin.H{"error": "编号冲突，请重试"})
		return
	}
	c.JSON(500, gin.H{"error": err.Error()})
}

// ---------------------------------------------------------------------------
// 项目
// ---------------------------------------------------------------------------

// pmProjectReq 项目新建 / 编辑请求（PUT 全量提交；owner_admin_id / budget_cents 缺省 = 不改）。
type pmProjectReq struct {
	Name         string  `json:"name"`
	Dept         string  `json:"dept"`
	Ptype        string  `json:"ptype"`
	OwnerAdminID *int64  `json:"owner_admin_id"`
	Priority     string  `json:"priority"`
	ApproveDate  string  `json:"approve_date"`
	PlanStart    string  `json:"plan_start"`
	PlanEnd      string  `json:"plan_end"`
	ActualEnd    *string `json:"actual_end"`
	Status       string  `json:"status"`
	Stage        *string `json:"stage"`
	Progress     int     `json:"progress"`
	BudgetCents  *int64  `json:"budget_cents"`
	RiskLevel    string  `json:"risk_level"`
	Risks        *string `json:"risks"`
	NextAction   *string `json:"next_action"`
	Remark       *string `json:"remark"`
	BudgetNote   string  `json:"budget_note"` // 调整总预算必填：调整依据（可含审批编号）
}

func (r *pmProjectReq) toProject() *domain.PmProject {
	p := &domain.PmProject{
		Name: strings.TrimSpace(r.Name), Dept: strings.TrimSpace(r.Dept), Ptype: strings.TrimSpace(r.Ptype),
		Priority:    r.Priority,
		ApproveDate: strings.TrimSpace(r.ApproveDate), PlanStart: strings.TrimSpace(r.PlanStart),
		PlanEnd:   strings.TrimSpace(r.PlanEnd),
		ActualEnd: pmText(r.ActualEnd), Status: domain.PmStatus(r.Status),
		Progress: r.Progress, RiskLevel: r.RiskLevel,
		Stage: pmText(r.Stage), Risks: pmText(r.Risks), NextAction: pmText(r.NextAction), Remark: pmText(r.Remark),
	}
	if r.OwnerAdminID != nil {
		p.OwnerAdminID = *r.OwnerAdminID
	}
	if r.BudgetCents != nil {
		p.BudgetCents = *r.BudgetCents
	}
	return p
}

// pmValidateProject 项目字段校验，返回给用户的错误文案（空=通过）；old 非空为编辑。
func (d Deps) pmValidateProject(ctx context.Context, p, old *domain.PmProject) string {
	switch {
	case p.Name == "":
		return "项目名称必填"
	case !pmValidDay(p.ApproveDate) || !pmValidDay(p.PlanStart) || !pmValidDay(p.PlanEnd):
		return "日期格式应为 YYYY-MM-DD"
	case p.PlanEnd < p.PlanStart:
		return "计划完成不能早于计划开始"
	case p.Progress < 0 || p.Progress > 100:
		return "进度应在 0~100 之间"
	case p.BudgetCents < 0:
		return "总预算不能为负"
	case !pmIn(domain.PmPriorities, p.Priority):
		return "优先级取值非法"
	case !pmIn(domain.PmRiskLevels, p.RiskLevel):
		return "风险等级取值非法"
	}
	if _, ok := domain.PmStatusText[p.Status]; !ok {
		return "项目状态取值非法"
	}
	if p.ActualEnd != nil && !pmValidDay(*p.ActualEnd) {
		return "实际完成日格式应为 YYYY-MM-DD"
	}
	if p.OwnerAdminID <= 0 {
		return "必须指定项目负责人"
	}
	if msg := d.pmCheckDict(ctx, domain.PmDictDept, p.Dept, "所属部门", old != nil && old.Dept == p.Dept); msg != "" {
		return msg
	}
	if msg := d.pmCheckDict(ctx, domain.PmDictPtype, p.Ptype, "项目类型", old != nil && old.Ptype == p.Ptype); msg != "" {
		return msg
	}
	var exists bool
	if err := d.Store.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM admins WHERE id = ?)`, p.OwnerAdminID).
		Scan(&exists); err != nil || !exists {
		return "负责人账号不存在"
	}
	return ""
}

// pmProjectFields 参与履历比较的项目字段。
func (d Deps) pmProjectFields(ctx context.Context, p *domain.PmProject) map[string]any {
	owner := p.OwnerName
	if owner == "" {
		owner = d.pmAdminName(ctx, p.OwnerAdminID)
	}
	return map[string]any{
		"name": p.Name, "dept": p.Dept, "ptype": p.Ptype, "owner": owner,
		"priority": p.Priority, "approve_date": p.ApproveDate, "plan_start": p.PlanStart,
		"plan_end": p.PlanEnd, "actual_end": deref(p.ActualEnd), "status": string(p.Status),
		"stage": deref(p.Stage), "progress": p.Progress, "budget_cents": p.BudgetCents,
		"risk_level": p.RiskLevel, "risks": deref(p.Risks), "next_action": deref(p.NextAction),
		"remark": deref(p.Remark),
	}
}

// pmAdminName 账号显示名（空则用户名；查无此人返回空串）。
func (d Deps) pmAdminName(ctx context.Context, id int64) string {
	var username string
	var display sql.NullString
	if err := d.Store.DB.QueryRowContext(ctx,
		`SELECT username, display_name FROM admins WHERE id = ?`, id).Scan(&username, &display); err != nil {
		return ""
	}
	if name := strings.TrimSpace(display.String); display.Valid && name != "" {
		return name
	}
	return username
}

// pmProjectList GET /api/admin/pm/projects —— 项目台账（全公司可见；默认不含已取消）。
func (d Deps) pmProjectList(c *gin.Context) {
	page, size := pmPage(c)
	owner, _ := strconv.ParseInt(c.Query("owner"), 10, 64)
	items, total, err := d.Store.PmProjects().List(c.Request.Context(), repo.PmProjectFilter{
		Keyword: c.Query("keyword"), Dept: c.Query("dept"), Status: c.Query("status"),
		Ptype: c.Query("ptype"), OwnerID: owner, Risk: c.Query("risk"),
		ShowCancelled: c.Query("show_cancelled") == "1", Sort: c.Query("sort"), Page: page, Size: size,
	})
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"total": total, "items": items})
}

// pmProjectCreate POST /api/admin/pm/projects —— 仅项目管理员；编号 P+年份+三位流水，事务内取号。
func (d Deps) pmProjectCreate(c *gin.Context) {
	a := pmActorOf(c)
	if !pmIsAdmin(a) {
		pmForbid(c, "仅项目管理员可新建项目")
		return
	}
	var req pmProjectReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	p := req.toProject()
	if p.Status == domain.PmAccepted && p.ActualEnd == nil { // 与编辑同口径：验收缺省落当天
		today := pmToday()
		p.ActualEnd = &today
	}
	if msg := d.pmValidateProject(ctx, p, nil); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	// 事务外的读取一律先做完：SQLite 连接池只有 1 条连接，事务闭包内再走 Store.DB 会等到自己释放
	p.OwnerName = d.pmAdminName(ctx, p.OwnerAdminID)
	created := pmCreated(d.pmProjectFields(ctx, p))
	var id int64
	err := d.Store.PmTx(ctx, func(q repo.DBTx) error {
		code, err := d.Store.PmProjects().NextCode(ctx, q, pmNow().Year())
		if err != nil {
			return err
		}
		p.Code = code
		if id, err = d.Store.PmProjects().Create(ctx, q, p); err != nil {
			return err
		}
		return d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, id, domain.PmEntityProject, id,
			domain.PmActionCreate, created, ""))
	})
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id, "code": p.Code})
}

// pmProjectGet GET /api/admin/pm/projects/:id —— 项目 + 里程碑 + 费用 + 履历 + 当前账号的可操作标记。
func (d Deps) pmProjectGet(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	p, ok := d.pmLoadProject(c, id)
	if !ok {
		return
	}
	milestones, err := d.Store.PmMilestones().List(ctx, id)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	expenses, err := d.Store.PmExpenses().ListByProject(ctx, id)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	events, err := d.Store.PmEvents().List(ctx, id, 0)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	a := pmActorOf(c)
	c.JSON(200, gin.H{
		"project": p, "milestones": milestones, "expenses": expenses, "events": events,
		"can": gin.H{"edit_project": pmCanEditProject(a, p), "edit_expense": pmCanEditExpense(a, p)},
	})
}

// pmProjectUpdate PUT /api/admin/pm/projects/:id —— 全量提交；编号不可改；
// 实际完成日随状态自动维护（已验收缺省落当天，其余状态清空）；调预算必须填调整依据。
func (d Deps) pmProjectUpdate(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	old, ok := d.pmLoadProject(c, id)
	if !ok {
		return
	}
	a := pmActorOf(c)
	if !pmCanEditProject(a, old) {
		pmForbid(c, "仅项目管理员或该项目负责人可修改")
		return
	}
	var req pmProjectReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	next := req.toProject()
	next.ID, next.Code = old.ID, old.Code
	next.OwnerAdminID, next.BudgetCents, next.OwnerName = old.OwnerAdminID, old.BudgetCents, old.OwnerName
	if req.OwnerAdminID != nil && *req.OwnerAdminID != old.OwnerAdminID {
		if !pmIsAdmin(a) {
			pmForbid(c, "仅项目管理员可变更负责人")
			return
		}
		next.OwnerAdminID, next.OwnerName = *req.OwnerAdminID, ""
	}
	if req.BudgetCents != nil && *req.BudgetCents != old.BudgetCents {
		if !pmIsAdmin(a) {
			pmForbid(c, "仅项目管理员可调整总预算")
			return
		}
		next.BudgetCents = *req.BudgetCents
	}
	if next.Status == domain.PmAccepted {
		if next.ActualEnd == nil {
			today := pmToday()
			next.ActualEnd = &today
		}
	} else {
		next.ActualEnd = nil
	}
	if msg := d.pmValidateProject(ctx, next, old); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	changes := pmDiff(d.pmProjectFields(ctx, old), d.pmProjectFields(ctx, next))
	note := strings.TrimSpace(req.BudgetNote)
	if _, hit := changes["budget_cents"]; hit && note == "" {
		c.JSON(400, gin.H{"error": "调整总预算必须填写调整依据"})
		return
	}
	err := d.Store.PmTx(ctx, func(q repo.DBTx) error {
		if err := d.Store.PmProjects().Update(ctx, q, next); err != nil {
			return err
		}
		if len(changes) == 0 && note == "" {
			return nil
		}
		return d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, id, domain.PmEntityProject, id,
			domain.PmActionUpdate, changes, note))
	})
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true, "changed": len(changes)})
}

// ---------------------------------------------------------------------------
// 里程碑
// ---------------------------------------------------------------------------

// pmMilestoneReq 里程碑新建 / 编辑请求（PUT 全量提交）。
type pmMilestoneReq struct {
	Name        string  `json:"name"`
	PlanStart   string  `json:"plan_start"`
	PlanEnd     string  `json:"plan_end"`
	ActualEnd   *string `json:"actual_end"`
	Responsible *string `json:"responsible"`
	Status      string  `json:"status"`
	Progress    int     `json:"progress"`
	Deliverable *string `json:"deliverable"`
	DelayReason *string `json:"delay_reason"`
	Remark      *string `json:"remark"`
	Sort        int     `json:"sort"`
}

func (r *pmMilestoneReq) toMilestone() *domain.PmMilestone {
	return &domain.PmMilestone{
		Name: strings.TrimSpace(r.Name), PlanStart: strings.TrimSpace(r.PlanStart),
		PlanEnd: strings.TrimSpace(r.PlanEnd), ActualEnd: pmText(r.ActualEnd),
		Responsible: pmText(r.Responsible), Status: domain.PmMsStatus(r.Status), Progress: r.Progress,
		Deliverable: pmText(r.Deliverable), DelayReason: pmText(r.DelayReason), Remark: pmText(r.Remark),
		Sort: r.Sort,
	}
}

// pmApplyMsStatus 完成状态与实际完成日对齐：已完成缺省落当天，其余状态清空。
func pmApplyMsStatus(m *domain.PmMilestone) {
	if m.Status == domain.PmMsDone {
		if m.ActualEnd == nil {
			today := pmToday()
			m.ActualEnd = &today
		}
		return
	}
	m.ActualEnd = nil
}

// pmValidateMilestone 里程碑字段校验，返回给用户的错误文案（空=通过）。
func pmValidateMilestone(m *domain.PmMilestone) string {
	switch {
	case m.Name == "":
		return "里程碑名称必填"
	case !pmValidDay(m.PlanStart) || !pmValidDay(m.PlanEnd):
		return "日期格式应为 YYYY-MM-DD"
	case m.PlanEnd < m.PlanStart:
		return "计划完成不能早于计划开始"
	case m.Progress < 0 || m.Progress > 100:
		return "进度应在 0~100 之间"
	}
	if _, ok := domain.PmMsStatusText[m.Status]; !ok {
		return "里程碑状态取值非法"
	}
	if m.ActualEnd != nil && !pmValidDay(*m.ActualEnd) {
		return "实际完成日格式应为 YYYY-MM-DD"
	}
	return ""
}

// pmMilestoneFields 参与履历比较的里程碑字段。
func pmMilestoneFields(m *domain.PmMilestone) map[string]any {
	return map[string]any{
		"name": m.Name, "plan_start": m.PlanStart, "plan_end": m.PlanEnd, "actual_end": deref(m.ActualEnd),
		"responsible": deref(m.Responsible), "status": string(m.Status), "progress": m.Progress,
		"deliverable": deref(m.Deliverable), "delay_reason": deref(m.DelayReason),
		"remark": deref(m.Remark), "sort": m.Sort,
	}
}

// pmActiveMilestone 取未作废的里程碑（查无 404 / 已作废 400 / 出错 500 时已写响应，返回 nil）。
func (d Deps) pmActiveMilestone(c *gin.Context) *domain.PmMilestone {
	id, ok := pmIDParam(c)
	if !ok {
		return nil
	}
	m, err := d.Store.PmMilestones().Get(c.Request.Context(), id)
	switch {
	case errors.Is(err, repo.ErrNotFound):
		c.JSON(404, gin.H{"error": "里程碑不存在"})
		return nil
	case err != nil:
		c.JSON(500, gin.H{"error": err.Error()})
		return nil
	}
	if m.VoidedAt != nil {
		c.JSON(400, gin.H{"error": "该里程碑已作废"})
		return nil
	}
	return m
}

// pmMilestoneList GET /api/admin/pm/projects/:id/milestones —— 有效里程碑。
func (d Deps) pmMilestoneList(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	items, err := d.Store.PmMilestones().List(c.Request.Context(), id)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"items": items})
}

// pmMilestoneCreate POST /api/admin/pm/projects/:id/milestones —— 编辑权跟随项目。
func (d Deps) pmMilestoneCreate(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	p := d.pmRequireProject(c, id, false)
	if p == nil {
		return
	}
	var req pmMilestoneReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	m := req.toMilestone()
	m.ProjectID = p.ID
	pmApplyMsStatus(m)
	if msg := pmValidateMilestone(m); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	a := pmActorOf(c)
	var newID int64
	err := d.Store.PmTx(ctx, func(q repo.DBTx) error {
		var err error
		if newID, err = d.Store.PmMilestones().Create(ctx, q, m); err != nil {
			return err
		}
		if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, p.ID, domain.PmEntityMilestone, newID,
			domain.PmActionCreate, pmCreated(pmMilestoneFields(m)), "")); err != nil {
			return err
		}
		return d.Store.PmProjects().Touch(ctx, q, p.ID)
	})
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"id": newID})
}

// pmMilestoneUpdate PUT /api/admin/pm/milestones/:id —— 全量提交；编辑权跟随所属项目。
func (d Deps) pmMilestoneUpdate(c *gin.Context) {
	old := d.pmActiveMilestone(c)
	if old == nil {
		return
	}
	if d.pmRequireProject(c, old.ProjectID, false) == nil {
		return
	}
	var req pmMilestoneReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	m := req.toMilestone()
	m.ID, m.ProjectID = old.ID, old.ProjectID
	pmApplyMsStatus(m)
	if msg := pmValidateMilestone(m); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	changes := pmDiff(pmMilestoneFields(old), pmMilestoneFields(m))
	err := d.pmStoreChange(ctx, pmActorOf(c), old.ProjectID, domain.PmEntityMilestone, m.ID, changes,
		func(q repo.DBTx) error { return d.Store.PmMilestones().Update(ctx, q, m) })
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true, "changed": len(changes)})
}

// pmMilestoneVoid DELETE /api/admin/pm/milestones/:id —— 作废（不物理删）。
func (d Deps) pmMilestoneVoid(c *gin.Context) {
	old := d.pmActiveMilestone(c)
	if old == nil {
		return
	}
	if d.pmRequireProject(c, old.ProjectID, false) == nil {
		return
	}
	ctx := c.Request.Context()
	err := d.pmStoreChange(ctx, pmActorOf(c), old.ProjectID, domain.PmEntityMilestone, old.ID, nil,
		func(q repo.DBTx) error { return d.Store.PmMilestones().Void(ctx, q, old.ID) })
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ---------------------------------------------------------------------------
// 费用
// ---------------------------------------------------------------------------

// pmExpenseReq 费用登记 / 编辑请求（PUT 全量提交；所属项目不可改）。
type pmExpenseReq struct {
	SpentDate     string  `json:"spent_date"`
	Category      string  `json:"category"`
	Description   *string `json:"description"`
	Vendor        *string `json:"vendor"`
	VoucherNo     *string `json:"voucher_no"`
	AmountCents   int64   `json:"amount_cents"`
	PayMethod     string  `json:"pay_method"`
	InvoiceStatus string  `json:"invoice_status"`
	Handler       *string `json:"handler"`
	Remark        *string `json:"remark"`
}

func (r *pmExpenseReq) toExpense() *domain.PmExpense {
	return &domain.PmExpense{
		SpentDate: strings.TrimSpace(r.SpentDate), Category: strings.TrimSpace(r.Category),
		Description: pmText(r.Description), Vendor: pmText(r.Vendor), VoucherNo: pmText(r.VoucherNo),
		AmountCents: r.AmountCents, PayMethod: strings.TrimSpace(r.PayMethod), InvoiceStatus: r.InvoiceStatus,
		Handler: pmText(r.Handler), Remark: pmText(r.Remark),
	}
}

// pmValidateExpense 费用字段校验，返回给用户的错误文案（空=通过）；old 非空为编辑。
func (d Deps) pmValidateExpense(ctx context.Context, e, old *domain.PmExpense) string {
	switch {
	case !pmValidDay(e.SpentDate):
		return "支出日期格式应为 YYYY-MM-DD"
	case e.AmountCents <= 0:
		return "金额必须大于 0"
	case !pmIn(domain.PmInvoiceStatuses, e.InvoiceStatus):
		return "发票状态取值非法"
	}
	if msg := d.pmCheckDict(ctx, domain.PmDictExpenseCategory, e.Category, "费用科目", old != nil && old.Category == e.Category); msg != "" {
		return msg
	}
	return d.pmCheckDict(ctx, domain.PmDictPayMethod, e.PayMethod, "支付方式", old != nil && old.PayMethod == e.PayMethod)
}

// pmExpenseFields 参与履历比较的费用字段。
func pmExpenseFields(e *domain.PmExpense) map[string]any {
	return map[string]any{
		"spent_date": e.SpentDate, "category": e.Category, "description": deref(e.Description),
		"vendor": deref(e.Vendor), "voucher_no": deref(e.VoucherNo), "amount_cents": e.AmountCents,
		"pay_method": e.PayMethod, "invoice_status": e.InvoiceStatus, "handler": deref(e.Handler),
		"remark": deref(e.Remark),
	}
}

// pmActiveExpense 取未作废的费用（查无 404 / 已作废 400 / 出错 500 时已写响应，返回 nil）。
func (d Deps) pmActiveExpense(c *gin.Context) *domain.PmExpense {
	id, ok := pmIDParam(c)
	if !ok {
		return nil
	}
	e, err := d.Store.PmExpenses().Get(c.Request.Context(), id)
	switch {
	case errors.Is(err, repo.ErrNotFound):
		c.JSON(404, gin.H{"error": "费用记录不存在"})
		return nil
	case err != nil:
		c.JSON(500, gin.H{"error": err.Error()})
		return nil
	}
	if e.VoidedAt != nil {
		c.JSON(400, gin.H{"error": "该费用已作废"})
		return nil
	}
	return e
}

// pmExpenseListByProject GET /api/admin/pm/projects/:id/expenses —— 项目的有效费用 + 合计。
func (d Deps) pmExpenseListByProject(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	items, err := d.Store.PmExpenses().ListByProject(c.Request.Context(), id)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	var total int64
	for _, e := range items {
		total += e.AmountCents
	}
	c.JSON(200, gin.H{"items": items, "total_cents": total})
}

// pmExpenseCreate POST /api/admin/pm/projects/:id/expenses —— 负责人管本项目，财务管全部。
func (d Deps) pmExpenseCreate(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	p := d.pmRequireProject(c, id, true)
	if p == nil {
		return
	}
	var req pmExpenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	a := pmActorOf(c)
	e := req.toExpense()
	e.ProjectID, e.CreatedBy = p.ID, a.ID
	if msg := d.pmValidateExpense(ctx, e, nil); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	var newID int64
	err := d.Store.PmTx(ctx, func(q repo.DBTx) error {
		var err error
		if newID, err = d.Store.PmExpenses().Create(ctx, q, e); err != nil {
			return err
		}
		if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, p.ID, domain.PmEntityExpense, newID,
			domain.PmActionCreate, pmCreated(pmExpenseFields(e)), "")); err != nil {
			return err
		}
		return d.Store.PmProjects().Touch(ctx, q, p.ID)
	})
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"id": newID})
}

// pmExpenseList GET /api/admin/pm/expenses —— 全公司费用台账（未作废；带项目编号与名称）。
func (d Deps) pmExpenseList(c *gin.Context) {
	page, size := pmPage(c)
	projectID, _ := strconv.ParseInt(c.Query("project_id"), 10, 64)
	items, total, err := d.Store.PmExpenses().List(c.Request.Context(), repo.PmExpenseFilter{
		ProjectID: projectID, Category: c.Query("category"), InvoiceStatus: c.Query("invoice_status"),
		PayMethod: c.Query("pay_method"), From: c.Query("from"), To: c.Query("to"),
		Keyword: c.Query("keyword"), Page: page, Size: size,
	})
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"total": total, "items": items})
}

// pmExpenseUpdate PUT /api/admin/pm/expenses/:id —— 全量提交；所属项目不可改。
func (d Deps) pmExpenseUpdate(c *gin.Context) {
	old := d.pmActiveExpense(c)
	if old == nil {
		return
	}
	if d.pmRequireProject(c, old.ProjectID, true) == nil {
		return
	}
	var req pmExpenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	e := req.toExpense()
	e.ID, e.ProjectID, e.CreatedBy = old.ID, old.ProjectID, old.CreatedBy
	if msg := d.pmValidateExpense(ctx, e, old); msg != "" {
		c.JSON(400, gin.H{"error": msg})
		return
	}
	changes := pmDiff(pmExpenseFields(old), pmExpenseFields(e))
	err := d.pmStoreChange(ctx, pmActorOf(c), old.ProjectID, domain.PmEntityExpense, e.ID, changes,
		func(q repo.DBTx) error { return d.Store.PmExpenses().Update(ctx, q, e) })
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true, "changed": len(changes)})
}

// pmExpenseVoid DELETE /api/admin/pm/expenses/:id —— 作废（不再计入累计支出）。
func (d Deps) pmExpenseVoid(c *gin.Context) {
	old := d.pmActiveExpense(c)
	if old == nil {
		return
	}
	if d.pmRequireProject(c, old.ProjectID, true) == nil {
		return
	}
	ctx := c.Request.Context()
	err := d.pmStoreChange(ctx, pmActorOf(c), old.ProjectID, domain.PmEntityExpense, old.ID, nil,
		func(q repo.DBTx) error { return d.Store.PmExpenses().Void(ctx, q, old.ID) })
	if err != nil {
		pmWriteErr(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ---------------------------------------------------------------------------
// 变更履历
// ---------------------------------------------------------------------------

// pmStoreChange 里程碑 / 费用的改与作废：业务写入、履历、项目 updated_at 刷新同一事务。
// changes 为 nil 表示作废（记 void 履历）；为空表示无变化（不记履历）。
func (d Deps) pmStoreChange(ctx context.Context, a pmActor, projectID int64, entityType string, entityID int64,
	changes map[string]any, write func(repo.DBTx) error) error {
	return d.Store.PmTx(ctx, func(q repo.DBTx) error {
		if err := write(q); err != nil {
			return err
		}
		if changes != nil {
			if len(changes) == 0 {
				return nil
			}
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, projectID, entityType, entityID,
				domain.PmActionUpdate, changes, "")); err != nil {
				return err
			}
		} else if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, projectID, entityType, entityID,
			domain.PmActionVoid, nil, "")); err != nil {
			return err
		}
		return d.Store.PmProjects().Touch(ctx, q, projectID)
	})
}

// pmEventList GET /api/admin/pm/projects/:id/events —— 变更履历（新→旧）。
func (d Deps) pmEventList(c *gin.Context) {
	id, ok := pmIDParam(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	items, err := d.Store.PmEvents().List(c.Request.Context(), id, limit)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"items": items})
}
