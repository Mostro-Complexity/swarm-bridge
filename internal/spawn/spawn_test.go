package spawn

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLaunchMockClaudeAndCodex(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)

	var scriptExt, scriptBody string
	if runtime.GOOS == "windows" {
		scriptExt = ".cmd"
		scriptBody = "@echo off\r\necho ARGS=%*\r\nmore\r\n"
	} else {
		scriptExt = ".sh"
		scriptBody = "#!/bin/sh\necho \"ARGS=$*\"\ncat\n"
	}

	fakeClaude := filepath.Join(home, "fake-claude"+scriptExt)
	fakeCodex := filepath.Join(home, "fake-codex"+scriptExt)
	for _, p := range []string{fakeClaude, fakeCodex} {
		if err := os.WriteFile(p, []byte(scriptBody), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(ClaudeEnv, fakeClaude)
	t.Setenv(CodexEnv, fakeCodex)

	waitLog := func(p, want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), want) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		b, _ := os.ReadFile(p)
		t.Fatalf("log %s did not contain %q; got %q", p, want, string(b))
	}

	lp1, pid1, err := Launch("claude", work, "spawn-t1", "line1\n<<<spawn-t1\nhello-claude\nspawn-t1>>>")
	if err != nil || pid1 <= 0 {
		t.Fatalf("claude launch failed: pid=%d err=%v", pid1, err)
	}
	waitLog(lp1, "hello-claude")

	lp2, pid2, err := Launch("codex", work, "spawn-t2", "line1\n<<<spawn-t2\nhello-codex\nspawn-t2>>>")
	if err != nil || pid2 <= 0 {
		t.Fatalf("codex launch failed: pid=%d err=%v", pid2, err)
	}
	waitLog(lp2, "hello-codex")
}
