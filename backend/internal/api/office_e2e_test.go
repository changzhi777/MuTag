package api

// Web 办公集成 e2e（Collabora WOPI）：文档库 CRUD、WOPI 三端点、开关与安全闸门。
// 上传纪律（计划 §1.5）：MaxBytesReader 硬限 + 扩展名白名单 + ZIP magic；下载强制 attachment；
// WOPI token 为 HMAC 短期凭证（TTL 24h，时钟可注入做过期测试）。

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zipBytes 最小「合法 Office 文件」：docx/pptx/xlsx 本质是 ZIP（前 4 字节 PK\x03\x04）。
func zipBytes(extra string) []byte {
	return append([]byte{0x50, 0x4B, 0x03, 0x04}, extra...)
}

// officeUpload 走真实 multipart 链路上传一个文档。
func officeUpload(t *testing.T, gr *ginRouter, bearer, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/office/docs", body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if bearer != "" {
		req.Header.Set("Authorization", bearer)
	}
	resp := httptest.NewRecorder()
	gr.r.ServeHTTP(resp, req)
	return resp
}

// newOfficeRouter 带文档功能开的生产形态路由（密码鉴权 + 独立文件目录 + 真实管理员账号）。
func newOfficeRouter(t *testing.T) (*ginRouter, string) {
	t.Helper()
	gr := newTestRouterWithPassword(t, "pw-1")
	gr.deps.OfficeDocs = true
	gr.deps.OfficeDir = t.TempDir()
	gr.deps.OfficeWOPIOrigin = "https://office.qingmulife.cn"
	gr.deps.OfficeMaxMB = 1 // 测试用小上限，快速验证 413
	gr.r = NewRouter(gr.deps)
	// 播种真实管理员账号：actor_id 有值（created_by 外键需要）；admins 空时生效
	SeedAdmin(gr.deps.Store, "offadmin:pw-123456:文档管理员")
	w := gr.do(t, http.MethodPost, "/api/admin/login", `{"username":"offadmin","password":"pw-123456"}`)
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, w, &login)
	return gr, "Bearer " + login.Token
}

