package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// startHub 在临时目录里跑一个真的中枢，登记两个会话，返回它们的代号。第二个会话有对话记录。
func startHub(t *testing.T) (me, peer string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	t.Setenv("SWARM_BRIDGE_CODEX", filepath.Join(home, "no-such-codex"))
	// 万一连不上中枢，客户端会去启动装好的程序。放一个启动不了的，免得它把测试程序当中枢拉起来。
	if err := os.Mkdir(filepath.Join(home, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"swarm-bridge", "swarm-bridge.exe"} {
		if err := os.WriteFile(filepath.Join(home, "bin", name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = hub.Serve() }()
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(home, "hub.json")); err == nil {
			break
		}
		if i > 200 {
			t.Fatal("hub did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() {
		_, _ = ask(proto.Request{Op: "stop_hub", NoSpawn: true})
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("hub did not stop")
		}
	})
	transcript := filepath.Join(home, ".claude", "peer.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","message":{"role":"user","content":"please fix the parser"},"timestamp":"2026-12-25T00:00:00Z"}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	env := config.Load().Env
	code := func(session, file string) string {
		r, err := ask(proto.Request{Op: "event", Event: &proto.Event{Agent: "claude", Session: session, Kind: proto.SessionStart, Env: env, Cwd: "/w/proj", CwdKey: "/w/proj", Transcript: file, CanNote: true}})
		if err != nil || len(r.Notes) == 0 {
			t.Fatalf("event: %v %+v", err, r)
		}
		_, rest, _ := strings.Cut(strings.Join(r.Notes, " "), "session code is ")
		return rest[:4]
	}
	return code("asker", ""), code("peer", transcript)
}

func ask(q proto.Request) (proto.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return client.Direct(ctx, q)
}

// app 扮演 MCP 客户端，也就是 Claude 或 Codex。
type app struct {
	t    *testing.T
	in   *io.PipeWriter
	out  chan map[string]any
	done chan struct{}
}

func connect(t *testing.T, version, capabilities string) *app {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	a := &app{t: t, in: inW, out: make(chan map[string]any, 16), done: make(chan struct{})}
	go func() { defer close(a.done); _ = Serve(inR, outW); _ = outW.Close() }()
	go func() {
		defer close(a.out)
		for sc := bufio.NewScanner(outR); sc.Scan(); {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				a.out <- m
			}
		}
	}()
	t.Cleanup(func() { _ = inW.Close(); <-a.done })
	a.send(`{"id":0,"method":"initialize","params":{"protocolVersion":"` + version + `","capabilities":` + capabilities + `}}`)
	a.recv()
	return a
}

func (a *app) send(body string) {
	a.t.Helper()
	if _, err := io.WriteString(a.in, `{"jsonrpc":"2.0",`+strings.TrimPrefix(body, "{")+"\n"); err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) recv() map[string]any {
	a.t.Helper()
	select {
	case m, ok := <-a.out:
		if !ok {
			a.t.Fatal("the server closed its output")
		}
		return m
	case <-time.After(10 * time.Second):
		a.t.Fatal("no message from the server")
	}
	return nil
}

func (a *app) quiet(d time.Duration) {
	a.t.Helper()
	select {
	case m, ok := <-a.out:
		if ok {
			a.t.Fatalf("unexpected message: %v", m)
		}
	case <-time.After(d):
	}
}

func (a *app) call(id, tool, args string) {
	a.t.Helper()
	a.send(`{"id":` + id + `,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`)
}

// text 取出工具调用的结果文字。
func (a *app) text() string {
	a.t.Helper()
	m := a.recv()
	r, ok := m["result"].(map[string]any)
	if !ok {
		a.t.Fatalf("expected a tool result, got %v", m)
	}
	return r["content"].([]any)[0].(map[string]any)["text"].(string)
}

// dialog 取出一个确认框，返回它的编号、正文和选项字段。
func (a *app) dialog() (id, message string, field map[string]any) {
	a.t.Helper()
	m := a.recv()
	if m["method"] != "elicitation/create" {
		a.t.Fatalf("expected a confirmation, got %v", m)
	}
	p := m["params"].(map[string]any)
	schema := p["requestedSchema"].(map[string]any)
	if req, _ := schema["required"].([]any); len(req) != 1 || req[0] != "decision" {
		a.t.Fatalf("the choice must be required: %v", schema)
	}
	return m["id"].(string), p["message"].(string), schema["properties"].(map[string]any)["decision"].(map[string]any)
}

// byHand 让测试里的回答不论多快都算人点的。
func byHand(t *testing.T) {
	was := glance
	glance = 0
	t.Cleanup(func() { glance = was })
}

func (a *app) answer(id, result string) {
	a.t.Helper()
	a.send(`{"id":"` + id + `","result":` + result + `}`)
}

