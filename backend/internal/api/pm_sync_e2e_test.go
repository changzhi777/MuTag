package api

// 项目台账「从腾讯文档同步」e2e（腾讯文档对接 Phase 2）。
// 伪造 tdoc 传输层（不占端口、不连真实服务），走 预览 → 确认 → 回滚 全链。
// 覆盖：六类计数、字段勾选与预算依据、并发保护（预览后改动的字段不覆盖）、回滚恢复、
// 已作废里程碑/费用不重建、Excel 序列号日期、权限与未配置、解码器数字严格化。

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"net/http/httptest"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/tdoc"
)

// ---------------------------------------------------------------------------
// 伪造腾讯文档：token / ID 转换 / 元数据 / 子表列表 / v2 区域读取
// ---------------------------------------------------------------------------

type syncFakeRT struct {
	mu    sync.Mutex
	grids map[string][][]string // sheetID → 网格
}

func (f *syncFakeRT) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f.reply(r)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (f *syncFakeRT) reply(r *http.Request) (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	switch {
	case path == "/oauth/v2/token":
		return 200, `{"access_token":"A1","token_type":"Bearer","expires_in":7200,"user_id":"uid-1"}`
	case path == "/openapi/drive/v2/util/converter":
		return 200, `{"ret":0,"msg":"Succeed","data":{"fileID":"FILE1"}}`
	case path == "/openapi/drive/v2/files/FILE1/metadata":
		return 200, `{"ret":0,"msg":"Succeed","data":{"ID":"FILE1","title":"公司项目梳理台账","type":"sheet",` +
			`"url":"https://docs.qq.com/sheet/DLEDGER","status":"normal","lastModifyTime":1700000000}}`
	case path == "/openapi/sheetbook/v2/FILE1/sheets-info":
		spec := func(id, title string, rows, cols int) string {
			return fmt.Sprintf(`{"sheetID":%q,"title":%q,"rowCount":%d,"columnCount":%d,"isVibile":true}`, id, title, rows, cols)
		}
		sp, sm, se := f.grids["SP"], f.grids["SM"], f.grids["SE"]
		return 200, `{"ret":0,"msg":"Succeed","data":{"getSheet":[` +
			spec("SP", "项目总台账", len(sp), 24) + `,` + spec("SM", "进度跟踪", len(sm), 14) + `,` +
			spec("SE", "费用明细", len(se), 13) + `]}}`
	case strings.HasPrefix(path, "/openapi/sheetbook/v2/FILE1/values/"):
		seg := path[len("/openapi/sheetbook/v2/FILE1/values/"):]
		sheetID := seg
		if i := strings.Index(seg, "!"); i >= 0 {
			sheetID = seg[:i]
		}
		grid, ok := f.grids[sheetID]
		if !ok {
			return 200, `{"ret":400003,"msg":"no such sheet"}`
		}
		rows := make([]string, 0, len(grid))
		for _, row := range grid {
			cells := make([]string, 0, len(row))
			for _, cell := range row {
				b, _ := json.Marshal(cell)
				cells = append(cells, string(b))
			}
			rows = append(rows, "["+strings.Join(cells, ",")+"]")
		}
		return 200, `{"ret":0,"msg":"Succeed","data":{"range":` + fmt.Sprintf("%q", seg) + `,"values":[` + strings.Join(rows, ",") + `]}}`
	}
	return 200, `{"ret":400003,"msg":"unexpected path ` + path + `"}`
}

func newFakeTDoc(grids map[string][][]string) *tdoc.Client {
	return tdoc.New(tdoc.Config{
		ClientID: "cid", ClientSecret: "s", RefreshToken: "r", Mode: tdoc.ModeV2,
		HTTP: &http.Client{Transport: &syncFakeRT{grids: grids}},
	})
}

func (gr *ginRouter) attachTDoc(client *tdoc.Client) {
	gr.deps.TDoc = client
	gr.r = NewRouter(gr.deps)
}

// ---------------------------------------------------------------------------
// 三张表的行构造（列序 = 模板表头）
// ---------------------------------------------------------------------------

var syncProjHeaders = []string{"序号", "项目编号", "项目名称", "所属部门", "项目类型", "负责人", "优先级", "立项日期",
	"计划开始", "计划完成", "实际完成日", "项目状态", "当前阶段", "进度(%)", "计划工期(天)", "总预算(¥)",
	"累计支出(¥)", "剩余预算(¥)", "预算执行率", "风险等级", "主要风险与问题", "下一步行动", "备注", "更新日期"}

func syncProjRow(code, name, dept, ptype, owner, priority, approve, start, end, actual, status, stage,
	progress, budget, risk, risks, next, remark string) []string {
	return []string{"", code, name, dept, ptype, owner, priority, approve, start, end, actual, status,
		stage, progress, "", budget, "", "", "", risk, risks, next, remark, ""}
}

