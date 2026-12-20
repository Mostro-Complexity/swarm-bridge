package hub

import (
	"encoding/json"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// 面板需要知道每条记录和消息涉及的双方，才能画出谁影响了谁。
func TestSnapshotRouting(t *testing.T) {
	s := NewState()
	s.Apply(ev("claude", proto.PreEdit, "1", f))
	s.Apply(ev("codex", proto.PreEdit, "2", f)) // 被拦下
	a := s.Sessions["claude:claude-1"].Code
	b := s.Sessions["codex:codex-1"].Code
	q := msgID(t, s.Send(b, a, "login() 改了吗", true))
	rep := msgID(t, s.Reply(a, q, "改了"))

	var v Snapshot
	if err := json.Unmarshal([]byte(s.Snapshot(nil)), &v); err != nil {
		t.Fatal(err)
	}
	var block, send *SnapshotEntry
	for i := range v.History {
		e := &v.History[i]
		switch {
		case e.KindCode == "block" && block == nil:
			block = e
		case e.KindCode == "send" && e.Ref == q:
			send = e
		}
	}
	if block == nil || block.WhoRef.Code != b || len(block.Against) != 1 || block.Against[0].Code != a {
		t.Fatalf("拦下记录应指向被拦的 Codex 和占用的 Claude：%+v", block)
	}
	if send == nil || send.WhoRef.Code != b || len(send.Against) != 1 || send.Against[0].Code != a || send.AtUnix == 0 {
		t.Fatalf("发消息记录应带发送方、接收方和时间：%+v", send)
	}
	var reply *SnapshotMessage
	for i := range v.Messages {
		if v.Messages[i].ID == rep {
			reply = &v.Messages[i]
		}
	}
	if reply == nil || reply.ReplyTo != q || reply.FromRef.Code != a || reply.ToRef.Code != b {
		t.Fatalf("回复应指向原消息和双方：%+v", reply)
	}
	if len(v.Locks) != 1 || v.Locks[0].Holder.Code != a || len(v.Locks[0].Waiters) != 1 || v.Locks[0].Waiters[0].Code != b {
		t.Fatalf("占用列表应显示 Claude 在改、Codex 在等：%+v", v.Locks)
	}
}
