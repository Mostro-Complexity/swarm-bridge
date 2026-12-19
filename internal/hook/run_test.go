package hook

import (
	"testing"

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
