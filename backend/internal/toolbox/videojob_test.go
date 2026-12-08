package toolbox

// imagejob / videojob 单测：fake 脚本代替真实工具（离线秒级）。
// fake iopaint：把收到的 argv 记进 $FAKE_ARGS，并模拟「读 in/ → 写 out/ 同名文件」。
// fake python：打印关键日志行（耗时/设备/异常），参数与 cwd 记进 $FAKE_ARGS。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeScript 生成可执行脚本并返回其路径。
func writeFakeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/bash\n"+body), 0o755); err != nil {
		t.Fatalf("写 fake 脚本: %v", err)
	}
	return p
}

func testOptions(dir string) Options {
	return Options{
		IOPaintBin: filepath.Join(dir, "no-iopaint"), // 各测试自行覆盖
		VSRPython:  filepath.Join(dir, "no-python"),
		VSRRepo:    filepath.Join(dir, "no-repo"),
		Workdir:    filepath.Join(dir, "work"),
		MaxImageMB: 30, MaxVideoMB: 500,
		ImageTimeoutSec: 120, VideoTimeoutSec: 60, RetentionHours: 24,
	}
}

func TestImageJobArgsAndCollect(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	fake := writeFakeScript(t, dir, "fake-iopaint", `
echo "$*" >> "$FAKE_ARGS"
img=""; mask=""; out=""
prev=""
for a in "$@"; do
  case "$prev" in
    --image) img="$a";;
    --mask) mask="$a";;
    --output) out="$a";;
  esac
  prev="$a"
done
mkdir -p "$out"
cp "$img"/input.png "$out"/input.png
`)
	in := filepath.Join(dir, "in")
	mask := filepath.Join(dir, "mask")
	out := filepath.Join(dir, "out")
	_ = os.MkdirAll(in, 0o755)
	_ = os.WriteFile(filepath.Join(in, "input.png"), []byte("fakepng"), 0o644)
	_ = os.MkdirAll(mask, 0o755)
	_ = os.WriteFile(filepath.Join(mask, "input.png"), []byte("fakemask"), 0o644)

	tb := New(testOptions(dir))
	tb.IOPaintBin = fake
	t.Setenv("FAKE_ARGS", argsFile)

	got, err := tb.RunImageRemoval(context.Background(), in, mask, out)
	if err != nil {
		t.Fatalf("RunImageRemoval: %v", err)
	}
	if !strings.HasSuffix(got, filepath.Join("out", "input.png")) {
		t.Fatalf("输出路径不符: %q", got)
	}
	if data, _ := os.ReadFile(got); string(data) != "fakepng" {
		t.Fatalf("输出内容不符: %q", data)
	}
	args, _ := os.ReadFile(argsFile)
	for _, want := range []string{"--model lama", "--device cpu", "--image", "--mask", "--output"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("argv 缺 %q: %s", want, args)
		}
	}

	// 多输出 → error
	_ = os.WriteFile(filepath.Join(out, "extra.png"), []byte("x"), 0o644)
	if _, err := tb.RunImageRemoval(context.Background(), in, mask, out); err == nil {
		t.Fatal("多文件输出应报错")
	}
}

func TestImageJobTimeout(t *testing.T) {
	dir := t.TempDir()
	fake := writeFakeScript(t, dir, "fake-iopaint-slow", `sleep 30`)
	o := testOptions(dir)
	o.ImageTimeoutSec = 1
	tb := New(o)
	tb.IOPaintBin = fake
	in, mask, out := filepath.Join(dir, "in"), filepath.Join(dir, "mask"), filepath.Join(dir, "out")
	_ = os.MkdirAll(in, 0o755)
	_ = os.MkdirAll(mask, 0o755)

	start := time.Now()
	_, err := tb.RunImageRemoval(context.Background(), in, mask, out)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("应超时报错: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("超时未生效（挂了 30 秒）")
	}
}

