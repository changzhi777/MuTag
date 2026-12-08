package api

// 项目管理模块（0010）进程内 e2e：业务链路（编号 / 校验 / 履历 / 作废 / 派生列）与角色权限矩阵。
// 权限只在后端逐接口校验（前端只做展示层隐藏），因此每条 403 断言对应一处真实的越权写入路径。

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mutag/backend/internal/domain"
)

// pmTestToday 上海时区当天（「缺省落当天」类断言的期望值；时区基准 pmCST 见 pm_perm.go）。
func pmTestToday() string { return time.Now().In(pmCST).Format("2006-01-02") }

// pmWant 断言状态码并返回响应（不符即 Fatal）。
func pmWant(t *testing.T, w *httptest.ResponseRecorder, code int) *httptest.ResponseRecorder {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status = %d, want %d: %s", w.Code, code, w.Body.String())
	}
	return w
}

// pmDecode 解析 200 响应体 JSON（非 200 或解析失败即 Fatal）。
func pmDecode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	pmWant(t, w, http.StatusOK)
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("json: %v body=%s", err, w.Body.String())
	}
}

// pmJSON 履历 {old,new} 的规范化 JSON（map 键有序），用于与手写期望逐字比对。
func pmJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// pmMerge 基准请求体 + 覆盖键（nil 值 = 去掉该键）。
func pmMerge(base, overrides map[string]any) string {
	for k, v := range overrides {
		if v == nil {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	b, _ := json.Marshal(base)
	return string(b)
}

// pmProjectBody 项目请求体：官网改版（预算 26 万元）+ 覆盖键。
func pmProjectBody(ownerID int64, overrides map[string]any) string {
	return pmMerge(map[string]any{
		"name": "官网改版", "dept": "marketing", "ptype": "marketing", "owner_admin_id": ownerID,
		"priority": "high", "approve_date": "2026-01-05", "plan_start": "2026-01-10",
		"plan_end": "2026-06-30", "status": "ongoing", "progress": 10, "stage": "设计",
		"budget_cents": 26000000, "risk_level": "medium", "risks": "供应商交付慢",
		"next_action": "本周出视觉稿",
	}, overrides)
}

// pmMilestoneBody 里程碑请求体：需求确认（2026-02-01 ~ 03-01）+ 覆盖键。
func pmMilestoneBody(overrides map[string]any) string {
	return pmMerge(map[string]any{
		"name": "需求确认", "plan_start": "2026-02-01", "plan_end": "2026-03-01",
		"status": "todo", "responsible": "张三", "deliverable": "需求说明书",
	}, overrides)
}

// pmExpenseBody 费用请求体：服务器采购 1200 元 + 覆盖键。
func pmExpenseBody(overrides map[string]any) string {
	return pmMerge(map[string]any{
		"spent_date": "2026-02-11", "category": "hardware", "amount_cents": 120000,
		"pay_method": "transfer", "invoice_status": "not_invoiced",
		"description": "服务器采购", "vendor": "阿里云", "voucher_no": "FP-001",
	}, overrides)
}

// pmDetail 项目详情响应。
type pmDetail struct {
	Project    domain.PmProject     `json:"project"`
	Milestones []domain.PmMilestone `json:"milestones"`
	Expenses   []domain.PmExpense   `json:"expenses"`
	Events     []domain.PmEvent     `json:"events"`
	Can        map[string]bool      `json:"can"`
}

// pmNewAdmin 建一个带项目角色的账号并登录，返回账号 id 与 Bearer。
func pmNewAdmin(t *testing.T, gr *ginRouter, root, username, role, display string) (int64, string) {
	t.Helper()
	var a struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/admins", root,
		fmt.Sprintf(`{"username":%q,"password":"pw-123456","display_name":%q,"pm_role":%q}`, username, display, role)), &a)
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/login",
		fmt.Sprintf(`{"username":%q,"password":"pw-123456"}`, username)), &login)
	if login.Token == "" {
		t.Fatalf("%s 登录未返回 token", username)
	}
	return a.ID, "Bearer " + login.Token
}

