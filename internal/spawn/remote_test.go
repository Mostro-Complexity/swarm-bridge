package spawn

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

// fakePeer 写一个冒充“另一个环境里的 swarm-bridge”的脚本：它收到 spawn-launch <agent> <id>，
// 先打印一行无关的输出，再打印 reply（里面的 {id} 换成第三个参数，也就是任务编号）。
// reply 为空时改成打印用法到标准错误并以 2 退出，就像不认识这条命令的旧版本。
func fakePeer(t *testing.T, reply string) string {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, "peer.cmd")
		body := "@echo off\r\necho some noise\r\necho " + strings.ReplaceAll(reply, "{id}", "%3") + "\r\n"
		if reply == "" {
			body = "@echo off\r\necho usage: swarm-bridge 1>&2\r\nexit /b 2\r\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := filepath.Join(dir, "peer.sh")
	body := "#!/bin/sh\necho some noise\nprintf '%s\\n' '" + strings.ReplaceAll(reply, "{id}", `'"$3"'`) + "'\n"
	if reply == "" {
		body = "#!/bin/sh\necho 'usage: swarm-bridge' >&2\nexit 2\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStartInThroughRelay(t *testing.T) {
	wsl := func(relay string) config.Client { return config.Client{Env: "wsl:Ubuntu", Relay: relay} }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 对面正常启动：回一行 JSON，前面夹着别的输出也不影响。
	ok := fakePeer(t, `{"spawn":"{id}","pid":4242,"log":"X.log"}`)
	o, err := StartIn(ctx, wsl(ok), "windows", "codex", "spawn-ab123")
	if err != nil || o.Pid != 4242 || o.Log != "X.log" || o.Err != "" {
		t.Fatalf("expected a started outcome, got %+v err=%v", o, err)
	}

	// 对面启动失败：错误原样带回来。
	bad := fakePeer(t, `{"spawn":"{id}","err":"codex CLI not found in PATH"}`)
	o, err = StartIn(ctx, wsl(bad), "windows", "codex", "spawn-ab123")
	if err != nil || o.Err != "codex CLI not found in PATH" {
		t.Fatalf("expected the peer's error to come back, got %+v err=%v", o, err)
	}

	// 对面是不认识 spawn-launch 的旧版本：只会打印用法并以非零退出，要提示去升级那一侧。
	old := fakePeer(t, "")
	_, err = StartIn(ctx, wsl(old), "windows", "codex", "spawn-ab123")
	if err == nil || !strings.Contains(err.Error(), "swarm-bridge update") {
		t.Fatalf("an old peer should be reported with an update hint, got %v", err)
	}

	// 回答的是别的任务：不能当成这个任务的结果。
	other := fakePeer(t, `{"spawn":"spawn-zzzzz","pid":1}`)
	if _, err = StartIn(ctx, wsl(other), "windows", "codex", "spawn-ab123"); err == nil {
		t.Fatal("an answer for a different job must not be accepted")
	}

	// 够不到的环境直接报错，不会去运行任何东西。
	if _, err = StartIn(ctx, config.Client{Env: "linux"}, "windows", "codex", "spawn-ab123"); err == nil {
		t.Fatal("a plain Linux machine cannot start sessions on Windows")
	}
	if _, err = StartIn(ctx, wsl(ok), "wsl:Debian", "codex", "spawn-ab123"); err == nil {
		t.Fatal("one WSL distro cannot start sessions in another")
	}
}

func TestReachable(t *testing.T) {
	wsl := config.Client{Env: "wsl:Ubuntu", Relay: "/mnt/c/x/swarm-bridge.exe"}
	for _, tc := range []struct {
		name   string
		cfg    config.Client
		target string
		want   bool
	}{
		{"同一个环境", config.Client{Env: "linux"}, "linux", true},
		{"同一个发行版，大小写不同", wsl, "wsl:ubuntu", true},
		{"WSL 到 Windows 要有转发程序", wsl, "windows", true},
		{"WSL 没有转发程序就到不了 Windows", config.Client{Env: "wsl:Ubuntu"}, "windows", false},
		{"WSL 到另一个发行版", wsl, "wsl:Debian", false},
		{"Linux 到 Windows", config.Client{Env: "linux"}, "windows", false},
		{"Windows 到 Linux", config.Client{Env: "windows"}, "linux", false},
	} {
		if got := Reachable(tc.cfg, tc.target); got != tc.want {
			t.Errorf("%s: Reachable(%+v, %q) = %v，期望 %v", tc.name, tc.cfg, tc.target, got, tc.want)
		}
	}
	if !SameEnv("wsl:Ubuntu", "WSL:ubuntu") || SameEnv("windows", "linux") {
		t.Error("SameEnv 应该不区分大小写，且区分不同环境")
	}
	if EnvLabel("windows") != "Windows" || EnvLabel("wsl:Ubuntu") != "WSL (Ubuntu)" || EnvLabel("linux") != "Linux" {
		t.Error("EnvLabel 显示名不对")
	}
}
