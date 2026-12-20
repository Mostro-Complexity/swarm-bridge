// Package mcp 是给 agent 用的 stdio MCP 服务器。
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/spawn"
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

// toolsFor returns localized tool schemas (compact to minimize context tokens).
func toolsFor(lang string) []map[string]any {
	t := func(en, zh string) string { return i18n.TL(lang, en, zh) }
	return []map[string]any{
		{"name": "swarm_status", "annotations": readOnly,
			"description": t(
				"Inspect other AI agent sessions on this machine (directory, goal, edited files). Pass me to also pick up pending messages.",
				"查看本机其他 AI agent 会话：在哪个目录、做什么、正在改哪些文件。带上 me 会同时取走发给本会话的消息。",
			),
			"inputSchema": obj(map[string]any{
				"dir": str(t("Optional absolute directory filter", "只看这个目录（绝对路径），可省略")),
				"me":  str(t("Optional session code for this session", "本会话代号，可省略")),
			})},
		{"name": "swarm_send",
			"description": t(
				"Send an asynchronous message to another agent session without interrupting its current tool call. Prefer built-in tools for same-agent sessions.",
				"给另一个 agent 会话发消息（异步，不打断对方当前操作）。同一家 agent 的会话之间请优先用它自带的功能。",
			),
			"inputSchema": obj(map[string]any{
				"me":         str(t("This session code", "本会话代号")),
				"to":         str(t("Peer session code from swarm_status", "对方会话代号，见 swarm_status")),
				"text":       str(t("Message content with enough context (the peer cannot see your chat)", "要说的内容，写清背景，对方看不到你的对话")),
				"want_reply": map[string]any{"type": "boolean", "description": t("Set true if you want a reply", "需要对方回复时设为 true")},
			}, "me", "to", "text")},
		{"name": "swarm_reply",
			"description": t("Reply to a message received from another session.", "回复另一个会话发来的消息。"),
			"inputSchema": obj(map[string]any{
				"me":   str(t("This session code", "本会话代号")),
				"id":   str(t("Received message ID (msg-...)", "收到的消息编号 msg-…")),
				"text": str(t("Reply text", "回复内容")),
			}, "me", "id", "text")},
		{"name": "swarm_read", "annotations": readOnly,
			"description": t(
				"Read recent conversation turns of another session (requires user opt-in via share <dir>). Check swarm_status first.",
				"读另一个会话最近的对话（需要用户对该项目开启）。先看 swarm_status，只在需要细节时用。",
			),
			"inputSchema": obj(map[string]any{
				"me":      str(t("This session code", "本会话代号")),
				"session": str(t("Peer session code", "对方会话代号")),
			}, "me", "session")},
		{"name": "swarm_wait", "annotations": readOnly,
			"description": t(
				"Wait for a blocked file to be released (ticket), or wait for a reply to a sent message (msg-...).",
				"修改被拦下后等对方释放文件，或等一条消息的回复。",
			),
			"inputSchema": obj(map[string]any{
				"ticket":          str(t("Ticket ID from the block message, or message ID msg-...", "拦截提示里的 ticket，或消息编号 msg-…")),
				"timeout_seconds": map[string]any{"type": "integer", "description": t("Max seconds to wait (default 45)", "最多等多少秒，默认 45")},
			}, "ticket")},
		{"name": "swarm_override",
			"description": t(
				"Request a one-time pass for a blocked edit or git action with a specific reason (logged and sent to the file holder).",
				"修改或 git 操作被拦下后，确实必须继续时说明理由，放行一次。理由会记录并告知对方。",
			),
			"inputSchema": obj(map[string]any{
				"ticket": str(t("Ticket ID from the block message", "拦截提示里的 ticket")),
				"reason": str(t("Why this action cannot wait", "为什么现在必须做")),
			}, "ticket", "reason")},
		{"name": "swarm_goal",
			"description": t(
				"Publish a one-line summary of this session's current objective so peers know what you are working on.",
				"用一句话写下本会话当前目标，让其他 agent 看到。",
			),
			"inputSchema": obj(map[string]any{
				"me":   str(t("This session code", "本会话代号")),
				"goal": str(t("One-line objective", "一句话目标")),
			}, "me", "goal")},
		{"name": "swarm_spawn",
			"description": t(
				"Start a new session for another agent (claude, codex, antigravity), e.g. when the user asks to hand work off or open a new conversation. Requires the user's per-directory opt-in (allow-spawn). If refused, relay the returned commands to the user; never launch agent CLIs or apps directly as a workaround.",
				"为另一家 agent（claude、codex、antigravity）新开一个会话，例如用户要把工作交出去或新开对话时。需要用户先对该目录开启 allow-spawn。被拒绝时把返回的命令转告用户；不要改为直接启动 agent 命令行或应用。",
			),
			"inputSchema": obj(map[string]any{
				"me":     str(t("This session code", "本会话代号")),
				"agent":  str(t("Target agent: claude, codex, or antigravity", "目标 agent：claude、codex 或 antigravity")),
				"prompt": str(t("Self-contained task instructions for the new session", "给新会话的清晰任务说明（写清上下文和预期输出）")),
				"dir":    str(t("Optional target absolute directory (defaults to your current directory)", "目标绝对目录，可省略（默认用当前会话目录）")),
				"title":  str(t("Optional short title for the new session", "可选：新会话短标题")),
			}, "me", "agent", "prompt")},
	}
}