// TestE2EPmProjectChain 业务链路：编号生成 / 字段校验 / 履历逐字段留痕 / 调预算须依据 /
// 验收自动落完成日 / 里程碑与费用只作废 / 累计支出派生 / 列表筛选。
func TestE2EPmProjectChain(t *testing.T) {
	gr := newTestRouter(t) // 免鉴权形态：操作者即项目管理员
	year := time.Now().In(pmCST).Year()
	code1, code2 := fmt.Sprintf("P%d-001", year), fmt.Sprintf("P%d-002", year)

	// 免鉴权形态：/me 回管理员
	var me struct {
		PMRole string `json:"pm_role"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/me", ""), &me)
	if me.PMRole != "admin" {
		t.Fatalf("免鉴权形态 /me 角色 = %q, want admin", me.PMRole)
	}

	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"zhang","password":"pw-123456","display_name":"张三"}`), &owner)

	// 新建：编号 = P+年份+三位流水，从 001 起；响应回 id 与编号
	type createdT struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	var p1, p2 createdT
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, nil)), &p1)
	if p1.ID == 0 || p1.Code != code1 {
		t.Fatalf("新建项目 = %+v, want code %s", p1, code1)
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, map[string]any{
		"name": "内部知识库", "dept": "ops", "ptype": "internal", "budget_cents": 5000000,
	})), &p2)
	if p2.ID == 0 || p2.Code != code2 {
		t.Fatalf("第二个项目 = %+v, want code %s", p2, code2)
	}

	path := fmt.Sprintf("/api/admin/pm/projects/%d", p1.ID)
	get := func() pmDetail {
		var d pmDetail
		pmDecode(t, gr.do(t, http.MethodGet, path, ""), &d)
		return d
	}

	// 详情：带出负责人显示名与派生累计支出；新建留一条 create 履历
	d := get()
	if d.Project.Code != code1 || d.Project.Name != "官网改版" || d.Project.OwnerName != "张三" ||
		d.Project.OwnerAdminID != owner.ID || d.Project.BudgetCents != 26000000 || d.Project.SpentCents != 0 {
		t.Fatalf("详情不符: %+v", d.Project)
	}
	if len(d.Events) != 1 || d.Events[0].Action != "create" || d.Events[0].EntityType != "project" || d.Events[0].Actor == "" {
		t.Fatalf("新建应留一条 create 履历: %+v", d.Events)
	}
	if !d.Can["edit_project"] || !d.Can["edit_expense"] {
		t.Fatalf("管理员的可操作标记: %v", d.Can)
	}

	// 字段校验：非法输入一律 400，且不占编号、不落库
	for name, overrides := range map[string]map[string]any{
		"缺名称":    {"name": ""},
		"完成早于开始": {"plan_end": "2026-01-01"},
		"部门不在字典": {"dept": "nasa"},
		"类型不在字典": {"ptype": "secret"},
		"负责人不存在": {"owner_admin_id": 999999},
		"缺负责人":   {"owner_admin_id": nil},
		"进度越界":   {"progress": 120},
		"状态非法":   {"status": "finished"},
		"风险等级非法": {"risk_level": "extreme"},
		"日期格式非法": {"approve_date": "2026/01/05"},
		"预算为负":   {"budget_cents": -100},
	} {
		w := gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, overrides))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s：应 400，got %d %s", name, w.Code, w.Body.String())
		}
	}

	// 改动只记变化的字段：旧值 → 新值
	var upd struct {
		Changed int `json:"changed"`
	}
	pmDecode(t, gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, map[string]any{"progress": 60, "stage": "开发"})), &upd)
	d = get()
	if upd.Changed != 2 || len(d.Events) != 2 || d.Events[0].Action != "update" {
		t.Fatalf("changed=%d events=%+v", upd.Changed, d.Events)
	}
	if got := pmJSON(d.Events[0].Changes["progress"]); got != `{"new":60,"old":10}` {
		t.Fatalf("progress 履历 = %s", got)
	}
	if got := pmJSON(d.Events[0].Changes["stage"]); got != `{"new":"开发","old":"设计"}` {
		t.Fatalf("stage 履历 = %s", got)
	}
	if _, hit := d.Events[0].Changes["name"]; hit || len(d.Events[0].Changes) != 2 {
		t.Fatalf("未改动的字段不应进履历: %v", d.Events[0].Changes)
	}

	// 调预算必须填调整依据；拒绝时预算不动
	moreBudget := map[string]any{"progress": 60, "stage": "开发", "budget_cents": 30000000}
	pmWant(t, gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, moreBudget)), http.StatusBadRequest)
	if got := get().Project.BudgetCents; got != 26000000 {
		t.Fatalf("被拒的调预算不应落库: %d", got)
	}
	pmDecode(t, gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, map[string]any{
		"progress": 60, "stage": "开发", "budget_cents": 30000000, "budget_note": " 董事会决议 2026-08 ",
	})), &upd)
	d = get()
	if d.Project.BudgetCents != 30000000 || upd.Changed != 1 {
		t.Fatalf("调预算后 budget=%d changed=%d", d.Project.BudgetCents, upd.Changed)
	}
	if d.Events[0].Note == nil || *d.Events[0].Note != "董事会决议 2026-08" {
		t.Fatalf("调预算履历应带调整依据: %+v", d.Events[0])
	}
	if got := pmJSON(d.Events[0].Changes["budget_cents"]); got != `{"new":30000000,"old":26000000}` {
		t.Fatalf("budget_cents 履历 = %s", got)
	}

	// 编号不可改
	gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, map[string]any{
		"progress": 60, "stage": "开发", "budget_cents": 30000000, "code": "HACK-1",
	}))
	if got := get().Project.Code; got != code1 {
		t.Fatalf("编号被改写为 %q", got)
	}

	// 验收：实际完成日缺省落当天；退回进行中则清空
	gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, map[string]any{
		"progress": 100, "stage": "开发", "budget_cents": 30000000, "status": "accepted",
	}))
	d = get()
	if d.Project.Status != "accepted" || d.Project.ActualEnd == nil || *d.Project.ActualEnd != pmTestToday() {
		t.Fatalf("验收后状态/完成日不符: %+v", d.Project)
	}
	gr.do(t, http.MethodPut, path, pmProjectBody(owner.ID, map[string]any{
		"progress": 100, "stage": "开发", "budget_cents": 30000000, "actual_end": "2026-01-01",
	}))
	if d = get(); d.Project.ActualEnd != nil {
		t.Fatalf("进行中的项目不应带实际完成日: %v", *d.Project.ActualEnd)
	}

	// 取消的项目默认不出现在台账；可按状态 / 关键字 / 部门筛选；size=0 不分页
	gr.do(t, http.MethodPut, fmt.Sprintf("/api/admin/pm/projects/%d", p2.ID), pmProjectBody(owner.ID, map[string]any{
		"name": "内部知识库", "dept": "ops", "ptype": "internal", "budget_cents": 5000000, "status": "cancelled",
	}))
	type listT struct {
		Total int                `json:"total"`
		Items []domain.PmProject `json:"items"`
	}
	var list listT
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects", ""), &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].Code != code1 {
		t.Fatalf("默认列表应只有未取消的 %s: total=%d", code1, list.Total)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?show_cancelled=1", ""), &list)
	if list.Total != 2 {
		t.Fatalf("show_cancelled 应 2 条: %d", list.Total)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?status=cancelled", ""), &list)
	if list.Total != 1 || list.Items[0].Code != code2 {
		t.Fatalf("status=cancelled 应只有 %s: %+v", code2, list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword="+url.QueryEscape("改版"), ""), &list)
	if list.Total != 1 || list.Items[0].Code != code1 {
		t.Fatalf("关键字「改版」应命中 %s: %+v", code1, list.Items)
	}
	// 已取消的项目即使命中关键字，默认也不出现；勾选显示已取消后才出现
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword="+url.QueryEscape("知识库"), ""), &list)
	if list.Total != 0 {
		t.Fatalf("已取消的项目不应出现在默认列表: %+v", list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet,
		"/api/admin/pm/projects?keyword="+url.QueryEscape("知识库")+"&show_cancelled=1", ""), &list)
	if list.Total != 1 || list.Items[0].Code != code2 {
		t.Fatalf("显示已取消时关键字「知识库」应命中 %s: %+v", code2, list.Items)
	}
	// 编号搜索不区分大小写（SQLite 的 LIKE 天然不区分，PG 区分——SQL 里显式 UPPER 保证双方言一致）
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword="+strings.ToLower(code1), ""), &list)
	if list.Total != 1 || list.Items[0].Code != code1 {
		t.Fatalf("小写编号 %s 应命中 %s: %+v", strings.ToLower(code1), code1, list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?dept=marketing", ""), &list)
	if list.Total != 1 || list.Items[0].Code != code1 {
		t.Fatalf("dept=marketing 应命中 %s: %+v", code1, list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?show_cancelled=1&size=1&page=2", ""), &list)
	if list.Total != 2 || len(list.Items) != 1 || list.Items[0].Code != code1 {
		t.Fatalf("分页第 2 页应是 %s: total=%d items=%+v", code1, list.Total, list.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?show_cancelled=1&size=0", ""), &list)
	if len(list.Items) != 2 {
		t.Fatalf("size=0 应不分页回 2 条: %d", len(list.Items))
	}

	// 查无此项目
	pmWant(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects/999999", ""), http.StatusNotFound)

	// ---------------------------------------------------------------------
	// 里程碑
	// ---------------------------------------------------------------------
	msPath := path + "/milestones"
	for name, body := range map[string]string{
		"缺名称":    `{"name":"","plan_start":"2026-02-01","plan_end":"2026-03-01","status":"todo"}`,
		"完成早于开始": `{"name":"需求确认","plan_start":"2026-03-01","plan_end":"2026-02-01","status":"todo"}`,
		"状态非法":   `{"name":"需求确认","plan_start":"2026-02-01","plan_end":"2026-03-01","status":"finished"}`,
		"进度越界":   `{"name":"需求确认","plan_start":"2026-02-01","plan_end":"2026-03-01","status":"todo","progress":101}`,
		"日期格式非法": `{"name":"需求确认","plan_start":"2026/02/01","plan_end":"2026-03-01","status":"todo"}`,
	} {
		if w := gr.do(t, http.MethodPost, msPath, body); w.Code != http.StatusBadRequest {
			t.Errorf("里程碑%s：应 400，got %d %s", name, w.Code, w.Body.String())
		}
	}
	var ms createdT
	pmDecode(t, gr.do(t, http.MethodPost, msPath, pmMilestoneBody(nil)), &ms)
	type msListT struct {
		Items []domain.PmMilestone `json:"items"`
	}
	var msList msListT
	pmDecode(t, gr.do(t, http.MethodGet, msPath, ""), &msList)
	if len(msList.Items) != 1 || msList.Items[0].Name != "需求确认" ||
		msList.Items[0].Responsible == nil || *msList.Items[0].Responsible != "张三" || msList.Items[0].Status != "todo" {
		t.Fatalf("里程碑列表不符: %+v", msList.Items)
	}

	// 标记完成：实际完成日缺省落当天；履历记到所属项目
	msIDPath := fmt.Sprintf("/api/admin/pm/milestones/%d", ms.ID)
	gr.do(t, http.MethodPut, msIDPath, pmMilestoneBody(map[string]any{"status": "done", "progress": 100}))
	pmDecode(t, gr.do(t, http.MethodGet, msPath, ""), &msList)
	if msList.Items[0].Status != "done" || msList.Items[0].ActualEnd == nil || *msList.Items[0].ActualEnd != pmTestToday() {
		t.Fatalf("完成后状态/完成日不符: %+v", msList.Items[0])
	}
	d = get()
	if d.Events[0].EntityType != "milestone" || d.Events[0].EntityID != ms.ID {
		t.Fatalf("里程碑改动应记入项目履历: %+v", d.Events[0])
	}
	if got := pmJSON(d.Events[0].Changes["status"]); got != `{"new":"done","old":"todo"}` {
		t.Fatalf("里程碑 status 履历 = %s", got)
	}

	// 作废而非删除：列表不再返回，重复作废 / 改已作废记录 → 400
	gr.do(t, http.MethodDelete, msIDPath, "")
	pmDecode(t, gr.do(t, http.MethodGet, msPath, ""), &msList)
	if len(msList.Items) != 0 {
		t.Fatalf("作废后不应再返回里程碑: %+v", msList.Items)
	}
	if d = get(); d.Events[0].Action != "void" || d.Events[0].EntityType != "milestone" {
		t.Fatalf("作废应留 void 履历: %+v", d.Events[0])
	}
	pmWant(t, gr.do(t, http.MethodDelete, msIDPath, ""), http.StatusBadRequest)
	pmWant(t, gr.do(t, http.MethodPut, msIDPath, pmMilestoneBody(nil)), http.StatusBadRequest)

	// ---------------------------------------------------------------------
	// 费用
	// ---------------------------------------------------------------------
	exPath := path + "/expenses"
	for name, body := range map[string]string{
		"金额为零":   `{"spent_date":"2026-02-10","category":"hardware","amount_cents":0,"pay_method":"transfer","invoice_status":"not_invoiced"}`,
		"金额为负":   `{"spent_date":"2026-02-10","category":"hardware","amount_cents":-500,"pay_method":"transfer","invoice_status":"not_invoiced"}`,
		"科目不在字典": `{"spent_date":"2026-02-10","category":"bribe","amount_cents":100,"pay_method":"transfer","invoice_status":"not_invoiced"}`,
		"支付方式非法": `{"spent_date":"2026-02-10","category":"hardware","amount_cents":100,"pay_method":"crypto","invoice_status":"not_invoiced"}`,
		"发票状态非法": `{"spent_date":"2026-02-10","category":"hardware","amount_cents":100,"pay_method":"transfer","invoice_status":"maybe"}`,
		"日期格式非法": `{"spent_date":"2026/02/10","category":"hardware","amount_cents":100,"pay_method":"transfer","invoice_status":"not_invoiced"}`,
	} {
		if w := gr.do(t, http.MethodPost, exPath, body); w.Code != http.StatusBadRequest {
			t.Errorf("费用%s：应 400，got %d %s", name, w.Code, w.Body.String())
		}
	}

	var e1, e2 createdT
	pmDecode(t, gr.do(t, http.MethodPost, exPath, pmExpenseBody(nil)), &e1) // 1200 元
	outsource := map[string]any{
		"spent_date": "2026-03-12", "category": "outsourcing", "amount_cents": 30000,
		"description": "外包开发", "vendor": "某某科技", "voucher_no": "FP-002",
	}
	pmDecode(t, gr.do(t, http.MethodPost, exPath, pmExpenseBody(outsource)), &e2) // 300 元

	// 累计支出 = 未作废费用合计
	if got := get().Project.SpentCents; got != 150000 {
		t.Fatalf("累计支出 = %d, want 150000", got)
	}
	e2Path := fmt.Sprintf("/api/admin/pm/expenses/%d", e2.ID)
	outsource["amount_cents"] = 45000
	gr.do(t, http.MethodPut, e2Path, pmExpenseBody(outsource))
	d = get()
	if d.Project.SpentCents != 165000 || d.Events[0].EntityType != "expense" || d.Events[0].EntityID != e2.ID {
		t.Fatalf("改金额后 spent=%d event=%+v", d.Project.SpentCents, d.Events[0])
	}
	if got := pmJSON(d.Events[0].Changes["amount_cents"]); got != `{"new":45000,"old":30000}` {
		t.Fatalf("amount_cents 履历 = %s", got)
	}

	// 作废的费用不再计入
	e1Path := fmt.Sprintf("/api/admin/pm/expenses/%d", e1.ID)
	gr.do(t, http.MethodDelete, e1Path, "")
	if got := get().Project.SpentCents; got != 45000 {
		t.Fatalf("作废后累计支出 = %d, want 45000", got)
	}
	type exListT struct {
		Items      []domain.PmExpense `json:"items"`
		TotalCents int64              `json:"total_cents"`
	}
	var exList exListT
	pmDecode(t, gr.do(t, http.MethodGet, exPath, ""), &exList)
	if len(exList.Items) != 1 || exList.Items[0].ID != e2.ID || exList.TotalCents != 45000 {
		t.Fatalf("项目费用列表不符: %+v", exList)
	}
	pmWant(t, gr.do(t, http.MethodDelete, e1Path, ""), http.StatusBadRequest)
	pmWant(t, gr.do(t, http.MethodPut, e1Path, pmExpenseBody(nil)), http.StatusBadRequest)

	// 全公司费用台账：带项目编号与名称，可按项目 / 科目 / 日期区间 / 关键字筛选
	var all struct {
		Total int                `json:"total"`
		Items []domain.PmExpense `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/expenses", ""), &all)
	if all.Total != 1 || all.Items[0].ProjectCode != code1 || all.Items[0].ProjectName != "官网改版" {
		t.Fatalf("费用台账不符: total=%d %+v", all.Total, all.Items)
	}
	for query, want := range map[string]int{
		"?project_id=" + fmt.Sprint(p2.ID):                       0,
		"?category=hardware":                                     0,
		"?category=outsourcing&from=2026-03-01&to=2026-03-31":    1,
		"?category=outsourcing&from=2026-04-01":                  0,
		"?keyword=" + url.QueryEscape("阿里云"):                     0,
		"?keyword=" + url.QueryEscape("科技"):                      1,
		"?project_id=" + fmt.Sprint(p1.ID) + "&keyword=" + code1: 1,
		"?invoice_status=not_needed":                             0,
		"?invoice_status=not_invoiced":                           1,
	} {
		pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/expenses"+query, ""), &all)
		if all.Total != want {
			t.Errorf("费用台账 %s：total = %d, want %d", query, all.Total, want)
		}
	}

	// ---------------------------------------------------------------------
	// 履历
	// ---------------------------------------------------------------------
	var ev struct {
		Items []domain.PmEvent `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, path+"/events", ""), &ev)
	if len(ev.Items) < 6 {
		t.Fatalf("履历条数 = %d", len(ev.Items))
	}
	for i := 1; i < len(ev.Items); i++ {
		if ev.Items[i].ID >= ev.Items[i-1].ID {
			t.Fatalf("履历应新→旧: %v", ev.Items)
		}
	}
	pmDecode(t, gr.do(t, http.MethodGet, path+"/events?limit=2", ""), &ev)
	if len(ev.Items) != 2 {
		t.Fatalf("limit=2 应回 2 条: %d", len(ev.Items))
	}
}

// TestE2EPmRoles 角色权限矩阵：管理员全权；负责人只改自己负责的项目及其里程碑、费用；
// 财务管全部费用；只读不可写。全公司可见。账号管理仅项目管理员（否则可自建管理员提权）。
func TestE2EPmRoles(t *testing.T) {
	gr := newTestRouterWithPassword(t, "root-pass")
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/login", `{"username":"","password":"root-pass"}`), &login)
	root := "Bearer " + login.Token // 单密码管理员
	year := time.Now().In(pmCST).Year()

	ownerAID, ownerA := pmNewAdmin(t, gr, root, "ownera", "owner", "甲")
	ownerBID, ownerB := pmNewAdmin(t, gr, root, "ownerb", "owner", "乙")
	financeID, finance := pmNewAdmin(t, gr, root, "fin", "finance", "财务")
	viewerID, viewer := pmNewAdmin(t, gr, root, "viewer", "viewer", "访客")
	_, admin := pmNewAdmin(t, gr, root, "boss", "admin", "老板")

	// 未登录 401；/me 回各账号的项目角色与显示名（前端据此渲染可操作项）
	pmWant(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects", ""), http.StatusUnauthorized)
	var me struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		PMRole      string `json:"pm_role"`
	}
	for tok, want := range map[string][3]string{
		ownerA: {"ownera", "owner", "甲"}, ownerB: {"ownerb", "owner", "乙"}, finance: {"fin", "finance", "财务"},
		viewer: {"viewer", "viewer", "访客"}, admin: {"boss", "admin", "老板"}, root: {"", "admin", "admin"},
	} {
		pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/me", tok, ""), &me)
		if me.Username != want[0] || me.PMRole != want[1] || me.DisplayName != want[2] {
			t.Errorf("/me = %q/%q/%q, want %v", me.Username, me.PMRole, me.DisplayName, want)
		}
	}

	// 只有项目管理员能新建项目；被拒不占编号
	for _, tok := range []string{ownerA, ownerB, finance, viewer} {
		pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", tok, pmProjectBody(ownerAID, nil)), http.StatusForbidden)
	}
	type createdT struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	var p, q createdT
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", root, pmProjectBody(ownerAID, nil)), &p)
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", admin,
		pmProjectBody(ownerBID, map[string]any{"name": "乙的项目"})), &q)
	if p.Code != fmt.Sprintf("P%d-001", year) || q.Code != fmt.Sprintf("P%d-002", year) {
		t.Fatalf("编号 = %s / %s", p.Code, q.Code)
	}
	// 非法角色建号 / 改角色 → 400
	pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/admins", root,
		`{"username":"bad","password":"pw-123456","pm_role":"boss"}`), http.StatusBadRequest)
	pmWant(t, gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/admins/%d", viewerID), root, `{"pm_role":"nope"}`), http.StatusBadRequest)

	path := fmt.Sprintf("/api/admin/pm/projects/%d", p.ID)
	// 全公司可见；可操作标记按角色给
	for tok, want := range map[string][2]bool{
		ownerA: {true, true}, ownerB: {false, false}, finance: {false, true}, viewer: {false, false},
	} {
		var d pmDetail
		pmDecode(t, gr.doH(t, http.MethodGet, path, tok, ""), &d)
		if d.Can["edit_project"] != want[0] || d.Can["edit_expense"] != want[1] {
			t.Errorf("%s 的可操作标记 = %v, want %v", tok, d.Can, want)
		}
	}

	// /me 带 id（前端按 owner_admin_id 判定「只改自己负责的项目」）
	var meID struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/me", ownerA, ""), &meID)
	if meID.ID != ownerAID {
		t.Fatalf("/me id = %d, want %d", meID.ID, ownerAID)
	}

	// 项目信息：负责人只改自己负责的；预算与负责人仅管理员可改
	edited := pmProjectBody(ownerAID, map[string]any{"progress": 50})
	pmDecode(t, gr.doH(t, http.MethodPut, path, ownerA, edited), &me)
	for _, tok := range []string{ownerB, finance, viewer} {
		pmWant(t, gr.doH(t, http.MethodPut, path, tok, edited), http.StatusForbidden)
	}
	pmWant(t, gr.doH(t, http.MethodPut, path, ownerA, pmProjectBody(ownerAID, map[string]any{
		"progress": 50, "budget_cents": 26000001})), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodPut, path, ownerA, pmProjectBody(ownerBID, map[string]any{"progress": 50})), http.StatusForbidden)
	// 管理员调预算同样要依据
	pmWant(t, gr.doH(t, http.MethodPut, path, admin, pmProjectBody(ownerAID, map[string]any{
		"progress": 50, "budget_cents": 30000000})), http.StatusBadRequest)
	// 以上越权 / 被拒的写入都不落库
	var d pmDetail
	pmDecode(t, gr.doH(t, http.MethodGet, path, viewer, ""), &d)
	if d.Project.Progress != 50 || d.Project.BudgetCents != 26000000 || d.Project.OwnerAdminID != ownerAID {
		t.Fatalf("被拒的写入落库了: %+v", d.Project)
	}
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/projects/999999", admin, edited), http.StatusNotFound)

	// 里程碑：跟随项目的编辑权（财务不管里程碑）
	msPath := path + "/milestones"
	for _, tok := range []string{viewer, ownerB, finance} {
		pmWant(t, gr.doH(t, http.MethodPost, msPath, tok, pmMilestoneBody(nil)), http.StatusForbidden)
	}
	var ms createdT
	pmDecode(t, gr.doH(t, http.MethodPost, msPath, ownerA, pmMilestoneBody(nil)), &ms)
	msIDPath := fmt.Sprintf("/api/admin/pm/milestones/%d", ms.ID)
	pmWant(t, gr.doH(t, http.MethodPut, msIDPath, ownerB, pmMilestoneBody(map[string]any{"status": "doing"})), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodDelete, msIDPath, viewer, ""), http.StatusForbidden)
	pmDecode(t, gr.doH(t, http.MethodPut, msIDPath, admin, pmMilestoneBody(map[string]any{"status": "doing"})), &me)
	pmWant(t, gr.doH(t, http.MethodDelete, msIDPath, ownerB, ""), http.StatusForbidden)

	// 费用：负责人管本项目的费用，财务管全部费用
	exPath := path + "/expenses"
	for _, tok := range []string{viewer, ownerB} {
		pmWant(t, gr.doH(t, http.MethodPost, exPath, tok, pmExpenseBody(nil)), http.StatusForbidden)
	}
	var ea, ef createdT
	pmDecode(t, gr.doH(t, http.MethodPost, exPath, ownerA, pmExpenseBody(nil)), &ea)
	finBody := pmExpenseBody(map[string]any{"amount_cents": 70000, "description": "财务代录"})
	pmDecode(t, gr.doH(t, http.MethodPost, exPath, finance, finBody), &ef)
	efPath := fmt.Sprintf("/api/admin/pm/expenses/%d", ef.ID)
	for _, tok := range []string{ownerB, viewer} {
		pmWant(t, gr.doH(t, http.MethodPut, efPath, tok, finBody), http.StatusForbidden)
	}
	pmDecode(t, gr.doH(t, http.MethodPut, efPath, ownerA,
		pmExpenseBody(map[string]any{"amount_cents": 80000, "description": "财务代录"})), &me)
	pmWant(t, gr.doH(t, http.MethodDelete, fmt.Sprintf("/api/admin/pm/expenses/%d", ea.ID), ownerB, ""), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodDelete, fmt.Sprintf("/api/admin/pm/expenses/%d", ea.ID), viewer, ""), http.StatusForbidden)
	pmDecode(t, gr.doH(t, http.MethodDelete, efPath, finance, ""), &me)
	pmDecode(t, gr.doH(t, http.MethodGet, path, viewer, ""), &d)
	if d.Project.SpentCents != 120000 {
		t.Fatalf("财务作废后累计支出 = %d, want 120000", d.Project.SpentCents)
	}

	// 字典：只有项目管理员能维护；停用项对新数据不可选、存量不受影响；只填显示名也能新增
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/dept", viewer, `{"items":[]}`), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/dept", ownerA, `{"items":[]}`), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/nope", admin, `{"items":[]}`), http.StatusBadRequest)
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/dept", admin,
		`{"items":[{"value":"rd","label":"研发部"},{"value":"rd","label":"研发部"}]}`), http.StatusBadRequest)
	pmWant(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/dept", admin,
		`{"items":[{"value":"rd","label":""}]}`), http.StatusBadRequest)
	pmDecode(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/dept", admin, `{"items":[
		{"value":"rd","label":"研发部","sort":1},{"value":"marketing","label":"市场部","sort":2,"active":0},
		{"value":"sales","label":"销售部","sort":3},{"value":"ops","label":"运营部","sort":4},
		{"value":"finance","label":"财务部","sort":5},{"value":"admin","label":"行政部","sort":6},
		{"value":"other","label":"其他","sort":7},{"label":"战略部","sort":8}]}`), &me)

	var dicts map[string][]domain.PmDict
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/dicts", viewer, ""), &dicts)
	if len(dicts["dept"]) != 7 || len(dicts["ptype"]) != 6 || len(dicts["expense_category"]) != 7 || len(dicts["pay_method"]) != 4 {
		t.Fatalf("启用项数量不符: %d/%d/%d/%d", len(dicts["dept"]), len(dicts["ptype"]), len(dicts["expense_category"]), len(dicts["pay_method"]))
	}
	var strategy string
	for _, it := range dicts["dept"] {
		if it.Value == "marketing" {
			t.Fatalf("停用项不应出现在默认字典: %+v", it)
		}
		if it.Label == "战略部" {
			strategy = it.Value
		}
	}
	if strategy == "" {
		t.Fatal("只填显示名的新项应自动生成取值")
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/dicts?all=1", viewer, ""), &dicts)
	if len(dicts["dept"]) != 8 || dicts["dept"][1].Value != "marketing" || dicts["dept"][1].Active != 0 {
		t.Fatalf("all=1 应含停用项: %+v", dicts["dept"])
	}
	pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", root,
		pmProjectBody(ownerAID, map[string]any{"dept": "marketing"})), http.StatusBadRequest)
	var r createdT
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", root,
		pmProjectBody(ownerBID, map[string]any{"dept": strategy, "name": "战略项目"})), &r)
	if r.Code != fmt.Sprintf("P%d-003", year) {
		t.Fatalf("编号 = %s", r.Code)
	}
	// 费用科目同理：停用「软硬件采购」后，存量费用照常改金额，新费用不可再选
	pmDecode(t, gr.doH(t, http.MethodPut, "/api/admin/pm/dicts/expense_category", admin, `{"items":[
		{"value":"labor","label":"人力成本"},{"value":"hardware","label":"软硬件采购","active":0},
		{"value":"outsourcing","label":"外包服务"},{"value":"marketing","label":"市场推广"},
		{"value":"travel","label":"差旅"},{"value":"venue","label":"场地"},{"value":"other","label":"其他"}]}`), &me)
	pmWant(t, gr.doH(t, http.MethodPost, exPath, admin, pmExpenseBody(nil)), http.StatusBadRequest)
	pmDecode(t, gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/pm/expenses/%d", ea.ID), admin,
		pmExpenseBody(map[string]any{"amount_cents": 130000})), &me)
	// 存量项目仍带着已停用的部门：可读，且不改部门的编辑照常保存
	pmDecode(t, gr.doH(t, http.MethodGet, path, viewer, ""), &d)
	if d.Project.Dept != "marketing" {
		t.Fatalf("存量项目的部门被改写: %q", d.Project.Dept)
	}
	pmDecode(t, gr.doH(t, http.MethodPut, path, ownerA, pmProjectBody(ownerAID, map[string]any{"progress": 60})), &me)

	// 账号管理仅项目管理员：否则可自建管理员账号或给自己提权
	pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/admins", ownerA, `{"username":"kid","password":"pw-123456"}`), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/admins/%d", ownerAID), ownerA, `{"pm_role":"admin"}`), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodDelete, fmt.Sprintf("/api/admin/admins/%d", viewerID), viewer, ""), http.StatusForbidden)

	// 角色改动即时生效（每次请求读库）；账号列表带角色
	pmDecode(t, gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/admins/%d", financeID), admin, `{"pm_role":"viewer"}`), &me)
	pmWant(t, gr.doH(t, http.MethodPost, exPath, finance, pmExpenseBody(nil)), http.StatusForbidden)
	pmDecode(t, gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/admins/%d", financeID), admin, `{"pm_role":"finance"}`), &me)
	pmDecode(t, gr.doH(t, http.MethodPost, exPath, finance,
		pmExpenseBody(map[string]any{"category": "outsourcing"})), &me)
	var accounts struct {
		Items []struct {
			Username string `json:"username"`
			PMRole   string `json:"pm_role"`
		} `json:"items"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/admins", ownerA, ""), &accounts)
	roles := map[string]string{}
	for _, a := range accounts.Items {
		roles[a.Username] = a.PMRole
	}
	if roles["ownera"] != "owner" || roles["fin"] != "finance" || roles["boss"] != "admin" {
		t.Fatalf("账号列表角色不符: %v", roles)
	}

	// 仍是项目负责人时不允许删号；转移负责人后可删，且 token 立即失效
	ownerPath := fmt.Sprintf("/api/admin/admins/%d", ownerAID)
	pmWant(t, gr.doH(t, http.MethodDelete, ownerPath, admin, ""), http.StatusBadRequest)
	pmDecode(t, gr.doH(t, http.MethodPut, path, admin, pmProjectBody(ownerBID, map[string]any{"progress": 60})), &me)
	pmDecode(t, gr.doH(t, http.MethodDelete, ownerPath, admin, ""), &me)
	pmWant(t, gr.doH(t, http.MethodGet, path, ownerA, ""), http.StatusUnauthorized)
}

