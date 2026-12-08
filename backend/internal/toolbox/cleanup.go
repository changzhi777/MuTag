package toolbox

// 临时文件清扫：每小时跑一轮，删 mtime 早于 Retention 的任务目录。
// 覆盖三类残留：任务完成后的历史目录 / error 被删半成品后的空壳 / 服务重启后的孤儿目录
// （注册表在内存，重启后 Get 404，磁盘目录只能靠这里兜底回收）。

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// StartSweeper 启动后台清扫 goroutine（ctx 结束即停）。Retention <= 0 视为立即过期（测试用）。
func (r *Registry) StartSweeper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.SweepOnce()
			}
		}
	}()
}

// SweepOnce 单轮清扫（导出以便测试直接调）。
func (r *Registry) SweepOnce() {
	entries, err := os.ReadDir(r.tb.Workdir)
	if err != nil {
		return // workdir 尚未创建 = 无可清
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if r.tb.Retention > 0 && time.Since(info.ModTime()) < r.tb.Retention {
			continue
		}
		if r.IsRunning(e.Name()) {
			continue // 运行中任务目录绝不碰
		}
		_ = os.RemoveAll(filepath.Join(r.tb.Workdir, e.Name()))
	}
}
