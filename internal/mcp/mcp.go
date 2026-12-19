// Package mcp 是给 agent 用的 stdio MCP 服务器。
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

type msg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(d string) map[string]any { return map[string]any{"type": "string", "description": d} }

var readOnly = map[string]any{"readOnlyHint": true}

// 工具保持少而短，少占上下文。
var tools = []map[string]any{
	{"name": "swarm_status", "annotations": readOnly,
		"description": "查看本机其他 AI agent 会话：在哪个目录、做什么、正在改哪些文件。带上 me 会同时取走发给本会话的消息。",
		"inputSchema": obj(map[string]any{"dir": str("只看这个目录（绝对路径），可省略"), "me": str("本会话代号，可省略")})},
	{"name": "swarm_send",
		"description": "给另一个 agent 会话发消息（异步，不打断对方当前操作）。同一家 agent 的会话之间请优先用它自带的功能。",
		"inputSchema": obj(map[string]any{"me": str("本会话代号"), "to": str("对方会话代号，见 swarm_status"), "text": str("要说的内容，写清背景，对方看不到你的对话"), "want_reply": map[string]any{"type": "boolean", "description": "需要对方回复时设为 true"}}, "me", "to", "text")},
	{"name": "swarm_reply",
		"description": "回复另一个会话发来的消息。",
		"inputSchema": obj(map[string]any{"me": str("本会话代号"), "id": str("收到的消息编号 msg-…"), "text": str("回复内容")}, "me", "id", "text")},
	{"name": "swarm_read", "annotations": readOnly,
		"description": "读另一个会话最近的对话（需要用户对该项目开启）。先看 swarm_status，只在需要细节时用。",
		"inputSchema": obj(map[string]any{"me": str("本会话代号"), "session": str("对方会话代号")}, "me", "session")},
	{"name": "swarm_wait", "annotations": readOnly,
		"description": "修改被拦下后等对方释放文件，或等一条消息的回复。",
		"inputSchema": obj(map[string]any{"ticket": str("拦截提示里的 ticket，或消息编号 msg-…"), "timeout_seconds": map[string]any{"type": "integer", "description": "最多等多少秒，默认 45"}}, "ticket")},
	{"name": "swarm_override",
		"description": "修改或 git 操作被拦下后，确实必须继续时说明理由，放行一次。理由会记录并告知对方。",
		"inputSchema": obj(map[string]any{"ticket": str("拦截提示里的 ticket"), "reason": str("为什么现在必须做")}, "ticket", "reason")},
	{"name": "swarm_goal",
		"description": "用一句话写下本会话当前目标，让其他 agent 看到。",
		"inputSchema": obj(map[string]any{"me": str("本会话代号"), "goal": str("一句话目标")}, "me", "goal")},
}

func call(cfg config.Client, name string, raw json.RawMessage) (string, error) {
	var a struct {
		Dir, Me, Ticket, Reason, Goal string
		To, Text, ID, Session         string
		WantReply                     bool `json:"want_reply"`
		Timeout                       int  `json:"timeout_seconds"`
	}
	_ = json.Unmarshal(raw, &a)
	q := proto.Request{Me: a.Me, Ticket: a.Ticket, Reason: a.Reason, Goal: a.Goal}
	wait := 5 * time.Second
	switch name {
	case "swarm_status":
		q = proto.Request{Op: "status", Me: a.Me}
		if a.Dir != "" {
			c := paths.Ctx{Env: cfg.Env, DriveMount: cfg.DriveMount}
			q.Path = c.Key(c.Abs(a.Dir, a.Dir))
		}
	case "swarm_wait":
		q.Op, q.Secs = "wait", a.Timeout
		wait = 110 * time.Second
	case "swarm_override":
		q.Op = "override"
	case "swarm_send":
		q.Op, q.To, q.Text, q.WantReply = "send", a.To, a.Text, a.WantReply
	case "swarm_reply":
		q.Op, q.Msg, q.Text = "reply", a.ID, a.Text
	case "swarm_read":
		q.Op, q.To = "read", a.Session
	case "swarm_goal":
		q.Op = "goal"
	default:
		return "没有这个工具：" + name, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	r, err := client.Call(ctx, cfg, q)
	return r.Text, err
}

// Serve 读写换行分隔的 JSON-RPC。
func Serve(in io.Reader, out io.Writer) error {
	cfg := config.Load()
	var mu sync.Mutex
	var wg sync.WaitGroup
	send := func(id json.RawMessage, key string, v any) {
		b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, key: v})
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, _ = out.Write(append(b, '\n'))
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || len(m.ID) == 0 || m.Method == "" {
			continue // 通知和响应不用回
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2025-06-18"
			}
			send(m.ID, "result", map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": "swarm-bridge", "version": config.Version}})
		case "ping":
			send(m.ID, "result", map[string]any{})
		case "tools/list":
			send(m.ID, "result", map[string]any{"tools": tools})
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(m.Params, &p)
			wg.Add(1)
			go func(id json.RawMessage) {
				defer wg.Done()
				text, err := call(cfg, p.Name, p.Arguments)
				if err != nil {
					text = "Swarm Bridge 中枢没有响应：" + err.Error()
				}
				send(id, "result", map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil})
			}(m.ID)
		default:
			send(m.ID, "error", map[string]any{"code": -32601, "message": "method not found"})
		}
	}
	wg.Wait()
	return sc.Err()
}