var syncMsHeaders = []string{"序号", "项目编号", "项目名称", "里程碑/阶段", "计划开始", "计划完成", "实际完成",
	"责任人", "完成状态", "完成率", "偏差天数", "交付物/成果", "延期原因与说明", "备注"}

func syncMsRow(code, name, start, end, actual, resp, status, rate, deliv, delay, remark string) []string {
	return []string{"", code, "", name, start, end, actual, resp, status, rate, "", deliv, delay, remark}
}

var syncExpHeaders = []string{"序号", "支出日期", "项目编号", "项目名称", "费用科目", "费用说明", "供应商/收款方",
	"合同/凭证号", "金额(¥)", "支付方式", "发票状态", "经办人", "备注"}

func syncExpRow(date, code, category, desc, vendor, voucher, amount, pay, invoice, handler, remark string) []string {
	return []string{"", date, code, "", category, desc, vendor, voucher, amount, pay, invoice, handler, remark}
}

// syncLedger 造三张表的网格：一个更新项目（进度+预算）、一个未变项目、一个新建项目、
// 一个里程碑更新、一个已作废里程碑的行、一个新建里程碑、一笔与已作废费用同键的行、
// 一个新建费用、一行进度非数值、一行金额非数值、一行示例。
func syncLedger() map[string][][]string {
	sp := [][]string{
		{"公司项目总台账（一行一个项目）"},
		{"填写说明：第 4~6 行为【示例】数据"},
		syncProjHeaders,
		syncProjRow("P2026-001", "已有项目", "研发部", "产品研发", "同步负责", "高", "2026-02-01",
			"2026-02-10", "2026-12-31", "", "进行中", "开发", "40", "1200", "中",
			"供应商交付慢", "本周出视觉稿", ""), // 总预算列单位是元：1200 元 = 120000 分
		syncProjRow("P2026-002", "未变项目", "研发部", "产品研发", "同步负责", "高", "2026-02-01",
			"2026-02-10", "2026-12-31", "", "进行中", "开发", "20", "260000", "低",
			"供应商交付慢", "本周出视觉稿", ""),
		syncProjRow("P2026-042", "导入新项目", "研发部", "产品研发", "同步负责", "高", "46023",
			"2026-02-10", "2026-12-31", "", "未启动", "", "0", "80000", "低", "", "", ""),
		syncProjRow("P2026-099", "错误行", "研发部", "产品研发", "同步负责", "高", "2026-02-01",
			"2026-02-10", "2026-12-31", "", "进行中", "", "待定", "1000", "低", "", "", ""),
		syncProjRow("P2026-098", "示例占位", "研发部", "产品研发", "同步负责", "中", "2026-02-01",
			"2026-02-10", "2026-12-31", "", "未启动", "", "0", "0", "无", "", "", "【示例】可删除或替换"),
	}
	sm := [][]string{
		{"项目进度跟踪（一行一个里程碑 / 阶段）"},
		{"填写说明：第 4~6 行为【示例】数据"},
		syncMsHeaders,
		syncMsRow("P2026-001", "需求确认", "2026-02-10", "2026-03-10", "2026-03-08", "", "已完成", "100", "", "", ""),
		syncMsRow("P2026-001", "旧节点", "2026-02-10", "2026-03-10", "", "", "未开始", "0", "", "", ""),
		syncMsRow("P2026-042", "需求评审", "2026-02-10", "2026-03-01", "", "", "未开始", "0", "PRD", "", ""),
	}
	se := [][]string{
		{"项目费用明细（一行一笔支出）"},
		{"填写说明：第 4~6 行为【示例】数据"},
		syncExpHeaders,
		syncExpRow("2026-03-01", "P2026-001", "软硬件采购", "旧采购", "旧供应商", "FP-900", "50", "转账", "未开票", "", ""),
		syncExpRow("2026-03-15", "P2026-042", "软硬件采购", "首批采购", "供应商甲", "HT-1", "500", "转账", "未开票", "", ""),
		syncExpRow("2026-03-16", "P2026-001", "软硬件采购", "金额错行", "", "", "abc", "转账", "未开票", "", ""),
	}
	return map[string][][]string{"SP": sp, "SM": sm, "SE": se}
}

