//go:build windows

package client

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

const (
	detachedProcess  = 0x00000008
	newProcessGroup  = 0x00000200
	breakawayFromJob = 0x01000000
)

// Detach 启动一个和调用方脱开的后台进程，输入输出全部丢弃。
func Detach(exe string, args ...string) (err error) {
	// 先尝试脱离父进程的 job，这样调用方退出时它不会被一起结束。
	for _, flags := range []uint32{detachedProcess | newProcessGroup | breakawayFromJob, detachedProcess | newProcessGroup} {
		cmd := exec.Command(exe, args...)
		cmd.Dir = filepath.Dir(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
	}
	return err
}
