package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

func TestMessagingFields(t *testing.T) {
	idle := []byte(`{"hook_event_name":"Notification","session_id":"s","notification_type":"idle_prompt"}`)
	if Parse("claude", idle) != nil {
		t.Error("空闲通知不该当成在等用户批准")
	}
	perm := []byte(`{"hook_event_name":"Notification","session_id":"s","notification_type":"permission_prompt"}`)
	if in := Parse("claude", perm); in == nil || in.Kind != proto.Waiting {
		t.Error("权限通知应为等待")
	}
	for kind, waiting := range map[string]bool{"elicitation_dialog": true, "elicitation_response": false, "elicitation_complete": false, "auth_success": false} {
		if in := Parse("claude", []byte(`{"hook_event_name":"Notification","session_id":"s","notification_type":"`+kind+`"}`)); (in != nil && in.Kind == proto.Waiting) != waiting {
			t.Errorf("%s：是否在等用户判断错了", kind)
		}
	}
	if in := Parse("codex", []byte(`{"hook_event_name":"Interrupt","session_id":"s"}`)); in == nil || !in.Interrupted {
		t.Error("打断应有标记")
	}
	if in := Parse("claude", []byte(`{"hook_event_name":"PostToolUse","session_id":"s","agent_id":"a1","transcript_path":"/t.jsonl","tool_name":"Bash"}`)); in == nil || !in.Sub || in.Transcript != "/t.jsonl" {
		t.Error("子代理和记录路径没解析出来")
	}
	if in := Parse("antigravity", []byte(`{"hookEventName":"Stop","conversationId":"c","transcriptPath":"/t.jsonl","terminationReason":"USER_CANCELED"}`)); in == nil || !in.Interrupted || in.Transcript != "/t.jsonl" {
		t.Error("Antigravity 字段没解析出来")
	}
	if CanInbox("codex", "PreToolUse") || !CanInbox("claude", "PostToolUse") || !CanInbox("antigravity", "PreInvocation") {
		t.Error("能带消息的回调不对")
	}
}

// 中枢写的任务说明送进新会话时，hook 要认得出是哪个任务；别的会话发来的消息不算用户输入。
func TestOurPrompts(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		s := hub.NewState()
		s.SetLang(lang)
		s.SpawnAllowed = []string{"/p"}
		s.Apply(&proto.Event{Agent: "claude", Session: "a", Kind: proto.Stop, Env: "linux", Cwd: "/p", CwdKey: "/p"})
		s.Apply(&proto.Event{Agent: "codex", Session: "b", Kind: proto.Stop, Env: "linux", Cwd: "/p", CwdKey: "/p"})
		a, b := s.Sessions["claude:a"].Code, s.Sessions["codex:b"].Code
		job, _, problem := s.PrepareSpawn(a, "codex", "/p", "/p", "linux", "", "do it", false)
		if job == nil {
			t.Fatal(problem)
		}
		if m := ours.FindStringSubmatch(job.Prompt); m == nil || m[1] != job.ID {
			t.Errorf("[%s] 没认出任务 %s：%v", lang, job.ID, m)
		}
		s.Send(a, b, "hello", false)
		r := s.Apply(&proto.Event{Agent: "codex", Session: "b", Kind: proto.Prompt, Env: "linux", Cwd: "/p", CwdKey: "/p", Injected: true, CanInbox: true, CanNote: true})
		msg := r.Notes[len(r.Notes)-1]
		if m := ours.FindStringSubmatch(msg); m == nil || m[1] != "" {
			t.Errorf("[%s] 消息应该认得出，但不是任务：%q %v", lang, msg, m)
		}
	}
	for _, p := range []string{"修一下 spawn-abc12", "Swarm Bridge 怎么用", "看看 msg-abc12"} {
		if ours.MatchString(p) {
			t.Errorf("用户自己的话被当成了本程序送的：%s", p)
		}
	}
}

func TestSelfApproval(t *testing.T) {
	for command, tool := range map[string]string{
		`swarm-bridge allow-spawn "C:/proj"`:                                       "swarm_spawn",
		`cd /x && ~/.swarm-bridge/bin/swarm-bridge allow-spawn .`:                  "swarm_spawn",
		`swarm-bridge.exe share C:\\proj`:                                          "swarm_read",
		`bash -lc 'swarm-bridge spawn codex /p "run tests"'`:                       "swarm_spawn",
		`cmd.exe /c swarm-bridge.exe allow-spawn C:/proj`:                          "swarm_spawn",
		`& "$env:USERPROFILE\.swarm-bridge\bin\swarm-bridge.exe" allow-spawn C:/p`: "swarm_spawn",
		`echo ok; SWARM_BRIDGE_LANG=en swarm-bridge share .`:                       "swarm_read",
	} {
		if got := selfApproval(command, "en"); !strings.Contains(got, tool+" tool") {
			t.Errorf("%s：应该拦下并指向 %s，得到 %q", command, tool, got)
		}
	}
	for _, command := range []string{
		"swarm-bridge status", "swarm-bridge", "swarm-bridge disallow-spawn /p", "swarm-bridge unshare /p",
		`echo "swarm-bridge allow-spawn /p"`, `grep -rn "swarm-bridge share" docs`, `git commit -m "swarm-bridge spawn"`,
		"cat <<'EOF'\nswarm-bridge allow-spawn /p\nEOF", "./dist/swarm-bridge-linux-amd64 allow-spawn /p",
	} {
		if got := selfApproval(command, "en"); got != "" {
			t.Errorf("%s：不该拦，得到 %q", command, got)
		}
	}
}

// 中枢连不上也要拦；别的命令照常放行。
func TestSelfApprovalWithoutHub(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	// 连不上中枢时客户端会去启动装好的程序。放一个启动不了的，免得它把测试程序当中枢拉起来。
	if err := os.Mkdir(filepath.Join(home, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"swarm-bridge", "swarm-bridge.exe"} {
		if err := os.WriteFile(filepath.Join(home, "bin", name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hook := func(command string) string {
		return string(Run("claude", []byte(`{"hook_event_name":"PreToolUse","session_id":"s","cwd":"/","tool_name":"Bash","tool_input":{"command":"`+command+`"}}`)))
	}
	if out := hook("swarm-bridge allow-spawn /p"); !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "swarm_spawn") {
		t.Errorf("应该拦下：%s", out)
	}
	if out := hook("ls"); strings.Contains(out, "deny") {
		t.Errorf("不该拦：%s", out)
	}
}
