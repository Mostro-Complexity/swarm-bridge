package hub

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 没有请求、没有占用时中枢自己退出，不留后台进程。
func TestServeExitsWhenIdle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	old, oldTick := idleExit, tick
	idleExit, tick = 200*time.Millisecond, 50*time.Millisecond
	defer func() { idleExit, tick = old, oldTick }()
	done := make(chan error, 1)
	go func() { done <- Serve() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("空闲后没有退出")
	}
	if _, err := os.Stat(filepath.Join(home, "hub.json")); !os.IsNotExist(err) {
		t.Fatal("退出后应删掉 hub.json", err)
	}
}
