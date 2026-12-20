package install

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

type change struct {
	path string
	// edit 接收旧内容（文件不存在时为 nil），返回新内容；返回 nil 表示不需要这个文件。
	edit func(old []byte) ([]byte, error)
	// prune 是删掉文件后最多往上清理几层空目录（0 按 1 算）。
	prune int
}

// errRemove 表示这个整个属于本程序的文件该删掉了。
var errRemove = errors.New("remove")

type target struct {
	name     string
	detected bool
	changes  []change
}

type env struct {
	home, codexHome, bin string
	remove               bool
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// command 拼出给 shell 执行的 hook 命令。
func (e env) command(agent string) string {
	b := e.bin
	// 不知道对方用 cmd 还是 PowerShell 执行，带空格时用短路径，两种都认。
	if strings.Contains(b, " ") {
		if s := shortPath(b); !strings.Contains(s, " ") {
			b = s
		}
	}
	if strings.ContainsAny(b, " &()") {
		b = `"` + b + `"`
	}
	return b + " hook " + agent
}

func group(matcher string, hooks ...map[string]any) json.RawMessage {
	g := newDoc()
	if matcher != "" {
		g.set("matcher", enc(matcher))
	}
	g.set("hooks", enc(hooks))
	return g.raw()
}

// jsonChange 在保持其余内容的前提下修改一个 JSON 文件。
func jsonChange(path string, remove bool, fn func(*doc) error) change {
	return change{path: path, edit: func(old []byte) ([]byte, error) {
		if old == nil && remove {
			return nil, nil
		}
		d, err := parseDoc(old)
		if err != nil {
			return nil, err
		}
		before := string(d.raw())
		if err := fn(d); err != nil {
			return nil, err
		}
		// 按内容比较：应用（如 Claude）改写自己的配置时会换缩进和键顺序，那不算改动。
		if old != nil && sameJSON([]byte(before), d.raw()) {
			return old, nil
		}
		return d.pretty(), nil
	}}
}

// SidecarName 是 Antigravity 后台进程的目录名，也是它在开关列表里的编号。
const SidecarName = "swarm-bridge-wake"

// ownJSON 管理一个整个由本程序写的文件。
func ownJSON(path string, remove bool, v map[string]any) change {
	return change{path: path, edit: func(old []byte) ([]byte, error) {
		if remove {
			// 只删认得出是自己写的。
			if old != nil && strings.Contains(string(old), "swarm-bridge") {
				return nil, errRemove
			}
			return nil, nil
		}
		d := newDoc()
		for _, k := range slices.Sorted(maps.Keys(v)) {
			d.set(k, enc(v[k]))
		}
		if old != nil && sameJSON(old, d.raw()) {
			return old, nil
		}
		return d.pretty(), nil
	}}
}

// sidecarEnabled 报告用户有没有在 Antigravity 里打开后台进程。开关只由用户拨，这里只读。
func sidecarEnabled(home string) bool {
	b, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "config.json"))
	if err != nil {
		return false
	}
	var c struct {
		Sidecars map[string]struct {
			Enabled bool `json:"enabled"`
		} `json:"sidecars"`
	}
	return json.Unmarshal(b, &c) == nil && c.Sidecars[SidecarName].Enabled
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func serverConflict(path string) error {
	return &warn{path + i18n.T(" already has another MCP server named swarm; left untouched", " 里已经有别的名为 swarm 的 MCP 服务器，没有改动它")}
}

type warn struct{ msg string }

func (w *warn) Error() string { return w.msg }

func (e env) mcpJSON(path string, server map[string]any) change {
	return jsonChange(path, e.remove, func(d *doc) error {
		var v json.RawMessage
		if !e.remove {
			v = enc(server)
		}
		conflict, err := editServer(d, v)
		if conflict && !e.remove {
			return serverConflict(path)
		}
		return err
	})
}

// extra 是个别事件上要多挂的 hook。
func (e env) hooksJSON(path string, events []string, matchers map[string]string, hook map[string]any, extra map[string]map[string]any) change {
	return jsonChange(path, e.remove, func(d *doc) error {
		want := map[string]json.RawMessage{}
		if !e.remove {
			for _, ev := range events {
				h := hook
				if ev == "Interrupt" {
					// Codex 给 Interrupt 的上限是 3 秒，写大了会在设置页报“钩子加载问题”。
					h = maps.Clone(hook)
					h["timeout"] = 3
				}
				if x := extra[ev]; x != nil {
					want[ev] = group(matchers[ev], h, x)
				} else {
					want[ev] = group(matchers[ev], h)
				}
			}
		}
		_, had := d.m["hooks"]
		if err := editHooks(d, events, want); err != nil {
			return err
		}
		// Codex 的 hooks.json 原本就有 "hooks" 键时，卸载后保留空对象。
		if _, ok := d.m["hooks"]; had && !ok && filepath.Base(path) == "hooks.json" {
			d.set("hooks", newDoc().raw())
		}
		return nil
	})
}

var claudeEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "Notification", "Stop", "SessionEnd"}
var codexEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionRequest", "Stop", "Interrupt"}

func (e env) targets() []target {
	claudeTools := "Edit|Write|MultiEdit|NotebookEdit|Bash|PowerShell"
	codexTools := "Bash|apply_patch|Edit|Write"
	join := func(p ...string) string { return filepath.Join(append([]string{e.home}, p...)...) }

	// Claude 用 exec 形式（args），不经过 shell，Windows 上不用管引号。
	claude := target{name: "claude", detected: exists(join(".claude")) || exists(join(".claude.json"))}
	claude.changes = []change{
		e.hooksJSON(join(".claude", "settings.json"), claudeEvents,
			map[string]string{"PreToolUse": claudeTools, "PostToolUse": claudeTools, "PostToolUseFailure": claudeTools},
			map[string]any{"type": "command", "command": e.bin, "args": []string{"hook", "claude"}, "timeout": 10},
			// 监听进程在后台等消息，有消息时以 2 退出把空闲会话唤醒。
			map[string]map[string]any{"Stop": {"type": "command", "command": e.bin, "args": []string{"listen", "claude"}, "asyncRewake": true, "timeout": 86400,
				// 唤醒时界面上显示的一行说明和给模型的开头（默认会写成 Stop hook 反馈）。
				"rewakeSummary": i18n.T("Swarm Bridge: message from another agent", "Swarm Bridge：收到另一个 agent 的消息"),
				"rewakeMessage": i18n.T("Swarm Bridge delivered a message from another agent session:\n", "Swarm Bridge 送来另一个 agent 会话的消息：\n")}}),
		e.mcpJSON(join(".claude.json"), map[string]any{"type": "stdio", "command": e.bin, "args": []string{"mcp"}}),
		e.skillChange(join(".claude", "skills")),
	}

	codex := target{name: "codex", detected: exists(e.codexHome)}
	toml := filepath.Join(e.codexHome, "config.toml")
	codex.changes = []change{
		e.hooksJSON(filepath.Join(e.codexHome, "hooks.json"), codexEvents,
			map[string]string{"PreToolUse": codexTools, "PostToolUse": codexTools},
			map[string]any{"type": "command", "command": e.command("codex"), "timeout": 10}, nil),
		{path: toml, edit: func(old []byte) ([]byte, error) {
			if old == nil && e.remove {
				return nil, nil
			}
			bin := e.bin
			if e.remove {
				bin = ""
			}
			out, conflict := editTOML(string(old), bin)
			if conflict {
				return nil, serverConflict(toml)
			}
			return []byte(out), nil
		}},
		e.skillChange(filepath.Join(e.codexHome, "skills")),
	}

	agy := target{name: "antigravity", detected: exists(join(".gemini", "antigravity")) || exists(join(".gemini", "config"))}
	agyHooks := join(".gemini", "config", "hooks.json")
	h := map[string]any{"type": "command", "command": e.command("antigravity"), "timeout": 10}
	agy.changes = []change{
		jsonChange(agyHooks, e.remove, func(d *doc) error {
			if e.remove {
				d.del("swarm-bridge")
				return nil
			}
			grouped := []any{map[string]any{"matcher": "*", "hooks": []any{h}}}
			flat := []any{h}
			ev := newDoc()
			ev.set("SessionStart", enc(flat))
			ev.set("PreInvocation", enc(flat))
			ev.set("PreToolUse", enc(grouped))
			ev.set("PostToolUse", enc(grouped))
			ev.set("Stop", enc(flat))
			d.set("swarm-bridge", ev.raw())
			return nil
		}),
		e.mcpJSON(join(".gemini", "config", "mcp_config.json"), map[string]any{"command": e.bin, "args": []string{"mcp"}}),
		// 唤醒空闲对话与新开对话用。新的后台进程默认停用，要用户自己在 Antigravity 里打开。
		ownJSON(join(".gemini", "config", "sidecars", SidecarName, "sidecar.json"), e.remove, map[string]any{
			"command": e.bin, "args": []string{"sidecar", "antigravity"}, "restart_policy": "always",
			"display_name": "Swarm Bridge 唤醒",
			"description":  i18n.T("Wake idle Antigravity conversations on peer messages and support opt-in cross-agent session spawning.", "让空闲的对话收到其他 agent 发来的消息，并支持在已授权目录按需新开对话。"),
		}),
		e.skillChange(join(".gemini", "config", "skills")),
	}
	return []target{claude, codex, agy}
}
