// Package hook 把三家 agent 的 hook 输入输出翻译成中枢的事件。
package hook

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// Input 是三家输入的公共部分。
type Input struct {
	Event   string // 原始事件名
	Kind    string // proto 里的事件种类；空表示忽略
	Session string
	Cwd     string
	ToolUse string
	Paths   []string
	Command string
	Prompt  string
	Failed  bool

	Transcript  string
	Sub         bool // 子代理里的调用
	Interrupted bool
	Ephemeral   bool // Codex 的一次性会话，不落盘
}

type rawInput struct {
	// Claude Code 与 Codex
	HookEventName string          `json:"hook_event_name"`
	SessionID     string          `json:"session_id"`
	Cwd           string          `json:"cwd"`
	ToolName      string          `json:"tool_name"`
	ToolInput     json.RawMessage `json:"tool_input"`
	ToolUseID     string          `json:"tool_use_id"`
	Prompt        string          `json:"prompt"`
	TranscriptC   json.RawMessage `json:"transcript_path"`
	AgentID       string          `json:"agent_id"`
	NotifyType    string          `json:"notification_type"`
	Message       string          `json:"message"`
	// Antigravity
	TranscriptA      string   `json:"transcriptPath"`
	Termination      string   `json:"terminationReason"`
	AgyEvent         string   `json:"hookEventName"`
	ConversationID   string   `json:"conversationId"`
	RootConversation string   `json:"rootConversationId"`
	WorkspacePaths   []string `json:"workspacePaths"`
	LastUserInput    string   `json:"lastUserInput"`
	StepIdx          *int     `json:"stepIdx"`
	Error            string   `json:"error"`
	ToolCall         *struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

var patchFile = regexp.MustCompile(`(?m)^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+?)\s*$`)

// PatchPaths 从 apply_patch 的补丁文本里取出涉及的文件。
func PatchPaths(patch string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range patchFile.FindAllStringSubmatch(patch, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// Title 取用户输入的第一行作为会话的目标。
func Title(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" && !strings.HasPrefix(l, "<") {
			if r := []rune(l); len(r) > 60 {
				return string(r[:60]) + "…"
			}
			return l
		}
	}
	return ""
}

// Parse 解析一次 hook 调用；看不懂就返回 nil，调用方应放行。
func Parse(agent string, data []byte) *Input {
	var r rawInput
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	if agent == "antigravity" {
		return parseAgy(&r)
	}
	in := &Input{Event: r.HookEventName, Session: r.SessionID, Cwd: r.Cwd, ToolUse: r.ToolUseID, Prompt: r.Prompt, Sub: r.AgentID != ""}
	_ = json.Unmarshal(r.TranscriptC, &in.Transcript)
	// 只认明确的 null：字段缺失可能只是版本旧，不能因此把会话藏起来。
	in.Ephemeral = agent == "codex" && string(r.TranscriptC) == "null"
	if in.Session == "" {
		return nil
	}
	var ti struct {
		FilePath     string          `json:"file_path"`
		NotebookPath string          `json:"notebook_path"`
		Command      json.RawMessage `json:"command"`
	}
	_ = json.Unmarshal(r.ToolInput, &ti)
	var command string
	if json.Unmarshal(ti.Command, &command) != nil {
		var argv []string
		if json.Unmarshal(ti.Command, &argv) == nil {
			command = strings.Join(argv, " ")
		}
	}
	edit, shell := false, false
	switch r.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		edit = true
		for _, p := range []string{ti.FilePath, ti.NotebookPath} {
			if p != "" {
				in.Paths = append(in.Paths, p)
			}
		}
	case "apply_patch":
		edit = true
		in.Paths = PatchPaths(command)
	case "Bash", "PowerShell":
		shell = true
		in.Command = command
	}
	switch r.HookEventName {
	case "SessionStart":
		in.Kind = proto.SessionStart
	case "UserPromptSubmit":
		in.Kind = proto.Prompt
	case "PreToolUse":
		in.Kind = toolKind(edit, shell, proto.PreEdit, proto.PreShell)
	case "PostToolUse":
		in.Kind = toolKind(edit, shell, proto.PostEdit, proto.PostShell)
	case "PostToolUseFailure":
		in.Kind, in.Failed = toolKind(edit, shell, proto.PostEdit, proto.PostShell), true
	case "Notification":
		// Claude 空闲一分钟也会发通知；那不是在等用户批准什么。
		if r.NotifyType == "idle_prompt" || strings.Contains(r.Message, "waiting for your input") {
			return nil
		}
		in.Kind = proto.Waiting
	case "PermissionRequest":
		in.Kind = proto.Waiting
	case "Stop":
		in.Kind = proto.Stop
	case "Interrupt":
		in.Kind, in.Interrupted = proto.Stop, true
	case "SessionEnd":
		in.Kind = proto.SessionEnd
	default:
		return nil
	}
	return in
}

