package api

// 工具箱 API 单测：参数校验矩阵（离线秒级，fake 工具）+ 真实工具 e2e（缺失自动 skip）。
// 矩阵：缺 file / 非 png / 坏 magic / 缺 rects / 越界 rects / 超限 413 / 单飞行 409 /
// 未知 jobID 404 / 无 token 401 / 未启用 503。

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mutag/backend/internal/toolbox"
)

// newToolboxRouter 带工具箱的测试路由（fake 工具路径 + TempDir 工作目录）。
func newToolboxRouter(t *testing.T, tb *toolbox.ToolBox) *ginRouter {
	t.Helper()
	gr := newTestRouter(t)
	gr.deps.Toolbox = tb
	gr.r = NewRouter(gr.deps)
	return gr
}

// writeFakeScript 生成可执行 shell 脚本（fake 工具）。
func writeFakeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/bash\n"+body), 0o755); err != nil {
		t.Fatalf("写 fake 脚本: %v", err)
	}
	return p
}

// multipartBody 组 multipart 表单。
func multipartBody(t *testing.T, fields map[string]string, fileField, fileName string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("WriteField: %v", err)
		}
	}
	part, err := w.CreateFormFile(fileField, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("part write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return &buf, w.FormDataContentType()
}

func doMultipart(gr *ginRouter, method, path string, body *bytes.Buffer, ctype string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", ctype)
	w := httptest.NewRecorder()
	gr.r.ServeHTTP(w, req)
	return w
}

func tinyPNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func TestToolboxDisabled(t *testing.T) {
	gr := newTestRouter(t) // deps.Toolbox = nil
	w := gr.do(t, http.MethodGet, "/api/admin/toolbox/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status code=%d", w.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	if st["image_available"] != false || st["video_available"] != false || st["reason"] == "" {
		t.Fatalf("未启用探测应双 false + reason: %v", st)
	}
	if w := gr.do(t, http.MethodPost, "/api/admin/toolbox/image/remove", "{}"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("未启用 image/remove 应 503: %d", w.Code)
	}
}

func TestToolboxImageValidation(t *testing.T) {
	dir := t.TempDir()
	fake := writeFakeScript(t, dir, "fake-iopaint", `
img=""; out=""; prev=""
for a in "$@"; do
  case "$prev" in --image) img="$a";; --output) out="$a";; esac
  prev="$a"
done
mkdir -p "$out" && cp "$img"/input.png "$out"/input.png
`)
	tb := toolbox.New(toolbox.Options{
		IOPaintBin: fake, VSRPython: filepath.Join(dir, "no-python"),
		VSRRepo: filepath.Join(dir, "no-repo"), Workdir: filepath.Join(dir, "work"),
		MaxImageMB: 1, MaxVideoMB: 500,
		ImageTimeoutSec: 60, VideoTimeoutSec: 60, RetentionHours: 24,
	})
	gr := newToolboxRouter(t, tb)
	pngData := tinyPNG(t, 64, 48, color.White)

	t.Run("缺file", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":5,"h":5}]`}, "other", "x.png", pngData)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
		}
	})
	t.Run("非png扩展名", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":5,"h":5}]`}, "file", "x.jpg", pngData)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("坏magic", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":5,"h":5}]`}, "file", "x.png", []byte("not-a-png"))
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("缺rects", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{}, "file", "x.png", pngData)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("越界rects", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":999,"h":5}]`}, "file", "x.png", pngData)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("超限413", func(t *testing.T) {
		big := bytes.Repeat([]byte("x"), 2<<20) // 2MB > MaxImageMB 1
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":5,"h":5}]`}, "file", "x.png", big)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct); w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("成功链路(fake工具)", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":0,"y":0,"w":10,"h":10}]`}, "file", "photo.png", pngData)
		w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct)
		if w.Code != 200 {
			t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
		}
		if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "_clean.png") {
			t.Fatalf("Content-Disposition 不符: %q", cd)
		}
		if got, err := png.Decode(bytes.NewReader(w.Body.Bytes())); err != nil || got.Bounds().Dx() != 64 {
			t.Fatalf("成品不可解码或尺寸不符: %v", err)
		}
	})
}

func TestToolboxVideoValidation(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	_ = os.MkdirAll(filepath.Join(repo, "backend"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "backend", "main.py"), []byte(""), 0o644)
	fake := writeFakeScript(t, dir, "fake-python", `echo "Processing time: 1 seconds"`)
	tb := toolbox.New(toolbox.Options{
		IOPaintBin: filepath.Join(dir, "no-iopaint"), VSRPython: fake, VSRRepo: repo,
		Workdir: filepath.Join(dir, "work"), MaxImageMB: 30, MaxVideoMB: 1,
		ImageTimeoutSec: 60, VideoTimeoutSec: 60, RetentionHours: 24,
	})
	gr := newToolboxRouter(t, tb)
	region := map[string]string{"region": `{"x":0,"y":190,"w":320,"h":50}`}
	fakeMP4 := []byte("fakevideo")

	t.Run("非法扩展名", func(t *testing.T) {
		buf, ct := multipartBody(t, region, "file", "x.gif", fakeMP4)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/video/jobs", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("非法region", func(t *testing.T) {
		buf, ct := multipartBody(t, map[string]string{"region": `{"x":0,"y":0,"w":0,"h":0}`}, "file", "x.mp4", fakeMP4)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/video/jobs", buf, ct); w.Code != 400 {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("未知jobID_404", func(t *testing.T) {
		if w := gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs/wmv_nope", ""); w.Code != 404 {
			t.Fatalf("code=%d", w.Code)
		}
		if w := gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs/../../etc", ""); w.Code != 404 {
			t.Fatalf("路径穿越应 404: %d", w.Code)
		}
	})
	t.Run("单飞行409与取消", func(t *testing.T) {
		buf, ct := multipartBody(t, region, "file", "a.mp4", fakeMP4)
		w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/video/jobs", buf, ct)
		if w.Code != 200 {
			t.Fatalf("创建 code=%d body=%s", w.Code, w.Body.String())
		}
		var created struct {
			JobID string `json:"job_id"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &created)

		// running 中再提交 → 409
		buf2, ct2 := multipartBody(t, region, "file", "b.mp4", fakeMP4)
		if w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/video/jobs", buf2, ct2); w.Code != http.StatusConflict {
			t.Fatalf("单飞行应 409: %d body=%s", w.Code, w.Body.String())
		}
		// 未完成时下载 → 400
		if w := gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs/"+created.JobID+"/result", ""); w.Code != 400 {
			t.Fatalf("未完成下载应 400: %d", w.Code)
		}
		// 取消
		if w := gr.do(t, http.MethodPost, "/api/admin/toolbox/video/jobs/"+created.JobID+"/cancel", ""); w.Code != 200 {
			t.Fatalf("取消 code=%d", w.Code)
		}
		if w := gr.do(t, http.MethodPost, "/api/admin/toolbox/video/jobs/"+created.JobID+"/cancel", ""); w.Code != 400 {
			t.Fatalf("重复取消应 400: %d", w.Code)
		}
		// 列表含该任务
		w = gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), created.JobID) {
			t.Fatalf("列表应含任务: %d %s", w.Code, w.Body.String())
		}
	})
}

