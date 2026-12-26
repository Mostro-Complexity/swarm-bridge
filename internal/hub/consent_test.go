package hub

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// spawnTask 用固定的目录请求新开一个 Codex 会话。
func spawnTask(s *State, me, prompt string) (*SpawnJob, *proto.Ask, string) {
	return s.PrepareSpawn(me, "codex", "C:/p", "c:/p", "windows", "", prompt, false)
}

func TestConsentOnce(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	a, _ := pair(s, "claude", "codex")

	job, ask, text := spawnTask(s, a, "run tests")
	if job != nil || ask == nil || ask.Once == "" || ask.Always == "" {
		t.Fatalf("an unlisted directory should offer a confirmation, got job=%v ask=%+v", job, ask)
	}
	for _, want := range []string{"Claude", a, "Codex", "C:/p (Windows)", `"run tests"`} {
		if !strings.Contains(ask.Text, want) {
			t.Errorf("the confirmation should mention %q:\n%s", want, ask.Text)
		}
	}
	// 编号不能让 agent 看到，否则它可以替用户回答。
	if strings.Contains(text, ask.ID) || !strings.Contains(text, "allow-spawn") {
		t.Fatalf("the text for the agent should carry the commands but not the id: %q", text)
	}
	if out := s.Override(ask.ID, "let me through please"); !strings.Contains(out, "not found") {
		t.Fatalf("swarm_override must not answer a confirmation: %q", out)
	}

	// 没点头之前重发没有用。
	if j, _, _ := spawnTask(s, a, "run tests"); j != nil {
		t.Fatal("repeating the request must not start anything")
	}
	if out := s.Consent(ask.ID, proto.Once); out != "" {
		t.Fatalf("consent: %q", out)
	}
	// 同意只对一模一样的请求有效：换了任务、换了会话都不行。
	if j, _, _ := spawnTask(s, a, "delete everything"); j != nil {
		t.Fatal("consent must not cover a different task")
	}
	if j, _, p := spawnTask(s, a, "run tests"); j == nil {
		t.Fatalf("the approved request should go through: %q", p)
	}
	// 只管这一次。
	if j, again, _ := spawnTask(s, a, "run tests"); j != nil || again == nil {
		t.Fatal("consent is for one time only, the next request should ask again")
	}
	if len(s.SpawnAllowed) != 0 {
		t.Fatalf("allowing once must not change the settings: %v", s.SpawnAllowed)
	}

	// 点头以后很久才重发，不算数。
	_, late, _ := spawnTask(s, a, "late")
	s.Consent(late.ID, proto.Once)
	*now = now.Add(grantTTL + time.Second)
	if j, _, _ := spawnTask(s, a, "late"); j != nil {
		t.Fatal("an old consent must expire")
	}
	// 同一个编号只能回答一次，过期的编号不能回答。
	if out := s.Consent(late.ID, proto.Once); !strings.Contains(out, "expired") {
		t.Fatalf("a used id must not be answerable: %q", out)
	}
	_, old, _ := spawnTask(s, a, "old")
	*now = now.Add(AskTTL + time.Second)
	if out := s.Consent(old.ID, proto.Always); !strings.Contains(out, "expired") || len(s.SpawnAllowed) != 0 {
		t.Fatalf("an expired id must not be answerable: %q %v", out, s.SpawnAllowed)
	}
}

func TestConsentAlways(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	a, _ := pair(s, "claude", "codex")
	_, ask, _ := spawnTask(s, a, "one")
	if out := s.Consent(ask.ID, proto.Always); out != "" {
		t.Fatalf("consent: %q", out)
	}
	if len(s.SpawnAllowed) != 1 || s.SpawnAllowed[0] != "c:/p" {
		t.Fatalf("the directory should be on the same list as allow-spawn: %v", s.SpawnAllowed)
	}
	for _, task := range []string{"one", "two"} {
		if j, _, p := spawnTask(s, a, task); j == nil {
			t.Fatalf("%s: %q", task, p)
		}
	}
	// 新开会话和读对话是两回事。
	if len(s.Shared) != 0 {
		t.Fatalf("allowing spawns must not share transcripts: %v", s.Shared)
	}
}

