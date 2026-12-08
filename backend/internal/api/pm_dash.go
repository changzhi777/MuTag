// pm_dash.go 看板 / 预警 / 月度快照（设计稿 §4.4 派生值口径、§4.5 预警规则、§4.8 快照）。
// 派生值全部后端计算；接口接受可选 as_of（YYYY-MM-DD，缺省上海时区今天）用于测试定值与历史回看；
// 快照与看板共用同一计算核心（pmCompute），保证口径一致。
package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/repo"
)

var pmPeriodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// pmAsOf 请求的口径日期（非法值按今天处理）。
func pmAsOf(c *gin.Context) string {
	if v := c.Query("as_of"); pmValidDay(v) {
		return v
	}
	return pmToday()
}

// pmParseDay YYYY-MM-DD → time（UTC 零点，仅做日期差值）。
func pmParseDay(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s, time.UTC)
	return t
}

// pmDayDiff 天数差 b−a（日期文本，字符串序即时间序）。
func pmDayDiff(a, b string) int {
	return int(pmParseDay(b).Sub(pmParseDay(a)).Hours() / 24)
}

// pmYuan 分 → 元两位小数（预警文案用）。
func pmYuan(cents int64) string { return fmt.Sprintf("%.2f", float64(cents)/100) }

// ---------------------------------------------------------------------------
// 看板形状
// ---------------------------------------------------------------------------

// pmKpis 看板 KPI ×8（口径沿用台账模板；平均进度含已取消项目）。
type pmKpis struct {
	Total          int      `json:"total"`
	Ongoing        int      `json:"ongoing"`
	Accepted       int      `json:"accepted"`
	AvgProgress    float64  `json:"avg_progress"` // 0~100
	BudgetCents    int64    `json:"budget_cents"`
	SpentCents     int64    `json:"spent_cents"`
	ExecRate       *float64 `json:"exec_rate"` // 支出 ÷ 预算；总预算为 0 → null
	OverspendCount int      `json:"overspend_count"`
}

// pmStatusRow 状态分布行（固定五行，含零行）。
type pmStatusRow struct {
	Status      domain.PmStatus `json:"status"`
	Label       string          `json:"label"`
	Count       int             `json:"count"`
	BudgetCents int64           `json:"budget_cents"`
	SpentCents  int64           `json:"spent_cents"`
}

// pmDeptRow 部门汇总行（启用字典部门 + 有项目的存量部门；预算为 0 → 执行率 null）。
type pmDeptRow struct {
	Dept           string   `json:"dept"`
	Label          string   `json:"label"`
	Count          int      `json:"count"`
	BudgetCents    int64    `json:"budget_cents"`
	SpentCents     int64    `json:"spent_cents"`
	ExecRate       *float64 `json:"exec_rate"`
	OverspendCount int      `json:"overspend_count"`
}

// pmTrendRow 月度支出趋势行（截至 as_of 的 12 个月，含零月）。
type pmTrendRow struct {
	Month      string `json:"month"`
	SpentCents int64  `json:"spent_cents"`
}

// pmOverviewData 看板与快照共用的计算产物。
type pmOverviewData struct {
	AsOf     string        `json:"as_of"`
	Kpis     pmKpis        `json:"kpis"`
	ByStatus []pmStatusRow `json:"by_status"`
	ByDept   []pmDeptRow   `json:"by_dept"`
	Trend    []pmTrendRow  `json:"trend"`
}

// pmAlert 预警项（实时计算，不落库）。
type pmAlert struct {
	Level           string `json:"level"` // red | yellow
	Type            string `json:"type"`
	ProjectID       int64  `json:"project_id"`
	ProjectCode     string `json:"project_code"`
	ProjectName     string `json:"project_name"`
	Message         string `json:"message"`
	MilestoneID     int64  `json:"milestone_id,omitempty"`
	MilestoneName   string `json:"milestone_name,omitempty"`
	DelayDays       int    `json:"delay_days,omitempty"` // 逾期天数 / 距到期天数 / 未更新天数
	UninvoicedCount int    `json:"uninvoiced_count,omitempty"`
	UninvoicedCents int64  `json:"uninvoiced_cents,omitempty"`
}

