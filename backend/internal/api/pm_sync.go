// pm_sync.go 项目台账「从腾讯文档同步」API（腾讯文档对接 Phase 2）。
// 预览 = 读取腾讯文档三张表 → 与库内比对 → 落 kind=tdoc_sync 的待确认批次；
// 确认 = 字段勾选入库（预览后被改动的字段跳过）+ 预算依据 + 明细增改（可整体取消）；
// 回滚复用导入批次的 /pm/import/batches/:batchID/rollback（更新字段的恢复在 pm_io.go）。
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/repo"
	"mutag/backend/internal/tdoc"
)

// pmSyncStatus GET /api/admin/pm/sync/status —— 同步入口是否可用（任意登录账号可看）。
func (d Deps) pmSyncStatus(c *gin.Context) {
	mode := string(tdoc.ModeV3)
	if d.TDoc != nil {
		mode = string(d.TDoc.Mode())
	}
	c.JSON(http.StatusOK, gin.H{"enabled": d.TDoc.Enabled(), "mode": mode})
}

// pmSyncPreview POST /api/admin/pm/sync/preview {url} —— 只读腾讯文档，比对后落待确认批次。
func (d Deps) pmSyncPreview(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可同步台账")
		return
	}
	if !d.TDoc.Enabled() {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdoc.UserMessage(tdoc.ErrNotConfigured)})
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供腾讯文档链接"})
		return
	}
	ctx := c.Request.Context()
	linkID, err := tdoc.ParseLink(req.URL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	fileID, err := d.TDoc.ConvertID(ctx, linkID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdoc.UserMessage(err)})
		return
	}
	meta, err := d.TDoc.Meta(ctx, fileID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdoc.UserMessage(err)})
		return
	}
	sheets, err := d.TDoc.Sheets(ctx, fileID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdoc.UserMessage(err)})
		return
	}
	byTitle := map[string]tdoc.SheetInfo{}
	for _, s := range sheets {
		byTitle[s.Title] = s
	}
	readTable := func(sheetName string, keys []string) (*tdoc.Table, error) {
		sheet, ok := byTitle[sheetName]
		if !ok {
			return nil, fmt.Errorf("文档里找不到「%s」工作表，请确认用的是台账模板", sheetName)
		}
		grid, err := d.TDoc.ReadSheet(ctx, fileID, sheet, pmSyncMaxRows)
		if err != nil {
			return nil, err
		}
		tb, err := tdoc.RowsFromGrid(grid, keys, 1)
		if err != nil {
			return nil, fmt.Errorf("「%s」：%s", sheetName, tdoc.UserMessage(err))
		}
		return tb, nil
	}
	projTb, err := readTable(pmSyncSheetProjects, pmSyncProjKeys)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdocUserText(err)})
		return
	}
	msTb, err := readTable(pmSyncSheetMs, pmSyncMsKeys)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdocUserText(err)})
		return
	}
	expTb, err := readTable(pmSyncSheetExpenses, pmSyncExpKeys)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": tdocUserText(err)})
		return
	}
	items, planOut, err := d.pmSyncBuildPlan(ctx,
		pmSyncRenameRows(projTb.Rows, pmSyncProjAliases),
		pmSyncRenameRows(msTb.Rows, pmSyncMsAliases),
		pmSyncRenameRows(expTb.Rows, pmSyncExpAliases))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	batchID := "pms" + strconv.FormatInt(time.Now().UnixNano(), 36)
	summary := map[string]any{
		"source": "tdoc",
		"doc":    gin.H{"title": meta.Title, "url": meta.URL},
		"counts": planOut["counts"], "errors": planOut["errors"], "skipped": planOut["skipped"],
	}
	itemsJSON, _ := json.Marshal(items)
	summaryJSON, _ := json.Marshal(summary)
	if _, err := d.Store.DB.ExecContext(ctx,
		`INSERT INTO pm_import_batches (batch_id, kind, file_name, summary, items, status, actor, created_at)
		 VALUES (?, 'tdoc_sync', ?, ?, ?, 'pending', ?, ?)`,
		batchID, meta.Title, string(summaryJSON), string(itemsJSON), actorOf(c), repo.NowText()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	lastModified := ""
	if meta.LastModified.Unix() > 0 {
		lastModified = meta.LastModified.In(pmCST).Format("2006-01-02 15:04:05")
	}
	out := gin.H{
		"batch_id": batchID, "mode": string(d.TDoc.Mode()),
		"doc": gin.H{"title": meta.Title, "url": meta.URL, "last_modified": lastModified},
	}
	for k, v := range planOut {
		out[k] = v
	}
	c.JSON(http.StatusOK, out)
}

