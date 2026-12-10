// office.go Web 办公集成（Collabora WOPI）：文档库 CRUD + WOPI Host 三端点。
// 开关 OFFICE_DOCS 关闭时所有端点统一 404（不暴露功能存在）。
// 上传纪律（计划 §1.5）：readMultipart 硬限 + 扩展名白名单 + ZIP magic（docx/pptx/xlsx 前四字节 PK\x03\x04）；
// 下载强制 attachment（防内联执行）；WOPI token 为 HMAC 短期凭证，TTL 24h（短了长编辑会话保存 401 丢稿）。
// 文件本体落盘 OfficeDir/{id}.{ext}，元数据入 office_docs（迁移 0011）。
package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/repo"
)

// officeNow 可注入时钟：WOPI token 的过期测试依赖它。
var officeNow = time.Now

const (
	officeTokenTTL = 24 * time.Hour
	officeMaxBytes = 50 << 20
)

var officeExtAllowed = map[string]bool{"docx": true, "pptx": true, "xlsx": true}

// errTooLarge WOPI 保存超限。
var errTooLarge = errors.New("office: body exceeds limit")

// officeKey WOPI token 的 HMAC key：由管理密码独立派生（与管理 token 不互换）；
// 免鉴权形态（本地开发）用固定 dev key。
func (d Deps) officeKey() []byte {
	if d.AdminPassword == "" {
		return []byte("mutag-office-open-dev")
	}
	sum := sha256.Sum256([]byte("mutag-office:" + d.AdminPassword))
	return sum[:]
}

// issueOfficeToken 签发 office.{docID}.{exp}.{sig}。
func issueOfficeToken(key []byte, docID int64, now time.Time) string {
	exp := strconv.FormatInt(now.Add(officeTokenTTL).Unix(), 10)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(exp + "|" + strconv.FormatInt(docID, 10)))
	sig := hex.EncodeToString(mac.Sum(nil))
	return "office." + strconv.FormatInt(docID, 10) + "." + exp + "." + sig
}

// verifyOfficeToken 校验 token 属于该文档且未过期。
func verifyOfficeToken(key []byte, token string, docID int64) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "office" || parts[1] != strconv.FormatInt(docID, 10) {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || officeNow().Unix() > expUnix {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(parts[2] + "|" + parts[1]))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[3]), []byte(want))
}

// officeDocsOn 开关守卫：关闭时统一 404（不暴露功能存在）。
func (d Deps) officeDocsOn(c *gin.Context) bool {
	if !d.OfficeDocs {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return false
	}
	return true
}

func (d Deps) officeDir() string {
	if d.OfficeDir == "" {
		return "data/docs"
	}
	return d.OfficeDir
}

func (d Deps) officeMaxBytes() int64 {
	if d.OfficeMaxMB <= 0 {
		return officeMaxBytes
	}
	return int64(d.OfficeMaxMB) << 20
}

type officeDoc struct {
	ID        int64
	Name      string
	Ext       string
	SizeBytes int64
	UpdatedAt string
}

const officeDocCols = `id, name, ext, size_bytes, updated_at`

func scanOfficeDoc(row interface{ Scan(...any) error }) (*officeDoc, error) {
	doc := &officeDoc{}
	if err := row.Scan(&doc.ID, &doc.Name, &doc.Ext, &doc.SizeBytes, &doc.UpdatedAt); err != nil {
		return nil, err
	}
	return doc, nil
}

func (d Deps) officePath(doc *officeDoc) string {
	return filepath.Join(d.officeDir(), fmt.Sprintf("%d.%s", doc.ID, doc.Ext))
}

