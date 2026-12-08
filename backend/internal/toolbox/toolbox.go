// Package toolbox 工具箱：本机外接工具（IOPaint 图片去水印 / VSR 视频去字幕）的探测与执行封装。
// API 层不直接 exec——子进程构造、超时与进程组管理全部收敛在本包。
// 工具只装在开发机上；未安装环境 Probe 返回不可用，前端呈禁用态（设计行为，非缺陷）。
// 规划：.claude/plan/toolbox-watermark.md。
package toolbox

import (
	"os"
	"path/filepath"
	"time"
)

// Options New 的配置入参（值可含 ~ 前缀，New 内统一展开）。
type Options struct {
	IOPaintBin      string  // 图片去水印可执行文件
	VSRPython       string  // 视频去字幕解释器
	VSRRepo         string  // VSR 仓库根（exec 的 cwd，必须）
	Workdir         string  // 任务工作目录
	MaxImageMB      int     // 图片上传硬上限
	MaxVideoMB      int     // 视频上传硬上限
	ImageTimeoutSec int     // 图片同步处理超时
	VideoTimeoutSec int     // 视频任务超时（兜底防僵尸进程）
	RetentionHours  float64 // 任务目录保留时长（sweeper 依据）
}

// ToolBox 工具箱运行时：路径、限额与并发闸门。
type ToolBox struct {
	IOPaintBin   string
	VSRPython    string
	VSRRepo      string
	Workdir      string
	MaxImageMB   int
	MaxVideoMB   int
	ImageTimeout time.Duration
	VideoTimeout time.Duration
	Retention    time.Duration

	Jobs   *Registry     // 视频任务注册表（New 时创建）
	imgSem chan struct{} // 图片同步处理并发闸门（容量 2，满即 409）
}

// expandHome 展开 ~/ 前缀（Go 不自动展开 ~；空串原样返回；展开失败原样返回）。
func expandHome(p string) string {
	if len(p) == 0 || p[0] != '~' {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, p[1:])
}

// absPath 相对路径 → 绝对（失败原样返回）。Workdir 必须绝对：exec 的 cwd 是 VSR
// 仓库根，相对 Workdir 会让 VSR 把成品写进自己的仓库目录（坑 7.2 实测）。
func absPath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// New 装配工具箱（含视频任务注册表；工作目录惰性创建）。
func New(o Options) *ToolBox {
	tb := &ToolBox{
		IOPaintBin: expandHome(o.IOPaintBin),
		VSRPython:  expandHome(o.VSRPython),
		VSRRepo:    expandHome(o.VSRRepo),
		// 绝对路径（坑 7.2）：exec 的 cwd 是 VSR 仓库根，相对 Workdir 会让 VSR 把
		// 成品写进自己的仓库目录而非服务的 out/——必须在 New 时一次定死绝对位置
		Workdir:      absPath(expandHome(o.Workdir)),
		MaxImageMB:   o.MaxImageMB,
		MaxVideoMB:   o.MaxVideoMB,
		ImageTimeout: time.Duration(o.ImageTimeoutSec) * time.Second,
		VideoTimeout: time.Duration(o.VideoTimeoutSec) * time.Second,
		Retention:    time.Duration(o.RetentionHours * float64(time.Hour)),
		imgSem:       make(chan struct{}, 2),
	}
	tb.Jobs = &Registry{tb: tb, jobs: map[string]*Job{}}
	return tb
}

// AcquireImage 占用一个图片并发名额（容量 2）。满即返回 nil（调用方回 409），
// 否则返回释放函数。
func (tb *ToolBox) AcquireImage() func() {
	select {
	case tb.imgSem <- struct{}{}:
		return func() { <-tb.imgSem }
	default:
		return nil
	}
}

// fileExists 存在性检查（探测用，不区分文件/目录）。
func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