func TestE2EOfficeDocsChain(t *testing.T) {
	gr, bearer := newOfficeRouter(t)

	// 1. 上传（合法 ZIP）
	content := zipBytes("第一版内容")
	w := officeUpload(t, gr, bearer, "项目章程.docx", content)
	if w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var up struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	pmDecode(t, w, &up)
	if up.ID <= 0 || up.Name != "项目章程.docx" || up.Size != int64(len(content)) {
		t.Fatalf("上传响应不符: %+v", up)
	}

	// 2. 列表
	var list struct {
		Items []struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			SizeBytes int64  `json:"size_bytes"`
		} `json:"items"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/office/docs", bearer, ""), &list)
	if len(list.Items) != 1 || list.Items[0].Name != "项目章程.docx" {
		t.Fatalf("列表不符: %+v", list.Items)
	}

	// 3. 换 WOPI token
	var tok struct {
		AccessToken string `json:"access_token"`
		WOPISrc     string `json:"wopi_src"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, fmt.Sprintf("/api/admin/office/docs/%d/token", up.ID), bearer, ""), &tok)
	if tok.AccessToken == "" || !strings.HasPrefix(tok.WOPISrc, "https://office.qingmulife.cn") {
		t.Fatalf("token 响应不符: %+v", tok)
	}

	// 4. CheckFileInfo
	w = gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d?access_token=%s", up.ID, tok.AccessToken), "")
	if w.Code != http.StatusOK {
		t.Fatalf("CheckFileInfo: %d %s", w.Code, w.Body.String())
	}
	var info struct {
		BaseFileName string `json:"BaseFileName"`
		Size         int64  `json:"Size"`
		UserCanWrite bool   `json:"UserCanWrite"`
	}
	pmDecode(t, w, &info)
	if info.BaseFileName != "项目章程.docx" || info.Size != int64(len(content)) || !info.UserCanWrite {
		t.Fatalf("CheckFileInfo 不符: %+v", info)
	}

	// 5. 读内容
	w = gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d/contents?access_token=%s", up.ID, tok.AccessToken), "")
	if w.Code != http.StatusOK || w.Body.String() != string(content) {
		t.Fatalf("读内容不符: %d %q", w.Code, w.Body.String()[:min(40, w.Body.Len())])
	}
	if disp := w.Header().Get("Content-Disposition"); !strings.Contains(disp, "attachment") {
		t.Fatalf("下载必须 attachment（防内联执行）: %q", disp)
	}

	// 6. 写回新内容（编辑保存）
	newContent := zipBytes("第二版内容，Collabora 保存")
	w = gr.do(t, http.MethodPost, fmt.Sprintf("/wopi/files/%d/contents?access_token=%s", up.ID, tok.AccessToken), string(newContent))
	if w.Code != http.StatusOK {
		t.Fatalf("写回: %d %s", w.Code, w.Body.String())
	}
	w = gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d/contents?access_token=%s", up.ID, tok.AccessToken), "")
	if w.Body.String() != string(newContent) {
		t.Fatal("写回后再读应得到新内容")
	}

	// 7. 重命名
	w = gr.doH(t, http.MethodPut, fmt.Sprintf("/api/admin/office/docs/%d", up.ID), bearer, `{"name":"项目章程-修订.docx"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("重命名: %d %s", w.Code, w.Body.String())
	}
	w = gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d?access_token=%s", up.ID, tok.AccessToken), "")
	var info2 struct {
		BaseFileName string `json:"BaseFileName"`
	}
	pmDecode(t, w, &info2)
	if info2.BaseFileName != "项目章程-修订.docx" {
		t.Fatalf("重命名后 BaseFileName 未变: %+v", info2)
	}

	// 8. 删除：记录与文件一起消失
	docPath := filepath.Join(gr.deps.OfficeDir, fmt.Sprintf("%d.docx", up.ID))
	if _, err := os.Stat(docPath); err != nil {
		t.Fatalf("落盘文件应存在: %v", err)
	}
	if w := gr.doH(t, http.MethodDelete, fmt.Sprintf("/api/admin/office/docs/%d", up.ID), bearer, ""); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(docPath); !os.IsNotExist(err) {
		t.Fatalf("删除后文件应不存在: %v", err)
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/office/docs", bearer, ""), &list)
	if len(list.Items) != 0 {
		t.Fatalf("删除后列表应为空: %+v", list.Items)
	}
}

// WOPI token 闸门：过期 / 篡改 / 开关关闭 / 非 ZIP / 超限。
func TestE2EOfficeTokenAndGuards(t *testing.T) {
	gr, bearer := newOfficeRouter(t)
	w := officeUpload(t, gr, bearer, "文档.docx", zipBytes("内容"))
	var up struct {
		ID int64 `json:"id"`
	}
	pmDecode(t, w, &up)

	var tok struct {
		AccessToken string `json:"access_token"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, fmt.Sprintf("/api/admin/office/docs/%d/token", up.ID), bearer, ""), &tok)

	// 过期：把时钟拨到 25 小时后，同一 token 应 401
	oldNow := officeNow
	officeNow = func() time.Time { return time.Now().Add(25 * time.Hour) }
	t.Cleanup(func() { officeNow = oldNow })
	if code := gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d/contents?access_token=%s", up.ID, tok.AccessToken), "").Code; code != http.StatusUnauthorized {
		t.Fatalf("过期 token 应 401: %d", code)
	}
	officeNow = oldNow

	// 篡改
	if code := gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d/contents?access_token=%sX", up.ID, tok.AccessToken), "").Code; code != http.StatusUnauthorized {
		t.Fatalf("篡改 token 应 401: %d", code)
	}
	// 缺失
	if code := gr.do(t, http.MethodGet, fmt.Sprintf("/wopi/files/%d/contents", up.ID), "").Code; code != http.StatusUnauthorized {
		t.Fatalf("缺 token 应 401: %d", code)
	}

	// 非 ZIP 内容（伪装 docx 的文本）→ 400
	if code := officeUpload(t, gr, bearer, "假文件.docx", []byte("this is not a zip file")).Code; code != http.StatusBadRequest {
		t.Fatalf("非 ZIP 应 400: %d", code)
	}
	// 扩展名白名单外 → 400
	if code := officeUpload(t, gr, bearer, "脚本.sh", zipBytes("")).Code; code != http.StatusBadRequest {
		t.Fatalf("白名单外扩展名应 400: %d", code)
	}
	// 超上限（1MB）→ 413
	big := make([]byte, 2<<20) // 2MB
	big[0], big[1], big[2], big[3] = 0x50, 0x4B, 0x03, 0x04
	if code := officeUpload(t, gr, bearer, "大文件.docx", big).Code; code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超限应 413: %d", code)
	}
}

