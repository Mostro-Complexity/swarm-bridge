// Package mcp 是给 agent 用的 stdio MCP 服务器。
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/spawn"
)

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(d string) map[string]any { return map[string]any{"type": "string", "description": d} }

// 工具的性质。应用据此决定要不要先请用户批准这次调用；没标的按最危险处理，后台会话里没人能批，会直接被拒绝。
var (
	readOnly = map[string]any{"readOnlyHint": true}
	// talk 是只在本机的会话之间传话的工具：不改也不删任何东西，也不连外面。
	talk = map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false}
)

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
		{"name": "swarm_send", "annotations": talk,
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
		{"name": "swarm_reply", "annotations": talk,
			"description": t("Reply to a message received from another session.", "回复另一个会话发来的消息。"),
			"inputSchema": obj(map[string]any{
				"me":   str(t("This session code", "本会话代号")),
				"id":   str(t("Received message ID (msg-...)", "收到的消息编号 msg-…")),
				"text": str(t("Reply text", "回复内容")),
			}, "me", "id", "text")},
		{"name": "swarm_read", "annotations": readOnly,
			"description": t(
				"Read recent conversation turns of another session. Unless the user already shares that directory, they are asked to confirm in this chat first. Check swarm_status first.",
				"读另一个会话最近的对话。用户没有长期放行那个目录时，会先在对话里请用户确认。先看 swarm_status，只在需要细节时用。",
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
		{"name": "swarm_goal", "annotations": talk,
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
				"Start a new session for another agent (claude, codex, antigravity), e.g. when the user asks to hand work off or open a new conversation. Unless the user already allows the directory, they are asked to confirm in this chat first. If it is not approved, relay the returned commands to the user; never launch agent CLIs or apps directly as a workaround.",
				"为另一家 agent（claude、codex、antigravity）新开一个会话，例如用户要把工作交出去或新开对话时。用户没有长期放行该目录时，会先在对话里请用户确认。没有获准时把返回的命令转告用户；不要改为直接启动 agent 命令行或应用。",
			),
			"inputSchema": obj(map[string]any{
				"me":     str(t("This session code", "本会话代号")),
				"agent":  str(t("Target agent: claude, codex, or antigravity", "目标 agent：claude、codex 或 antigravity")),
				"prompt": str(t("Self-contained task instructions for the new session", "给新会话的清晰任务说明（写清上下文和预期输出）")),
				"dir": str(t(
					"Optional target absolute directory (defaults to your current directory). The session starts in the environment that owns the path: C:\\proj or C:/proj starts it on Windows (even when you run in WSL); \\\\wsl.localhost\\<distro>\\home\\u\\proj starts it in that WSL distro (even when you run on Windows); /mnt/c/... stays inside WSL. swarm_status shows each session's environment next to its dir.",
					"目标绝对目录，可省略（默认用当前会话目录）。会话在这个路径所属的环境里启动：C:\\proj 或 C:/proj 在 Windows 上启动（即使你在 WSL 里）；\\\\wsl.localhost\\<发行版>\\home\\u\\proj 在那个 WSL 发行版里启动（即使你在 Windows 上）；/mnt/c/... 仍在 WSL 内启动。swarm_status 会在目录旁边标出会话所属的环境。",
				)),
				"title": str(t("Optional short title for the new session", "可选：新会话短标题")),
			}, "me", "agent", "prompt")},
	}
}

func call(cfg config.Client, name string, raw json.RawMessage, confirm client.Confirm) (string, error) {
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
		return callSpawn(cfg, spawn.Request{Me: a.Me, Agent: a.Agent, Dir: a.Dir, Title: a.Title, Prompt: a.Prompt, Lang: lang, Confirm: confirm})
	default:
		return i18n.TL(lang, "Unknown tool: ", "没有这个工具：") + name, nil
	}
	r, err := client.WithConsent(func(q proto.Request) (proto.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		return client.Call(ctx, cfg, q)
	}, q, confirm)
	return r.Text, err
}

func callSpawn(cfg config.Client, req spawn.Request) (string, error) {
	res, err := spawn.Run(cfg, req)
	if err != nil {
		return "", err
	}
	lang := req.Lang
	switch {
	case res.ID == "" || res.Queued:
		return res.Text, nil
	case res.Err != nil:
		return fmt.Sprintf(i18n.TL(lang,
			"Failed to launch %s session (%s): %v\nTell the user the reason; do not launch the agent another way.",
			"启动 %s 会话（%s）失败：%v\n请把原因告诉用户，不要换别的方式启动 agent。",
		), hub.AgentName(res.Agent), res.ID, res.Err), nil
	}
	return fmt.Sprintf(i18n.TL(lang,
		"Started %s (%s, pid %d) in %s.\nLog: %s\nIt runs in the background without a window and was asked to message this session when it finishes, so there is no need to poll. Its log shows how far it is, and so does swarm_status if the hooks on that side are running.",
		"已启动 %s（%s，pid %d），目录：%s。\n日志：%s\n它在后台运行，没有窗口；任务里要求它做完后给本会话发消息，不用反复查询。进展可以看日志；那一侧的 hook 正常运行时，swarm_status 里也有它。",
	), hub.AgentName(res.Agent), res.ID, res.Pid, res.Where(), res.Log), nil
}
