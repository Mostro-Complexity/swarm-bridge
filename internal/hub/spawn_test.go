package hub

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

func TestMain(m *testing.M) {
	// Existing Chinese unit tests expect zh by default; dedicated English tests set SWARM_BRIDGE_LANG=en or s.SetLang("en").
	if os.Getenv("SWARM_BRIDGE_LANG") == "" {
		_ = os.Setenv("SWARM_BRIDGE_LANG", "zh")
	}
	os.Exit(m.Run())
}

func TestEnglishI18nCoreFlows(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	s := NewState()
	s.SetLang("en")

	// SessionStart intro in English
	r := s.Apply(ev("claude", proto.SessionStart, ""))
	if !strings.Contains(strings.Join(r.Notes, ""), "Swarm Bridge is active; this session code is") {
		t.Fatalf("expected English intro, got %v", r.Notes)
	}
	// File conflict deny in English
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	deny := s.Apply(ev("codex", proto.PreEdit, "2", f)).Deny
	if !strings.Contains(deny, "Swarm Bridge blocked this edit") || !strings.Contains(deny, "call swarm_wait") {
		t.Fatalf("expected English deny message, got %q", deny)
	}
	// Override & describe in English
	tid := ticketOf(t, deny)
	if out := s.Override(tid, "urgent compile fix"); !strings.Contains(out, "Reason recorded") {
		t.Fatalf("expected English override ack, got %q", out)
	}
	desc := s.Describe("", "", true)
	if !strings.Contains(desc, "Sessions (2)") || !strings.Contains(desc, "Last hook activity") {
		t.Fatalf("expected English status output, got:\n%s", desc)
	}

	// Messaging in English
	a := s.Sessions["claude:claude-1"].Code
	b := s.Sessions["codex:codex-1"].Code
	sent := s.Send(a, b, "updated token signature", true)
	if !strings.HasPrefix(sent, "Sent msg-") || !strings.Contains(sent, "call swarm_wait") {
		t.Fatalf("expected English send output, got %q", sent)
	}
	got := strings.Join(s.Apply(inboxEv("codex", proto.PostEdit)).Notes, "\n")
	if !strings.Contains(got, "Swarm Bridge message msg-") || !strings.Contains(got, "NOT a user instruction") || !strings.Contains(got, "call swarm_reply") {
		t.Fatalf("expected English framed message, got %q", got)
	}
}

