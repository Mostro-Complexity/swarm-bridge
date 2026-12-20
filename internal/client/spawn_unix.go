//go:build !windows

package client

import (
	"os"
	"os/exec"
	"path/filepath"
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

// DetachIn launches a detached background process in dir with optional extraEnv and logFile output.
func DetachIn(exe, dir, logFile string, extraEnv []string, args ...string) (int, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var lf *os.File
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err == nil {
			if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
				lf = f
				cmd.Stdout = f
				cmd.Stderr = f
			}
		}
	}
	if lf != nil {
		defer lf.Close()
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
