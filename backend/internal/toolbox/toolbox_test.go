package toolbox

// 单测：~ 展开 / env 覆盖 / 并发闸门 / 探测 / 蒙版像素级断言。
// 全部离线秒级，不依赖真实工具。

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"mutag/backend/internal/config"
)

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("无 HOME: %v", err)
	}
	cases := []struct{ in, want string }{
		{"", ""},
		{"data/toolbox", "data/toolbox"},
		{"~/x", filepath.Join(home, "x")},
		{"~/", home}, // Join(home, "") 的结果：home 本身（尾分隔符被清理）
	}
	for _, c := range cases {
		if got := expandHome(c.in); got != c.want {
			t.Fatalf("expandHome(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestToolboxEnvOverride(t *testing.T) {
	t.Setenv("TOOLBOX_IOPAINT", "/fake/iopaint")
	t.Setenv("TOOLBOX_WORKDIR", "/fake/workdir")
	t.Setenv("TOOLBOX_MAX_IMAGE_MB", "7")
	t.Setenv("TOOLBOX_IMAGE_TIMEOUT_SEC", "11")
	cfg := config.Load()
	tb := New(Options{
		IOPaintBin: cfg.ToolboxIOPaint, VSRPython: cfg.ToolboxVSRPython,
		VSRRepo: cfg.ToolboxVSRRepo, Workdir: cfg.ToolboxWorkdir,
		MaxImageMB: cfg.ToolboxMaxImageMB, MaxVideoMB: cfg.ToolboxMaxVideoMB,
		ImageTimeoutSec: cfg.ToolboxImageTimeoutSec, VideoTimeoutSec: cfg.ToolboxVideoTimeoutSec,
		RetentionHours: cfg.ToolboxRetentionHours,
	})
	if tb.IOPaintBin != "/fake/iopaint" || tb.Workdir != "/fake/workdir" {
		t.Fatalf("env 覆盖失败: iopaint=%q workdir=%q", tb.IOPaintBin, tb.Workdir)
	}
	if tb.MaxImageMB != 7 || tb.ImageTimeout != 11*1e9 {
		t.Fatalf("env 覆盖失败: maxMB=%d timeout=%s", tb.MaxImageMB, tb.ImageTimeout)
	}
	if tb.Jobs == nil {
		t.Fatal("New 未创建注册表")
	}
}

func TestAcquireImage(t *testing.T) {
	tb := New(Options{Workdir: t.TempDir()})
	r1 := tb.AcquireImage()
	r2 := tb.AcquireImage()
	if r1 == nil || r2 == nil {
		t.Fatal("前两个名额应能获取")
	}
	if tb.AcquireImage() != nil {
		t.Fatal("第 3 个名额应被拒（容量 2）")
	}
	r1()
	if tb.AcquireImage() == nil {
		t.Fatal("释放后应能再获取")
	}
}

func TestProbe(t *testing.T) {
	dir := t.TempDir()
	fake := New(Options{
		IOPaintBin: filepath.Join(dir, "no-iopaint"),
		VSRPython:  filepath.Join(dir, "no-python"),
		VSRRepo:    filepath.Join(dir, "no-repo"),
		Workdir:    filepath.Join(dir, "work"),
	})
	st := fake.Probe()
	if st.ImageAvailable || st.VideoAvailable || st.Reason != "" {
		t.Fatalf("伪路径探测应全不可用: %+v", st)
	}

	// 真实本机路径：断言 Probe 与 os.Stat 一致（存在与否都不算失败）
	real := New(Options{
		IOPaintBin: expandHome("~/.venvs/iopaint/bin/iopaint"),
		VSRPython:  expandHome("~/.venvs/vsr/bin/python"),
		VSRRepo:    expandHome("~/tools/video-subtitle-remover"),
		Workdir:    dir,
	})
	st = real.Probe()
	if st.ImageAvailable != fileExists(real.IOPaintBin) {
		t.Fatalf("图片探测与 Stat 不一致: %+v", st)
	}
	if st.VideoAvailable != (fileExists(real.VSRPython) && fileExists(filepath.Join(real.VSRRepo, "backend", "main.py"))) {
		t.Fatalf("视频探测与 Stat 不一致: %+v", st)
	}

	// nil 指针安全（Deps.Toolbox == nil 的未启用形态）
	var nilTB *ToolBox
	if s := nilTB.Probe(); s.ImageAvailable || s.VideoAvailable || s.Reason == "" {
		t.Fatalf("nil 探测应双 false + reason: %+v", s)
	}
}

func TestMaskPNG(t *testing.T) {
	rects := []Rect{
		{X: 10, Y: 10, W: 100, H: 50},
		{X: 400, Y: 300, W: 200, H: 200}, // 右下越界 → 裁剪到 512×384
	}
	data, err := BuildMaskPNG(512, 384, rects)
	if err != nil {
		t.Fatalf("BuildMaskPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if img.Bounds() != image.Rect(0, 0, 512, 384) {
		t.Fatalf("尺寸不符: %v", img.Bounds())
	}
	gray := img.(*image.Gray)
	check := func(x, y int, want uint8, what string) {
		if got := gray.GrayAt(x, y).Y; got != want {
			t.Fatalf("%s: (%d,%d)=%d want %d", what, x, y, got, want)
		}
	}
	check(5, 5, 0, "矩形外应全黑")
	check(50, 30, 255, "矩形 1 内应全白")
	check(9, 10, 0, "矩形 1 左边界外应黑")
	check(450, 350, 255, "矩形 2 内应全白")
	check(511, 383, 255, "矩形 2 越界裁剪后仍应白")
	check(399, 350, 0, "矩形 2 左边界外应黑")

	if _, err := BuildMaskPNG(0, 10, nil); err == nil {
		t.Fatal("非法尺寸应报错")
	}
}