// officeLoad 按 id 取文档元数据（404 已写响应，返回 false）。
func (d Deps) officeLoad(c *gin.Context) (*officeDoc, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id 非法"})
		return nil, false
	}
	doc, err := scanOfficeDoc(d.Store.DB.QueryRowContext(c.Request.Context(),
		`SELECT `+officeDocCols+` FROM office_docs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "文档不存在"})
		return nil, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return nil, false
	}
	return doc, true
}

// ---------------------------------------------------------------------------
// 文档库 CRUD（仅管理员）
// ---------------------------------------------------------------------------

// officeList GET /api/admin/office/docs —— 文档库列表（新→旧）。
func (d Deps) officeList(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	rows, err := d.Store.DB.QueryContext(c.Request.Context(),
		`SELECT `+officeDocCols+` FROM office_docs ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()
	items := []gin.H{}
	for rows.Next() {
		doc, err := scanOfficeDoc(rows)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		items = append(items, gin.H{
			"id": doc.ID, "name": doc.Name, "ext": doc.Ext,
			"size_bytes": doc.SizeBytes, "updated_at": doc.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// officeUpload POST /api/admin/office/docs —— multipart 上传（仅管理员）。
func (d Deps) officeUpload(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可上传文档")
		return
	}
	if !d.readMultipart(c, d.officeMaxBytes()) {
		return
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 file 字段"})
		return
	}
	defer file.Close()

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(header.Filename), "."))
	if !officeExtAllowed[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅支持 docx / pptx / xlsx"})
		return
	}
	name := strings.TrimSpace(header.Filename)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "文件名不能为空"})
		return
	}

	dir := d.officeDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// 先写临时文件（限流已由 readMultipart 承担），ZIP magic 校验通过后再入库
	tmp := filepath.Join(dir, fmt.Sprintf("tmp-%d.%s", time.Now().UnixNano(), ext))
	if err := writeFrom(file, tmp); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer os.Remove(tmp) // rename 成功后此调用为无害 no-op

	st, err := os.Stat(tmp)
	if err != nil || st.Size() == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "文件内容为空"})
		return
	}
	head := make([]byte, 4)
	if f, err := os.Open(tmp); err == nil {
		_, _ = io.ReadFull(f, head)
		f.Close()
		if head[0] != 0x50 || head[1] != 0x4B || head[2] != 0x03 || head[3] != 0x04 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "文件内容不是有效的 Office 文档（应为 OOXML/ZIP 格式）"})
			return
		}
	}

	ctx := c.Request.Context()
	now := repo.NowText()
	var id int64
	if err := d.Store.DB.QueryRowContext(ctx,
		`INSERT INTO office_docs (name, ext, size_bytes, created_by, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		name, ext, st.Size(), pmActorOf(c).ID, now, now).Scan(&id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := os.Rename(tmp, filepath.Join(dir, fmt.Sprintf("%d.%s", id, ext))); err != nil {
		_, _ = d.Store.DB.ExecContext(ctx, `DELETE FROM office_docs WHERE id=?`, id)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "name": name, "size": st.Size()})
}

// officeRename PUT /api/admin/office/docs/:id —— 重命名（扩展名不可变）。
func (d Deps) officeRename(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可管理文档")
		return
	}
	doc, ok := d.officeLoad(c)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name 必填"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if !strings.HasSuffix(strings.ToLower(name), "."+doc.Ext) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "重命名不可改变扩展名（须为 ." + doc.Ext + "）"})
		return
	}
	if _, err := d.Store.DB.ExecContext(c.Request.Context(),
		`UPDATE office_docs SET name=?, updated_at=? WHERE id=?`, name, repo.NowText(), doc.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// officeDelete DELETE /api/admin/office/docs/:id —— 先删记录再删文件（孤儿文件可容忍）。
func (d Deps) officeDelete(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可管理文档")
		return
	}
	doc, ok := d.officeLoad(c)
	if !ok {
		return
	}
	if _, err := d.Store.DB.ExecContext(c.Request.Context(),
		`DELETE FROM office_docs WHERE id=?`, doc.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = os.Remove(d.officePath(doc))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// officeDownload GET /api/admin/office/docs/:id/download —— 原文件下载（attachment）。
func (d Deps) officeDownload(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	doc, ok := d.officeLoad(c)
	if !ok {
		return
	}
	path := d.officePath(doc)
	if _, err := os.Stat(path); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "文件不存在"})
		return
	}
	c.Header("Content-Disposition", "attachment")
	c.File(path)
}

// officeToken GET /api/admin/office/docs/:id/token —— 为编辑器签发 WOPI access_token。
func (d Deps) officeToken(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	doc, ok := d.officeLoad(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"access_token": issueOfficeToken(d.officeKey(), doc.ID, officeNow()),
		"wopi_src":     d.OfficeWOPIOrigin + "/wopi/files/" + strconv.FormatInt(doc.ID, 10),
	})
}

// ---------------------------------------------------------------------------
// Collabora discovery 代理：前端跨域拿不到 /hosting/discovery，由后端代取并解析。
// 结果按编辑动作（action=edit）优先缓存 1 小时——Collabora 版本段的 /browser/{hash}/ 会随升级变化。
// ---------------------------------------------------------------------------

var (
	discoveryMu    sync.Mutex
	discoveryCache map[string]string
	discoveryAt    time.Time
)

// parseDiscovery 解析 discovery XML：扩展名 → 编辑 urlsrc（edit 优先，其次 view）。
func parseDiscovery(xmlData []byte) map[string]string {
	type action struct {
		Ext    string `xml:"ext,attr"`
		Name   string `xml:"name,attr"`
		URLSrc string `xml:"urlsrc,attr"`
	}
	type app struct {
		Actions []action `xml:"action"`
	}
	type discovery struct {
		Apps []app `xml:"app"`
	}
	var d discovery
	if err := xml.Unmarshal(xmlData, &d); err != nil {
		return nil
	}
	rank := map[string]int{"edit": 2, "view": 1}
	type entry struct {
		url  string
		rank int
	}
	best := map[string]entry{}
	for _, a := range d.Apps {
		for _, act := range a.Actions {
			if act.Ext == "" || act.URLSrc == "" || rank[act.Name] == 0 {
				continue // 只认 edit/view（convert 等动作不入编辑映射）
			}
			if cur, ok := best[act.Ext]; !ok || rank[act.Name] > cur.rank {
				best[act.Ext] = entry{act.URLSrc, rank[act.Name]}
			}
		}
	}
	if len(best) == 0 {
		return nil
	}
	out := make(map[string]string, len(best))
	for ext, e := range best {
		out[ext] = e.url
	}
	return out
}

// officeDiscovery GET /api/admin/office/discovery —— 扩展名 → 编辑器 urlsrc。
func (d Deps) officeDiscovery(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	if d.OfficeWOPIOrigin == "" {
		c.JSON(http.StatusBadGateway, gin.H{"error": "未配置 OFFICE_WOPI_ORIGIN"})
		return
	}
	discoveryMu.Lock()
	cached, at := discoveryCache, discoveryAt
	discoveryMu.Unlock()
	if cached != nil && officeNow().Sub(at) < time.Hour {
		c.JSON(http.StatusOK, gin.H{"urls": cached})
		return
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(strings.TrimRight(d.OfficeWOPIOrigin, "/") + "/hosting/discovery")
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法连接 Collabora：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("Collabora discovery 返回 %d", resp.StatusCode)})
		return
	}
	urls := parseDiscovery(body)
	if urls == nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Collabora discovery 应答无法解析"})
		return
	}
	discoveryMu.Lock()
	discoveryCache, discoveryAt = urls, officeNow()
	discoveryMu.Unlock()
	c.JSON(http.StatusOK, gin.H{"urls": urls})
}

// ---------------------------------------------------------------------------
// WOPI Host 端点（Collabora 回调，access_token 鉴权，不走 Bearer）
// ---------------------------------------------------------------------------

// wopiAuth 校验 access_token 与文档，返回文档（401/404 已写响应，返回 nil）。
func (d Deps) wopiAuth(c *gin.Context) *officeDoc {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return nil
	}
	if !verifyOfficeToken(d.officeKey(), c.Query("access_token"), id) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid access_token"})
		return nil
	}
	doc, err := scanOfficeDoc(d.Store.DB.QueryRowContext(c.Request.Context(),
		`SELECT `+officeDocCols+` FROM office_docs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return nil
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return nil
	}
	return doc
}