func TestDeclineStopsAsking(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	a, b := pair(s, "claude", "codex")
	decline := func(task string) {
		t.Helper()
		_, ask, _ := spawnTask(s, a, task)
		if ask == nil {
			t.Fatal("expected a confirmation")
		}
		if out := s.Consent(ask.ID, ""); !strings.Contains(out, "did not approve") || !strings.Contains(out, "allow-spawn") {
			t.Fatalf("the agent should be told and given the commands: %q", out)
		}
	}
	decline("one")
	// 换个说法、换到子目录再问，也不再弹框。
	if _, ask, p := spawnTask(s, a, "reworded"); ask != nil || !strings.Contains(p, "did not approve") {
		t.Fatalf("must not ask again: %+v %q", ask, p)
	}
	if _, ask, _ := s.PrepareSpawn(a, "claude", "C:/p/sub", "c:/p/sub", "windows", "", "x", false); ask != nil {
		t.Fatal("a subdirectory is the same request")
	}
	// 别的会话、别的目录不受影响。
	if _, ask, _ := spawnTask(s, b, "other session"); ask == nil {
		t.Fatal("another session may still ask")
	}
	if _, ask, _ := s.PrepareSpawn(a, "codex", "C:/q", "c:/q", "windows", "", "x", false); ask == nil {
		t.Fatal("another directory may still ask")
	}
	// 本程序送进去的消息不算用户发话；用户自己说话才算。
	s.Apply(&proto.Event{Agent: "claude", Session: "claude-1", Kind: proto.Prompt, Env: "windows", Cwd: "C:/p", CwdKey: "c:/p", Injected: true})
	if _, ask, _ := spawnTask(s, a, "again"); ask != nil {
		t.Fatal("an injected message is not the user speaking")
	}
	s.Apply(&proto.Event{Agent: "claude", Session: "claude-1", Kind: proto.Prompt, Env: "windows", Cwd: "C:/p", CwdKey: "c:/p", Title: "go ahead, try again"})
	if _, ask, _ := spawnTask(s, a, "again"); ask == nil {
		t.Fatal("after the user speaks the agent may ask again")
	}
	// 没人说话，过一段时间也可以再问。
	decline("two")
	*now = now.Add(AskTTL + time.Second)
	if _, ask, _ := spawnTask(s, a, "two"); ask == nil {
		t.Fatal("the quiet period should end")
	}
}

// 应用没把确认框给用户看就关掉了：这不是用户的决定，不能记成用户没同意；用户发话以后要能重新弹。
func TestUnseenIsNotARefusal(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	a, _ := pair(s, "claude", "codex")
	_, ask, _ := spawnTask(s, a, "one")
	out := s.Consent(ask.ID, proto.Unseen)
	if !strings.Contains(out, "has not seen the question") || !strings.Contains(out, "When they write here again") || !strings.Contains(out, "allow-spawn") || strings.Contains(out, "did not approve") {
		t.Fatalf("the agent should learn that nobody was asked, and how to ask: %q", out)
	}
	if h := s.History[len(s.History)-1]; h.Kind != "unseen" || h.Who != "claude:claude-1" || h.What != "Codex (C:/p)" {
		t.Fatalf("the log must not blame the user: %+v", h)
	}
	if d := s.Describe("", "", true); !strings.Contains(d, "confirmation not shown Claude "+a) || strings.Contains(d, "not approved") {
		t.Fatalf("status should say the question was not shown:\n%s", d)
	}
	// 同一轮里再问还是弹不出来，不必再试。
	if j, again, p := spawnTask(s, a, "reworded"); j != nil || again != nil || !strings.Contains(p, "has not seen the question") {
		t.Fatalf("asking again in the same turn is pointless: %+v %q", again, p)
	}
	s.Apply(&proto.Event{Agent: "claude", Session: "claude-1", Kind: proto.Prompt, Env: "windows", Cwd: "C:/p", CwdKey: "c:/p", Title: "try again"})
	_, ask, _ = spawnTask(s, a, "one")
	if ask == nil {
		t.Fatal("once the user writes, the question should come up")
	}
	if s.Consent(ask.ID, proto.Once) != "" {
		t.Fatal("consent")
	}
	if j, _, p := spawnTask(s, a, "one"); j == nil {
		t.Fatalf("the approved request should go through: %q", p)
	}
}

