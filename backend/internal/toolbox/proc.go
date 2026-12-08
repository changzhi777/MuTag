package toolbox

// 子进程进程组助手：VSR 会拉 ffmpeg 子进程，超时/取消只杀直接子进程不够（坑 7.4）——
// 统一 Setpgid 建新进程组，击杀时 Kill(-pid) 整组收掉。项目只构建 darwin/linux，
// unix 语义直接可用（无 Windows 目标）。

import (
	"os/exec"
	"syscall"
)

// procGroupAttr 新建进程组（子进程成为组长）。
func procGroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup 整组击杀（子进程未启动时为空操作）。
func killProcessGroup(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