func toolKind(edit, shell bool, e, s string) string {
	switch {
	case edit:
		return e
	case shell:
		return s
	}
	return proto.Touch
}

var agyEdit = regexp.MustCompile(`(?i)(edit|write|replace|create|delete|remove|move|rename|patch)`)

func parseAgy(r *rawInput) *Input {
	in := &Input{Event: r.AgyEvent, Session: r.RootConversation, Cwd: r.Cwd, Prompt: r.LastUserInput, Failed: r.Error != "",
		Transcript: r.TranscriptA, Interrupted: r.Termination == "USER_CANCELED"}
	if in.Session == "" {
		in.Session = r.ConversationID
	}
	if in.Session == "" {
		return nil
	}
	if in.Cwd == "" && len(r.WorkspacePaths) > 0 {
		in.Cwd = r.WorkspacePaths[0]
	}
	edit, shell := false, false
	if t := r.ToolCall; t != nil {
		in.ToolUse = t.ID
		if in.ToolUse == "" && r.StepIdx != nil {
			in.ToolUse = r.ConversationID + "#" + strconv.Itoa(*r.StepIdx)
		}
		if c := str(t.Args, "CommandLine"); c != "" {
			shell, in.Command = true, c
			if d := str(t.Args, "Cwd"); d != "" {
				in.Cwd = d
			}
		} else if agyEdit.MatchString(t.Name) {
			for _, k := range []string{"Path", "TargetFile", "AbsolutePath", "SourcePath", "DestinationPath"} {
				if p := str(t.Args, k); p != "" {
					edit = true
					in.Paths = append(in.Paths, p)
				}
			}
		}
	}
	switch r.AgyEvent {
	case "SessionStart":
		in.Kind = proto.SessionStart
	case "PreInvocation":
		in.Kind = proto.Prompt
	case "PreToolUse":
		in.Kind = toolKind(edit, shell, proto.PreEdit, proto.PreShell)
	case "PostToolUse":
		in.Kind = toolKind(edit, shell, proto.PostEdit, proto.PostShell)
	case "Stop":
		in.Kind = proto.Stop
	default:
		return nil
	}
	return in
}

// CanInbox 报告这个回调能否可靠地把收到的消息带给 agent。
func CanInbox(agent, event string) bool {
	if agent == "antigravity" {
		return event == "PreInvocation" || event == "SessionStart"
	}
	switch event {
	case "SessionStart", "UserPromptSubmit", "PostToolUse":
		return true
	}
	return false
}

// CanNote 报告这个回调能否把提醒文字带给 agent。
func CanNote(agent, event string) bool {
	if agent == "antigravity" {
		return event == "PreInvocation" || event == "SessionStart"
	}
	switch event {
	case "SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse":
		return true
	}
	return false
}

func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Render 生成 hook 的标准输出。绝不输出 allow：放行必须走各家原本的权限流程。
func Render(agent, event, deny string, notes []string, agyPass string) []byte {
	text := strings.Join(notes, "\n")
	if agent == "antigravity" {
		switch {
		case event == "PreToolUse" && deny != "":
			return marshal(map[string]any{"decision": "deny", "reason": deny})
		case event == "PreToolUse":
			if agyPass == "object" {
				return []byte("{}")
			}
			return nil
		case (event == "PreInvocation" || event == "SessionStart") && text != "":
			return marshal(map[string]any{"injectSteps": []any{map[string]any{"systemMessage": map[string]any{"systemMessage": text}}}})
		}
		return []byte("{}")
	}
	out := map[string]any{"hookEventName": event}
	if deny != "" && event == "PreToolUse" {
		out["permissionDecision"] = "deny"
		out["permissionDecisionReason"] = deny
		if text != "" {
			out["permissionDecisionReason"] = deny + "\n" + text
		}
	} else if text != "" && CanNote(agent, event) {
		out["additionalContext"] = text
	} else {
		return nil
	}
	return marshal(map[string]any{"hookSpecificOutput": out})
}