// pmAlertRank 预警类型排序权重（红在前、类型按规则表顺序）。
var pmAlertRank = map[string]int{
	"overdue": 0, "overspend": 1, "high_risk": 2, "milestone_overdue": 3,
	"budget_near": 4, "medium_risk": 5, "milestone_due_soon": 6, "uninvoiced": 7, "stale": 8,
}

// ---------------------------------------------------------------------------
// 计算核心
// ---------------------------------------------------------------------------

// pmExpenseAgg 费用聚合（截至 as_of 的未作废费用）：按项目支出 / 未开票 / 按月支出。
type pmExpenseAgg struct {
	Spent           map[int64]int64
	UninvoicedCount map[int64]int
	UninvoicedCents map[int64]int64
	ByMonth         map[string]int64
}

// pmAggregateExpenses 一次费用列表扫描，供 KPI、部门汇总、趋势与未开票预警共用。
func (d Deps) pmAggregateExpenses(ctx context.Context, asOf string) (*pmExpenseAgg, error) {
	items, _, err := d.Store.PmExpenses().List(ctx, repo.PmExpenseFilter{To: asOf})
	if err != nil {
		return nil, err
	}
	agg := &pmExpenseAgg{
		Spent:           map[int64]int64{},
		UninvoicedCount: map[int64]int{},
		UninvoicedCents: map[int64]int64{},
		ByMonth:         map[string]int64{},
	}
	for _, e := range items {
		agg.Spent[e.ProjectID] += e.AmountCents
		agg.ByMonth[e.SpentDate[:7]] += e.AmountCents
		if e.InvoiceStatus == domain.PmInvoiceNotInvoiced {
			agg.UninvoicedCount[e.ProjectID]++
			agg.UninvoicedCents[e.ProjectID] += e.AmountCents
		}
	}
	return agg, nil
}

// pmCompute 看板与预警的同一套计算核心（as_of 统一基准）。
func (d Deps) pmCompute(ctx context.Context, asOf string) (*pmOverviewData, []pmAlert, error) {
	projects, err := d.Store.PmProjects().ListAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	agg, err := d.pmAggregateExpenses(ctx, asOf)
	if err != nil {
		return nil, nil, err
	}
	dicts, err := d.Store.PmDicts().ListAll(ctx)
	if err != nil {
		return nil, nil, err
	}

	// 部门行 = 启用字典部门 ∪ 有项目的存量取值（停用但仍有项目也展示，显示名取字典，无则用取值本身）
	usedDept := map[string]bool{}
	for _, p := range projects {
		usedDept[p.Dept] = true
	}
	deptOrder := []string{}
	deptLabel := map[string]string{}
	for _, it := range dicts {
		if it.DictType != domain.PmDictDept || (it.Active == 0 && !usedDept[it.Value]) {
			continue
		}
		if _, seen := deptLabel[it.Value]; !seen {
			deptOrder = append(deptOrder, it.Value)
			deptLabel[it.Value] = it.Label
		}
	}
	extra := []string{}
	for dpt := range usedDept {
		if _, ok := deptLabel[dpt]; !ok {
			extra = append(extra, dpt)
		}
	}
	sort.Strings(extra)
	for _, dpt := range extra {
		deptOrder = append(deptOrder, dpt)
		deptLabel[dpt] = dpt
	}

	// KPI 与分布：同一遍累计
	kpis := pmKpis{Total: len(projects)}
	var progressSum int
	statusRows := map[domain.PmStatus]*pmStatusRow{}
	for _, s := range domain.PmStatuses {
		statusRows[s] = &pmStatusRow{Status: s, Label: domain.PmStatusText[s]}
	}
	type deptAcc struct {
		count         int
		budget, spent int64
		overspend     int
	}
	deptAccs := map[string]*deptAcc{}
	for _, p := range projects {
		spent := agg.Spent[p.ID]
		progressSum += p.Progress
		kpis.BudgetCents += p.BudgetCents
		kpis.SpentCents += spent
		switch p.Status {
		case domain.PmOngoing:
			kpis.Ongoing++
		case domain.PmAccepted:
			kpis.Accepted++
		}
		if p.BudgetCents > 0 && spent > p.BudgetCents {
			kpis.OverspendCount++
		}
		sr := statusRows[p.Status]
		sr.Count++
		sr.BudgetCents += p.BudgetCents
		sr.SpentCents += spent
		da := deptAccs[p.Dept]
		if da == nil {
			da = &deptAcc{}
			deptAccs[p.Dept] = da
		}
		da.count++
		da.budget += p.BudgetCents
		da.spent += spent
		if p.BudgetCents > 0 && spent > p.BudgetCents {
			da.overspend++
		}
	}
	if len(projects) > 0 {
		kpis.AvgProgress = float64(progressSum) / float64(len(projects))
	}
	if kpis.BudgetCents > 0 {
		rate := float64(kpis.SpentCents) / float64(kpis.BudgetCents)
		kpis.ExecRate = &rate
	}
	byStatus := make([]pmStatusRow, 0, len(statusRows))
	for _, s := range domain.PmStatuses {
		byStatus = append(byStatus, *statusRows[s])
	}
	byDept := make([]pmDeptRow, 0, len(deptOrder))
	for _, dpt := range deptOrder {
		row := pmDeptRow{Dept: dpt, Label: deptLabel[dpt]}
		if da := deptAccs[dpt]; da != nil {
			row.Count, row.BudgetCents, row.SpentCents, row.OverspendCount = da.count, da.budget, da.spent, da.overspend
			if da.budget > 0 {
				r := float64(da.spent) / float64(da.budget)
				row.ExecRate = &r
			}
		}
		byDept = append(byDept, row)
	}

	// 月度支出趋势：截至 as_of 的 12 个月（先归到 1 号再平移，避免月末溢出跳月）
	asFirst := pmParseDay(asOf[:7] + "-01")
	trend := make([]pmTrendRow, 0, 12)
	for i := 11; i >= 0; i-- {
		m := asFirst.AddDate(0, -i, 0).Format("2006-01")
		trend = append(trend, pmTrendRow{Month: m, SpentCents: agg.ByMonth[m]})
	}

	alerts, err := d.pmComputeAlerts(ctx, asOf, projects, agg)
	if err != nil {
		return nil, nil, err
	}
	return &pmOverviewData{AsOf: asOf, Kpis: kpis, ByStatus: byStatus, ByDept: byDept, Trend: trend}, alerts, nil
}

