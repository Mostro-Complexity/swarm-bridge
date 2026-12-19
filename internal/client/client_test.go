package client

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// 中枢要从装好的位置启动，否则会一直占着下载来的安装程序。
func TestHubExePrefersInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	self, _ := os.Executable()
	if got, _ := hubExe(); got != self {
		t.Fatal("没装时用自己", got)
	}
	name := "swarm-bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(home, "bin", name)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, _ := hubExe(); got != p {
		t.Fatal("装过后用装好的那份", got)
	}
}