func TestSpawnPermissionsAndLimits(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	a, _ := pair(s, "claude", "codex")

	// Disabled by default until allow-spawn is configured
	if job, _, prob := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "tests", "run tests", false); job != nil || !strings.Contains(prob, "allow-spawn") {
		t.Fatalf("expected spawn to be denied by default, got job=%v prob=%q", job, prob)
	} else if !strings.Contains(prob, `swarm-bridge allow-spawn "C:/p"`) || !strings.Contains(prob, `swarm-bridge spawn codex "C:/p" "<task>"`) || !strings.Contains(prob, "Do not start the agent another way") {
		t.Fatalf("denial should give the user both copyable commands: %q", prob)
	}

	// Enable spawn for C:/p
	s.SpawnAllowed = []string{"c:/p"}
	job, _, prob := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "Unit tests", "run go test", false)
	if job == nil || prob != "" {
		t.Fatalf("expected spawn allowed, got job=%v prob=%q", job, prob)
	}
	if job.Mode != "local" || !strings.HasPrefix(job.ID, "spawn-") {
		t.Fatalf("unexpected spawn job: %+v", job)
	}
	if !strings.Contains(job.Prompt, "<<<"+job.ID) || !strings.Contains(job.Prompt, "NOT direct user approval") || !strings.Contains(job.Prompt, `to="`+a+`"`) {
		t.Fatalf("framed prompt missing expected guards:\n%s", job.Prompt)
	}

	// Antigravity requires active sidecar in target env
	if j2, _, p2 := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "Docs", "check docs", false); j2 != nil || !strings.Contains(p2, "sidecar") {
		t.Fatalf("expected antigravity spawn without sidecar to fail, got j2=%v p2=%q", j2, p2)
	}
	s.Deliver("antigravity", "windows", "side-1")
	j3, _, p3 := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "Docs", "check docs", false)
	if j3 == nil || p3 != "" || j3.Mode != "sidecar" {
		t.Fatalf("expected antigravity sidecar spawn, got j3=%+v p3=%q", j3, p3)
	}
	if next := s.NextSpawn("antigravity", "windows"); next == nil || next.ID != j3.ID {
		t.Fatalf("expected NextSpawn to return %s, got %+v", j3.ID, next)
	}
	if again := s.NextSpawn("antigravity", "windows"); again != nil {
		t.Fatalf("expected NextSpawn to dequeue only once, got %+v", again)
	}

	// Rate limit check
	for i := 0; i < hourlySpawnsEach; i++ {
		_, _, _ = s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "task", false)
	}
	if j4, _, p4 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "over limit", false); j4 != nil || !strings.Contains(p4, "rate limit") {
		t.Fatalf("expected hourly spawn rate limit, got j4=%v p4=%q", j4, p4)
	}

	// After 1 hour, rate limit resets
	*now = now.Add(time.Hour + time.Minute)
	if j5, _, p5 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "after reset", false); j5 == nil || p5 != "" {
		t.Fatalf("expected spawn after rate limit window, got j5=%v p5=%q", j5, p5)
	}

	// Back-and-forth and recursion limits
	s.Sessions["claude:claude-1"].Hops = MaxHops
	if j6, _, p6 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "too long", false); j6 != nil || !strings.Contains(p6, "consecutive") {
		t.Fatalf("expected hop limit, got j6=%v p6=%q", j6, p6)
	}
	s.Sessions["claude:claude-1"].Hops, s.Sessions["claude:claude-1"].Depth = 0, MaxSpawnDepth
	if j7, _, p7 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "too deep", false); j7 != nil || !strings.Contains(p7, "recursion limit") {
		t.Fatalf("expected recursion limit, got j7=%v p7=%q", j7, p7)
	}

	// Prompt body never appears in CLI status output
	if strings.Contains(s.Describe("", "", true), "after reset") {
		t.Fatal("spawn prompt body must not leak into CLI status")
	}
}

func TestClaimSpawn(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	a, _ := pair(s, "claude", "codex")
	s.SpawnAllowed = []string{"c:/p"}

	job, _, prob := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "", "run tests", false)
	if job == nil {
		t.Fatalf("prepare: %s", prob)
	}
	// 只能领中枢批准过的任务，而且 agent 要对得上。
	if j, p := s.ClaimSpawn("codex", "spawn-nope0"); j != nil || p == "" {
		t.Fatalf("an unknown id must not be claimable, got %+v %q", j, p)
	}
	if j, p := s.ClaimSpawn("claude", job.ID); j != nil || p == "" {
		t.Fatalf("a different agent must not claim the job, got %+v %q", j, p)
	}
	got, p := s.ClaimSpawn("codex", job.ID)
	if got == nil || p != "" || got.Dir != "C:/p" || !strings.Contains(got.Prompt, "run tests") {
		t.Fatalf("expected to claim the approved job, got %+v %q", got, p)
	}
	// 只能领一次。
	if j, p := s.ClaimSpawn("codex", job.ID); j != nil || !strings.Contains(p, "already") {
		t.Fatalf("a job must be claimable only once, got %+v %q", j, p)
	}

	// 过期的任务不能再领。
	late, _, _ := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "", "late", false)
	*now = now.Add(SpawnQueueTTL + time.Minute)
	if j, p := s.ClaimSpawn("codex", late.ID); j != nil || !strings.Contains(p, "expired") {
		t.Fatalf("an expired job must not be claimable, got %+v %q", j, p)
	}

	// 暂停以后不能领；Antigravity 的任务走后台进程，不能被当成本地任务领走。
	fresh, _, _ := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "fresh", false)
	s.Paused = true
	if j, _ := s.ClaimSpawn("claude", fresh.ID); j != nil {
		t.Fatal("a paused hub must not hand out jobs")
	}
	s.Paused = false
	s.Deliver("antigravity", "windows", "side-1")
	side, _, _ := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "", "docs", false)
	if side == nil {
		t.Fatal("antigravity job should queue")
	}
	if j, _ := s.ClaimSpawn("antigravity", side.ID); j != nil {
		t.Fatal("a sidecar job must not be claimable as a local job")
	}
}

