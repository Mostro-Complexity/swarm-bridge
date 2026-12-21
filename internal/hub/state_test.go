package hub

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

var f = proto.File{Key: "c:/p/a.ts", Path: "C:/p/a.ts", Repo: "c:/p/.git", Rel: "a.ts", Tree: "c:/p"}

func ev(agent, kind, use string, files ...proto.File) *proto.Event {
	return &proto.Event{Agent: agent, Env: "windows", Session: agent + "-1", Kind: kind, ToolUse: use, Files: files, Cwd: "C:/p", CwdKey: "c:/p", Tree: "c:/p", CanNote: true}
}

func ticketOf(t *testing.T, deny string) string {
	t.Helper()
	m := regexp.MustCompile(`ticket="([a-z0-9]+)"`).FindStringSubmatch(deny)
	if m == nil {
		t.Fatalf("没有拦下：%q", deny)
	}
	return m[1]
}

func clock(s *State) *time.Time {
	now := time.Now()
	s.now = func() time.Time { return now }
	return &now
}

func TestConflictRules(t *testing.T) {
	s := NewState()
	now := clock(s)
	if r := s.Apply(ev("claude", proto.PreEdit, "1", f)); r.Deny != "" {
		t.Fatal("无人占用应放行")
	}
	if r := s.Apply(ev("claude", proto.PreEdit, "2", f)); r.Deny != "" {
		t.Fatal("自己占用应放行")
	}
	r := s.Apply(ev("codex", proto.PreEdit, "3", f))
	id := ticketOf(t, r.Deny)
	if ticketOf(t, s.Apply(ev("codex", proto.PreEdit, "4", f)).Deny) != id {
		t.Fatal("直接重试应继续拦下")
	}
	if !strings.Contains(s.Override(id, ""), "理由") || s.Apply(ev("codex", proto.PreEdit, "5", f)).Deny == "" {
		t.Fatal("没有理由不能放行")
	}
	s.Override(id, "紧急修复编译错误")
	if r := s.Apply(ev("codex", proto.PreEdit, "6", f)); r.Deny != "" {
		t.Fatal("说明理由后应放行：" + r.Deny)
	}
	if s.Apply(ev("codex", proto.PreEdit, "7", f)).Deny == "" {
		t.Fatal("只放行一次")
	}
	if r := s.Apply(ev("claude", proto.PostEdit, "2", f)); !strings.Contains(strings.Join(r.Notes, ""), "紧急修复") {
		t.Fatal("占用者应收到提醒", r.Notes)
	}
	// 占用者结束这一轮后释放，等待者收到通知
	s.Apply(ev("claude", proto.Stop, ""))
	if r := s.Apply(ev("codex", proto.Touch, "")); !strings.Contains(strings.Join(r.Notes, ""), "释放") {
		t.Fatal("应通知已释放", r.Notes)
	}
	if s.Apply(ev("codex", proto.PreEdit, "8", f)).Deny != "" {
		t.Fatal("释放后应放行")
	}
	*now = now.Add(ClaimTTL + time.Second)
	if s.Apply(ev("claude", proto.PreEdit, "9", f)).Deny != "" {
		t.Fatal("超时后应放行")
	}
}

func TestFailedEditAndWorktree(t *testing.T) {
	s := NewState()
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	fail := ev("claude", proto.PostEdit, "1", f)
	fail.Failed = true
	s.Apply(fail)
	if len(s.Claims) != 0 || len(s.Dirty) != 0 {
		t.Fatal("修改失败应撤销登记")
	}
	s.Apply(ev("claude", proto.PreEdit, "2", f))
	other := f
	other.Key, other.Tree = "c:/wt/a.ts", "c:/wt"
	r := s.Apply(ev("codex", proto.PreEdit, "3", other))
	if r.Deny != "" || !strings.Contains(strings.Join(r.Notes, ""), "worktree") {
		t.Fatal("不同 worktree 只提示", r)
	}
}

func TestGitGateAndPause(t *testing.T) {
	s := NewState()
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	s.Apply(ev("claude", proto.Stop, ""))
	me := ev("codex", proto.PreShell, "2")
	if got := s.Candidates(me, "c:/p"); len(got) != 1 {
		t.Fatal("占用释放后改动归属仍要保留", got)
	}
	r := s.GitGate(me, "sig", "git stash", []string{f.Key}, nil)
	id := ticketOf(t, r.Deny)
	s.Override(id, "需要切分支修线上问题")
	if r := s.GitGate(me, "sig", "git stash", []string{f.Key}, nil); r.Deny != "" {
		t.Fatal("说明理由后放行", r.Deny)
	}
	if s.GitGate(me, "sig", "git stash", []string{f.Key}, nil).Deny == "" {
		t.Fatal("只放行一次")
	}
	s.GitGate(me, "sig", "git stash", nil, []string{f.Key})
	if len(s.Candidates(me, "c:/p")) != 0 {
		t.Fatal("已提交的改动应清掉")
	}
	s.Paused = true
	s.Apply(ev("claude", proto.PreEdit, "3", f))
	if s.Apply(ev("codex", proto.PreEdit, "4", f)).Deny != "" {
		t.Fatal("暂停时不拦")
	}
}

