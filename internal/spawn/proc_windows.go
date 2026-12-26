//go:build windows

package spawn

import (
	"os/exec"
	"syscall"
)

// hideWindow 让子进程不弹控制台窗口：MCP 进程是桌面应用启动的，自己没有控制台，
// 它再启动 wsl.exe 这样的控制台程序时，不加这个标志会闪出一个黑窗口。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
