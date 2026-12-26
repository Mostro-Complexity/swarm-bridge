package spawn

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// fakeHub 冒充中枢：记下收到的每个请求，并按 reply 回答。返回的函数取出已记下的请求。
func fakeHub(t *testing.T, reply func(proto.Request) proto.Response) func() []proto.Request {
	t.Helper()
	var mu sync.Mutex
	var got []proto.Request
	old := hubCall
	hubCall = func(_ context.Context, _ config.Client, q proto.Request) (proto.Response, error) {
		mu.Lock()
		got = append(got, q)
		mu.Unlock()
		return reply(q), nil
	}
	t.Cleanup(func() { hubCall = old })
	return func() []proto.Request {
		mu.Lock()
		defer mu.Unlock()
		return append([]proto.Request(nil), got...)
	}
}

func approve(q proto.Request) proto.Response {
	if q.Op != "spawn_prepare" {
		return proto.Response{}
	}
	return proto.Response{SpawnID: "spawn-ab123", SpawnMode: "local", SpawnDir: q.Dir, SpawnPrompt: "framed " + q.Text}
}

// 缺陷本身：在 WSL 里给出 Windows 路径，要按 Windows 目录处理，而不是拼到当前目录后面。
func TestRunStartsWindowsDirFromWSL(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	peer := fakePeer(t, `{"spawn":"{id}","pid":4242,"log":"X.log"}`)
	cfg := config.Client{Env: "wsl:Ubuntu", Relay: peer, DriveMount: "/mnt/"}
	seen := fakeHub(t, approve)

	res, err := Run(cfg, Request{Me: "ab12", Agent: " Codex ", Dir: `C:\Projects\Demo2024-3`, Prompt: "run tests"})
	if err != nil || res.ID != "spawn-ab123" || res.Err != nil {
		t.Fatalf("expected a started session, got %+v err=%v", res, err)
	}
	if !res.Remote || res.Env != "windows" || res.Pid != 4242 || res.Log != "X.log" || res.Where() != "C:/Projects/Demo2024-3 (Windows)" {
		t.Errorf("the session should be reported as started on Windows: %+v", res)
	}
	reqs := seen()
	if len(reqs) != 2 {
		t.Fatalf("expected spawn_prepare and spawn_result, got %+v", reqs)
	}
	p := reqs[0]
	if p.Op != "spawn_prepare" || p.Dir != "C:/Projects/Demo2024-3" || p.Path != "c:/projects/demo2024-3" || p.To != "windows" || p.Agent != "codex" || p.Me != "ab12" {
		t.Errorf("the hub must be told the Windows directory, its key and the target environment: %+v", p)
	}
	if r := reqs[1]; r.Op != "spawn_result" || r.SpawnID != "spawn-ab123" || !r.SpawnOK {
		t.Errorf("a successful start must be reported: %+v", r)
	}
}

func TestRunReportsFailureOnTheOtherSide(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	peer := fakePeer(t, `{"spawn":"{id}","err":"codex CLI not found in PATH"}`)
	seen := fakeHub(t, approve)
	res, err := Run(config.Client{Env: "wsl:Ubuntu", Relay: peer}, Request{Agent: "codex", Dir: "C:/p", Prompt: "x", ByUser: true})
	if err != nil || res.Err == nil || !strings.Contains(res.Err.Error(), "codex CLI not found") {
		t.Fatalf("the peer's failure should come back in the result, got %+v err=%v", res, err)
	}
	reqs := seen()
	if last := reqs[len(reqs)-1]; last.Op != "spawn_result" || last.SpawnOK || !strings.Contains(last.Reason, "codex CLI not found") {
		t.Errorf("the failure must be reported to the hub: %+v", last)
	}
}

func TestRunStopsWhenTheHubRefuses(t *testing.T) {
	seen := fakeHub(t, func(q proto.Request) proto.Response { return proto.Response{Text: "not enabled"} })
	peer := fakePeer(t, `{"spawn":"{id}","pid":1}`)
	res, err := Run(config.Client{Env: "wsl:Ubuntu", Relay: peer}, Request{Me: "ab12", Agent: "codex", Dir: `C:\p`, Prompt: "x"})
	if err != nil || res.ID != "" || res.Text != "not enabled" {
		t.Fatalf("a refusal must be passed on untouched, got %+v err=%v", res, err)
	}
	if n := len(seen()); n != 1 {
		t.Errorf("nothing may be launched or reported after a refusal, hub saw %d requests", n)
	}
}

// 够不到的环境：不惊动中枢，也不占用新开次数，直接说清楚。
func TestRunSaysWhenTheDirectoryIsUnreachable(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	seen := fakeHub(t, approve)
	res, err := Run(config.Client{Env: "linux"}, Request{Me: "ab12", Agent: "codex", Dir: `C:\Projects\x`, Prompt: "x"})
	if err != nil || res.ID != "" || !strings.Contains(res.Text, `swarm-bridge spawn codex "C:/Projects/x"`) || !strings.Contains(res.Text, "Windows") {
		t.Fatalf("expected an explanation, got %+v err=%v", res, err)
	}
	if n := len(seen()); n != 0 {
		t.Errorf("the hub must not be asked about a directory that cannot be reached, saw %d requests", n)
	}
	// Antigravity 由目标环境里的后台进程启动，不需要这边够得着。
	res, err = Run(config.Client{Env: "linux"}, Request{Me: "ab12", Agent: "antigravity", Dir: `C:\Projects\x`, Prompt: "x"})
	if err != nil || res.ID == "" {
		t.Fatalf("antigravity does not need the directory to be reachable, got %+v err=%v", res, err)
	}
}

