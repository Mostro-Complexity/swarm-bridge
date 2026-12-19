//go:build !windows

package client

import (
	"os/exec"
	"syscall"
)

// Detach 启动一个和调用方脱开的后台进程，输入输出全部丢弃。
func Detach(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