// pmComputeAlerts 预警清单（§4.5 九条规则，实时计算不落库）：
// 红 = 项目逾期 / 超支 / 高风险(进行中或已暂停) / 里程碑逾期未完成；
// 黄 = 执行率 90~100% / 中风险(进行中或已暂停) / 里程碑 7 天内到期未完成 / 有未开票费用 / 进行中超 14 天未更新。
func (d Deps) pmComputeAlerts(ctx context.Context, asOf string, projects []domain.PmProject, agg *pmExpenseAgg) ([]pmAlert, error) {
	milestones, err := d.Store.PmMilestones().ListAll(ctx)
	if err != nil {
		return nil, err
	}
	projByID := map[int64]domain.PmProject{}
	for _, p := range projects {
		projByID[p.ID] = p
	}
	var out []pmAlert
	mk := func(level, typ string, p domain.PmProject, msg string) pmAlert {
		return pmAlert{Level: level, Type: typ, ProjectID: p.ID, ProjectCode: p.Code,
			ProjectName: p.Name, Message: msg}
	}
	push := func(a pmAlert) { out = append(out, a) }

	riskActive := map[domain.PmStatus]bool{domain.PmOngoing: true, domain.PmPaused: true}
	dueSoonEnd := pmParseDay(asOf).AddDate(0, 0, 7).Format("2006-01-02")

	for _, p := range projects {
		spent := agg.Spent[p.ID]
		// 项目逾期：计划完成已过且未验收未取消（红）
		if p.PlanEnd < asOf && p.Status != domain.PmAccepted && p.Status != domain.PmCancelled {
			a := mk("red", "overdue", p, fmt.Sprintf("计划完成 %s 已逾期 %d 天", p.PlanEnd, pmDayDiff(p.PlanEnd, asOf)))
			a.DelayDays = pmDayDiff(p.PlanEnd, asOf)
			push(a)
		}
		// 超支：剩余预算 < 0（红）
		if p.BudgetCents > 0 && spent > p.BudgetCents {
			push(mk("red", "overspend", p,
				fmt.Sprintf("累计支出 %s 元，已超总预算 %s 元", pmYuan(spent), pmYuan(p.BudgetCents))))
		}
		// 执行率 90~100%（黄）——整数运算避免浮点边界
		if p.BudgetCents > 0 && spent <= p.BudgetCents && spent*10 >= p.BudgetCents*9 {
			push(mk("yellow", "budget_near", p,
				fmt.Sprintf("预算执行率 %.1f%%，接近预算上限", float64(spent)/float64(p.BudgetCents)*100)))
		}
		// 高 / 中风险：仅进行中与已暂停（红 / 黄）
		if p.RiskLevel == "high" && riskActive[p.Status] {
			push(mk("red", "high_risk", p, fmt.Sprintf("高风险项目（%s）", domain.PmStatusText[p.Status])))
		}
		if p.RiskLevel == "medium" && riskActive[p.Status] {
			push(mk("yellow", "medium_risk", p, fmt.Sprintf("中风险项目（%s）", domain.PmStatusText[p.Status])))
		}
		// 有未开票费用（黄）
		if n := agg.UninvoicedCount[p.ID]; n > 0 {
			a := mk("yellow", "uninvoiced", p, fmt.Sprintf("%d 笔费用未开票，合计 %s 元", n, pmYuan(agg.UninvoicedCents[p.ID])))
			a.UninvoicedCount, a.UninvoicedCents = n, agg.UninvoicedCents[p.ID]
			push(a)
		}
		// 进行中超过 14 天未更新（黄；模板要求每周更新）
		if p.Status == domain.PmOngoing {
			updatedDate := p.UpdatedAt.In(pmCST).Format("2006-01-02")
			if days := pmDayDiff(updatedDate, asOf); days > 14 {
				a := mk("yellow", "stale", p, fmt.Sprintf("已 %d 天未更新（要求每周更新）", days))
				a.DelayDays = days
				push(a)
			}
		}
	}
	// 里程碑：已过期未完成（红）/ 7 天内到期未完成（黄，区间 [as_of, as_of+7]）
	for _, m := range milestones {
		p, ok := projByID[m.ProjectID]
		if !ok || m.Status == domain.PmMsDone {
			continue
		}
		switch {
		case m.PlanEnd < asOf:
			a := mk("red", "milestone_overdue", p,
				fmt.Sprintf("里程碑「%s」已逾期 %d 天未完成", m.Name, pmDayDiff(m.PlanEnd, asOf)))
			a.MilestoneID, a.MilestoneName, a.DelayDays = m.ID, m.Name, pmDayDiff(m.PlanEnd, asOf)
			push(a)
		case m.PlanEnd <= dueSoonEnd:
			days := pmDayDiff(asOf, m.PlanEnd)
			msg := fmt.Sprintf("里程碑「%s」还有 %d 天到期", m.Name, days)
			if days == 0 {
				msg = fmt.Sprintf("里程碑「%s」今日到期", m.Name)
			}
			a := mk("yellow", "milestone_due_soon", p, msg)
			a.MilestoneID, a.MilestoneName, a.DelayDays = m.ID, m.Name, days
			push(a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level == "red"
		}
		if out[i].ProjectCode != out[j].ProjectCode {
			return out[i].ProjectCode < out[j].ProjectCode
		}
		if out[i].Type != out[j].Type {
			return pmAlertRank[out[i].Type] < pmAlertRank[out[j].Type]
		}
		return out[i].MilestoneID < out[j].MilestoneID
	})
	return out, nil
}