// tdocUserText 读文档过程中的错误：tdoc 分类错误给用户文案，其余原样。
func tdocUserText(err error) string {
	for _, is := range []func(error, error) bool{errors.Is} {
		_ = is
	}
	if errors.Is(err, tdoc.ErrNotConfigured) || errors.Is(err, tdoc.ErrAuth) ||
		errors.Is(err, tdoc.ErrPermission) || errors.Is(err, tdoc.ErrNotFound) ||
		errors.Is(err, tdoc.ErrRateLimited) || errors.Is(err, tdoc.ErrUnavailable) ||
		errors.Is(err, tdoc.ErrLayout) {
		return tdoc.UserMessage(err)
	}
	var ae *tdoc.APIError
	if errors.As(err, &ae) {
		return tdoc.UserMessage(err)
	}
	return err.Error()
}

// ---------------------------------------------------------------------------
// 确认
// ---------------------------------------------------------------------------

// pmSyncConfirmReq 确认请求：skip 整项目跳过；fields 每项目勾选的字段（缺省不动）；
// budget_notes 调预算的依据；include_details=false 时不动里程碑与费用（只同步项目）。
type pmSyncConfirmReq struct {
	Skip           []string            `json:"skip"`
	Fields         map[string][]string `json:"fields"`
	BudgetNotes    map[string]string   `json:"budget_notes"`
	IncludeDetails bool                `json:"include_details"`
}

// pmSyncUpdateJob 一个项目更新的事务写入件（预检阶段算好，事务内只写）。
type pmSyncUpdateJob struct {
	next    *domain.PmProject
	changes map[string]any
	note    string
}

// pmSyncMsUpdateJob 一个里程碑更新的事务写入件。
type pmSyncMsUpdateJob struct {
	projectID int64
	next      *domain.PmMilestone
	changes   map[string]any
}