const (
	once   = `{"action":"accept","content":{"decision":"once"}}`
	always = `{"action":"accept","content":{"decision":"always"}}`
)

func TestReadAsksTheUser(t *testing.T) {
	byHand(t)
	me, peer := startHub(t)
	args := `{"me":"` + me + `","session":"` + peer + `"}`
	a := connect(t, "2025-06-18", `{"elicitation":{}}`)

	a.call("1", "swarm_read", args)
	id, message, field := a.dialog()
	if !strings.Contains(message, me) || !strings.Contains(message, peer) || !strings.Contains(message, "/w/proj") {
		t.Errorf("the confirmation should say who, whom and where: %s", message)
	}
	if v, n := field["enum"].([]any), field["enumNames"].([]any); len(v) != 2 || len(n) != 2 || v[0] != "once" || v[1] != "always" {
		t.Errorf("before 2025-11-25 options are enum + enumNames: %v", field)
	}
	a.answer(id, once)
	if out := a.text(); !strings.Contains(out, "fix the parser") {
		t.Fatalf("after a yes the same call should return the conversation: %q", out)
	}

	// 只管一次；这回拒绝，之后不再弹。
	a.call("2", "swarm_read", args)
	id, _, _ = a.dialog()
	a.answer(id, `{"action":"decline"}`)
	if out := a.text(); !strings.Contains(out, "did not approve") || strings.Contains(out, "fix the parser") {
		t.Fatalf("after a no nothing should be read: %q", out)
	}
	a.call("3", "swarm_read", args)
	if out := a.text(); !strings.Contains(out, "did not approve") {
		t.Fatalf("a declined request should not ask again: %q", out)
	}
}

func TestSpawnAsksTheUser(t *testing.T) {
	me, _ := startHub(t)
	args := `{"me":"` + me + `","agent":"codex","prompt":"run the tests"}`
	a := connect(t, "2025-11-25", `{"elicitation":{"form":{},"url":{}}}`)

	a.call("1", "swarm_spawn", args)
	id, message, field := a.dialog()
	if !strings.Contains(message, `"run the tests"`) || !strings.Contains(message, "Codex") {
		t.Errorf("the confirmation should show the task and the agent: %s", message)
	}
	if o, _ := field["oneOf"].([]any); len(o) != 2 || o[1].(map[string]any)["const"] != "always" || field["enum"] != nil {
		t.Errorf("from 2025-11-25 on options are oneOf: %v", field)
	}
	a.answer(id, always)
	// 测试里没有 codex 可启动：走到启动这一步就说明已经放行。
	if out := a.text(); !strings.Contains(out, "Failed to launch Codex") {
		t.Fatalf("after a yes the session should be started: %q", out)
	}
	a.call("2", "swarm_spawn", args)
	if out := a.text(); !strings.Contains(out, "Failed to launch Codex") {
		t.Fatalf("an always-allowed directory should not ask: %q", out)
	}
}

// 弹不了确认框的客户端，照旧拿到给用户的命令。
func TestNoConfirmationWithoutSupport(t *testing.T) {
	me, _ := startHub(t)
	for name, caps := range map[string]string{"none": `{}`, "url only": `{"elicitation":{"url":{}}}`, "null": `{"elicitation":null}`} {
		a := connect(t, "2025-06-18", caps)
		a.call("1", "swarm_spawn", `{"me":"`+me+`","agent":"codex","prompt":"run the tests"}`)
		if out := a.text(); !strings.Contains(out, "swarm-bridge allow-spawn") {
			t.Errorf("%s: %q", name, out)
		}
	}
}