func call(cfg config.Client, name string, raw json.RawMessage) (string, error) {
	lang := i18n.Resolve(cfg.Lang)
	var a struct {
		Dir, Me, Ticket, Reason, Goal string
		To, Text, ID, Session         string
		Agent, Prompt, Title          string
		WantReply                     bool `json:"want_reply"`
		Timeout                       int  `json:"timeout_seconds"`
	}
	_ = json.Unmarshal(raw, &a)
	q := proto.Request{Me: a.Me, Ticket: a.Ticket, Reason: a.Reason, Goal: a.Goal, Lang: lang}
	wait := 5 * time.Second
	switch name {
	case "swarm_status":
		q = proto.Request{Op: "status", Me: a.Me, Lang: lang}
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
	case "swarm_spawn":
		return callSpawn(cfg, lang, a.Me, a.Agent, a.Dir, a.Title, a.Prompt)
	default:
		return i18n.TL(lang, "Unknown tool: ", "没有这个工具：") + name, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	r, err := client.Call(ctx, cfg, q)
	return r.Text, err
}

func callSpawn(cfg config.Client, lang, me, agent, dir, title, prompt string) (string, error) {
	dirKey := ""
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err == nil {
			dir = abs
		}
		c := paths.Ctx{Env: cfg.Env, DriveMount: cfg.DriveMount}
		s := filepath.ToSlash(dir)
		dirKey = c.Key(paths.Resolve(c.Abs(s, s)))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := client.Call(ctx, cfg, proto.Request{
		Op: "spawn_prepare", Me: me, Agent: agent, Dir: dir, Path: dirKey, To: cfg.Env, Title: title, Text: prompt, Lang: lang,
	})
	if err != nil {
		return "", err
	}
	if r.SpawnID == "" || r.SpawnMode == "sidecar" {
		return r.Text, nil
	}
	logPath, pid, err := spawn.Launch(agent, r.SpawnDir, r.SpawnID, r.SpawnPrompt)
	reportCtx, reportCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer reportCancel()
	if err != nil {
		_, _ = client.Call(reportCtx, cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: false, Reason: err.Error(), Lang: lang})
		return fmt.Sprintf(i18n.TL(lang,
			"Failed to launch %s session (%s): %v",
			"启动 %s 会话（%s）失败：%v",
		), hub.AgentName(agent), r.SpawnID, err), nil
	}
	_, _ = client.Call(reportCtx, cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: true, Lang: lang})
	return fmt.Sprintf(i18n.TL(lang,
		"Started %s (%s, pid %d) in %s.\nLog: %s\nThe new session will register with Swarm Bridge automatically; use swarm_status to check its progress.",
		"已启动 %s（%s，pid %d），目录：%s。\n日志：%s\n新会话会自动登记到 Swarm Bridge，可用 swarm_status 查看进展。",
	), hub.AgentName(agent), r.SpawnID, pid, r.SpawnDir, logPath), nil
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
			send(m.ID, "result", map[string]any{"tools": toolsFor(i18n.Resolve(cfg.Lang))})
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
					text = i18n.TL(cfg.Lang, "Swarm Bridge hub not reachable: ", "Swarm Bridge 中枢没有响应：") + err.Error()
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
