package api

// 项目导入导出 e2e（0010 Phase 5）：三 sheet 导入「预览 → 确认 → 回滚」+ 排版版 / 母版保真双模式导出。
// 导入纪律：示例行跳过、重复编号跳过、错误行拦截确认、回滚=取消新增项目（编号永不回池）+ 删新增明细。

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// pmImportPayload 导入请求体（前端 SheetJS 解析后的行，值可为中文显示名或码）。
type pmImportPayload struct {
	FileName   string           `json:"file_name"`
	Projects   []map[string]any `json:"projects"`
	Milestones []map[string]any `json:"milestones"`
	Expenses   []map[string]any `json:"expenses"`
}

func pmImportBody(t *testing.T, p pmImportPayload) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestE2EPmImportExport(t *testing.T) {
	gr := newTestRouter(t)
	// 负责人账号（导入行按显示名/用户名匹配）
	var owner struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/admins",
		`{"username":"impowner","password":"pw-123456","display_name":"导入负责"}`), &owner)
	// 已存在项目 P2026-001（rd/研发部）
	var exist struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID,
		map[string]any{"name": "已有项目", "dept": "rd", "ptype": "rd"})), &exist)

	preview := func(body string) map[string]any {
		w := gr.do(t, http.MethodPost, "/api/admin/pm/import/preview", body)
		if w.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", w.Code, w.Body.String())
		}
		var out map[string]any
		pmDecode(t, w, &out)
		return out
	}

	// ---- 预览 #1：含错误行（金额 0）→ confirm 应被拦截 ----
	bad := pmImportPayload{FileName: "台账.xlsx",
		Projects: []map[string]any{
			{"编号": "P2026-042", "名称": "导入新项目", "所属部门": "研发部", "项目类型": "产品研发", "负责人": "导入负责",
				"优先级": "高", "立项日期": "2026-02-01", "计划开始": "2026-02-10", "计划完成": "2026-12-31",
				"项目状态": "进行中", "进度": 40, "总预算": 100000, "风险等级": "中"},
			{"编号": "P2026-001", "名称": "已有项目", "所属部门": "研发部", "项目类型": "产品研发", "负责人": "导入负责",
				"优先级": "高", "立项日期": "2026-02-01", "计划开始": "2026-02-10", "计划完成": "2026-12-31",
				"项目状态": "进行中", "进度": 10, "总预算": 100000, "风险等级": "低"},
		},
		Milestones: []map[string]any{
			{"项目编号": "P2026-042", "里程碑": "需求确认", "计划开始": "2026-02-10", "计划完成": "2026-03-10", "完成状态": "已完成", "完成率": 100, "实际完成": "2026-03-08"},
			{"项目编号": "P2026-001", "里程碑": "挂已有项目", "计划开始": "2026-02-10", "计划完成": "2026-03-10", "完成状态": "未开始", "完成率": 0},
			{"项目编号": "P2026-999", "里程碑": "挂不存在", "计划开始": "2026-02-10", "计划完成": "2026-03-10", "完成状态": "未开始", "完成率": 0},
		},
		Expenses: []map[string]any{
			{"项目编号": "P2026-042", "支出日期": "2026-03-15", "费用科目": "人力成本", "金额": 50000, "支付方式": "转账", "发票状态": "未开票"},
			{"项目编号": "P2026-042", "支出日期": "2026-03-16", "费用科目": "人力成本", "金额": 0, "支付方式": "转账", "发票状态": "未开票"},
		},
	}
	var p1 map[string]any
	p1 = preview(pmImportBody(t, bad))
	batchID, _ := p1["batch_id"].(string)
	if batchID == "" {
		t.Fatalf("preview 未返回批次: %v", p1)
	}
	if len(p1["errors"].([]any)) == 0 {
		t.Fatalf("错误行（金额 0 / 挂不存在编号）应产生 errors: %v", p1)
	}
	// 有错误行 → confirm 拦截
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+batchID+"/confirm", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("含错误行 confirm 应 400: %d %s", w.Code, w.Body.String())
	}

	// ---- 预览 #2（修正 + 一行【示例】）→ 确认入库 ----
	good := bad
	good.Expenses = []map[string]any{
		{"项目编号": "P2026-042", "支出日期": "2026-03-15", "费用科目": "人力成本", "金额": 50000, "支付方式": "转账", "发票状态": "未开票"},
	}
	good.Milestones = bad.Milestones[:2]
	good.Projects = append(bad.Projects, map[string]any{
		"编号": "", "名称": "示例占位", "所属部门": "研发部", "项目类型": "产品研发", "负责人": "导入负责",
		"优先级": "中", "立项日期": "2026-02-01", "计划开始": "2026-02-10", "计划完成": "2026-12-31",
		"项目状态": "未启动", "进度": 0, "总预算": 0, "风险等级": "无", "备注": "【示例】可删除或替换",
	})
	var p2 map[string]any
	p2 = preview(pmImportBody(t, good))
	if errs, ok := p2["errors"].([]any); !ok || len(errs) != 0 {
		t.Fatalf("修正后不应有错误行: %v", p2["errors"])
	}
	// 计数：新项目 1（P2026-042）、跳过项目 2（P2026-001 已存在 + 【示例】行）；里程碑建 2；费用建 1
	if got := fmt.Sprint(p2["projects_create"]); got != "1" || fmt.Sprint(p2["projects_skip"]) != "2" {
		t.Fatalf("项目计数 = %v/%v, want 1/2", p2["projects_create"], p2["projects_skip"])
	}
	batch2, _ := p2["batch_id"].(string)
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+batch2+"/confirm", ""); w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}

	// 落库断言：行内编号 P2026-042 生效；后续系统取号 = 043（编号续接不回池）
	var newP struct {
		Items []struct {
			ID         int64  `json:"id"`
			Code       string `json:"code"`
			Name       string `json:"name"`
			Dept       string `json:"dept"`
			Status     string `json:"status"`
			SpentCents int64  `json:"spent_cents"`
		} `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword=P2026-042", ""), &newP)
	if len(newP.Items) != 1 || newP.Items[0].Code != "P2026-042" || newP.Items[0].Status != "ongoing" {
		t.Fatalf("导入项目落库不符: %+v", newP.Items)
	}
	importedID := newP.Items[0].ID
	if newP.Items[0].SpentCents != 5000000 {
		t.Fatalf("导入费用未挂接: %d", newP.Items[0].SpentCents)
	}
	var msList struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", importedID), ""), &msList)
	if len(msList.Items) != 1 || msList.Items[0].Name != "需求确认" {
		t.Fatalf("导入里程碑不符: %+v", msList.Items)
	}
	// 已有项目也新增了里程碑
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", exist.ID), ""), &msList)
	if len(msList.Items) != 1 || msList.Items[0].Name != "挂已有项目" {
		t.Fatalf("挂已有项目的里程碑不符: %+v", msList.Items)
	}
	// 中文值已转码：导入项目的 dept 库内应为 rd
	if newP.Items[0].Dept != "rd" {
		t.Fatalf("中文「研发部」应转码 rd: %q", newP.Items[0].Dept)
	}
	// 系统取号续接：下一个新建项目应为 P2026-043
	var next struct {
		Code string `json:"code"`
	}
	pmDecode(t, gr.do(t, http.MethodPost, "/api/admin/pm/projects", pmProjectBody(owner.ID,
		map[string]any{"name": "续接编号", "dept": "rd", "ptype": "rd"})), &next)
	if next.Code != "P2026-043" {
		t.Fatalf("系统取号 = %s, want P2026-043（续接导入编号）", next.Code)
	}

	// ---- 回滚：新增项目取消归档（编号不回池）、新增明细删除；已有项目的里程碑不受影响 ----
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+batch2+"/rollback", ""); w.Code != http.StatusOK {
		t.Fatalf("rollback: %d %s", w.Code, w.Body.String())
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?keyword=P2026-042&show_cancelled=1", ""), &newP)
	if len(newP.Items) != 1 || newP.Items[0].Status != "cancelled" {
		t.Fatalf("回滚后项目应取消归档: %+v", newP.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", importedID), ""), &msList)
	if len(msList.Items) != 0 {
		t.Fatalf("回滚后新增明细应删除: %+v", msList.Items)
	}
	pmDecode(t, gr.do(t, http.MethodGet, fmt.Sprintf("/api/admin/pm/projects/%d/milestones", exist.ID), ""), &msList)
	if len(msList.Items) != 1 {
		t.Fatalf("已有项目的里程碑不应被回滚误删: %+v", msList.Items)
	}
	// 回滚后再 confirm / 再 rollback → 400
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+batch2+"/confirm", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("回滚后再 confirm 应 400: %d", w.Code)
	}
	if w := gr.do(t, http.MethodPost, "/api/admin/pm/import/batches/"+batch2+"/rollback", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("重复 rollback 应 400: %d", w.Code)
	}
	// 批次列表
	var batches struct {
		Items []struct {
			BatchID string `json:"batch_id"`
			Status  string `json:"status"`
		} `json:"items"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/import/batches", ""), &batches)
	if len(batches.Items) < 2 {
		t.Fatalf("批次列表 = %d", len(batches.Items))
	}

	// ---- 导出 · 排版版：三 sheet + 冻结 + 数据读回 ----
	w := gr.do(t, http.MethodGet, "/api/admin/pm/export.xlsx", "")
	if w.Code != http.StatusOK {
		t.Fatalf("export plain: %d %s", w.Code, w.Body.String())
	}
	rf, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	sheets := rf.GetSheetList()
	if len(sheets) < 3 {
		t.Fatalf("sheets = %v", sheets)
	}
	rows, _ := rf.GetRows(sheets[0])
	if len(rows) < 2 {
		t.Fatalf("台账行数 = %d", len(rows))
	}
	panes, _ := rf.GetPanes(sheets[0])
	if !panes.Freeze {
		t.Fatal("排版版缺冻结表头")
	}

	// ---- 导出 · 母版保真：保留图表/下拉/公式 + 写入当前数据与看板缓存 ----
	w = gr.do(t, http.MethodGet, "/api/admin/pm/export.xlsx?mode=template", "")
	if w.Code != http.StatusOK {
		t.Fatalf("export template: %d %s", w.Code, w.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	charts, validations := 0, 0
	for _, fe := range zr.File {
		if strings.HasPrefix(fe.Name, "xl/charts/chart") {
			charts++
		}
		if strings.HasPrefix(fe.Name, "xl/worksheets/sheet") {
			data, _ := fe.Open()
			buf := new(bytes.Buffer)
			_, _ = buf.ReadFrom(data)
			_ = data.Close()
			validations += strings.Count(buf.String(), "<dataValidation ")
		}
	}
	if charts != 2 || validations == 0 {
		t.Fatalf("母版保真：charts=%d validations=%d（模板应有 2 图表与下拉）", charts, validations)
	}
	rt, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("open template: %v", err)
	}
	// 台账按编号升序写全部项目（已取消保留行——纪律）：B4=001，B5=042（已回滚取消），B6=043
	for cell, want := range map[string]string{"B4": "P2026-001", "B5": "P2026-042", "B6": "P2026-043"} {
		if v, _ := rt.GetCellValue("项目总台账", cell); v != want {
			t.Fatalf("模板台账 %s = %q, want %q（取消项目保留行）", cell, v, want)
		}
	}
	d4, _ := rt.GetCellValue("项目总台账", "D4")
	if d4 != "研发部" {
		t.Fatalf("部门应写中文显示名: %q", d4)
	}
	// 看板缓存值 = 当前总数（含已取消，Phase 2 口径）
	projectsTotal := 0
	var listT struct {
		Total int `json:"total"`
	}
	pmDecode(t, gr.do(t, http.MethodGet, "/api/admin/pm/projects?show_cancelled=1&size=0", ""), &listT)
	projectsTotal = listT.Total
	a5, _ := rt.GetCellValue("项目看板", "A5")
	if fmt.Sprint(projectsTotal) != strings.TrimSpace(a5) {
		t.Fatalf("看板 A5 缓存 = %q, want %d", a5, projectsTotal)
	}
	if formula, _ := rt.GetCellFormula("项目看板", "A5"); !strings.Contains(formula, "COUNTA") {
		t.Fatalf("看板公式应保留: %q", formula)
	}
	calc, _ := rt.GetCalcProps()
	if calc.FullCalcOnLoad == nil || !*calc.FullCalcOnLoad {
		t.Fatal("缺 FullCalcOnLoad")
	}
}