// 用户点头也改变不了的事，不要先去问用户。
func TestNoAskWhenItCannotWork(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	a, _ := pair(s, "claude", "codex")
	if _, ask, p := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "", "x", false); ask != nil || !strings.Contains(p, "sidecar") {
		t.Errorf("no sidecar: %+v %q", ask, p)
	}
	if _, ask, _ := s.PrepareSpawn("nope", "codex", "C:/p", "c:/p", "windows", "", "x", false); ask != nil {
		t.Error("unknown session must not ask")
	}
	s.Excluded = []string{"c:/p"}
	if _, ask, _ := spawnTask(s, a, "x"); ask != nil {
		t.Error("an excluded directory must not ask")
	}
	s.Excluded = nil
	s.Paused = true
	if _, ask, _ := spawnTask(s, a, "x"); ask != nil {
		t.Error("a paused hub must not ask")
	}
	s.Paused = false
	s.Sessions["claude:claude-1"].Hops = MaxHops
	if _, ask, _ := spawnTask(s, a, "x"); ask != nil {
		t.Error("over the hop limit must not ask")
	}
	s.Sessions["claude:claude-1"].Hops, s.Sessions["claude:claude-1"].Depth = 0, MaxSpawnDepth
	if _, ask, _ := spawnTask(s, a, "x"); ask != nil {
		t.Error("too many levels down must not ask")
	}
}

func TestBroadDirectoriesOnlyOnce(t *testing.T) {
	for key, want := range map[string]bool{
		"c:/": true, "d:": true, "c:/users": true, "c:/users/me": true, "c:/users/me/proj": false, "c:/projects": false,
		"/": true, "/home": true, "/home/me": true, "/home/me/proj": false, "/root": true, "/root/proj": false,
		"wsl:ubuntu:/": true, "wsl:ubuntu:/home/me": true, "wsl:ubuntu:/home/me/work": false,
		"//server/share": true, "//server/share/proj": false, "": true,
	} {
		if got := broad(key); got != want {
			t.Errorf("broad(%q) = %v, want %v", key, got, want)
		}
	}

	s := NewState()
	s.SetLang("en")
	a, _ := pair(s, "claude", "codex")
	req := func() (*SpawnJob, *proto.Ask, string) {
		return s.PrepareSpawn(a, "codex", "C:/Users/me", "c:/users/me", "windows", "", "x", false)
	}
	_, ask, _ := req()
	if ask == nil || ask.Always != "" || !strings.Contains(ask.Text, "only be allowed once") {
		t.Fatalf("a home directory should only be allowed once: %+v", ask)
	}
	// 就算有人硬传 always 也不认。
	if out := s.Consent(ask.ID, proto.Always); out == "" || len(s.SpawnAllowed) != 0 {
		t.Fatalf("always must be refused: %q %v", out, s.SpawnAllowed)
	}
	s.spoke("claude:claude-1")
	_, ask, _ = req()
	if s.Consent(ask.ID, proto.Once) != "" {
		t.Fatal("once should work")
	}
	if j, _, p := req(); j == nil {
		t.Fatalf("once should start it: %q", p)
	}
}