// wopiFileInfo GET /wopi/files/:id —— WOPI CheckFileInfo（Collabora 需要的最小字段集）。
func (d Deps) wopiFileInfo(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	doc := d.wopiAuth(c)
	if doc == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"BaseFileName":     doc.Name,
		"Size":             doc.SizeBytes,
		"Version":          doc.UpdatedAt,
		"UserCanWrite":     true,
		"UserFriendlyName": "MuTag 管理员",
		"SupportLocks":     false,
		"UserIdentity":     "mutag-admin",
	})
}

// wopiGetContents GET /wopi/files/:id/contents —— 读文件流（attachment）。
func (d Deps) wopiGetContents(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	doc := d.wopiAuth(c)
	if doc == nil {
		return
	}
	path := d.officePath(doc)
	if _, err := os.Stat(path); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.Header("Content-Disposition", "attachment")
	c.File(path)
}

// wopiPutContents POST /wopi/files/:id/contents —— Collabora 编辑保存（body 即文件字节）。
func (d Deps) wopiPutContents(c *gin.Context) {
	if !d.officeDocsOn(c) {
		return
	}
	doc := d.wopiAuth(c)
	if doc == nil {
		return
	}
	max := d.officeMaxBytes()
	path := d.officePath(doc)
	tmp := path + ".tmp"
	saved, err := os.Create(tmp)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// 限读 max+1 字节：读满即说明超限（errTooLarge 仅作语义标记，io.LimitReader 不会产生它）
	_, copyErr := io.Copy(saved, io.LimitReader(c.Request.Body, max+1))
	saved.Close()
	st, statErr := os.Stat(tmp)
	if (copyErr == nil && statErr == nil && st.Size() > max) || copyErr == errTooLarge {
		_ = os.Remove(tmp)
		c.JSON(http.StatusBadRequest, gin.H{"error": "保存内容超限"})
		return
	}
	if copyErr != nil {
		_ = os.Remove(tmp)
		c.JSON(http.StatusInternalServerError, gin.H{"error": copyErr.Error()})
		return
	}
	if statErr != nil || st.Size() == 0 {
		_ = os.Remove(tmp)
		c.JSON(http.StatusBadRequest, gin.H{"error": "保存内容为空"})
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if _, err := d.Store.DB.ExecContext(c.Request.Context(),
		`UPDATE office_docs SET size_bytes=?, updated_at=? WHERE id=?`,
		st.Size(), repo.NowText(), doc.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
