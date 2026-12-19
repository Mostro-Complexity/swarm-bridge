package config

import (
	"path/filepath"
	"testing"
)

// Windows 上打包应用里的程序写 AppData 会被重定向，状态目录必须在用户目录下。
func TestHomeIsNotInAppData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", "")
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
	if got := Home(); got != filepath.Join(dir, ".swarm-bridge") {
		t.Fatal(got)
	}
}