// syncSetup 建基础数据：负责人账号 + 两个项目 + 一个有效里程碑 + 一个已作废里程碑 + 一笔已作废费用。
// bearer 非空时走带鉴权的请求（密码路由）。
func syncSetup(t *testing.T, gr *ginRouter, bearer string) (id1, id2 int64) {
	t.Helper()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		if bearer == "" {
			return gr.do(t, method, path, body)
		}
		return gr.doH(t, method, path, bearer, body)
	}
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, do(http.MethodPost, "/api/admin/admins",
		`{"username":"syncowner","password":"pw-123456","display_name":"同步负责"}`), &owner)

	// P2026-001：进度 10、预算 ¥1000，将被文档改成 40 / ¥1200
	var p1 struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, do(http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, map[string]any{
		"name": "已有项目", "dept": "rd", "ptype": "rd", "status": "ongoing", "progress": 10,
		"budget_cents": 100000, "approve_date": "2026-02-01", "plan_start": "2026-02-10",
		"plan_end": "2026-12-31", "priority": "high", "risk_level": "medium", "stage": "开发",
	})), &p1)
	// 有效里程碑：需求确认（todo / 0%）
	pmDecode(t, do(http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", p1.ID),
		pmMilestoneBody(map[string]any{"plan_start": "2026-02-10", "plan_end": "2026-03-10",
			"responsible": "", "deliverable": "", "delay_reason": "", "remark": ""})), &struct{}{})
	// 已作废里程碑：旧节点
	var ms struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, do(http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", p1.ID),
		pmMilestoneBody(map[string]any{"name": "旧节点"})), &ms)
	if w := do(http.MethodDelete, fmt.Sprintf("/api/admin/pm/milestones/%d", ms.ID), ""); w.Code != http.StatusOK {
		t.Fatalf("void milestone: %d %s", w.Code, w.Body.String())
	}
	// 已作废费用：旧采购 ¥50（文档里有一行同键数据，断言不会重建）
	var exp struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, do(http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/expenses", p1.ID),
		pmExpenseBody(map[string]any{"spent_date": "2026-03-01", "amount_cents": 5000,
			"description": "旧采购", "vendor": "旧供应商", "voucher_no": "FP-900",
			"pay_method": "transfer", "invoice_status": "not_invoiced", "category": "hardware"})), &exp)
	if w := do(http.MethodDelete, fmt.Sprintf("/api/admin/pm/expenses/%d", exp.ID), ""); w.Code != http.StatusOK {
		t.Fatalf("void expense: %d %s", w.Code, w.Body.String())
	}
	// P2026-002：与文档完全一致（未变）
	var p2 struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, do(http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, map[string]any{
		"name": "未变项目", "dept": "rd", "ptype": "rd", "status": "ongoing", "progress": 20,
		"budget_cents": 26000000, "approve_date": "2026-02-01", "plan_start": "2026-02-10",
		"plan_end": "2026-12-31", "priority": "high", "risk_level": "low", "stage": "开发",
	})), &p2)
	return p1.ID, p2.ID
}

type pmSyncPreviewOut struct {
	BatchID string `json:"batch_id"`
	Doc     struct {
		Title        string `json:"title"`
		URL          string `json:"url"`
		LastModified string `json:"last_modified"`
	} `json:"doc"`
	Mode           string           `json:"mode"`
	CreateProjects []map[string]any `json:"create_projects"`
	UpdateProjects []struct {
		Code      string `json:"code"`
		ProjectID int64  `json:"project_id"`
		Fields    []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
			Old   any    `json:"old"`
			New   any    `json:"new"`
		} `json:"fields"`
	} `json:"update_projects"`
	Milestones struct {
		Add        []map[string]any `json:"add"`
		Update     []map[string]any `json:"update"`
		SkipVoided []map[string]any `json:"skip_voided"`
	} `json:"milestones"`
	Expenses struct {
		Add []map[string]any `json:"add"`
	} `json:"expenses"`
	Errors  []pmImportError `json:"errors"`
	Skipped []pmImportError `json:"skipped"`
	Counts  map[string]any  `json:"counts"`
}

func syncPreview(t *testing.T, gr *ginRouter) (*pmSyncPreviewOut, int, string) {
	t.Helper()
	w := gr.do(t, http.MethodPost, "/api/admin/pm/sync/preview",
		`{"url":"https://docs.qq.com/sheet/DLEDGER?tab=BB08J2"}`)
	var out pmSyncPreviewOut
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return &out, w.Code, w.Body.String()
}

func syncCount(out *pmSyncPreviewOut, key string) float64 {
	return num(out.Counts[key])
}

// ---------------------------------------------------------------------------
// 全链：预览 → 依据拦截 → 确认 → 回滚
// ---------------------------------------------------------------------------

