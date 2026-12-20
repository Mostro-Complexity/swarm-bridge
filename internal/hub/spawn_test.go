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
	if job, prob := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "tests", "run tests", false); job != nil || !strings.Contains(prob, "allow-spawn") {
		t.Fatalf("expected spawn to be denied by default, got job=%v prob=%q", job, prob)
	} else if !strings.Contains(prob, `swarm-bridge allow-spawn "C:/p"`) || !strings.Contains(prob, `swarm-bridge spawn codex "C:/p" "<task>"`) || !strings.Contains(prob, "Do not start the agent another way") {
		t.Fatalf("denial should give the user both copyable commands: %q", prob)
	}

	// Enable spawn for C:/p
	s.SpawnAllowed = []string{"c:/p"}
	job, prob := s.PrepareSpawn(a, "codex", "C:/p", "c:/p", "windows", "Unit tests", "run go test", false)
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
	if j2, p2 := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "Docs", "check docs", false); j2 != nil || !strings.Contains(p2, "sidecar") {
		t.Fatalf("expected antigravity spawn without sidecar to fail, got j2=%v p2=%q", j2, p2)
	}
	s.Deliver("antigravity", "windows", "side-1")
	j3, p3 := s.PrepareSpawn(a, "antigravity", "C:/p", "c:/p", "windows", "Docs", "check docs", false)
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
		_, _ = s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "task", false)
	}
	if j4, p4 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "over limit", false); j4 != nil || !strings.Contains(p4, "rate limit") {
		t.Fatalf("expected hourly spawn rate limit, got j4=%v p4=%q", j4, p4)
	}

	// After 1 hour, rate limit resets
	*now = now.Add(time.Hour + time.Minute)
	if j5, p5 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "after reset", false); j5 == nil || p5 != "" {
		t.Fatalf("expected spawn after rate limit window, got j5=%v p5=%q", j5, p5)
	}

	// Hop recursion limit
	s.Sessions["claude:claude-1"].Hops = MaxSpawnHops
	if j6, p6 := s.PrepareSpawn(a, "claude", "C:/p", "c:/p", "windows", "", "too deep", false); j6 != nil || !strings.Contains(p6, "recursion limit") {
		t.Fatalf("expected recursion limit, got j6=%v p6=%q", j6, p6)
	}

	// Prompt body never appears in CLI status output
	if strings.Contains(s.Describe("", "", true), "after reset") {
		t.Fatal("spawn prompt body must not leak into CLI status")
	}
}
