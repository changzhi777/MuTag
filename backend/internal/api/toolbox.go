// Package api 工具箱：本机外接去水印工具的探测与执行端点（规划 .claude/plan/toolbox-watermark.md）。
// 全部挂在 /api/admin/toolbox/*（adminAuth 之内，无匿名访问）；工具只装在开发机，
// 未启用（Deps.Toolbox == nil）时 status 返回双 false、其余端点 503——前端呈「不可用」禁用态。
// 这是后端第一组 multipart 端点：gin 的 MaxMultipartMemory 只是内存阈值不是上限，
// 上限必须显式 http.MaxBytesReader（坑 7.12）。
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image" // 均经 DecodeConfig 使用；png 以下划线导入注册解码器
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/toolbox"
)

var pngMagic = []byte{0x89, 'P', 'N', 'G'}

// toolboxStatus GET /api/admin/toolbox/status —— 工具可用性探测（毫秒级 os.Stat）。
func (d Deps) toolboxStatus(c *gin.Context) {
	c.JSON(200, d.Toolbox.Probe()) // nil 指针安全：Probe 内部兜底双 false + reason
}

// toolboxImageRemove POST /api/admin/toolbox/image/remove —— 图片去水印（同步二进制直返）。
// 请求：multipart file（仅 .png）+ rects（JSON 数组 [{x,y,w,h}] 自然像素）。
// 响应：200 = 成品 PNG 字节（Content-Disposition: attachment）；失败 = JSON error（前端按 Content-Type 区分）。
func (d Deps) toolboxImageRemove(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	tb := d.Toolbox
	release := tb.AcquireImage() // 并发闸门容量 2，满 → 409
	if release == nil {
		c.JSON(409, gin.H{"error": "图片处理并发已满，请稍后再试"})
		return
	}
	defer release()

	if !d.readMultipart(c, int64(tb.MaxImageMB)<<20) {
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(400, gin.H{"error": "缺少文件字段 file"})
		return
	}
	if !strings.EqualFold(filepath.Ext(fh.Filename), ".png") {
		c.JSON(400, gin.H{"error": "仅支持 PNG——请走页面上传（前端会自动转 PNG）"})
		return
	}
	src, err := fh.Open()
	if err != nil {
		c.JSON(400, gin.H{"error": "读取上传文件失败"})
		return
	}
	defer src.Close()

	head := make([]byte, 8)
	if _, err := io.ReadFull(src, head); err != nil || !bytes.Equal(head[:4], pngMagic) {
		c.JSON(400, gin.H{"error": "文件内容不是 PNG（magic 校验失败）"})
		return
	}

	// 工作目录：data/toolbox/wmi-*/{in,mask,out}，请求结束整体删除
	_ = os.MkdirAll(tb.Workdir, 0o755)
	tmpDir, err := os.MkdirTemp(tb.Workdir, "wmi-")
	if err != nil {
		c.JSON(500, gin.H{"error": "创建工作目录失败: " + err.Error()})
		return
	}
	defer os.RemoveAll(tmpDir)

	for _, sub := range []string{"in", "mask", "out"} {
		if err := os.MkdirAll(filepath.Join(tmpDir, sub), 0o755); err != nil {
			c.JSON(500, gin.H{"error": "创建工作子目录失败: " + err.Error()})
			return
		}
	}
	// 先完整落盘（头部字节 + 剩余流）——前置校验消费过 src，直接写 src 会得到残缺文件
	inPath := filepath.Join(tmpDir, "in", "input.png")
	if err := writeFrom(io.MultiReader(bytes.NewReader(head), src), inPath); err != nil {
		c.JSON(500, gin.H{"error": "落盘失败: " + err.Error()})
		return
	}
	// 从落盘文件解析自然宽高
	cfgF, err := os.Open(inPath)
	if err != nil {
		c.JSON(500, gin.H{"error": "读取落盘文件失败: " + err.Error()})
		return
	}
	cfg, _, err := image.DecodeConfig(cfgF)
	cfgF.Close()
	if err != nil {
		c.JSON(400, gin.H{"error": "PNG 解析失败: " + err.Error()})
		return
	}
	var rects []toolbox.Rect
	if err := json.Unmarshal([]byte(c.PostForm("rects")), &rects); err != nil {
		c.JSON(400, gin.H{"error": "rects 字段须为 JSON 数组 [{x,y,w,h}]"})
		return
	}
	if len(rects) == 0 || len(rects) > 20 {
		c.JSON(400, gin.H{"error": "蒙版需 1~20 个矩形"})
		return
	}
	for _, r := range rects {
		if r.W <= 0 || r.H <= 0 {
			c.JSON(400, gin.H{"error": "矩形宽高须为正数"})
			return
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > cfg.Width || r.Y+r.H > cfg.Height {
			c.JSON(400, gin.H{"error": fmt.Sprintf("矩形越界（图片 %dx%d）", cfg.Width, cfg.Height)})
			return
		}
	}

	// 蒙版落盘（in/ 已在上方创建并落盘原图；out/ 由 RunImageRemoval 创建）
	mask, err := toolbox.BuildMaskPNG(cfg.Width, cfg.Height, rects)
	if err != nil {
		c.JSON(500, gin.H{"error": "蒙版生成失败: " + err.Error()})
		return
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "mask", "input.png"), mask, 0o644); err != nil {
		c.JSON(500, gin.H{"error": "蒙版落盘失败: " + err.Error()})
		return
	}

	result, err := tb.RunImageRemoval(c.Request.Context(),
		filepath.Join(tmpDir, "in"), filepath.Join(tmpDir, "mask"), filepath.Join(tmpDir, "out"))
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	data, err := os.ReadFile(result)
	if err != nil {
		c.JSON(500, gin.H{"error": "读取结果失败: " + err.Error()})
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": cleanDownloadName(fh.Filename, "image") + "_clean.png",
	}))
	c.Data(200, "image/png", data)
}