// pmSyncConfirm POST /api/admin/pm/sync/batches/:batchID/confirm —— 事务入库 + 履历。
func (d Deps) pmSyncConfirm(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可同步台账")
		return
	}
	batchID := c.Param("batchID")
	ctx := c.Request.Context()
	batch, err := d.loadBatch(ctx, batchID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if batch.Status != "pending" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "批次已处理"})
		return
	}
	if batch.Kind != "tdoc_sync" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该批次不是同步批次，请在导入入口确认"})
		return
	}
	// 与导入不同：预览的错误行本来就不进同步计划（列在预览里供修文档），
	// 确认只处理计划内的行，不被文档里尚未修正的行拦住。
	var req pmSyncConfirmReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	a := pmActorOf(c)
	docTitle := ""
	if sumDoc, ok := batch.Summary["doc"].(map[string]any); ok {
		docTitle, _ = sumDoc["title"].(string)
	}
	syncNote := func(budgetNote string) string {
		n := "腾讯文档同步 · " + docTitle
		if budgetNote != "" {
			n += "；预算依据：" + budgetNote
		}
		return n
	}
	skipSet := map[string]bool{}
	for _, code := range req.Skip {
		skipSet[code] = true
	}
	want := func(code, key string) bool {
		for _, k := range req.Fields[code] {
			if k == key {
				return true
			}
		}
		return false
	}

	// ---- 事务外预检与读取（SQLite 单连接：事务内不得再走 Store.DB） ----
	updateRaw := rowsOf(batch.Items, "update_projects")
	// 预检 1：勾了预算字段的必须有依据（整次拒绝，避免一半入库）
	for _, item := range updateRaw {
		code := rowText(item, "code")
		if skipSet[code] || !want(code, "budget_cents") {
			continue
		}
		if strings.TrimSpace(req.BudgetNotes[code]) == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "「" + code + "」调整总预算必须填写调整依据（或取消勾选预算字段）"})
			return
		}
	}
	// 预检 2：被更新项目的当前值
	currents := map[int64]*domain.PmProject{}
	for _, item := range updateRaw {
		pid := int64(num(item["project_id"]))
		if pid <= 0 || currents[pid] != nil {
			continue
		}
		if p, err := d.Store.PmProjects().Get(ctx, pid); err == nil {
			currents[pid] = p
		}
	}
	// 项目更新作业：字段守卫（当前值 ≠ 预览旧值则跳过该字段）+ 校验 + 履历差异
	updateJobs := map[int64]*pmSyncUpdateJob{}
	for _, item := range updateRaw {
		code := rowText(item, "code")
		if skipSet[code] {
			continue
		}
		cur := currents[int64(num(item["project_id"]))]
		if cur == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "项目 " + code + " 不存在，请重新同步"})
			return
		}
		next := *cur
		oldRaw, _ := item["old_raw"].(map[string]any)
		row, _ := item["row"].(map[string]any)
		budgetNote := ""
		for _, def := range pmSyncProjectFieldDefs {
			if !want(code, def.Key) {
				continue
			}
			if !pmSyncRawEqual(def.Key, pmSyncRawValue(cur, def.Key), oldRaw[def.Key]) {
				continue // 预览之后被改过：不覆盖
			}
			pmSyncSetProjectField(&next, def.Key, pmSyncRowValue(row, def.Key))
			if def.Key == "budget_cents" {
				budgetNote = strings.TrimSpace(req.BudgetNotes[code])
			}
		}
		pmApplyProjectStatus(&next)
		if msg := d.pmValidateProject(ctx, &next, cur); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "「" + code + "」" + msg})
			return
		}
		changes := pmDiff(d.pmProjectFields(ctx, cur), d.pmProjectFields(ctx, &next))
		if len(changes) == 0 {
			continue // 全部字段都已变化或未勾选
		}
		updateJobs[cur.ID] = &pmSyncUpdateJob{next: &next, changes: changes, note: syncNote(budgetNote)}
	}
	// 编号 → 项目 id（更新项 + 新建项 + 明细的宿主）
	codeToID := map[string]int64{}
	for _, item := range updateRaw {
		codeToID[rowText(item, "code")] = int64(num(item["project_id"]))
	}
	ownerNames := map[int64]string{}
	for _, raw := range rowsOf(batch.Items, "create_projects") {
		if oid := int64(num(raw["owner_admin_id"])); oid > 0 && ownerNames[oid] == "" {
			ownerNames[oid] = d.pmAdminName(ctx, oid)
		}
		if code := rowText(raw, "code"); code != "" && codeToID[code] == 0 {
			if p, err := d.Store.PmProjects().GetByCode(ctx, code); err == nil {
				codeToID[code] = p.ID
			}
		}
	}
	detailKeys := []string{"milestone_adds", "milestone_updates", "expense_adds"}
	for _, key := range detailKeys {
		for _, raw := range rowsOf(batch.Items, key) {
			code := rowText(raw, "project_code")
			if code != "" && codeToID[code] == 0 {
				if p, err := d.Store.PmProjects().GetByCode(ctx, code); err == nil {
					codeToID[code] = p.ID
				}
			}
		}
	}
	// 里程碑更新作业
	msUpdateJobs := []pmSyncMsUpdateJob{}
	if req.IncludeDetails {
		for _, item := range rowsOf(batch.Items, "milestone_updates") {
			m, err := d.Store.PmMilestones().Get(ctx, int64(num(item["milestone_id"])))
			if err != nil || m.VoidedAt != nil {
				continue // 预览后被作废：不动
			}
			oldRaw, _ := item["old_raw"].(map[string]any)
			row, _ := item["row"].(map[string]any)
			nextMs := *m
			for _, def := range pmSyncMsFieldDefs {
				if pmSyncRawEqual(def.Key, pmSyncMsRaw(m)[def.Key], oldRaw[def.Key]) {
					pmSyncSetMsField(&nextMs, def.Key, pmSyncMsRowValue(row, def.Key))
				}
			}
			pmApplyMsStatus(&nextMs)
			if msg := pmValidateMilestone(&nextMs); msg != "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "里程碑「" + rowText(item, "name") + "」" + msg})
				return
			}
			if changes := pmDiff(pmMilestoneFields(m), pmMilestoneFields(&nextMs)); len(changes) > 0 {
				msUpdateJobs = append(msUpdateJobs, pmSyncMsUpdateJob{
					projectID: m.ProjectID, next: &nextMs, changes: changes})
			}
		}
	}

	// ---- 事务写入 ----
	appliedFields, staleFields := 0, 0
	createdProjects, skippedProjects := 0, 0
	msAdded, msUpdated, expAdded := 0, 0, 0
	var projectIDs, milestoneIDs, expenseIDs []int64
	rollbackUpdates := []map[string]any{}
	err = d.Store.PmTx(ctx, func(q repo.DBTx) error {
		// 项目更新（每项目一条履历；applied/stale 计数基于守卫结果重算——预检可能被并发抢先）
		for _, item := range updateRaw {
			code := rowText(item, "code")
			cur := currents[int64(num(item["project_id"]))]
			if skipSet[code] {
				skippedProjects++
				continue
			}
			job := updateJobs[cur.ID]
			if job == nil {
				continue // 字段全部被并发改动或未勾选
			}
			if err := d.Store.PmProjects().Update(ctx, q, job.next); err != nil {
				return err
			}
			if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, cur.ID, domain.PmEntityProject, cur.ID,
				domain.PmActionUpdate, job.changes, job.note)); err != nil {
				return err
			}
			if err := d.Store.PmProjects().Touch(ctx, q, cur.ID); err != nil {
				return err
			}
			// 回滚清单：记录实际写入的字段（old 为预览旧值，synced 为本次写入值）
			oldRaw, _ := item["old_raw"].(map[string]any)
			nextRaw := pmSyncProjectRaw(job.next)
			fields := make([]map[string]any, 0, len(job.changes))
			for _, def := range pmSyncProjectFieldDefs {
				if _, hit := job.changes[def.Key]; hit {
					fields = append(fields, map[string]any{"key": def.Key, "old": oldRaw[def.Key], "synced": nextRaw[def.Key]})
				}
			}
			rollbackUpdates = append(rollbackUpdates, map[string]any{"project_id": cur.ID, "fields": fields})
		}
		// 新建项目
		for _, raw := range rowsOf(batch.Items, "create_projects") {
			code := rowText(raw, "code")
			if code == "" { // 无编号行系统取号
				next, err := d.Store.PmProjects().NextCode(ctx, q, pmNow().Year())
				if err != nil {
					return err
				}
				code = next
			}
			if codeToID[code] > 0 {
				return fmt.Errorf("编号 %s 已存在（同步期间被他人创建），请重新同步", code)
			}
			id, err := d.pmInsertProjectRow(ctx, q, a, raw, code, ownerNames, syncNote(""))
			if err != nil {
				return err
			}
			projectIDs = append(projectIDs, id)
			codeToID[code] = id
			createdProjects++
		}
		if req.IncludeDetails {
			// 新增里程碑
			for _, raw := range rowsOf(batch.Items, "milestone_adds") {
				pid := codeToID[rowText(raw, "project_code")]
				if pid == 0 {
					continue
				}
				id, err := d.pmInsertMilestoneRow(ctx, q, a, raw, pid, syncNote(""))
				if err != nil {
					return err
				}
				milestoneIDs = append(milestoneIDs, id)
				msAdded++
			}
			// 更新里程碑
			for i := range msUpdateJobs {
				job := &msUpdateJobs[i]
				if err := d.Store.PmMilestones().Update(ctx, q, job.next); err != nil {
					return err
				}
				if err := d.Store.PmEvents().Create(ctx, q, pmNewEvent(a, job.projectID, domain.PmEntityMilestone,
					job.next.ID, domain.PmActionUpdate, job.changes, syncNote(""))); err != nil {
					return err
				}
				if err := d.Store.PmProjects().Touch(ctx, q, job.projectID); err != nil {
					return err
				}
				msUpdated++
			}
			// 新增费用
			for _, raw := range rowsOf(batch.Items, "expense_adds") {
				pid := codeToID[rowText(raw, "project_code")]
				if pid == 0 {
					continue
				}
				id, err := d.pmInsertExpenseRow(ctx, q, a, raw, pid, syncNote(""))
				if err != nil {
					return err
				}
				expenseIDs = append(expenseIDs, id)
				expAdded++
			}
		}
		// 计数（守卫结果）：applied = 守卫通过的字段；stale = 勾选但当前值已变的字段
		for _, item := range updateRaw {
			code := rowText(item, "code")
			if skipSet[code] {
				continue
			}
			cur := currents[int64(num(item["project_id"]))]
			oldRaw, _ := item["old_raw"].(map[string]any)
			for _, def := range pmSyncProjectFieldDefs {
				if !want(code, def.Key) {
					continue
				}
				if !pmSyncRawEqual(def.Key, pmSyncRawValue(cur, def.Key), oldRaw[def.Key]) {
					staleFields++
				} else {
					appliedFields++
				}
			}
		}
		ids := map[string]any{
			"project_ids": projectIDs, "milestone_ids": milestoneIDs, "expense_ids": expenseIDs,
			"external_milestone_ids": []int64{}, "external_expense_ids": []int64{},
			"updates": rollbackUpdates, "doc_title": docTitle,
		}
		idsJSON, _ := json.Marshal(ids)
		if _, err := q.ExecContext(ctx,
			`UPDATE pm_import_batches SET items=?, status='confirmed', confirmed_at=? WHERE batch_id=? AND status='pending'`,
			string(idsJSON), repo.NowText(), batchID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "applied_fields": appliedFields, "stale_fields": staleFields,
		"skipped_projects": skippedProjects, "created_projects": createdProjects,
		"ms_added": msAdded, "ms_updated": msUpdated, "exp_added": expAdded,
	})
}