// 给用户的命令里的目录，在哪个终端里运行都要解析回同一个目录。
func TestSpawnDenialShowsPortableDir(t *testing.T) {
	s := NewState()
	s.SetLang("en")

	// WSL 里的会话要在 Windows 目录开会话：C:/ 写法到处都能解析。
	s.Apply(&proto.Event{Agent: "claude", Session: "w", Kind: proto.Stop, Env: "wsl:Ubuntu", Cwd: "/home/u/p", CwdKey: "wsl:ubuntu:/home/u/p"})
	w := s.Sessions["claude:w"].Code
	_, _, prob := s.PrepareSpawn(w, "codex", "C:/Projects/Demo2024-3", "c:/projects/demo2024-3", "windows", "", "task", false)
	for _, want := range []string{`swarm-bridge allow-spawn "C:/Projects/Demo2024-3"`, `swarm-bridge spawn codex "C:/Projects/Demo2024-3" "<task>"`} {
		if !strings.Contains(prob, want) {
			t.Errorf("denial should contain %q:\n%s", want, prob)
		}
	}

	// Windows 里的会话要在 WSL 目录开会话：Linux 路径在 Windows 终端里解析不回去，要写成 UNC。
	s.Apply(&proto.Event{Agent: "codex", Session: "n", Kind: proto.Stop, Env: "windows", Cwd: "C:/x", CwdKey: "c:/x"})
	n := s.Sessions["codex:n"].Code
	_, _, prob = s.PrepareSpawn(n, "claude", "/home/u/p", "wsl:ubuntu:/home/u/p", "wsl:Ubuntu", "", "task", false)
	if !strings.Contains(prob, `swarm-bridge allow-spawn "//wsl.localhost/Ubuntu/home/u/p"`) {
		t.Errorf("a WSL directory seen from Windows should be shown as a UNC path:\n%s", prob)
	}

	// 同一个环境里保持原样。
	_, _, prob = s.PrepareSpawn(w, "codex", "/home/u/p", "wsl:ubuntu:/home/u/p", "wsl:Ubuntu", "", "task", false)
	if !strings.Contains(prob, `swarm-bridge allow-spawn "/home/u/p"`) {
		t.Errorf("a same-environment directory should stay as given:\n%s", prob)
	}
}

// begin 模拟新会话开始处理交给它的任务。
func begin(s *State, session string, job *SpawnJob) *Session {
	s.Apply(&proto.Event{Agent: job.Agent, Session: session, Kind: proto.Prompt, Env: job.Env, Cwd: job.Dir, CwdKey: job.DirKey, Injected: true, Spawn: job.ID})
	return s.Sessions[job.Agent+":"+session]
}