func TestVideoJobLogParsing(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	repo := filepath.Join(dir, "repo")
	_ = os.MkdirAll(filepath.Join(repo, "backend"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "backend", "main.py"), []byte(""), 0o644)
	fake := writeFakeScript(t, dir, "fake-python", `
echo "$*" >> "$FAKE_ARGS"
echo "cwd=$(pwd)" >> "$FAKE_ARGS"
echo "Subtitle removal model: STTN Smart Erase (MPS)"
sleep 0.2
echo "Processing time: 5 seconds"
echo "[Complete] Subtitles removed. Output saved"
out=""; prev=""
for a in "$@"; do
  case "$prev" in -o) out="$a";; esac
  prev="$a"
done
mkdir -p "$(dirname "$out")" && echo fake > "$out"
`)
	src := filepath.Join(dir, "src.mp4")
	_ = os.WriteFile(src, []byte("fakevideo"), 0o644)

	o := testOptions(dir)
	o.VSRPython = fake
	o.VSRRepo = repo
	o.Workdir = filepath.Join(dir, "work")
	tb := New(o)
	t.Setenv("FAKE_ARGS", argsFile)

	job, err := tb.Jobs.Create(context.Background(), src, "clip.mp4", ".mp4", Rect{X: 0, Y: 190, W: 320, H: 50})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !jobIDRe.MatchString(job.ID) {
		t.Fatalf("jobID 形态不符: %q", job.ID)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if job.isTerminal() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if job.Status != StatusDone {
		t.Fatalf("应 done: %+v log=%v", job.Snapshot(), job.LogTail)
	}
	if job.ProcessingSeconds != 5 || job.Device != "MPS" {
		t.Fatalf("日志解析失败: seconds=%d device=%q", job.ProcessingSeconds, job.Device)
	}
	args, _ := os.ReadFile(argsFile)
	sargs := string(args)
	for _, want := range []string{"-i", "input.mp4", "-o", "--inpaint-mode sttn-auto", "-c 190 240 0 320"} {
		if !strings.Contains(sargs, want) {
			t.Fatalf("argv 缺 %q: %s", want, sargs)
		}
	}
	if !strings.Contains(sargs, "cwd="+repo) {
		t.Fatalf("cwd 未钉在仓库根: %s", sargs)
	}
	path, name := tb.Jobs.ResultInfo(job.ID)
	if path == "" || name != "clip_clean.mp4" {
		t.Fatalf("ResultInfo: %q %q", path, name)
	}
}

func TestVideoJobErrorLine(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	_ = os.MkdirAll(filepath.Join(repo, "backend"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "backend", "main.py"), []byte(""), 0o644)
	// exit 0 但日志带内部异常（坑 7.5：吞异常）→ 必须 error 态
	fake := writeFakeScript(t, dir, "fake-python-err", `
echo "Error during video processing: 'NoneType' object is not subscriptable"
`)
	src := filepath.Join(dir, "src.mp4")
	_ = os.WriteFile(src, []byte("v"), 0o644)
	o := testOptions(dir)
	o.VSRPython = fake
	o.VSRRepo = repo
	tb := New(o)
	job, err := tb.Jobs.Create(context.Background(), src, "a.mp4", ".mp4", Rect{X: 0, Y: 0, W: 10, H: 10})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if job.isTerminal() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if job.Status != StatusError || !strings.Contains(job.Error, "Error during video processing") {
		t.Fatalf("吞异常应判 error: %+v", job.Snapshot())
	}
}

func TestVideoJobCancelAndSingleFlight(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	_ = os.MkdirAll(filepath.Join(repo, "backend"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "backend", "main.py"), []byte(""), 0o644)
	fake := writeFakeScript(t, dir, "fake-python-slow", `sleep 30`)
	src := filepath.Join(dir, "src.mp4")
	_ = os.WriteFile(src, []byte("v"), 0o644)
	o := testOptions(dir)
	o.VSRPython = fake
	o.VSRRepo = repo
	tb := New(o)

	job, err := tb.Jobs.Create(context.Background(), src, "a.mp4", ".mp4", Rect{X: 0, Y: 0, W: 10, H: 10})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// 单飞行：running 中再建 → RunningError
	if _, err := tb.Jobs.Create(context.Background(), src, "b.mp4", ".mp4", Rect{X: 0, Y: 0, W: 10, H: 10}); err == nil {
		t.Fatal("单飞行未生效")
	} else if re, ok := err.(*RunningError); !ok || re.ID != job.ID {
		t.Fatalf("错误类型/ID 不符: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if job.Snapshot()["status"] == StatusProcessing {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !tb.Jobs.Cancel(job.ID) {
		t.Fatal("Cancel 应成功")
	}
	if tb.Jobs.Cancel(job.ID) {
		t.Fatal("已终态再 Cancel 应返回 false")
	}
	snap := job.Snapshot()
	if snap["status"] != StatusCanceled {
		t.Fatalf("应 canceled: %+v", snap)
	}
	// 进程组应已死：杀完轮询后子进程退出
	if job.cmd.Process != nil {
		done := make(chan struct{})
		go func() { _, _ = job.cmd.Process.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("子进程未被击杀")
		}
	}
}

// fake 脚本兜底：未知解释器形态（go test 直接执行 shell 需要可执行位与 shebang，已覆盖）。
var _ = exec.Command // 保持 os/exec 导入（未来用例扩展）
