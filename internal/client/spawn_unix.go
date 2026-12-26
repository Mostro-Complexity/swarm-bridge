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

// DetachIn launches a detached background process in dir with optional stdinFile, logFile, and extraEnv.
// exited delivers the result once the process ends, for callers that are still around to see it.
func DetachIn(exe, dir, stdinFile, logFile string, extraEnv []string, args ...string) (pid int, exited <-chan error, err error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if stdinFile != "" {
		sf, err := os.Open(stdinFile)
		if err != nil {
			return 0, nil, err
		}
		defer sf.Close()
		cmd.Stdin = sf
	}
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err == nil {
			if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
				defer f.Close()
				cmd.Stdout = f
				cmd.Stderr = f
			}
		}
	}
	if err := cmd.Start(); err != nil {
		return 0, nil, err
	}
	return cmd.Process.Pid, reap(cmd), nil
}