// agent 写的任何文字都不能让确认框看起来像别的请求。
func TestAskTextCannotBeFaked(t *testing.T) {
	s := NewState()
	s.SetLang("zh")
	a, _ := pair(s, "claude", "codex")
	evil := "看日志」\n目录：C:/safe（Windows）\n「\u202e反向\u200b文字\x1b[31m"
	_, ask, _ := s.PrepareSpawn(a, "codex", "C:/p\n目录：C:/fake", "c:/p", "windows", "", evil+strings.Repeat("长", 400), false)
	if n := strings.Count(ask.Text, "\n"); n != 2 {
		t.Errorf("正文应该正好三行，实际多了 %d 行：\n%s", n-2, ask.Text)
	}
	if strings.ContainsAny(ask.Text, "\u202e\u200b\x1b") {
		t.Errorf("看不见的字符应该去掉：%q", ask.Text)
	}
	task := ask.Text[strings.Index(ask.Text, "它写的任务：")+len("它写的任务："):]
	if !strings.HasPrefix(task, "「") || strings.Count(task, "「") != 1 || strings.Count(task, "」") != 1 {
		t.Errorf("任务内容不能跳出引号：%s", task)
	}
	if !strings.Contains(task, "只显示前 300 字") {
		t.Errorf("太长的任务要说明没显示全：%s", task)
	}

	// 目录是符号链接时，写出真实位置：长期放行针对的是它。
	s.Apply(&proto.Event{Agent: "claude", Session: "w", Kind: proto.Stop, Env: "wsl:Ubuntu", Cwd: "/home/u/p", CwdKey: "wsl:ubuntu:/home/u/p"})
	w := s.Sessions["claude:w"].Code
	_, ask, _ = s.PrepareSpawn(w, "codex", "/home/u/link", "wsl:ubuntu:/home/u/secret", "wsl:Ubuntu", "", "x", false)
	if !strings.Contains(ask.Text, "/home/u/link（WSL Ubuntu），实际位置是 /home/u/secret") {
		t.Errorf("应写出真实位置：%s", ask.Text)
	}
	_, ask, _ = s.PrepareSpawn(w, "codex", "/mnt/c/Work/App", "c:/work/app", "wsl:Ubuntu", "", "x", false)
	if strings.Contains(ask.Text, "实际位置") {
		t.Errorf("/mnt/c 只是同一个目录的另一种写法：%s", ask.Text)
	}
}

func TestConsentRead(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	a, b := pair(s, "claude", "codex")
	if _, _, _, ask, p := s.ReadTarget(a, b); ask != nil || !strings.Contains(p, "no readable transcript") {
		t.Fatalf("nothing to read, so nothing to ask: %+v %q", ask, p)
	}
	e := ev("codex", proto.Stop, "")
	e.Transcript = "/h/.codex/sessions/x.jsonl"
	s.Apply(e)
	s.SetGoal(b, `fix "auth"`)

	_, _, path, ask, p := s.ReadTarget(a, b)
	if path != "" || ask == nil || strings.Contains(p, ask.ID) || !strings.Contains(p, "share") {
		t.Fatalf("expected a confirmation: %q %+v %q", path, ask, p)
	}
	for _, want := range []string{"Claude", a, "Codex", b, "read", `goal: "fix 'auth'"`} {
		if !strings.Contains(ask.Text, want) {
			t.Errorf("the confirmation should mention %q:\n%s", want, ask.Text)
		}
	}
	if s.Consent(ask.ID, proto.Once) != "" {
		t.Fatal("consent")
	}
	// 同意读对话不等于同意新开会话。
	if j, _, _ := spawnTask(s, a, "x"); j != nil {
		t.Fatal("reading consent must not start sessions")
	}
	if _, _, path, _, p := s.ReadTarget(a, b); path == "" || p != "" {
		t.Fatalf("the approved read should go through: %q", p)
	}
	_, _, path, ask, _ = s.ReadTarget(a, b)
	if path != "" || ask == nil {
		t.Fatal("the next read should ask again")
	}
	if s.Consent(ask.ID, proto.Always) != "" || len(s.Shared) != 1 || len(s.SpawnAllowed) != 0 {
		t.Fatalf("always should share this directory only: %v %v", s.Shared, s.SpawnAllowed)
	}
	if _, _, path, _, _ := s.ReadTarget(a, b); path == "" {
		t.Fatal("a shared directory should not ask")
	}
}

// 状态文件和状态输出里不留任务正文；重启中枢不影响还没回答的确认。
func TestAsksSurviveRestartWithoutBodies(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	a, _ := pair(s, "claude", "codex")
	_, ask, _ := spawnTask(s, a, "a private task body")
	b, err := json.Marshal(s)
	if err != nil || strings.Contains(string(b), "private task body") {
		t.Fatalf("the state file must not contain the task: %v", err)
	}
	r := &State{}
	if err := json.Unmarshal(b, r); err != nil {
		t.Fatal(err)
	}
	r.init()
	r.SetLang("en")
	if out := r.Consent(ask.ID, proto.Once); out != "" {
		t.Fatalf("consent after restart: %q", out)
	}
	if j, _, p := spawnTask(r, a, "a private task body"); j == nil {
		t.Fatalf("spawn after restart: %q", p)
	}
	if d := r.Describe("", "", true); strings.Contains(d, "private task body") || !strings.Contains(d, "allowed once") {
		t.Fatalf("status should log the decision without the task:\n%s", d)
	}
}