// spawn-launch 只启动中枢交出来的任务：中枢不给，就什么都不启动。
func TestServeLaunchOnlyStartsWhatTheHubApproved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	ext, body := ".sh", "#!/bin/sh\necho \"ARGS=$*\"\ncat\n"
	if runtime.GOOS == "windows" {
		ext, body = ".cmd", "@echo off\r\necho ARGS=%*\r\nmore\r\n"
	}
	fake := filepath.Join(home, "fake-codex"+ext)
	if err := os.WriteFile(fake, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(CodexEnv, fake)
	work := t.TempDir()

	serve := func(reply func(proto.Request) proto.Response) (Outcome, []proto.Request) {
		seen := fakeHub(t, reply)
		var out bytes.Buffer
		ServeLaunch(config.Client{Env: "windows"}, "codex", "spawn-ab123", &out)
		var o Outcome
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &o); err != nil {
			t.Fatalf("the answer must be one JSON line, got %q: %v", out.String(), err)
		}
		return o, seen()
	}

	// 中枢交出任务：在任务指定的目录里启动，提示词原样送进去。
	o, reqs := serve(func(q proto.Request) proto.Response {
		return proto.Response{SpawnID: q.SpawnID, SpawnMode: "local", SpawnDir: work, SpawnPrompt: "approved-task-body"}
	})
	if o.ID != "spawn-ab123" || o.Err != "" || o.Pid <= 0 || o.Log == "" {
		t.Fatalf("expected the approved job to start, got %+v", o)
	}
	if len(reqs) != 1 || reqs[0].Op != "spawn_claim" || reqs[0].SpawnID != "spawn-ab123" || reqs[0].Agent != "codex" || !reqs[0].NoSpawn {
		t.Errorf("the job must be claimed by id without starting a hub: %+v", reqs)
	}
	end := time.Now().Add(5 * time.Second)
	for time.Now().Before(end) {
		if b, _ := os.ReadFile(o.Log); strings.Contains(string(b), "approved-task-body") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if b, _ := os.ReadFile(o.Log); !strings.Contains(string(b), "approved-task-body") || !strings.Contains(string(b), "ARGS=exec -C") {
		t.Errorf("the agent should have been started with the approved prompt, log: %q", b)
	}

	// 中枢不交（没批准、已经启动过、过期、暂停）：原因带回去，什么也不启动。
	before, _ := filepath.Glob(filepath.Join(home, "spawns", "*"))
	o, _ = serve(func(proto.Request) proto.Response {
		return proto.Response{Text: "This spawn job has already been started."}
	})
	after, _ := filepath.Glob(filepath.Join(home, "spawns", "*"))
	if o.Err != "This spawn job has already been started." || o.Pid != 0 || len(before) != len(after) {
		t.Errorf("a refused claim must not start anything: %+v (files before %d, after %d)", o, len(before), len(after))
	}
}

// 这一侧没装命令行程序时，点了同意也启动不了，所以不惊动中枢，也不弹确认框。
func TestRunDoesNotAskWhenTheProgramIsMissing(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	empty := t.TempDir()
	for _, k := range []string{"PATH", "HOME", "USERPROFILE", "LOCALAPPDATA"} {
		t.Setenv(k, empty)
	}
	t.Setenv(ClaudeEnv, "")
	t.Setenv(CodexEnv, "")
	seen := fakeHub(t, approve)
	asked := false
	for _, agent := range []string{"claude", "codex"} {
		res, err := Run(config.Client{Env: "wsl:Ubuntu"}, Request{Me: "ab12", Agent: agent, Prompt: "x", Confirm: func(proto.Ask) string { asked = true; return proto.Once }})
		if err != nil || res.ID != "" || !strings.Contains(res.Text, "the "+agent+" command is not installed in the WSL (Ubuntu)") {
			t.Errorf("%s: expected an explanation, got %+v err=%v", agent, res, err)
		}
	}
	if n := len(seen()); n != 0 || asked {
		t.Errorf("neither the hub nor the user should be bothered: hub saw %d requests, asked=%v", n, asked)
	}
	// 不认识的 agent 由中枢说明；另一侧装没装这里不知道，照常申请。
	Run(config.Client{Env: "wsl:Ubuntu"}, Request{Me: "ab12", Agent: "gemini", Prompt: "x"})
	Run(config.Client{Env: "wsl:Ubuntu", Relay: fakePeer(t, `{"spawn":"{id}","pid":1}`)}, Request{Me: "ab12", Agent: "claude", Dir: "C:/p", Prompt: "x"})
	var prepared []string
	for _, q := range seen() {
		if q.Op == "spawn_prepare" {
			prepared = append(prepared, q.Agent+" "+q.To)
		}
	}
	if got := strings.Join(prepared, ", "); got != "gemini wsl:Ubuntu, claude windows" {
		t.Errorf("the hub should still be asked in these cases, it saw: %s", got)
	}
}
