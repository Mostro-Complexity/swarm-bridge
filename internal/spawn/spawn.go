// Package spawn launches detached peer agent sessions (Claude Code, Codex) in a target directory.
// Antigravity sessions are delegated via the Hub to the Antigravity sidecar (agentapi new-conversation).
package spawn

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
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

// Launch starts a detached session for agent ("claude" or "codex") in dir with prompt passed via stdin.
// Delivering the prompt via stdin avoids Windows .cmd newline/redirection truncation, shell length limits,
// and keeps prompt content out of process command-line listings.
func Launch(agent, dir, spawnID, prompt string) (logPath string, pid int, err error) {
	spawnsDir := filepath.Join(config.Home(), "spawns")
	if err := os.MkdirAll(spawnsDir, 0o700); err != nil {
		return "", 0, err
	}
	promptPath := filepath.Join(spawnsDir, spawnID+".prompt")
	if err := os.WriteFile(promptPath, []byte(prompt), 0o600); err != nil {
		return "", 0, err
	}
	logPath = filepath.Join(spawnsDir, spawnID+".log")
	switch agent {
	case "claude":
		exe, err := FindClaude()
		if err != nil {
			return "", 0, err
		}
		pid, err = client.DetachIn(exe, dir, promptPath, logPath, []string{"CLAUDE_CODE_ENTRYPOINT=sdk-cli"}, "-p")
		return logPath, pid, err
	case "codex":
		exe, err := FindCodex()
		if err != nil {
			return "", 0, err
		}
		pid, err = client.DetachIn(exe, dir, promptPath, logPath, nil, "exec", "-C", dir, "-")
		return logPath, pid, err
	default:
		return "", 0, errors.New(i18n.T("unsupported local spawn agent: ", "不支持本地启动的 agent：") + agent)
	}
}
