//go:build windows

package client

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const (
	detachedProcess  = 0x00000008
	newProcessGroup  = 0x00000200
	breakawayFromJob = 0x01000000
	createNoWindow   = 0x08000000
)

// Detach 启动一个和调用方脱开的后台进程，输入输出全部丢弃。
func Detach(exe string, args ...string) (err error) {
	// 先尝试脱离父进程的 job，这样调用方退出时它不会被一起结束。
	// Use CREATE_NO_WINDOW (not DETACHED_PROCESS) so redirected file stdin/stdout handles
	// inherit reliably through .cmd/.bat wrappers (e.g. claude.cmd -> node.exe) with no popup window.
	for _, flags := range []uint32{createNoWindow | newProcessGroup | breakawayFromJob, createNoWindow | newProcessGroup} {
		cmd := exec.Command(exe, args...)
		cmd.Dir = filepath.Dir(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
	}
	return err
}

// DetachIn launches a detached background process in dir with optional stdinFile, logFile, and extraEnv.
// exited delivers the result once the process ends, for callers that are still around to see it.
func DetachIn(exe, dir, stdinFile, logFile string, extraEnv []string, args ...string) (pid int, exited <-chan error, err error) {
	var sf, lf *os.File
	if stdinFile != "" {
		sf, err = os.Open(stdinFile)
		if err != nil {
			return 0, nil, err
		}
		defer sf.Close()
	}
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err == nil {
			if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
				lf = f
				defer lf.Close()
			}
		}
	}
	// Use CREATE_NO_WINDOW (not DETACHED_PROCESS) so redirected file stdin/stdout handles
	// inherit reliably through .cmd/.bat wrappers (e.g. claude.cmd -> node.exe) with no popup window.
	for _, flags := range []uint32{createNoWindow | newProcessGroup | breakawayFromJob, createNoWindow | newProcessGroup} {
		if sf != nil {
			_, _ = sf.Seek(0, 0)
		}
		cmd := exec.Command(exe, args...)
		if dir != "" {
			cmd.Dir = dir
		} else {
			cmd.Dir = filepath.Dir(exe)
		}
		if len(extraEnv) > 0 {
			cmd.Env = append(os.Environ(), extraEnv...)
		}
		if sf != nil {
			cmd.Stdin = sf
		}
		if lf != nil {
			cmd.Stdout = lf
			cmd.Stderr = lf
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Pid, reap(cmd), nil
		}
	}
	return 0, nil, err
}