// toolboxVideoCreate POST /api/admin/toolbox/video/jobs —— 创建视频去字幕任务（异步，单飞行）。
func (d Deps) toolboxVideoCreate(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	tb := d.Toolbox
	if !d.readMultipart(c, int64(tb.MaxVideoMB)<<20) {
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(400, gin.H{"error": "缺少文件字段 file"})
		return
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	switch ext {
	case ".mp4", ".mov", ".m4v", ".mkv", ".avi":
	default:
		c.JSON(400, gin.H{"error": "仅支持 MP4/MOV/M4V/MKV/AVI"})
		return
	}
	var region toolbox.Rect
	if err := json.Unmarshal([]byte(c.PostForm("region")), &region); err != nil {
		c.JSON(400, gin.H{"error": "region 字段须为 JSON {x,y,w,h}"})
		return
	}
	if region.W <= 0 || region.H <= 0 || region.X < 0 || region.Y < 0 ||
		region.X+region.W > 1_000_000 || region.Y+region.H > 1_000_000 {
		c.JSON(400, gin.H{"error": "字幕区域坐标非法"})
		return
	}

	_ = os.MkdirAll(tb.Workdir, 0o755)
	tmp, err := os.CreateTemp(tb.Workdir, "wmv-upload-*"+ext)
	if err != nil {
		c.JSON(500, gin.H{"error": "创建上传临时文件失败: " + err.Error()})
		return
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // Create 内被 rename 后此删为空操作
	src, err := fh.Open()
	if err != nil {
		c.JSON(400, gin.H{"error": "读取上传文件失败"})
		return
	}
	if err := writeFrom(src, tmpName); err != nil {
		src.Close()
		c.JSON(500, gin.H{"error": "落盘失败: " + err.Error()})
		return
	}
	src.Close()

	job, err := tb.Jobs.Create(c.Request.Context(), tmpName, fh.Filename, ext, region)
	if err != nil {
		var re *toolbox.RunningError
		if errors.As(err, &re) {
			c.JSON(409, gin.H{"error": "已有视频任务在运行，请等待完成或取消", "running_job_id": re.ID})
			return
		}
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	snap := job.Snapshot()
	c.JSON(200, gin.H{"job_id": snap["job_id"], "status": snap["status"]})
}

// toolboxVideoJobs GET /api/admin/toolbox/video/jobs —— 任务列表（页面刷新恢复现场用）。
func (d Deps) toolboxVideoJobs(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	jobs := d.Toolbox.Jobs.List()
	items := make([]map[string]any, 0, len(jobs))
	for _, j := range jobs {
		items = append(items, j.Snapshot())
	}
	c.JSON(200, gin.H{"items": items})
}

// toolboxVideoStatus GET /api/admin/toolbox/video/jobs/:jobID —— 单任务状态。
func (d Deps) toolboxVideoStatus(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	job, err := d.Toolbox.Jobs.Get(c.Param("jobID"))
	if err != nil {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, job.Snapshot())
}

// toolboxVideoCancel POST /api/admin/toolbox/video/jobs/:jobID/cancel —— 取消（杀进程组）。
func (d Deps) toolboxVideoCancel(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	if _, err := d.Toolbox.Jobs.Get(c.Param("jobID")); err != nil {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	if !d.Toolbox.Jobs.Cancel(c.Param("jobID")) {
		c.JSON(400, gin.H{"error": "任务已结束，无法取消"})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// toolboxVideoResult GET /api/admin/toolbox/video/jobs/:jobID/result —— 成品 mp4 下载。
func (d Deps) toolboxVideoResult(c *gin.Context) {
	if d.Toolbox == nil {
		c.JSON(503, gin.H{"error": "工具箱未启用"})
		return
	}
	job, err := d.Toolbox.Jobs.Get(c.Param("jobID"))
	if err != nil {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	snap := job.Snapshot()
	if snap["status"] != toolbox.StatusDone {
		c.JSON(400, gin.H{"error": "任务尚未完成，无成品可下载"})
		return
	}
	// 锁内取成品路径与下载名（src_name 永不进 argv，只做下载命名）
	path, name := d.Toolbox.Jobs.ResultInfo(c.Param("jobID"))
	if path == "" {
		c.JSON(404, gin.H{"error": "成品文件不存在（可能已被清理）"})
		return
	}
	if _, err := os.Stat(path); err != nil {
		c.JSON(404, gin.H{"error": "成品文件不存在（可能已被清理）"})
		return
	}
	c.FileAttachment(path, name)
}

// readMultipart 统一上传上限闸门：超限 413、解析失败 400。返回是否继续。
func (d Deps) readMultipart(c *gin.Context, maxBytes int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			c.JSON(413, gin.H{"error": fmt.Sprintf("上传超过上限（%dMB）", mbe.Limit>>20+1)})
			return false
		}
		c.JSON(400, gin.H{"error": "multipart 解析失败: " + err.Error()})
		return false
	}
	return true
}

// writeFrom 把已打开的读取流写到目标路径。
func writeFrom(r io.Reader, dst string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, r)
	return err
}

// cleanDownloadName 下载文件名净化：去路径、去引号、空则回落默认。
func cleanDownloadName(name, fallback string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.TrimSpace(strings.ReplaceAll(base, "\"", ""))
	if base == "" || base == "." || base == "/" {
		return fallback
	}
	return base
}