// 瞬间就回来的“没同意”不可能是人点的：桌面端在不是用户发起的轮次里，会不显示就自己取消。
func TestAnAppAnsweringForTheUser(t *testing.T) {
	me, peer := startHub(t)
	a := connect(t, "2025-11-25", `{"elicitation":{"form":{}}}`)
	for i, c := range []struct{ tool, args, result string }{
		{"swarm_spawn", `{"me":"` + me + `","agent":"codex","prompt":"run the tests"}`, `{"action":"cancel"}`},
		{"swarm_read", `{"me":"` + me + `","session":"` + peer + `"}`, `{"action":"decline"}`},
	} {
		for turn := range 2 {
			a.call(strconv.Itoa(10*i+turn), c.tool, c.args)
			id, _, _ := a.dialog()
			a.answer(id, c.result)
			if out := a.text(); !strings.Contains(out, "has not seen the question") || strings.Contains(out, "did not approve") {
				t.Fatalf("%s: the agent should learn that the question was not shown: %q", c.tool, out)
			}
			// 用户发话以后，要能重新弹出来。
			if _, err := ask(proto.Request{Op: "event", Event: &proto.Event{Agent: "claude", Session: "asker", Kind: proto.Prompt, Env: config.Load().Env, Cwd: "/w/proj", CwdKey: "/w/proj", Title: "try again"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// 有的客户端会替用户同意空白的确认框，或者乱填；只有选了我们给出的选项才算数。
func TestOnlyARealChoiceCounts(t *testing.T) {
	full, narrow := proto.Ask{Once: "o", Always: "a"}, proto.Ask{Once: "o"}
	for _, c := range []struct {
		raw  string
		ask  proto.Ask
		want string
	}{
		{once, full, proto.Once},
		{always, full, proto.Always},
		{once, narrow, proto.Once},
		{always, narrow, ""},
		{`{"action":"accept"}`, full, ""},
		{`{"action":"accept","content":{}}`, full, ""},
		{`{"action":"accept","content":null}`, full, ""},
		{`{"action":"accept","content":{"decision":"yes"}}`, full, ""},
		{`{"action":"accept","content":{"decision":true}}`, full, ""},
		{`{"action":"decline","content":{"decision":"once"}}`, full, ""},
		{`{"action":"cancel"}`, full, ""},
		{``, full, ""},
	} {
		if got := choice(json.RawMessage(c.raw), c.ask); got != c.want {
			t.Errorf("choice(%s) = %q, want %q", c.raw, got, c.want)
		}
	}
}

// 用户在确认框开着的时候按了停止：收掉确认框，不启动，也不再回答这次调用。
func TestCancelWhileAsking(t *testing.T) {
	me, _ := startHub(t)
	a := connect(t, "2025-11-25", `{"elicitation":{}}`)
	a.call("7", "swarm_spawn", `{"me":"`+me+`","agent":"codex","prompt":"run the tests"}`)
	id, _, _ := a.dialog()
	a.send(`{"method":"notifications/cancelled","params":{"requestId":7}}`)
	m := a.recv()
	if p, _ := m["params"].(map[string]any); m["method"] != "notifications/cancelled" || p["requestId"] != id {
		t.Fatalf("the open confirmation should be withdrawn: %v", m)
	}
	a.answer(id, once) // 晚到的同意不算数
	a.quiet(300 * time.Millisecond)
	r, err := ask(proto.Request{Op: "status", Reason: "full"})
	if err != nil || strings.Contains(r.Text, "Spawned sessions") {
		t.Fatalf("nothing should have been started: %v\n%s", err, r.Text)
	}
}

func TestDisconnectWhileAsking(t *testing.T) {
	me, _ := startHub(t)
	a := connect(t, "2025-11-25", `{"elicitation":{}}`)
	a.call("1", "swarm_spawn", `{"me":"`+me+`","agent":"codex","prompt":"run the tests"}`)
	a.dialog()
	_ = a.in.Close()
	go func() {
		for range a.out { // 读完剩下的输出，免得服务端卡在写上
		}
	}()
	select {
	case <-a.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the server should exit when the client is gone, not wait for an answer")
	}
}

func TestAskGivesUpEventually(t *testing.T) {
	me, _ := startHub(t)
	defer func(d time.Duration) { askWait = d }(askWait)
	askWait = 100 * time.Millisecond
	a := connect(t, "2025-11-25", `{"elicitation":{}}`)
	a.call("1", "swarm_spawn", `{"me":"`+me+`","agent":"codex","prompt":"run the tests"}`)
	a.dialog()
	if m := a.recv(); m["method"] != "notifications/cancelled" {
		t.Fatalf("the open confirmation should be withdrawn: %v", m)
	}
	if out := a.text(); !strings.Contains(out, "did not approve") {
		t.Fatalf("no answer is not a yes: %q", out)
	}
}

func TestAskWaitIsShorterThanTheHubKeepsIt(t *testing.T) {
	if askWait >= hub.AskTTL {
		t.Fatalf("a late answer would be refused: %v >= %v", askWait, hub.AskTTL)
	}
}

func TestProtocolVersion(t *testing.T) {
	c := &conn{}
	for in, want := range map[string]string{"": "2025-06-18", "2024-11-05": "2024-11-05", "2025-11-25": "2025-11-25", "2026-07-28": "2025-11-25"} {
		if got := c.initialize(json.RawMessage(`{"protocolVersion":"` + in + `"}`))["protocolVersion"]; got != want {
			t.Errorf("%q: got %v, want %s", in, got, want)
		}
	}
}

// printf '…' | swarm-bridge mcp 这样用时，输入先结束，结果仍然要给出来。
func TestAnswersAfterInputEnds(t *testing.T) {
	startHub(t)
	var out strings.Builder
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" + `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"swarm_status","arguments":{}}}` + "\n"
	if err := Serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Sessions (2)") {
		t.Fatalf("expected the status, got %s", out.String())
	}
}