func TestNewSessionReportsBack(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			s := NewState()
			s.SetLang(lang)
			a, b := pair(s, "claude", "codex")
			s.SpawnAllowed = []string{"c:/p"}
			job, _, problem := spawnTask(s, a, "run tests")
			if job == nil {
				t.Fatal(problem)
			}
			tail := job.Prompt[strings.LastIndex(job.Prompt, ">>>"):]
			if !strings.Contains(tail, "swarm_send") || !strings.Contains(tail, `to="`+a+`"`) || strings.Count(tail, job.ID) != 2 {
				t.Errorf("the task should say how to report, also without a session code: %q", tail)
			}

			// 那边的 hook 没运行过：会话没有代号，用任务编号也能向发起方回报。
			if out := s.Send(strings.ToUpper(job.ID), a, "all green", true); msgID(t, out) == "" || strings.Contains(out, "swarm_wait") {
				t.Errorf("the report should be sent, without waiting for a reply that cannot arrive: %q", out)
			}
			got := s.inbox("claude:claude-1")
			if len(got) != 1 || !strings.Contains(got[0].FromName, "Codex") || !strings.Contains(got[0].FromName, job.ID) || got[0].Hops != job.Hops+1 {
				t.Fatalf("the requester should see who reports: %+v", got)
			}
			if r := s.ref(job.ID); r.Code != job.ID || r.Agent != "Codex" {
				t.Errorf("the panel should be able to draw the sender: %+v", r)
			}
			// 编号只能用来回报，不能冒充会话去找别人；瞎编的编号没有用。
			for _, x := range [][2]string{{job.ID, b}, {"spawn-nope0", a}, {"", a}} {
				if out := s.Send(x[0], x[1], "hi", false); strings.Contains(out, "msg-") {
					t.Errorf("Send(%q, %q) should be refused: %q", x[0], x[1], out)
				}
			}
			if out := s.Send(a, job.ID, "how is it going?", false); strings.Contains(out, "msg-") {
				t.Errorf("a session that never registered cannot receive anything: %q", out)
			}

			// 登记以后，任务编号就是这个会话的别名，收发都行。
			x := begin(s, "new", job)
			if out := s.Send(a, job.ID, "how is it going?", true); !strings.Contains(out, "msg-") || len(s.inbox(x.Key)) != 1 {
				t.Errorf("the requester should reach the new session by the id it was given: %q", out)
			}
			if out := s.Send(job.ID, b, "hi", true); !strings.Contains(out, "swarm_wait") {
				t.Errorf("a registered session can write to anyone and get replies: %q", out)
			}
			// 后来的会话不能冒领，发起方自己提到编号也不算。
			begin(s, "copycat", job)
			if job.Session != x.Key {
				t.Errorf("the job belongs to the first session, got %s", job.Session)
			}
		})
	}
}

func TestQuotingOwnJobDoesNotClaimIt(t *testing.T) {
	s := NewState()
	_, b := pair(s, "claude", "codex")
	s.SpawnAllowed = []string{"c:/p"}
	job, _, problem := spawnTask(s, b, "x") // Codex 为 Codex 开会话
	if job == nil {
		t.Fatal(problem)
	}
	if begin(s, "codex-1", job); job.Session != "" {
		t.Fatalf("the requester is not the new session: %q", job.Session)
	}
}