func pmAlertCounts(alerts []pmAlert) (red, yellow int) {
	for _, a := range alerts {
		if a.Level == "red" {
			red++
		} else {
			yellow++
		}
	}
	return red, yellow
}

// ---------------------------------------------------------------------------
// 处理器
// ---------------------------------------------------------------------------

// pmDashboard GET /api/admin/pm/dashboard —— KPI ×8 + 状态 / 部门分布 + 月度支出趋势 + 预警计数。
func (d Deps) pmDashboard(c *gin.Context) {
	asOf := pmAsOf(c)
	ov, alerts, err := d.pmCompute(c.Request.Context(), asOf)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	// 上月快照懒补（§4.8，幂等）；失败只记日志，不影响看板
	if err := d.pmEnsureLastMonthSnapshot(c.Request.Context()); err != nil {
		log.Printf("pm snapshot ensure: %v", err)
	}
	red, yellow := pmAlertCounts(alerts)
	c.JSON(200, gin.H{
		"as_of": ov.AsOf, "kpis": ov.Kpis, "by_status": ov.ByStatus, "by_dept": ov.ByDept,
		"trend": ov.Trend, "alerts": gin.H{"red": red, "yellow": yellow},
	})
}

// pmAlerts GET /api/admin/pm/alerts —— 预警清单（可按级别 / 类型筛；计数按未过滤全集）。
func (d Deps) pmAlerts(c *gin.Context) {
	asOf := pmAsOf(c)
	_, alerts, err := d.pmCompute(c.Request.Context(), asOf)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	level, typ := c.Query("level"), c.Query("type")
	items := make([]pmAlert, 0, len(alerts))
	for _, a := range alerts {
		if (level == "" || a.Level == level) && (typ == "" || a.Type == typ) {
			items = append(items, a)
		}
	}
	red, yellow := pmAlertCounts(alerts)
	c.JSON(200, gin.H{"as_of": asOf, "items": items, "red": red, "yellow": yellow})
}

