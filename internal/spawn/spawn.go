// Package spawn launches detached peer agent sessions (Claude Code, Codex) in a target directory.
// Antigravity sessions are delegated via the Hub to the Antigravity sidecar (agentapi new-conversation).
package spawn

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// Env overrides for testing or custom binary paths.
const (
	ClaudeEnv = "SWARM_BRIDGE_CLAUDE"
	CodexEnv  = "SWARM_BRIDGE_CODEX"
)

func firstFile(paths ...string) string {
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// FindClaude locates the claude CLI binary.
func FindClaude() (string, error) {
	if p := os.Getenv(ClaudeEnv); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var cands []string
	if runtime.GOOS == "windows" {
		cands = append(cands,
			filepath.Join(home, ".local", "bin", "claude.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "claude", "claude.exe"),
		)
	} else {
		cands = append(cands,
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, ".claude", "local", "claude"),
		)
	}
	if p := firstFile(cands...); p != "" {
		return p, nil
	}
	return "", errors.New(i18n.T("claude CLI not found in PATH", "找不到 claude 命令"))
}

// FindCodex locates the codex CLI binary.
func FindCodex() (string, error) {
	if p := os.Getenv(CodexEnv); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var cands []string
	if runtime.GOOS == "windows" {
		cands = append(cands, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenAI", "Codex", "bin", "codex.exe"))
		if m, _ := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "OpenAI", "Codex", "bin", "*", "codex.exe")); len(m) > 0 {
			cands = append(cands, m...)
		}
	} else {
		cands = append(cands, filepath.Join(home, ".local", "bin", "codex"))
	}
	if p := firstFile(cands...); p != "" {
		return p, nil
	}
	return "", errors.New(i18n.T("codex CLI not found in PATH", "找不到 codex 命令"))
}

// installed 报告这一侧有没有启动 agent 要用的命令行程序。不认识的 agent 不在这里判断。
func installed(agent string) bool {
	var err error
	switch agent {
	case "claude":
		_, err = FindClaude()
	case "codex":
		_, err = FindCodex()
	}
	return err == nil
}

// TalkTools 是只查看、只传话的工具。在后台启动的 Claude 不看工具自己的标注，没有事先放行的一律拒绝，
// 不放行这几个，新会话就没法把结果发回来。改文件、跑命令仍按用户自己的权限设置；
// 再开新会话（swarm_spawn）和强行放行冲突（swarm_override）也不在其中。
var TalkTools = []string{"swarm_status", "swarm_send", "swarm_reply", "swarm_read", "swarm_wait", "swarm_goal"}

// settle 是启动以后再观察多久。没登录、目录不被接受之类的失败，程序一般不到一秒就自己退出了。
var settle = 3 * time.Second

// watch 看新会话是不是一启动就失败了；是的话，返回的错误里带上它最后说的话。
func watch(exited <-chan error, logPath string) error {
	select {
	case err := <-exited:
		if err != nil {
			return fmt.Errorf(i18n.T("it quit right after starting (%v): %s (log: %s)", "刚启动就退出了（%v）：%s（日志：%s）"), err, lastWords(logPath), logPath)
		}
	case <-time.After(settle):
	}
	return nil
}

// lastWords 取日志里最后一行文字：命令行程序因为什么退出，一般就写在那里。
func lastWords(logPath string) string {
	b, _ := os.ReadFile(logPath)
	lines := strings.FieldsFunc(strings.ToValidUTF8(string(b), ""), func(r rune) bool { return r == '\n' || r == '\r' })
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, lines[i]))
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > 200 {
			l = string(r[:200]) + "…"
		}
		return proto.Defang(l)
	}
	return i18n.T("no output", "没有任何输出")
}

// Launch starts a detached session for agent ("claude" or "codex") in dir with prompt passed via stdin.
// Delivering the prompt via stdin avoids Windows .cmd newline/redirection truncation, shell length limits,
// and keeps prompt content out of process command-line listings. A session that fails within the first
// few seconds (not signed in, directory not accepted, ...) is reported as an error, not as started.
func Launch(agent, dir, spawnID, prompt string) (logPath string, pid int, err error) {
	dir = filepath.FromSlash(dir) // 中枢里的目录是斜杠写法，Windows 上要换回反斜杠
	spawnsDir := filepath.Join(config.Home(), "spawns")
	if err := os.MkdirAll(spawnsDir, 0o700); err != nil {
		return "", 0, err
	}
	promptPath := filepath.Join(spawnsDir, spawnID+".prompt")
	if err := os.WriteFile(promptPath, []byte(prompt), 0o600); err != nil {
		return "", 0, err
	}
	logPath = filepath.Join(spawnsDir, spawnID+".log")
	var exited <-chan error
	switch agent {
	case "claude":
		exe, err := FindClaude()
		if err != nil {
			return "", 0, err
		}
		pid, exited, err = client.DetachIn(exe, dir, promptPath, logPath, []string{"CLAUDE_CODE_ENTRYPOINT=sdk-cli"},
			"-p", "--allowedTools", "mcp__swarm__"+strings.Join(TalkTools, ",mcp__swarm__"))
		if err != nil {
			return logPath, pid, err
		}
	case "codex":
		exe, err := FindCodex()
		if err != nil {
			return "", 0, err
		}
		pid, exited, err = client.DetachIn(exe, dir, promptPath, logPath, nil, "exec", "-C", dir, "-")
		if err != nil {
			return logPath, pid, err
		}
	default:
		return "", 0, errors.New(i18n.T("unsupported local spawn agent: ", "不支持本地启动的 agent：") + agent)
	}
	return logPath, pid, watch(exited, logPath)
}