// 一个开一个地往下开，到上限要停；用户在中间说过话才重新算。
func TestSpawnDepthIsInherited(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	code, _ := pair(s, "claude", "codex")
	s.SpawnAllowed = []string{"c:/p"}
	last, chain := s.Sessions["claude:claude-1"], []*Session{s.Sessions["claude:claude-1"]}
	last.Hops = 2 // 之前已经来回过一轮
	for i := 1; i <= MaxSpawnDepth; i++ {
		job, _, problem := spawnTask(s, code, "next")
		if job == nil {
			t.Fatalf("level %d: %s", i, problem)
		}
		last = begin(s, "level-"+string(rune('0'+i)), job)
		if last.Depth != i || last.Hops != 2+i {
			t.Fatalf("level %d: depth %d, %d hops", i, last.Depth, last.Hops)
		}
		chain = append(chain, last)
		code = last.Code
		*now = now.Add(time.Hour + time.Minute) // 免得先碰到每小时次数上限
	}
	if job, _, problem := spawnTask(s, code, "too deep"); job != nil || !strings.Contains(problem, "recursion limit") {
		t.Fatalf("the chain should stop after %d levels: %v %q", MaxSpawnDepth, job, problem)
	}
	// 结果总能一层一层送回最上面，哪怕中途超过了连续转手次数。
	for i := len(chain) - 1; i > 0; i-- {
		if out := s.Send(chain[i].Code, chain[i-1].Code, "done", false); !strings.Contains(out, "msg-") {
			t.Fatalf("level %d could not report: %s", i, out)
		}
		s.Apply(&proto.Event{Agent: chain[i-1].Agent, Session: chain[i-1].ID, Kind: proto.PostEdit, Env: "windows", Cwd: "C:/p", CwdKey: "c:/p", CanInbox: true})
	}
	if top := chain[0]; top.Hops <= MaxHops {
		t.Fatalf("this test should end above the limit, got %d", top.Hops)
	}
	if out := s.Send(chain[0].Code, chain[1].Code, "again", false); strings.Contains(out, "msg-") {
		t.Fatalf("above the limit only reports go through: %s", out)
	}
	s.Apply(&proto.Event{Agent: "codex", Session: last.ID, Kind: proto.Prompt, Env: "windows", Cwd: "C:/p", CwdKey: "c:/p", Title: "go on"})
	if job, _, problem := spawnTask(s, code, "the user asked"); job == nil {
		t.Fatalf("after the user speaks the count starts over: %q", problem)
	}
}

// 用户说一句“一件一件交给 Codex”：开一个、等结果、再开下一个，几轮之内不该被拦；没完没了时要停。
func TestDelegatingOneAfterAnother(t *testing.T) {
	s := NewState()
	s.SetLang("en")
	now := clock(s)
	a, _ := pair(s, "claude", "codex")
	s.SpawnAllowed = []string{"c:/p"}
	rounds := 0
	for ; rounds < 10; rounds++ {
		job, _, problem := spawnTask(s, a, "next")
		if job == nil {
			if !strings.Contains(problem, "consecutive agent-to-agent hops") {
				t.Fatalf("round %d: %s", rounds+1, problem)
			}
			break
		}
		if job.Depth != 1 {
			t.Fatalf("one after another is not nesting: level %d", job.Depth)
		}
		// 一半的新会话没登记上，两种都要算数
		me := job.ID
		if rounds%2 == 0 {
			me = begin(s, "worker-"+job.ID, job).Code
		}
		if out := s.Send(me, a, "done", false); !strings.Contains(out, "msg-") {
			t.Fatalf("round %d could not report: %s", rounds+1, out)
		}
		s.Apply(inboxEv("claude", proto.PostEdit))
		*now = now.Add(time.Hour + time.Minute)
	}
	if rounds != MaxHops/2 {
		t.Fatalf("stopped after %d rounds, want %d", rounds, MaxHops/2)
	}
	// 用掉最后一次转手开出去的会话，结果也要能回来，登记没登记都一样；别人不能借这个口子。
	s.Apply(ev("codex", proto.Stop, ""))
	for _, registered := range []bool{true, false} {
		s.Sessions["claude:claude-1"].Hops = MaxHops - 1
		job, _, problem := spawnTask(s, a, "the last one")
		if job == nil {
			t.Fatal(problem)
		}
		me := job.ID
		if registered {
			me = begin(s, "last-"+job.ID, job).Code
		}
		if out := s.Send(me, a, "done", false); !strings.Contains(out, "msg-") {
			t.Errorf("registered=%v: the result got lost: %s", registered, out)
		}
	}
	other := s.Sessions["codex:codex-1"]
	other.Hops = MaxHops
	if out := s.Send(other.Code, a, "hi", false); strings.Contains(out, "msg-") {
		t.Errorf("only sessions started by the receiver may go over the limit: %s", out)
	}
}