func TestE2EPmSyncChain(t *testing.T) {
	gr := newTestRouter(t)
	gr.attachTDoc(newFakeTDoc(syncLedger()))
	id1, _ := syncSetup(t, gr, "")

	out, code, body := syncPreview(t, gr)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	if out.BatchID == "" || out.Doc.Title != "公司项目梳理台账" || out.Doc.LastModified == "" {
		t.Fatalf("预览应带批次与文档信息: %+v", out.Doc)
	}
	// 六类计数：新建 1 / 更新 1 / 里程碑 增1改1跳过1 / 费用增 1 / 错误 2 / 跳过 1
	for key, want := range map[string]float64{
		"create": 1, "update": 1, "ms_add": 1, "ms_update": 1, "ms_skip_voided": 1,
		"exp_add": 1, "errors": 2, "skipped": 1,
	} {
		if got := syncCount(out, key); got != want {
			t.Fatalf("counts[%s] = %v, want %v（counts=%v body=%s）", key, got, want, out.Counts, body)
		}
	}
	// 更新明细：P2026-001 恰好两个字段（进度与总预算），旧值是库内值
	if len(out.UpdateProjects) != 1 || out.UpdateProjects[0].Code != "P2026-001" {
		t.Fatalf("更新项目应为 P2026-001: %+v", out.UpdateProjects)
	}
	upd := out.UpdateProjects[0]
	if len(upd.Fields) != 2 {
		t.Fatalf("P2026-001 应恰好 2 个差异字段: %+v", upd.Fields)
	}
	gotField := func(key string) (old, new any, ok bool) {
		for _, f := range upd.Fields {
			if f.Key == key {
				return f.Old, f.New, true
			}
		}
		return nil, nil, false
	}
	if old, new, ok := gotField("progress"); !ok || num(old) != 10 || num(new) != 40 {
		t.Fatalf("进度差异不符: %+v", upd.Fields)
	}
	if old, new, ok := gotField("budget_cents"); !ok || num(old) != 100000 || num(new) != 120000 {
		t.Fatalf("总预算差异不符: %+v", upd.Fields)
	}
	// 新建项目：序列号日期 46023 应转成 2026-01-01
	if len(out.CreateProjects) != 1 || rowText(out.CreateProjects[0], "code") != "P2026-042" {
		t.Fatalf("新建项目应为 P2026-042: %+v", out.CreateProjects)
	}
	if got := rowText(out.CreateProjects[0], "approve_date"); got != "2026-01-01" {
		t.Fatalf("序列号日期应转 2026-01-01, got %q", got)
	}
	if got := rowText(out.CreateProjects[0], "status"); got != "not_started" {
		t.Fatalf("项目状态应转码 not_started, got %q", got)
	}
	// 错误行带行号与字段
	foundProgress, foundAmount := false, false
	for _, e := range out.Errors {
		if strings.Contains(e.Filed, "进度") {
			foundProgress = true
		}
		if strings.Contains(e.Filed, "金额") {
			foundAmount = true
		}
	}
	if !foundProgress || !foundAmount {
		t.Fatalf("错误应点名进度与金额: %+v", out.Errors)
	}

	// ---- 确认 #1：预算字段勾了但没填依据 → 400 ----
	w := gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm",
		`{"fields":{"P2026-001":["progress","budget_cents"]},"include_details":true}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "依据") {
		t.Fatalf("预算无依据应 400: %d %s", w.Code, w.Body.String())
	}

	// ---- 确认 #2：带依据（含预算）→ 生效 ----
	w = gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm",
		`{"fields":{"P2026-001":["progress","budget_cents"]},`+
			`"budget_notes":{"P2026-001":"按 12 月经营会决议调整"},"include_details":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}

	// 项目：进度与预算已同步；P2026-002 未动；P2026-042 已建
	var d1 pmDetail
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &d1)
	if d1.Project.Progress != 40 || d1.Project.BudgetCents != 120000 {
		t.Fatalf("P2026-001 应同步为 40 / 120000: %d / %d", d1.Project.Progress, d1.Project.BudgetCents)
	}
	// 里程碑：需求确认已更新；旧节点仍作废（未重建）
	var msDone, msOld domain.PmMilestone
	for _, m := range d1.Milestones {
		switch m.Name {
		case "需求确认":
			msDone = m
		case "旧节点":
			msOld = m
		}
	}
	if msDone.ID == 0 || msDone.Status != domain.PmMsDone || msDone.Progress != 100 || deref(msDone.ActualEnd) != "2026-03-08" {
		t.Fatalf("需求确认应更新为已完成: %+v", msDone)
	}
	if msOld.ID != 0 {
		t.Fatalf("已作废里程碑不应出现在有效列表: %+v", msOld)
	}
	// 已作废费用未重建：P2026-001 的有效费用应为 0 笔
	if len(d1.Expenses) != 0 {
		t.Fatalf("同键的已作废费用不应重建: %+v", d1.Expenses)
	}
	// P2026-042：项目 + 里程碑 + 费用都已落库
	var list struct {
		Items []domain.PmProject `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet,
		"/api/admin/pm/projects?show_cancelled=1&keyword=P2026-042", ""), &list)
	if len(list.Items) != 1 {
		t.Fatalf("P2026-042 未创建: %+v", list.Items)
	}
	p42 := list.Items[0]
	if p42.Status != domain.PmNotStarted || p42.ApproveDate != "2026-01-01" {
		t.Fatalf("P2026-042 落库值不符: %+v", p42)
	}
	var d42 pmDetail
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", p42.ID), ""), &d42)
	if len(d42.Milestones) != 1 || d42.Milestones[0].Name != "需求评审" || len(d42.Expenses) != 1 {
		t.Fatalf("P2026-042 的明细应各 1 条: %+v / %+v", d42.Milestones, d42.Expenses)
	}
	if d42.Expenses[0].AmountCents != 50000 {
		t.Fatalf("新建费用金额应 50000 分: %+v", d42.Expenses[0])
	}
	// 履历：P2026-001 的项目更新带来源备注与预算依据（明细更新也带来源，但断言取项目实体那条）
	var projEvent *domain.PmEvent
	for i := range d1.Events {
		if d1.Events[i].EntityType == domain.PmEntityProject && d1.Events[i].Action == domain.PmActionUpdate {
			projEvent = &d1.Events[i]
			break
		}
	}
	if projEvent == nil || projEvent.Note == nil ||
		!strings.Contains(*projEvent.Note, "腾讯文档同步") ||
		!strings.Contains(*projEvent.Note, "12 月经营会决议") {
		t.Fatalf("履历备注应含同步来源与依据: %+v", d1.Events)
	}
	if _, hit := projEvent.Changes["progress"]; !hit {
		t.Fatalf("履历应含 progress 变化: %+v", projEvent.Changes)
	}
	if _, hit := projEvent.Changes["budget_cents"]; !hit {
		t.Fatalf("履历应含 budget_cents 变化: %+v", projEvent.Changes)
	}

	// ---- 回滚：字段恢复、新建项目取消、新增明细删除 ----
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+out.BatchID+"/rollback", ""); w.Code != http.StatusOK {
		t.Fatalf("rollback: %d %s", w.Code, w.Body.String())
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &d1)
	if d1.Project.Progress != 10 || d1.Project.BudgetCents != 100000 {
		t.Fatalf("回滚后应恢复 10 / 100000: %d / %d", d1.Project.Progress, d1.Project.BudgetCents)
	}
	pmDecode(t, gr.do(t, http.MethodGet,
		"/api/admin/pm/projects?show_cancelled=1&keyword=P2026-042", ""), &list)
	if len(list.Items) != 1 || list.Items[0].Status != domain.PmCancelled {
		t.Fatalf("回滚后 P2026-042 应已取消: %+v", list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", p42.ID), ""), &d42)
	if len(d42.Milestones) != 0 || len(d42.Expenses) != 0 {
		t.Fatalf("回滚后新增明细应删除: %+v / %+v", d42.Milestones, d42.Expenses)
	}
	// 需求确认的更新保留（回滚只恢复项目字段——首版范围）
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &d1)
	for _, m := range d1.Milestones {
		if m.Name == "需求确认" && m.Status != domain.PmMsDone {
			t.Fatalf("里程碑更新不应被项目回滚影响: %+v", m)
		}
	}
	// 二次回滚拒绝
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+out.BatchID+"/rollback", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("二次回滚应 400: %d %s", w.Code, w.Body.String())
	}
	// 导入确认不能碰同步批次：再预览一次，用导入确认接口应被拒
	out2, code2, _ := syncPreview(t, gr)
	if code2 != http.StatusOK {
		t.Fatalf("preview #2: %d", code2)
	}
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+out2.BatchID+"/confirm", ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "同步") {
		t.Fatalf("导入确认不应处理同步批次（错误应点名批次来源）: %d %s", w.Code, w.Body.String())
	}
}

// 同步确认拒绝 xlsx 导入批次（kind 双向守卫的另一半）。
func TestE2EPmSyncRejectsImportBatch(t *testing.T) {
	gr := newTestRouter(t)
	gr.attachTDoc(newFakeTDoc(syncLedger()))
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"importowner","password":"pw-123456","display_name":"导入负责"}`), &owner)
	// 先建一个 xlsx 导入 pending 批次（无错误行）
	w := gr.do(t, http.MethodPost, "/api/admin/pm/import/preview", pmImportBody(t, pmImportPayload{
		FileName: "台账.xlsx",
		Projects: []map[string]any{{
			"编号": "P2026-601", "名称": "导入批次项目", "所属部门": "研发部", "项目类型": "产品研发",
			"负责人": "导入负责", "优先级": "高", "立项日期": "2026-02-01", "计划开始": "2026-02-10",
			"计划完成": "2026-12-31", "项目状态": "未启动", "进度": 0, "总预算": 0, "风险等级": "无",
		}},
	}))
	var out struct {
		BatchID string `json:"batch_id"`
	}
	pmDecode(t, w, &out)
	if out.BatchID == "" {
		t.Fatalf("import preview 未返回批次: %s", w.Body.String())
	}
	// 同步确认入口应拒绝
	w = gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm", `{"include_details":true}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "导入") {
		t.Fatalf("同步确认应拒导入批次: %d %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 并发保护：预览之后库内被改动的字段不覆盖
// ---------------------------------------------------------------------------

func TestE2EPmSyncStaleFieldGuard(t *testing.T) {
	gr := newTestRouter(t)
	gr.attachTDoc(newFakeTDoc(syncLedger()))
	id1, _ := syncSetup(t, gr, "")

	out, code, body := syncPreview(t, gr)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	// 预览之后有人把进度改成 55（其余字段原样提交，避免全量覆盖）
	var detail pmDetail
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &detail)
	put := fmt.Sprintf(
		`{"name":%q,"dept":%q,"ptype":%q,"owner_admin_id":%d,"priority":%q,"approve_date":%q,`+
			`"plan_start":%q,"plan_end":%q,"actual_end":%q,"status":%q,"stage":%q,`+
			`"progress":55,"budget_cents":%d,"risk_level":%q}`,
		detail.Project.Name, detail.Project.Dept, detail.Project.Ptype, detail.Project.OwnerAdminID,
		detail.Project.Priority, detail.Project.ApproveDate, detail.Project.PlanStart, detail.Project.PlanEnd,
		deref(detail.Project.ActualEnd), string(detail.Project.Status), deref(detail.Project.Stage),
		detail.Project.BudgetCents, detail.Project.RiskLevel)
	if w := gr.do(t, http.MethodPut, fmt.Sprintf("/api/admin/pm/projects/%d", id1), put); w.Code != http.StatusOK {
		t.Fatalf("手动改进度: %d %s", w.Code, w.Body.String())
	}

	w := gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm",
		`{"fields":{"P2026-001":["progress","budget_cents"]},`+
			`"budget_notes":{"P2026-001":"依据"},"include_details":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		StaleFields int `json:"stale_fields"`
	}
	pmDecode(t, w, &res)
	if res.StaleFields != 1 {
		t.Fatalf("应跳过 1 个已变化字段: %+v", res)
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &detail)
	if detail.Project.Progress != 55 {
		t.Fatalf("被并发改过的进度不应被覆盖: %d", detail.Project.Progress)
	}
	if detail.Project.BudgetCents != 120000 {
		t.Fatalf("未变的预算应照常同步: %d", detail.Project.BudgetCents)
	}
}

// ---------------------------------------------------------------------------
// 权限与未配置
// ---------------------------------------------------------------------------

func TestE2EPmSyncPermissionsAndUnconfigured(t *testing.T) {
	// 未配置凭证：status enabled=false，preview 400 而不是 500
	gr := newTestRouter(t)
	w := gr.do(t, http.MethodGet, "/api/admin/pm/sync/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status: %d %s", w.Code, w.Body.String())
	}
	var st struct {
		Enabled bool   `json:"enabled"`
		Mode    string `json:"mode"`
	}
	pmDecode(t, w, &st)
	if st.Enabled || st.Mode != "v3" {
		t.Fatalf("未配置应为 enabled=false mode=v3: %+v", st)
	}
	w = gr.do(t, http.MethodPost, "/api/admin/pm/sync/preview", `{"url":"https://docs.qq.com/sheet/DLEDGER"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "未配置") {
		t.Fatalf("未配置预览应 400 提示未配置: %d %s", w.Code, w.Body.String())
	}

	// 已配置 + 密码鉴权：只读角色预览 403，管理员放行
	gr2 := newTestRouterWithPassword(t, "pw-123")
	gr2.attachTDoc(newFakeTDoc(syncLedger()))
	login := func(username, password string) string {
		w := gr2.do(t, http.MethodPost, "/api/admin/login",
			fmt.Sprintf(`{"username":%q,"password":%q}`, username, password))
		if w.Code != http.StatusOK {
			t.Fatalf("login %s: %d %s", username, w.Code, w.Body.String())
		}
		var out struct {
			Token string `json:"token"`
		}
		pmDecode(t, w, &out)
		return "Bearer " + out.Token
	}
	adminToken := login("", "pw-123")
	syncSetup(t, gr2, adminToken)
	pmDecode(t, gr2.doH(t, http.MethodPost, "/api/admin/admins", adminToken,
		`{"username":"viewer1","password":"pw-123456","pm_role":"viewer"}`), &struct{}{})
	viewerToken := login("viewer1", "pw-123456")

	if w := gr2.doH(t, http.MethodGet, "/api/admin/pm/sync/status", viewerToken, ""); w.Code != http.StatusOK {
		t.Fatalf("viewer 应可看 status: %d %s", w.Code, w.Body.String())
	}
	w = gr2.doH(t, http.MethodPost, "/api/admin/pm/sync/preview", viewerToken,
		`{"url":"https://docs.qq.com/sheet/DLEDGER"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer 预览应 403: %d %s", w.Code, w.Body.String())
	}
	w = gr2.doH(t, http.MethodPost, "/api/admin/pm/sync/preview", adminToken,
		`{"url":"https://docs.qq.com/sheet/DLEDGER"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("管理员预览应 200: %d %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 解码器数字严格化（同步与导入共用）：非数值文本报错而不是 0
// ---------------------------------------------------------------------------

func TestE2EPmDecodeStrictNumbers(t *testing.T) {
	gr := newTestRouter(t)
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"strictowner","password":"pw-123456","display_name":"严格负责"}`), &owner)

	previewErrs := func(body string) []pmImportError {
		w := gr.do(t, http.MethodPost, "/api/admin/pm/import/preview", body)
		if w.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", w.Code, w.Body.String())
		}
		var out struct {
			Errors []pmImportError `json:"errors"`
		}
		pmDecode(t, w, &out)
		return out.Errors
	}
	base := func(progress, budget any) string {
		return pmImportBody(t, pmImportPayload{FileName: "x.xlsx", Projects: []map[string]any{{
			"编号": "P2026-501", "名称": "严格行", "所属部门": "研发部", "项目类型": "产品研发",
			"负责人": "严格负责", "优先级": "高", "立项日期": "2026-02-01", "计划开始": "2026-02-10",
			"计划完成": "2026-12-31", "项目状态": "进行中", "进度": progress, "总预算": budget,
			"风险等级": "低",
		}}})
	}
	if errs := previewErrs(base("待定", 1000)); len(errs) == 0 || !strings.Contains(errs[0].Filed, "进度") {
		t.Fatalf("进度非数值应报错: %+v", errs)
	}
	if errs := previewErrs(base(40, "abc")); len(errs) == 0 || !strings.Contains(errs[0].Filed, "总预算") {
		t.Fatalf("总预算非数值应报错: %+v", errs)
	}
	// 数值字符串（v2 形态）：照常解码
	w := gr.do(t, http.MethodPost, "/api/admin/pm/import/preview", base("40", "1200.5"))
	var out struct {
		Errors  []pmImportError `json:"errors"`
		BatchID string          `json:"batch_id"`
	}
	pmDecode(t, w, &out)
	if len(out.Errors) != 0 {
		t.Fatalf("数值字符串不应报错: %+v", out.Errors)
	}
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+out.BatchID+"/confirm", ""); w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}
	var list struct {
		Items []domain.PmProject `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword=P2026-501", ""), &list)
	if len(list.Items) != 1 || list.Items[0].Progress != 40 || list.Items[0].BudgetCents != 120050 {
		t.Fatalf("数值字符串应解码为 40 / 120050: %+v", list.Items)
	}
	// 费用金额非数值
	var expID struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects",
		pmProjectBody(owner.ID, map[string]any{"name": "费用宿主"})), &expID)
	w = gr.do(t, http.MethodPost, "/api/admin/pm/import/preview", pmImportBody(t, pmImportPayload{
		FileName: "x.xlsx",
		Expenses: []map[string]any{{"项目编号": "P2026-502", "支出日期": "2026-03-01",
			"费用科目": "软硬件采购", "金额": "abc", "支付方式": "转账", "发票状态": "未开票"}},
	}))
	pmDecode(t, w, &out)
	if len(out.Errors) == 0 || !strings.Contains(out.Errors[0].Filed, "金额") {
		t.Fatalf("金额非数值应报错: %+v", out.Errors)
	}
}

// 无编号行：确认时系统取号（NextCode 续当年最大流水；文档里占用的编号不冲突）。
func TestE2EPmSyncAutoCode(t *testing.T) {
	gr := newTestRouter(t)
	grids := syncLedger()
	grids["SP"] = append(grids["SP"], syncProjRow("", "自动取号项目", "研发部", "产品研发", "同步负责",
		"中", "2026-03-01", "2026-03-10", "2026-12-31", "", "未启动", "", "0", "0", "无", "", "", ""))
	gr.attachTDoc(newFakeTDoc(grids))
	syncSetup(t, gr, "")

	out, code, body := syncPreview(t, gr)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	if got := syncCount(out, "create"); got != 2 {
		t.Fatalf("create = %v, want 2（文档行 042 + 无编号行）", got)
	}
	w := gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm",
		`{"include_details":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}
	var list struct {
		Items []domain.PmProject `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword=自动取号项目", ""), &list)
	if len(list.Items) != 1 {
		t.Fatalf("自动取号项目未创建: %+v", list.Items)
	}
	// 042 被文档行占用 → 系统取号应续到 043
	if got := list.Items[0].Code; got != "P2026-043" {
		t.Fatalf("取号 = %q, want P2026-043", got)
	}
}

// 批次历史带 kind 与同步来源摘要（前端历史列表区分上传 / 腾讯文档同步）。
func TestE2EPmSyncBatchListKind(t *testing.T) {
	gr := newTestRouter(t)
	gr.attachTDoc(newFakeTDoc(syncLedger()))
	syncSetup(t, gr, "")

	out, code, body := syncPreview(t, gr)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	var list struct {
		Items []struct {
			BatchID string         `json:"batch_id"`
			Kind    string         `json:"kind"`
			Summary map[string]any `json:"summary"`
		} `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/import/batches", ""), &list)
	if len(list.Items) == 0 || list.Items[0].BatchID != out.BatchID {
		t.Fatalf("批次列表缺少刚预览的批次: %+v", list.Items)
	}
	if list.Items[0].Kind != "tdoc_sync" {
		t.Fatalf("同步批次 kind = %q, want tdoc_sync", list.Items[0].Kind)
	}
	if list.Items[0].Summary["source"] != "tdoc" {
		t.Fatalf("摘要应带来源 tdoc: %+v", list.Items[0].Summary)
	}
}

// 回滚守卫：同步确认之后又被手动改过的字段不恢复（仍等于同步值的才恢复旧值）。
func TestE2EPmSyncRollbackSkipsChangedFields(t *testing.T) {
	gr := newTestRouter(t)
	gr.attachTDoc(newFakeTDoc(syncLedger()))
	id1, _ := syncSetup(t, gr, "")

	out, code, body := syncPreview(t, gr)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	w := gr.do(t, http.MethodPost, "/api/admin/pm/sync/batches/"+out.BatchID+"/confirm",
		`{"fields":{"P2026-001":["progress","budget_cents"]},`+
			`"budget_notes":{"P2026-001":"依据"},"include_details":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}

	// 确认之后手动把进度改成 66（预算不动）
	var detail pmDetail
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &detail)
	put := fmt.Sprintf(
		`{"name":%q,"dept":%q,"ptype":%q,"owner_admin_id":%d,"priority":%q,"approve_date":%q,`+
			`"plan_start":%q,"plan_end":%q,"actual_end":%q,"status":%q,"stage":%q,`+
			`"progress":66,"budget_cents":%d,"risk_level":%q}`,
		detail.Project.Name, detail.Project.Dept, detail.Project.Ptype, detail.Project.OwnerAdminID,
		detail.Project.Priority, detail.Project.ApproveDate, detail.Project.PlanStart, detail.Project.PlanEnd,
		deref(detail.Project.ActualEnd), string(detail.Project.Status), deref(detail.Project.Stage),
		detail.Project.BudgetCents, detail.Project.RiskLevel)
	if w := gr.do(t, http.MethodPut, fmt.Sprintf("/api/admin/pm/projects/%d", id1), put); w.Code != http.StatusOK {
		t.Fatalf("手动改进度: %d %s", w.Code, w.Body.String())
	}

	// 回滚：进度已被再改过 → 不恢复（保持 66）；预算仍等于同步值 → 恢复 100000
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+out.BatchID+"/rollback", ""); w.Code != http.StatusOK {
		t.Fatalf("rollback: %d %s", w.Code, w.Body.String())
	}
	// after 用全新变量：json.Unmarshal 到已有 struct 会复用旧 Changes map（残留上次 decode 的键），必须换新
	var after pmDetail
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d", id1), ""), &after)
	if after.Project.Progress != 66 {
		t.Fatalf("回滚后进度应保持手动值 66: %d", after.Project.Progress)
	}
	if after.Project.BudgetCents != 100000 {
		t.Fatalf("回滚后预算应恢复 100000: %d", after.Project.BudgetCents)
	}
	// 履历：恢复记录只含预算字段
	var projEvent *domain.PmEvent
	for i := range after.Events {
		if strings.Contains(deref(after.Events[i].Note), "回滚，恢复字段") {
			projEvent = &after.Events[i]
			break
		}
	}
	if projEvent == nil {
		t.Fatalf("应有恢复履历: %+v", after.Events)
	}
	if _, hit := projEvent.Changes["progress"]; hit {
		t.Fatalf("进度不应出现在恢复履历里: %+v", projEvent.Changes)
	}
	if _, hit := projEvent.Changes["budget_cents"]; !hit {
		t.Fatalf("预算应在恢复履历里: %+v", projEvent.Changes)
	}
}