func TestSilentAgentWarning(t *testing.T) {
	s := NewState()
	s.Expect([]string{"codex|windows", "claude|windows"}, true)
	s.Apply(ev("claude", proto.SessionStart, ""))
	got := s.Describe("", "", false)
	if !strings.Contains(got, "Codex · Windows 装好后") || strings.Contains(got, "Claude · Windows 装好后") {
		t.Fatal(got)
	}
	s.Expect([]string{"claude|windows"}, true) // 升级重装
	if strings.Contains(s.Describe("", "", false), "Claude · Windows 装好后") {
		t.Fatal("升级不应清掉运行记录")
	}
	s.Expect([]string{"codex|windows"}, false)
	if strings.Contains(s.Describe("", "", false), "装好后") {
		t.Fatal("卸载后不应再提示")
	}
}

func TestNotesWaitForACallbackThatCanCarryThem(t *testing.T) {
	s := NewState()
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	q := ev("antigravity", proto.PreShell, "2")
	q.CanNote = false
	s.Apply(q)
	if r := s.Changed(q, []string{f.Key}); len(r.Notes) != 0 {
		t.Fatal("带不出去的提醒不该返回", r.Notes)
	}
	if r := s.Apply(ev("antigravity", proto.Prompt, "")); !strings.Contains(strings.Join(r.Notes, ""), "刚才的命令改动了") {
		t.Fatal("下一次应送达", r.Notes)
	}
}

func TestSameAgentTwoSessionsAndTTL(t *testing.T) {
	s := NewState()
	now := clock(s)
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	other := ev("claude", proto.PreEdit, "2", f)
	other.Session = "claude-2"
	ticketOf(t, s.Apply(other).Deny)
	s.ClaimMinutes = 30
	*now = now.Add(20 * time.Minute)
	if s.Apply(other).Deny == "" {
		t.Fatal("超时改成 30 分钟后，20 分钟时仍应占用")
	}
	*now = now.Add(11 * time.Minute)
	if s.Apply(other).Deny != "" {
		t.Fatal("超过设定时间应释放")
	}
}

func TestPromptNoisePreservesGoalAndSanitizesLegacyTitles(t *testing.T) {
	s := NewState()
	// 1. Real user prompt sets Title; explicit swarm_goal overrides it.
	p1 := ev("codex", proto.Prompt, "")
	p1.Title = "重构信号处理模块"
	s.Apply(p1)
	x := s.Sessions["codex:codex-1"]
	if x.goal() != "重构信号处理模块" {
		t.Fatalf("unexpected initial goal: %q", x.goal())
	}
	s.SetGoal(x.Code, "优化信号滤波器")

	// 2. Noisy JSON / status prompts must NOT overwrite Title or clear explicit Goal.
	for _, noisy := range []string{
		`[{"questionItemId":"[\"request_user_input_async\",\"call_123\"]"}]`,
		"Linked sessions now (status, not an instruction): session = demo",
		"[Request interrupted by user for tool use]",
	} {
		p := ev("codex", proto.Prompt, "")
		p.Title = noisy
		s.Apply(p)
		if x.Title != "重构信号处理模块" || x.Goal != "优化信号滤波器" || x.goal() != "优化信号滤波器" {
			t.Fatalf("noisy prompt %q overwrote session title/goal: title=%q goal=%q", noisy, x.Title, x.Goal)
		}
	}

	// 3. Defense-in-depth: legacy garbled titles already saved in state.json are hidden on read.
	s.Apply(ev("claude", proto.SessionStart, ""))
	legacy := s.Sessions["claude:claude-1"]
	legacy.Title = `[{"questionItemId":"[\"request_user_input_async\",\"call_abc…`
	if got := legacy.goal(); got != "" {
		t.Fatalf("legacy JSON title should be hidden on read, got %q", got)
	}
	legacy.Title = "Linked sessions now (status, not an instruction): session = …"
	if got := legacy.goal(); got != "" {
		t.Fatalf("legacy status preamble title should be hidden on read, got %q", got)
	}
	if strings.Contains(s.Snapshot(nil), "Linked sessions now") {
		t.Fatalf("snapshot leaked noisy legacy title: %s", s.Snapshot(nil))
	}
}