// pmPeriodEnd 月份的最后一天（YYYY-MM-DD）。
func pmPeriodEnd(period string) string {
	t, err := time.Parse("2006-01", period)
	if err != nil {
		return period + "-28"
	}
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// pmBuildSnapshot 生成某月快照（period=YYYY-MM）：月末已过以月末为口径，未过以今天为口径。
// 快照内容 = 与看板同一口径的 KPI + 状态 / 部门分布（支出按 spent_date ≤ 口径日）。
// 返回是否新建（period 已存在时 false, nil——双机并发由唯一约束兜底）。
func (d Deps) pmBuildSnapshot(ctx context.Context, period string, actorID int64) (bool, error) {
	projects, err := d.Store.PmProjects().ListAll(ctx)
	if err != nil {
		return false, err
	}
	if len(projects) == 0 {
		return true, nil // 没有项目不生成空快照
	}
	asOf := pmPeriodEnd(period)
	if asOf > pmToday() {
		asOf = pmToday()
	}
	ov, _, err := d.pmCompute(ctx, asOf)
	if err != nil {
		return false, err
	}
	err = d.Store.PmSnapshots().Create(ctx, &domain.PmSnapshot{
		Period: period, ItemCount: ov.Kpis.Total, CreatedBy: actorID,
		Data: map[string]any{"kpis": ov.Kpis, "by_status": ov.ByStatus, "by_dept": ov.ByDept},
	})
	if err != nil && !errors.Is(err, repo.ErrExists) {
		return false, err
	}
	return !errors.Is(err, repo.ErrExists), nil
}

// pmEnsureLastMonthSnapshot 看板访问时的懒补（§4.8）：上月快照缺失则按当前数据补生成。
func (d Deps) pmEnsureLastMonthSnapshot(ctx context.Context) error {
	period := pmNow().AddDate(0, -1, 0).Format("2006-01")
	if _, err := d.Store.PmSnapshots().Get(ctx, period); err == nil {
		return nil
	}
	_, err := d.pmBuildSnapshot(ctx, period, 0)
	return err
}

// pmSnapshotList GET /api/admin/pm/snapshots —— 快照列表（月份倒序，不含内容）。
func (d Deps) pmSnapshotList(c *gin.Context) {
	items, err := d.Store.PmSnapshots().List(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"items": items})
}

// pmSnapshotGet GET /api/admin/pm/snapshots/:period —— 快照回看（含 KPI 与分布）。
func (d Deps) pmSnapshotGet(c *gin.Context) {
	period := c.Param("period")
	if !pmPeriodRe.MatchString(period) {
		c.JSON(400, gin.H{"error": "period 应为 YYYY-MM"})
		return
	}
	s, err := d.Store.PmSnapshots().Get(c.Request.Context(), period)
	switch {
	case errors.Is(err, repo.ErrNotFound):
		c.JSON(404, gin.H{"error": "快照不存在"})
		return
	case err != nil:
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{
		"period": s.Period, "item_count": s.ItemCount, "created_by": s.CreatedBy,
		"created_at": s.CreatedAt, "data": s.Data,
	})
}

