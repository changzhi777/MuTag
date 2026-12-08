package toolbox

// 图片去水印任务：exec IOPaint（同步秒级）。命令形态来源实测（v2.4 设计稿 §5.1）：
//   iopaint run --model lama --device cpu --image <inDir> --mask <maskDir> --output <outDir>
// 注意：输出是目录不是单文件（坑 7.1）——单输入 → 单输出，0 个或多个都算失败不猜测。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// RunImageRemoval 同步执行图片去除。inDir/maskDir 里的同名文件配对，成品落 outDir。
// 返回 outDir 下唯一输出文件的路径。
func (tb *ToolBox) RunImageRemoval(ctx context.Context, inDir, maskDir, outDir string) (string, error) {
	for _, d := range []string{inDir, maskDir, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, tb.ImageTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, tb.IOPaintBin, "run",
		"--model", "lama", "--device", "cpu",
		"--image", inDir, "--mask", maskDir, "--output", outDir)
	// 超时击杀要打进程组：CommandContext 默认只杀直接子进程，IOPaint 的子进程
	// 会握着管道不放，CombinedOutput 就一直等 EOF（坑 7.4 实锤——fake sleep 30 挂满 30 秒）
	cmd.Cancel = func() error {
		killProcessGroup(cmd)
		return os.ErrProcessDone
	}
	cmd.WaitDelay = 5 * time.Second // 兜底：即使有握管道的孤儿，Wait 也强制返回
	cmd.SysProcAttr = procGroupAttr()
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("图片处理超时（限 %s），框越大越慢，请收窄蒙版后重试", tb.ImageTimeout)
		}
		return "", fmt.Errorf("iopaint 执行失败: %v", tailLines(string(out)))
	}
	return collectSingleFile(outDir)
}

// collectSingleFile 收集目录下唯一文件；0 个或多个 → error。
func collectSingleFile(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	switch len(files) {
	case 0:
		return "", errors.New("工具未产出结果文件")
	case 1:
		return files[0], nil
	default:
		return "", fmt.Errorf("工具产出了 %d 个文件，预期 1 个", len(files))
	}
}

// tailLines 取日志尾部（报错回显用，防刷屏）。
func tailLines(s string) string {
	const max = 400
	if len(s) > max {
		return s[len(s)-max:]
	}
	return s
}
