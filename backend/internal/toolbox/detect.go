package toolbox

// 工具可用性探测：只做 os.Stat 存在性检查（毫秒级），不跑 iopaint --version
// （torch import 要 2~4 秒，探测必须快——status 在页面每次 mount 时调用）。

import (
	"path/filepath"
)

// Status 探测结果（JSON 形态与前端约定）。
type Status struct {
	ImageAvailable bool   `json:"image_available"`
	VideoAvailable bool   `json:"video_available"`
	IOPaintPath    string `json:"iopaint_path"`
	VSRRepo        string `json:"vsr_repo"`
	Workdir        string `json:"workdir"`
	Reason         string `json:"reason,omitempty"` // 整体未启用时给前端的文案
}

// Probe 探测三件套：iopaint 可执行文件 / vsr 解释器 / vsr 仓库的 backend/main.py。
func (tb *ToolBox) Probe() Status {
	if tb == nil {
		return Status{Reason: "工具箱未启用"}
	}
	s := Status{IOPaintPath: tb.IOPaintBin, VSRRepo: tb.VSRRepo, Workdir: tb.Workdir}
	if fileExists(tb.IOPaintBin) {
		s.ImageAvailable = true
	}
	if fileExists(tb.VSRPython) && fileExists(filepath.Join(tb.VSRRepo, "backend", "main.py")) {
		s.VideoAvailable = true
	}
	return s
}