// pmSnapshotCreate POST /api/admin/pm/snapshots —— 手动生成（仅项目管理员；period 缺省当前月）。
func (d Deps) pmSnapshotCreate(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可生成快照")
		return
	}
	var req struct {
		Period string `json:"period"`
	}
	_ = c.ShouldBindJSON(&req) // 空体 = 缺省当前月
	period := strings.TrimSpace(req.Period)
	if period == "" {
		period = pmNow().Format("2006-01")
	}
	if !pmPeriodRe.MatchString(period) {
		c.JSON(400, gin.H{"error": "period 应为 YYYY-MM"})
		return
	}
	if period > pmNow().Format("2006-01") {
		c.JSON(400, gin.H{"error": "不能生成未来月份的快照"})
		return
	}
	created, err := d.pmBuildSnapshot(c.Request.Context(), period, pmActorOf(c).ID)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true, "period": period, "exists": !created})
}

// ---------------------------------------------------------------------------
// 甘特数据（Phase 4）
// ---------------------------------------------------------------------------

// pmTimelineGroup 甘特分组 = 项目。
type pmTimelineGroup struct {
	ID           int64  `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	Dept         string `json:"dept"`
	OwnerAdminID int64  `json:"owner_admin_id"`
	Owner        string `json:"owner_name"`
	Status       string `json:"status"`
	MsCount      int    `json:"milestone_count"`
}

// pmTimelineItem 甘特条目 = 有效里程碑（plan_start→plan_end 计划条，actual_end 完成点）。
type pmTimelineItem struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	Name        string `json:"name"`
	PlanStart   string `json:"plan_start"`
	PlanEnd     string `json:"plan_end"`
	ActualEnd   string `json:"actual_end"`
	Status      string `json:"status"`
	Progress    int    `json:"progress"`
	Responsible string `json:"responsible"`
	Deliverable string `json:"deliverable"`
}

// pmTimeline GET /api/admin/pm/timeline —— 甘特数据：分组（项目）+ 条目（里程碑）。
// 筛选：dept / owner / status / show_cancelled（与项目台账同一套口径；已取消默认不出）。
func (d Deps) pmTimeline(c *gin.Context) {
	ctx := c.Request.Context()
	page, size := pmPage(c)
	ownerID, _ := strconv.ParseInt(c.Query("owner"), 10, 64)
	projects, _, err := d.Store.PmProjects().List(ctx, repo.PmProjectFilter{
		Dept: c.Query("dept"), Status: c.Query("status"), OwnerID: ownerID,
		ShowCancelled: c.Query("show_cancelled") == "1", Page: page, Size: size,
	})
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	include := map[int64]bool{}
	msCount := map[int64]int{}
	groups := make([]pmTimelineGroup, 0, len(projects))
	for _, p := range projects {
		include[p.ID] = true
		groups = append(groups, pmTimelineGroup{
			ID: p.ID, Code: p.Code, Name: p.Name, Dept: p.Dept,
			OwnerAdminID: p.OwnerAdminID, Owner: p.OwnerName, Status: string(p.Status),
		})
	}
	milestones, err := d.Store.PmMilestones().ListAll(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	items := []pmTimelineItem{}
	for _, m := range milestones {
		if !include[m.ProjectID] {
			continue
		}
		msCount[m.ProjectID]++
		items = append(items, pmTimelineItem{
			ID: m.ID, ProjectID: m.ProjectID, Name: m.Name,
			PlanStart: m.PlanStart, PlanEnd: m.PlanEnd, ActualEnd: deref(m.ActualEnd),
			Status: string(m.Status), Progress: m.Progress,
			Responsible: deref(m.Responsible), Deliverable: deref(m.Deliverable),
		})
	}
	for i := range groups {
		groups[i].MsCount = msCount[groups[i].ID]
	}
	c.JSON(200, gin.H{"groups": groups, "items": items})
}
