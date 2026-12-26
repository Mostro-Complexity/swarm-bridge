//go:build !windows

package spawn

import "os/exec"

func hideWindow(*exec.Cmd) {}
