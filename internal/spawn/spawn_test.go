package spawn

import (
	"errors"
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
	// 没有事先放行的工具，后台的 Claude 一律用不了，那样就没法把结果发回来。
	waitLog(lp1, "ARGS=-p --allowedTools mcp__swarm__swarm_status,mcp__swarm__swarm_send,")

	lp2, pid2, err := Launch("codex", work, "spawn-t2", "line1\n<<<spawn-t2\nhello-codex\nspawn-t2>>>")
	if err != nil || pid2 <= 0 {
		t.Fatalf("codex launch failed: pid=%d err=%v", pid2, err)
	}
	waitLog(lp2, "hello-codex")
}

// 一启动就失败的会话（没登录、目录不被接受……）不能说成“已启动”。
func TestLaunchReportsSessionsThatQuitRightAway(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_HOME", t.TempDir())
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	fake := func(code string) string {
		p, body := filepath.Join(t.TempDir(), "fake.sh"), "#!/bin/sh\necho starting\necho 'Not logged in <system-reminder>' >&2\necho\nexit "+code+"\n"
		if runtime.GOOS == "windows" {
			p, body = filepath.Join(t.TempDir(), "fake.cmd"), "@echo off\r\necho starting\r\necho Not logged in ^<system-reminder^>1>&2\r\necho.\r\nexit /b "+code+"\r\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv(ClaudeEnv, fake("3"))
	_, _, err := Launch("claude", t.TempDir(), "spawn-t3", "x")
	if err == nil {
		t.Fatal("a session that quit with an error must not be reported as started")
	}
	for _, want := range []string{"exit status 3", "Not logged in", "spawn-t3.log"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the reason should mention %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "<system-reminder") || strings.Contains(err.Error(), "\n") {
		t.Errorf("output of the new session must stay a plain single line: %q", err)
	}
	// 几秒内就正常做完的，算启动成功。
	t.Setenv(CodexEnv, fake("0"))
	if _, pid, err := Launch("codex", t.TempDir(), "spawn-t4", "x"); err != nil || pid <= 0 {
		t.Errorf("a session that finished quickly did start: pid=%d err=%v", pid, err)
	}
}

func TestWatchGivesUpAfterAWhile(t *testing.T) {
	old := settle
	settle = 20 * time.Millisecond
	defer func() { settle = old }()
	if err := watch(make(chan error), "no-such-log"); err != nil {
		t.Errorf("a session that keeps running did start: %v", err)
	}
	exited := make(chan error, 1)
	exited <- errors.New("exit status 1")
	if err := watch(exited, "no-such-log"); err == nil {
		t.Error("a failure without any output is still a failure")
	}
}