// 开关关闭：全部 office/wopi 端点 404；config 下发 office_docs=false。非管理员 403。
func TestE2EOfficeSwitchAndPermissions(t *testing.T) {
	// 关闭态
	gr := newTestRouterWithPassword(t, "pw-1")
	gr.deps.OfficeDocs = false
	gr.deps.OfficeDir = t.TempDir()
	gr.r = NewRouter(gr.deps)
	w := gr.do(t, http.MethodPost, "/api/admin/login", `{"username":"","password":"pw-1"}`)
	var login struct {
		Token string `json:"token"`
	}
	pmDecode(t, w, &login)
	bearer := "Bearer " + login.Token

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/office/docs"},
		{http.MethodGet, "/api/admin/office/discovery"},
		{http.MethodGet, "/wopi/files/1"},
		{http.MethodGet, "/wopi/files/1/contents"},
	} {
		if code := gr.doH(t, tc.method, tc.path, bearer, "").Code; code != http.StatusNotFound {
			t.Fatalf("关闭态 %s %s 应 404: %d", tc.method, tc.path, code)
		}
	}
	var cfg struct {
		OfficeDocs bool `json:"office_docs"`
	}
	pmDecode(t, gr.doH(t, http.MethodGet, "/api/admin/config", bearer, ""), &cfg)
	if cfg.OfficeDocs {
		t.Fatal("关闭态 config 应下发 office_docs=false")
	}

	// 开启态的 config 与 403
	gr2, adminBearer := newOfficeRouter(t)
	var cfg2 struct {
		OfficeDocs       bool   `json:"office_docs"`
		OfficeWOPIOrigin string `json:"office_wopi_origin"`
	}
	pmDecode(t, gr2.doH(t, http.MethodGet, "/api/admin/config", adminBearer, ""), &cfg2)
	if !cfg2.OfficeDocs {
		t.Fatal("开启态 config 应下发 office_docs=true")
	}
	if cfg2.OfficeWOPIOrigin != "https://office.qingmulife.cn" {
		t.Fatalf("config 应下发 office_wopi_origin: %+v", cfg2)
	}
	// 建只读账号
	if w := gr2.doH(t, http.MethodPost, "/api/admin/admins", adminBearer,
		`{"username":"offviewer","password":"pw-123456","pm_role":"viewer"}`); w.Code != http.StatusOK {
		t.Fatalf("建 viewer: %d %s", w.Code, w.Body.String())
	}
	w = gr2.do(t, http.MethodPost, "/api/admin/login", `{"username":"offviewer","password":"pw-123456"}`)
	var vLogin struct {
		Token string `json:"token"`
	}
	pmDecode(t, w, &vLogin)
	if code := officeUpload(t, gr2, "Bearer "+vLogin.Token, "a.docx", zipBytes("")).Code; code != http.StatusForbidden {
		t.Fatalf("viewer 上传应 403: %d", code)
	}
}