func TestToolboxAuth401(t *testing.T) {
	gr := newTestRouterWithPassword(t, "test-pw")
	w := gr.do(t, http.MethodGet, "/api/admin/toolbox/status", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无 token 应 401: %d", w.Code)
	}
}

// 真实工具 e2e：本机装了才跑（skip 守卫对齐 MUTAG_TEST_PG_DSN 风格）。
func realToolbox(t *testing.T) *toolbox.ToolBox {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("无 HOME")
	}
	iopaint := filepath.Join(home, ".venvs/iopaint/bin/iopaint")
	vsrPy := filepath.Join(home, ".venvs/vsr/bin/python")
	vsrRepo := filepath.Join(home, "tools/video-subtitle-remover")
	if _, err := os.Stat(iopaint); err != nil {
		t.Skip("iopaint 未安装")
	}
	dir := t.TempDir()
	return toolbox.New(toolbox.Options{
		IOPaintBin: iopaint, VSRPython: vsrPy, VSRRepo: vsrRepo,
		Workdir: filepath.Join(dir, "work"), MaxImageMB: 30, MaxVideoMB: 500,
		ImageTimeoutSec: 120, VideoTimeoutSec: 300, RetentionHours: 24,
	})
}

func TestE2EToolboxImage(t *testing.T) {
	tb := realToolbox(t)
	gr := newToolboxRouter(t, tb)
	pngData := tinyPNG(t, 64, 64, color.RGBA{R: 30, G: 144, B: 255, A: 255})
	buf, ct := multipartBody(t, map[string]string{"rects": `[{"x":20,"y":20,"w":20,"h":20}]`}, "file", "e2e.png", pngData)
	w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/image/remove", buf, ct)
	if w.Code != 200 {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	if got, err := png.Decode(bytes.NewReader(w.Body.Bytes())); err != nil || got.Bounds().Dx() != 64 {
		t.Fatalf("成品不可解码: %v", err)
	}
	if bytes.Equal(w.Body.Bytes(), pngData) {
		t.Fatal("成品与输入逐字节相同（未生效）")
	}
}

func TestE2EToolboxVideo(t *testing.T) {
	tb := realToolbox(t)
	if tb.Probe().VideoAvailable != true {
		t.Skip("VSR 未安装")
	}
	// VSR 每次运行都会重写仓库内权重合并产物（merge 幂等检查有缺陷），仓库不可写时必然失败——
	// Claude 沙箱拒写 ~/tools 就是这一场景；真跑需在可写环境（终端/CI 无工具时已 skip）
	probe := filepath.Join(tb.VSRRepo, ".wtest")
	if err := os.WriteFile(probe, []byte("x"), 0o644); err != nil {
		t.Skipf("VSR 仓库不可写（沙箱限制）: %v", err)
	}
	_ = os.Remove(probe)
	sample := filepath.Join("..", "..", "testdata", "toolbox", "sample_2s.mp4")
	raw, err := os.ReadFile(sample)
	if err != nil {
		t.Skipf("testdata 缺 sample_2s.mp4: %v", err)
	}
	gr := newToolboxRouter(t, tb)
	buf, ct := multipartBody(t, map[string]string{"region": `{"x":0,"y":170,"w":320,"h":70}`}, "file", "sample_2s.mp4", raw)
	w := doMultipart(gr, http.MethodPost, "/api/admin/toolbox/video/jobs", buf, ct)
	if w.Code != 200 {
		t.Fatalf("创建 code=%d body=%s", w.Code, w.Body.String())
	}
	var created struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)

	// 轮询到终态（含模型加载 + CPU 推理，本机实测约 30~60 秒）
	deadline := time.Now().Add(240 * time.Second)
	var status map[string]any
	for time.Now().Before(deadline) {
		rw := gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs/"+created.JobID, "")
		status = map[string]any{}
		_ = json.Unmarshal(rw.Body.Bytes(), &status)
		s, _ := status["status"].(string)
		if s == "done" || s == "error" || s == "canceled" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if status["status"] != "done" {
		t.Fatalf("任务未完成: %v", status)
	}
	if rw := gr.do(t, http.MethodGet, "/api/admin/toolbox/video/jobs/"+created.JobID+"/result", ""); rw.Code != 200 || rw.Body.Len() == 0 {
		t.Fatalf("成品下载: code=%d size=%d", rw.Code, rw.Body.Len())
	}
}