// TestE2EAdminsRoleDefaults 不带角色建的账号默认是项目管理员（存量账号升级后权限不缩水）；
// 没填显示名的账号也能正常出现在账号列表里。
func TestE2EAdminsRoleDefaults(t *testing.T) {
	gr := newTestRouterWithPassword(t, "root-pass")
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/login", `{"username":"","password":"root-pass"}`), &login)
	root := "Bearer " + login.Token
	var created struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/admins", root, `{"username":"plain","password":"pw-123456"}`), &created)
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/admins", root,
		`{"username":"staff","password":"pw-123456","display_name":"同事","pm_role":"viewer"}`), &created)
	// 经仓储直接建号、不带显示名（ADMIN_SEED 不带显示名时的形态）：显示名落 NULL
	if _, err := gr.deps.Store.Admins().Create(testCtx(), &domain.Admin{Username: "nodisplay", PasswordHash: "x"}); err != nil {
		t.Fatalf("建无显示名账号: %v", err)
	}

	var list struct {
		Items []struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			PMRole      string `json:"pm_role"`
		} `json:"items"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/admins", root, ""), &list)
	roles := map[string]string{}
	for _, a := range list.Items {
		roles[a.Username] = a.PMRole
	}
	if roles["plain"] != "admin" || roles["staff"] != "viewer" || roles["nodisplay"] != "admin" {
		t.Fatalf("账号角色不符（缺省应为 admin）: %v", roles)
	}
}

// pmTestNow 上海时区当前时间（快照期 / 预警日期锚点）。
func pmTestNow() time.Time { return time.Now().In(pmCST) }

// pmDashKpis / pmDashShape 看板响应形状。
type pmDashKpis struct {
	Total          int      `json:"total"`
	Ongoing        int      `json:"ongoing"`
	Accepted       int      `json:"accepted"`
	AvgProgress    float64  `json:"avg_progress"`
	BudgetCents    int64    `json:"budget_cents"`
	SpentCents     int64    `json:"spent_cents"`
	ExecRate       *float64 `json:"exec_rate"`
	OverspendCount int      `json:"overspend_count"`
}

type pmDashStatusRow struct {
	Status      string `json:"status"`
	Label       string `json:"label"`
	Count       int    `json:"count"`
	BudgetCents int64  `json:"budget_cents"`
	SpentCents  int64  `json:"spent_cents"`
}

type pmDashDeptRow struct {
	Dept           string   `json:"dept"`
	Label          string   `json:"label"`
	Count          int      `json:"count"`
	BudgetCents    int64    `json:"budget_cents"`
	SpentCents     int64    `json:"spent_cents"`
	ExecRate       *float64 `json:"exec_rate"`
	OverspendCount int      `json:"overspend_count"`
}

type pmDashTrendRow struct {
	Month      string `json:"month"`
	SpentCents int64  `json:"spent_cents"`
}

type pmDashResp struct {
	AsOf     string            `json:"as_of"`
	Kpis     pmDashKpis        `json:"kpis"`
	ByStatus []pmDashStatusRow `json:"by_status"`
	ByDept   []pmDashDeptRow   `json:"by_dept"`
	Trend    []pmDashTrendRow  `json:"trend"`
	Alerts   struct {
		Red    int `json:"red"`
		Yellow int `json:"yellow"`
	} `json:"alerts"`
}

type pmAlertItem struct {
	Level           string `json:"level"`
	Type            string `json:"type"`
	ProjectID       int64  `json:"project_id"`
	ProjectCode     string `json:"project_code"`
	ProjectName     string `json:"project_name"`
	Message         string `json:"message"`
	MilestoneID     int64  `json:"milestone_id"`
	MilestoneName   string `json:"milestone_name"`
	DelayDays       int    `json:"delay_days"`
	UninvoicedCount int    `json:"uninvoiced_count"`
	UninvoicedCents int64  `json:"uninvoiced_cents"`
}

type pmAlertsResp struct {
	AsOf   string        `json:"as_of"`
	Items  []pmAlertItem `json:"items"`
	Red    int           `json:"red"`
	Yellow int           `json:"yellow"`
}

// TestE2EPmDashboardKpis 模板看板对拍：5 个项目的预算 / 支出 / 进度按台账模板示例逐项推导，
// 8 项 KPI、状态分布、部门汇总、月度支出趋势、预警计数与模板数字一致；上月快照懒生成。
func TestE2EPmDashboardKpis(t *testing.T) {
	gr := newTestRouter(t)
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"pmowner","password":"pw-123456","display_name":"负责人"}`), &owner)

	// 与模板示例对齐：预算单位「分」。手工推导 ——
	// 总预算 227,000,000 分(227 万)、支出 123,030,000 分(123.03 万)、进度和 352 → 平均 70.4、
	// 进行中 3 / 已验收 1 / 超支 1（市场部 27,000,000 > 26,000,000）；设备采购 plan_end 2026-11-20
	// 在 as_of=2026-12-07 逾期 17 天。
	fixtures := []struct {
		name string
		ovs  map[string]any // pmProjectBody 的覆盖集（owner 由使用处填）
		exps []struct {
			date  string
			cents int64
		}
	}{
		{"核心系统研发", map[string]any{"name": "核心系统研发", "dept": "rd", "ptype": "rd",
			"approve_date": "2025-12-20", "plan_start": "2026-01-01", "plan_end": "2027-03-31",
			"progress": 90, "budget_cents": 90000000, "risk_level": "low", "stage": "开发"},
			[]struct {
				date  string
				cents int64
			}{{"2026-06-10", 30000000}, {"2026-09-15", 20000000}}},
		{"数据平台建设", map[string]any{"name": "数据平台建设", "dept": "rd", "ptype": "rd",
			"approve_date": "2025-12-20", "plan_start": "2026-02-01", "plan_end": "2026-10-31",
			"progress": 100, "budget_cents": 78000000, "risk_level": "none", "status": "accepted"},
			[]struct {
				date  string
				cents int64
			}{{"2026-07-01", 31000000}}},
		{"品牌推广活动", map[string]any{"name": "品牌推广活动", "dept": "marketing", "ptype": "marketing",
			"approve_date": "2026-02-10", "plan_start": "2026-03-01", "plan_end": "2026-12-31",
			"progress": 85, "budget_cents": 26000000, "risk_level": "low"},
			[]struct {
				date  string
				cents int64
			}{{"2026-08-20", 27000000}}},
		{"财务系统升级", map[string]any{"name": "财务系统升级", "dept": "finance", "ptype": "internal",
			"approve_date": "2026-03-15", "plan_start": "2026-04-01", "plan_end": "2027-01-31",
			"progress": 45, "budget_cents": 18000000, "risk_level": "low"},
			[]struct {
				date  string
				cents int64
			}{{"2026-10-05", 8150000}}},
		{"设备采购", map[string]any{"name": "设备采购", "dept": "admin", "ptype": "procurement",
			"approve_date": "2026-04-20", "plan_start": "2026-05-01", "plan_end": "2026-11-20",
			"progress": 32, "budget_cents": 15000000, "risk_level": "none", "status": "not_started"},
			[]struct {
				date  string
				cents int64
			}{{"2026-11-20", 6880000}}},
	}
	ids := map[string]int64{}
	for _, f := range fixtures {
		var c struct {
			ID int64 `json:"id"`
		}
		pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, f.ovs)), &c)
		ids[f.name] = c.ID
		for _, e := range f.exps {
			pmWant(t, gr.do(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/expenses", c.ID),
				pmExpenseBody(map[string]any{
					"spent_date": e.date, "amount_cents": e.cents, "invoice_status": "not_needed",
				})), http.StatusOK)
		}
	}

	// 已作废的里程碑不进预警（作废纪律的看板面）：先建后废，若误入聚合则逾期红会多出一条
	var ms struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", ids["核心系统研发"]),
		pmMilestoneBody(map[string]any{"name": "需求确认", "plan_start": "2026-02-01", "plan_end": "2026-03-01", "status": "todo"})), &ms)
	pmWant(t, gr.do(t, http.MethodDelete, fmt.Sprintf("/api/admin/pm/milestones/%d", ms.ID), ""), http.StatusOK)

	// 看板：定 as_of=2026-12-07（模板示例的口径基准）
	var dash pmDashResp
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/dashboard?as_of=2026-12-07", ""), &dash)
	if dash.AsOf != "2026-12-07" {
		t.Fatalf("as_of = %q", dash.AsOf)
	}
	k := dash.Kpis
	if k.Total != 5 || k.Ongoing != 3 || k.Accepted != 1 {
		t.Fatalf("KPI 计数 = %+v", k)
	}
	if k.AvgProgress != 70.4 {
		t.Fatalf("平均进度 = %v, want 70.4（模板 0.704）", k.AvgProgress)
	}
	if k.BudgetCents != 227000000 || k.SpentCents != 123030000 {
		t.Fatalf("预算/支出 = %d/%d", k.BudgetCents, k.SpentCents)
	}
	if k.ExecRate == nil || math.Abs(*k.ExecRate-123030000.0/227000000.0) > 1e-12 ||
		math.Round(*k.ExecRate*1e5)/1e5 != 0.54198 {
		t.Fatalf("执行率 = %v, want 模板 0.54198", k.ExecRate)
	}
	if k.OverspendCount != 1 {
		t.Fatalf("超支数 = %d", k.OverspendCount)
	}

	// 状态分布：固定五行，支出归到对应状态
	wantStatus := map[string][2]int64{ // status → {预算, 支出}
		"not_started": {15000000, 6880000}, "ongoing": {134000000, 85150000},
		"paused": {0, 0}, "accepted": {78000000, 31000000}, "cancelled": {0, 0},
	}
	if len(dash.ByStatus) != 5 {
		t.Fatalf("状态分布行数 = %d", len(dash.ByStatus))
	}
	for _, row := range dash.ByStatus {
		want := wantStatus[row.Status]
		if row.BudgetCents != want[0] || row.SpentCents != want[1] {
			t.Errorf("状态 %s = %d/%d, want %v", row.Status, row.BudgetCents, row.SpentCents, want)
		}
		if row.Status == "ongoing" && row.Count != 3 || row.Status == "accepted" && row.Count != 1 ||
			row.Status == "not_started" && row.Count != 1 {
			t.Errorf("状态 %s 计数 = %d", row.Status, row.Count)
		}
	}

	// 部门汇总：与模板部门表逐项一致（研发 2/168 万/81 万 · 市场 1/26 万/27 万超支 · 财务 1/18 万/8.15 万 · 行政 1/15 万/6.88 万）
	wantDept := map[string][5]any{ // dept → {count, budget, spent, round5(rate), overspend}
		"rd":        {2, int64(168000000), int64(81000000), 0.48214, 0},
		"marketing": {1, int64(26000000), int64(27000000), 1.03846, 1},
		"finance":   {1, int64(18000000), int64(8150000), 0.45278, 0},
		"admin":     {1, int64(15000000), int64(6880000), 0.45867, 0},
	}
	seen := map[string]bool{}
	for _, row := range dash.ByDept {
		want, ok := wantDept[row.Dept]
		if !ok {
			// 启用字典里的其他部门：零项目零行（行必须出现但全为零）
			if row.Count != 0 || row.BudgetCents != 0 || row.SpentCents != 0 || row.OverspendCount != 0 || row.ExecRate != nil {
				t.Errorf("无项目部门 %s 应为全零行: %+v", row.Dept, row)
			}
			continue
		}
		seen[row.Dept] = true
		if row.Count != want[0] || row.BudgetCents != want[1] || row.SpentCents != want[2] ||
			row.OverspendCount != want[4] {
			t.Errorf("部门 %s = %d/%d/%d/%d, want %v", row.Dept, row.Count, row.BudgetCents, row.SpentCents, row.OverspendCount, want)
		}
		if row.ExecRate == nil || math.Round(*row.ExecRate*1e5)/1e5 != want[3] {
			t.Errorf("部门 %s 执行率 = %v, want %v", row.Dept, row.ExecRate, want[3])
		}
	}
	for d := range wantDept {
		if !seen[d] {
			t.Errorf("缺部门行 %s", d)
		}
	}

	// 月度支出趋势：截至 as_of 的 12 个月，逐月对上
	wantTrend := map[string]int64{
		"2026-01": 0, "2026-02": 0, "2026-03": 0, "2026-04": 0, "2026-05": 0,
		"2026-06": 30000000, "2026-07": 31000000, "2026-08": 27000000,
		"2026-09": 20000000, "2026-10": 8150000, "2026-11": 6880000, "2026-12": 0,
	}
	if len(dash.Trend) != 12 {
		t.Fatalf("趋势月数 = %d, want 12", len(dash.Trend))
	}
	for _, row := range dash.Trend {
		if row.SpentCents != wantTrend[row.Month] {
			t.Errorf("趋势 %s = %d, want %d", row.Month, row.SpentCents, wantTrend[row.Month])
		}
	}

	// 预警计数：逾期（设备采购）+ 超支（品牌推广）= 红 2，无黄
	if dash.Alerts.Red != 2 || dash.Alerts.Yellow != 0 {
		t.Fatalf("预警计数 = %d 红 / %d 黄", dash.Alerts.Red, dash.Alerts.Yellow)
	}
	var alerts pmAlertsResp
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/alerts?as_of=2026-12-07", ""), &alerts)
	if len(alerts.Items) != 2 || alerts.Red != 2 || alerts.Yellow != 0 {
		t.Fatalf("预警清单 = %+v", alerts)
	}
	byType := map[string]pmAlertItem{}
	for _, a := range alerts.Items {
		byType[a.Type+"@"+a.ProjectCode] = a
		if a.Level != "red" || a.ProjectID == 0 || a.Message == "" {
			t.Fatalf("预警项形状不符: %+v", a)
		}
	}
	ov := byType["overdue@P2026-005"]
	if ov.ProjectName != "设备采购" || ov.DelayDays != 17 {
		t.Fatalf("逾期预警 = %+v（模板偏差 17 天）", ov)
	}
	os := byType["overspend@P2026-003"]
	if os.ProjectName != "品牌推广活动" || os.MilestoneID != 0 {
		t.Fatalf("超支预警 = %+v", os)
	}

	// 上月快照懒生成：看板访问后，上月快照按当前数据补齐且与看板同口径
	prev := pmTestNow().AddDate(0, -1, 0).Format("2006-01")
	var snapList struct {
		Items []struct {
			Period    string `json:"period"`
			ItemCount int    `json:"item_count"`
		} `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/snapshots", ""), &snapList)
	if len(snapList.Items) != 1 || snapList.Items[0].Period != prev || snapList.Items[0].ItemCount != 5 {
		t.Fatalf("懒生成的快照 = %+v, want [%s]×5 项目", snapList.Items, prev)
	}
	// 再看一次看板不重复生成
	pmWant(t, gr.do(t, http.MethodGet, "/api/admin/pm/dashboard?as_of=2026-12-07", ""), http.StatusOK)
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/snapshots", ""), &snapList)
	if len(snapList.Items) != 1 {
		t.Fatalf("重复访问不应再生成: %d", len(snapList.Items))
	}
	var snap struct {
		Period    string `json:"period"`
		ItemCount int    `json:"item_count"`
		Data      struct {
			Kpis     pmDashKpis      `json:"kpis"`
			ByDept   []pmDashDeptRow `json:"by_dept"`
			ByStatus []struct {
				Status string `json:"status"`
				Count  int    `json:"count"`
			} `json:"by_status"`
		} `json:"data"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/snapshots/"+prev, ""), &snap)
	if snap.Period != prev || snap.ItemCount != 5 || snap.Data.Kpis.BudgetCents != 227000000 {
		t.Fatalf("快照回看 = %+v", snap)
	}
	for _, row := range snap.Data.ByDept {
		if row.Dept == "marketing" && (row.OverspendCount != 1 || row.SpentCents != 27000000) {
			t.Fatalf("快照市场部行 = %+v", row)
		}
	}
	pmWant(t, gr.do(t, http.MethodGet, "/api/admin/pm/snapshots/2025-01", ""), http.StatusNotFound)

	// 手动生成：默认当前月，幂等；非法 / 未来 period 拒绝
	var gen struct {
		OK     bool   `json:"ok"`
		Period string `json:"period"`
		Exists bool   `json:"exists"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/snapshots", `{}`), &gen)
	if !gen.OK || gen.Period != pmTestNow().Format("2006-01") {
		t.Fatalf("手动生成 = %+v", gen)
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/snapshots", `{}`), &gen)
	if !gen.OK || !gen.Exists {
		t.Fatalf("重复生成应幂等 = %+v", gen)
	}
	pmWant(t, gr.do(t, http.MethodPost, "/api/admin/pm/snapshots", `{"period":"2026-1"}`), http.StatusBadRequest)
	pmWant(t, gr.do(t, http.MethodPost, "/api/admin/pm/snapshots", `{"period":"2099-01"}`), http.StatusBadRequest)
	pmWant(t, gr.do(t, http.MethodGet, "/api/admin/pm/dashboard?as_of=nope", ""), http.StatusOK) // 非法 as_of 按今天

	// 快照口径=月末：补一笔 12 月费用后，手动生成的 10 月快照只含 ≤10-31 的费用
	pmWant(t, gr.do(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/expenses", ids["设备采购"]),
		pmExpenseBody(map[string]any{"spent_date": "2026-12-05", "amount_cents": 500000, "invoice_status": "not_needed"})), http.StatusOK)
	pmWant(t, gr.do(t, http.MethodPost, "/api/admin/pm/snapshots", `{"period":"2026-10"}`), http.StatusOK)
	var oct struct {
		Data struct {
			Kpis pmDashKpis `json:"kpis"`
		} `json:"data"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/snapshots/2026-10", ""), &oct)
	// 手工核算：6/7/8/9/10 月五笔 = 30M+31M+27M+20M+8.15M = 116,150,000（11/12 月两笔被月末口径排除）
	if oct.Data.Kpis.SpentCents != 116150000 || oct.Data.Kpis.BudgetCents != 227000000 {
		t.Fatalf("10 月快照支出 = %d, want 116150000（月末口径，不含 11/12 月两笔）", oct.Data.Kpis.SpentCents)
	}
}

// TestE2EPmAlertsMatrix 预警规则矩阵：九条规则逐条触发 / 逐条豁免（已验收不逾期、已取消不报风险等）。
func TestE2EPmAlertsMatrix(t *testing.T) {
	gr := newTestRouterWithPassword(t, "root-pass")
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/login", `{"username":"","password":"root-pass"}`), &login)
	root := "Bearer " + login.Token
	viewerID, viewer := pmNewAdmin(t, gr, root, "watcher", "viewer", "访客")
	_ = viewerID
	asOf := pmTestToday()
	year := pmTestNow().Year()
	code := func(n int) string { return fmt.Sprintf("P%d-%03d", year, n) }

	day := func(offset int) string {
		return pmTestNow().AddDate(0, 0, offset).Format("2006-01-02")
	}
	type spec struct {
		name string
		body map[string]any // pmProjectBody 的覆盖集
		exps []struct {
			date  string
			cents int64
			inv   string
		}
		ms []struct {
			name   string
			start  string
			end    string
			status string
		}
	}
	specs := []spec{
		// PA：黄 ×6 —— 执行率 95%、中风险、里程碑 7 天内到期 ×2、有未开票、20 天未更新（直改库）
		{"甲", map[string]any{"name": "甲项目", "dept": "rd", "ptype": "rd",
			"approve_date": day(-90), "plan_start": day(-60), "plan_end": day(100),
			"progress": 40, "budget_cents": 10000000, "risk_level": "medium"},
			[]struct {
				date  string
				cents int64
				inv   string
			}{{day(-1), 3000000, "not_invoiced"}, {day(-2), 6500000, "invoiced"}},
			[]struct {
				name   string
				start  string
				end    string
				status string
			}{{"初验", day(-60), day(-40), "done"}, {"设计评审", day(-30), day(3), "doing"}, {"验收准备", day(-30), asOf, "todo"}}},
		// PB：红 ×3 + 黄 ×1 —— 逾期 10 天、高风险、里程碑逾期 5 天、执行率恰好 100%
		{"乙", map[string]any{"name": "乙项目", "dept": "rd", "ptype": "delivery",
			"approve_date": day(-120), "plan_start": day(-100), "plan_end": day(-10),
			"progress": 60, "budget_cents": 20000000, "risk_level": "high"},
			[]struct {
				date  string
				cents int64
				inv   string
			}{{day(-10), 20000000, "not_needed"}},
			[]struct {
				name   string
				start  string
				end    string
				status string
			}{{"联调", day(-20), day(-5), "doing"}}},
		// PC：红 ×1 —— 已暂停 + 高风险；预算 0（执行率为 null，不进预算类预警）
		{"丙", map[string]any{"name": "丙项目", "dept": "ops", "ptype": "internal",
			"approve_date": day(-40), "plan_start": day(-30), "plan_end": day(200),
			"progress": 25, "budget_cents": 0, "risk_level": "high", "status": "paused"},
			nil, nil},
		// PD：已取消 + 高风险 + 计划完成已过 —— 全部豁免
		{"丁", map[string]any{"name": "丁项目", "dept": "sales", "ptype": "marketing",
			"approve_date": day(-220), "plan_start": day(-200), "plan_end": day(-100),
			"progress": 10, "budget_cents": 20000000, "risk_level": "high", "status": "cancelled"},
			nil, nil},
		// PE：已验收逾期豁免；但超支照报（规则不限状态）
		{"戊", map[string]any{"name": "戊项目", "dept": "finance", "ptype": "internal",
			"approve_date": day(-170), "plan_start": day(-150), "plan_end": day(-50),
			"progress": 100, "budget_cents": 5000000, "risk_level": "medium", "status": "accepted"},
			[]struct {
				date  string
				cents int64
				inv   string
			}{{day(-30), 6000000, "not_needed"}},
			nil},
	}
	ids := map[string]int64{}
	for _, s := range specs {
		var c struct {
			ID int64 `json:"id"`
		}
		// owner_admin_id=1 = 先建的 watcher 账号（负责人身份不影响预警规则）
		pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/pm/projects", root, pmProjectBody(1, s.body)), &c)
		ids[s.name] = c.ID
		for _, e := range s.exps {
			pmWant(t, gr.doH(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/expenses", c.ID), root,
				pmExpenseBody(map[string]any{
					"spent_date": e.date, "amount_cents": e.cents, "invoice_status": e.inv,
				})), http.StatusOK)
		}
		for _, m := range s.ms {
			pmWant(t, gr.doH(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", c.ID), root,
				pmMilestoneBody(map[string]any{
					"name": m.name, "plan_start": m.start, "plan_end": m.end, "status": m.status,
				})), http.StatusOK)
		}
	}
	// 直改 updated_at（锚定上海时区保证天数确定性）：
	// 甲 −20 天（进行中 → 黄「未更新」）；乙 −7 天（进行中，≤14 天不报警，锚定阈值边界）；戊 −20 天（已验收 → 状态豁免）
	for name, days := range map[string]int{"甲": -20, "乙": -7, "戊": -20} {
		at := pmTestNow().AddDate(0, 0, days).UTC().Format("2006-01-02T15:04:05.000+00:00")
		if _, err := gr.deps.DB.Exec(`UPDATE pm_projects SET updated_at=? WHERE id=?`, at, ids[name]); err != nil {
			t.Fatalf("backdate %s: %v", name, err)
		}
	}

	var resp pmAlertsResp
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/alerts?as_of="+asOf, root, ""), &resp)
	if resp.AsOf != asOf {
		t.Fatalf("as_of = %q", resp.AsOf)
	}
	// 期望：红 5（乙逾期/乙高风险/乙里程碑逾期/丙高风险/戊超支），黄 7（甲执行率/甲中风险/甲到期×2/甲未开票/甲未更新/乙执行率100%）
	type want struct {
		level  string
		ms     int64
		delay  int
		invN   int
		invAmt int64
	}
	expect := map[string]want{
		code(1) + "@budget_near":        {"yellow", 0, 0, 0, 0},
		code(1) + "@medium_risk":        {"yellow", 0, 0, 0, 0},
		code(1) + "@milestone_due_soon": {"yellow", 0, 3, 0, 0}, // 另一条 delay=0 在下方单独断言
		code(1) + "@uninvoiced":         {"yellow", 0, 0, 1, 3000000},
		code(1) + "@stale":              {"yellow", 0, 20, 0, 0},
		code(2) + "@overdue":            {"red", 0, 10, 0, 0},
		code(2) + "@high_risk":          {"red", 0, 0, 0, 0},
		code(2) + "@milestone_overdue":  {"red", 0, 5, 0, 0},
		code(2) + "@budget_near":        {"yellow", 0, 0, 0, 0},
		code(3) + "@high_risk":          {"red", 0, 0, 0, 0},
		code(5) + "@overspend":          {"red", 0, 0, 0, 0},
	}
	found := map[string][]pmAlertItem{}
	for _, a := range resp.Items {
		found[a.ProjectCode+"@"+a.Type] = append(found[a.ProjectCode+"@"+a.Type], a)
	}
	for key, w := range expect {
		items, ok := found[key]
		if !ok {
			t.Errorf("缺预警 %s", key)
			continue
		}
		a := items[0]
		if a.Level != w.level || a.Message == "" || a.ProjectID == 0 {
			t.Errorf("预警 %s 级别/形状 = %+v", key, a)
		}
		switch a.Type {
		case "milestone_due_soon", "milestone_overdue":
			if a.MilestoneID == 0 || a.MilestoneName == "" {
				t.Errorf("里程碑预警 %s 缺里程碑引用: %+v", key, a)
			}
		}
		if key == code(1)+"/milestone_due_soon" {
			if len(items) != 2 {
				t.Errorf("甲的到期预警应有 2 条（+3 天与今天）: %d", len(items))
			}
			delays := map[int]bool{}
			for _, it := range items {
				delays[it.DelayDays] = true
			}
			if !delays[3] || !delays[0] {
				t.Errorf("到期预警 delay 集合 = %v, want {0,3}", delays)
			}
		} else if a.DelayDays != w.delay {
			t.Errorf("预警 %s delay = %d, want %d", key, a.DelayDays, w.delay)
		}
		if a.UninvoicedCount != w.invN || a.UninvoicedCents != w.invAmt {
			t.Errorf("预警 %s 未开票 = %d/%d, want %d/%d", key, a.UninvoicedCount, a.UninvoicedCents, w.invN, w.invAmt)
		}
	}
	for key := range found {
		if _, ok := expect[key]; !ok {
			t.Errorf("多余预警 %s", key)
		}
	}
	if resp.Red != 5 || resp.Yellow != 7 {
		t.Errorf("计数 = 红 %d / 黄 %d, want 5/7", resp.Red, resp.Yellow)
	}

	// 筛选：级别 / 类型
	var onlyRed pmAlertsResp
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/alerts?as_of="+asOf+"&level=red", root, ""), &onlyRed)
	if len(onlyRed.Items) != 5 {
		t.Errorf("level=red = %d 条", len(onlyRed.Items))
	}
	var highRisk pmAlertsResp
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/alerts?as_of="+asOf+"&type=high_risk", root, ""), &highRisk)
	if len(highRisk.Items) != 2 {
		t.Errorf("type=high_risk = %d 条, want 2（乙/丙，丁已取消豁免）", len(highRisk.Items))
	}
	var near pmAlertsResp
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/alerts?as_of="+asOf+"&level=yellow&type=budget_near", root, ""), &near)
	if len(near.Items) != 2 {
		t.Errorf("黄+执行率预警 = %d 条, want 2", len(near.Items))
	}

	// 看板口径一致性：平均进度含已取消（丁 10 计入分母），预算 0 的部门执行率为 null
	var dash pmDashResp
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/dashboard?as_of="+asOf, root, ""), &dash)
	if dash.Kpis.AvgProgress != 47.0 {
		t.Errorf("平均进度 = %v, want 47.0（(40+60+25+10+100)/5，含已取消）", dash.Kpis.AvgProgress)
	}
	if dash.Kpis.Total != 5 || dash.Kpis.Ongoing != 2 || dash.Kpis.Accepted != 1 {
		t.Errorf("计数 = %+v", dash.Kpis)
	}
	for _, row := range dash.ByDept {
		if row.Dept == "ops" && row.BudgetCents == 0 && row.ExecRate != nil {
			t.Errorf("预算为 0 的部门执行率应为 null: %+v", row)
		}
	}
	if dash.Alerts.Red != 5 || dash.Alerts.Yellow != 7 {
		t.Errorf("看板预警计数 = %d/%d, want 5/7", dash.Alerts.Red, dash.Alerts.Yellow)
	}

	// 快照：生成仅项目管理员；回看全部角色可
	pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/pm/snapshots", viewer, `{}`), http.StatusForbidden)
	pmWant(t, gr.doH(t, http.MethodPost, "/api/admin/pm/snapshots", root, `{"period":"nope"}`), http.StatusBadRequest)
	var gen struct {
		OK bool `json:"ok"`
	}
	pmDecode(t, gr.doH(t, http.MethodPost, "/api/admin/pm/snapshots", root, `{}`), &gen)
	if !gen.OK {
		t.Fatal("管理员生成快照失败")
	}
	var snapList struct {
		Items []struct {
			Period string `json:"period"`
		} `json:"items"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/pm/snapshots", viewer, ""), &snapList)
	if len(snapList.Items) == 0 {
		t.Fatal("访客应能回看快照列表")
	}
}

// TestE2EPmTimeline 甘特数据：分组=项目（默认不含已取消），条目=有效里程碑（含实际完成），
// 支持部门 / 负责人 / 项目状态筛选；作废里程碑不出现。
func TestE2EPmTimeline(t *testing.T) {
	gr := newTestRouter(t)
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"gowner","password":"pw-123456","display_name":"甘特负责人"}`), &owner)

	mk := func(name string, o map[string]any) int64 {
		o["name"] = name
		var c struct {
			ID int64 `json:"id"`
		}
		pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID, o)), &c)
		return c.ID
	}
	pa := mk("甲项目", map[string]any{"name": "甲项目", "dept": "rd"})
	pb := mk("乙项目", map[string]any{"name": "乙项目", "dept": "marketing", "status": "cancelled"})
	pc := mk("丙项目", map[string]any{"name": "丙项目", "dept": "rd", "status": "accepted"})

	ms := func(pid int64, body map[string]any) int64 {
		var c struct {
			ID int64 `json:"id"`
		}
		pmDecode(t, gr.do(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", pid),
			pmMerge(map[string]any{
				"name": "节点", "plan_start": "2026-01-01", "plan_end": "2026-02-01", "status": "todo",
			}, body)), &c)
		return c.ID
	}
	msDone := ms(pa, map[string]any{"name": "已完成节点", "status": "done", "actual_end": "2026-01-20"})
	ms(pc, map[string]any{"name": "丙的验收节点", "status": "doing"})
	var doomed struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", pa),
		`{"name":"将作废","plan_start":"2026-03-01","plan_end":"2026-04-01","status":"todo"}`), &doomed)
	gr.do(t, http.MethodDelete, fmt.Sprintf("/api/admin/pm/milestones/%d", doomed.ID), "")
	ms(pb, map[string]any{"name": "乙的节点"})

	type itemT struct {
		ID        int64  `json:"id"`
		ProjectID int64  `json:"project_id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		ActualEnd string `json:"actual_end"`
	}
	type groupT struct {
		ID           int64  `json:"id"`
		Code         string `json:"code"`
		Name         string `json:"name"`
		OwnerAdminID int64  `json:"owner_admin_id"`
		Owner        string `json:"owner_name"`
	}
	type respT struct {
		Groups []groupT `json:"groups"`
		Items  []itemT  `json:"items"`
	}
	var r respT
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/timeline", ""), &r)
	if len(r.Groups) != 2 { // 已取消的乙默认不出
		t.Fatalf("groups = %d, want 2（不含已取消）", len(r.Groups))
	}
	if r.Groups[0].Code == "" || r.Groups[0].Owner != "甘特负责人" || r.Groups[0].OwnerAdminID != owner.ID {
		t.Fatalf("groups[0] = %+v", r.Groups[0])
	}
	if len(r.Items) != 2 {
		t.Fatalf("items = %d, want 2（作废节点不出现）", len(r.Items))
	}
	byName := map[string]itemT{}
	for _, it := range r.Items {
		if it.ProjectID != pa && it.ProjectID != pc {
			t.Fatalf("条目挂到被排除的项目: %+v", it)
		}
		byName[it.Name] = it
	}
	done := byName["已完成节点"]
	if done.Status != "done" || done.ActualEnd != "2026-01-20" {
		t.Fatalf("已完成节点 = %+v", done)
	}
	if len(byName) == 0 || byName["已完成节点"].ID != msDone {
		t.Fatalf("条目 id 不符")
	}

	// status=cancelled 只回已取消项目
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/timeline?status=cancelled", ""), &r)
	if len(r.Groups) != 1 || len(r.Items) != 1 {
		t.Fatalf("status=cancelled: groups=%d items=%d, want 1/1", len(r.Groups), len(r.Items))
	}
	// 部门筛选
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/timeline?dept=rd", ""), &r)
	if len(r.Groups) != 2 {
		t.Fatalf("dept=rd: groups = %d, want 2", len(r.Groups))
	}
	// show_cancelled=1 全量
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/timeline?show_cancelled=1", ""), &r)
	if len(r.Groups) != 3 || len(r.Items) != 3 {
		t.Fatalf("show_cancelled: groups=%d items=%d, want 3/3", len(r.Groups), len(r.Items))
	}
}
