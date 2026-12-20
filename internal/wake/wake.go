// Package wake 让空闲会话收到消息：监听进程向中枢要消息，再用各家的官方途径送进去。
package wake

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

const (
	maxListen   = 25 * time.Hour // 中枢按会话空闲时间叫停，这里只是兜底
	pollSecs    = 60
	sendTimeout = 30 * time.Second
	retryDelay  = 10 * time.Second
)

func call(cfg config.Client, q proto.Request) (proto.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), (pollSecs+20)*time.Second)
	defer cancel()
	return client.Call(ctx, cfg, q)
}

// Listen 等这个会话的消息并送进去。返回进程退出码：
// Claude 的 asyncRewake hook 以 2 退出时，stderr 里的内容会唤醒会话。
func Listen(agent, session string, stderr io.Writer) int {
	if agent == "claude" {
		// 无界面运行（claude -p、SDK）结束前会一直等后台 hook 跑完，在那里监听会把调用方卡住。
		if strings.HasPrefix(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), "sdk-") {
			return 0
		}
		go exitWithParent()
	}
	cfg := config.Load()
	q := proto.Request{Op: "listen", Me: agent + ":" + session, Listener: fmt.Sprintf("%020d", time.Now().UnixNano()), Secs: pollSecs, NoSpawn: true}
	fails := 0
	for end := time.Now().Add(maxListen); time.Now().Before(end); {
		r, err := call(cfg, q)
		if err != nil {
			if fails++; fails > 4 {
				return 0
			}
			time.Sleep(time.Duration(fails) * 2 * time.Second)
			continue
		}
		fails = 0
		switch {
		case r.Stop != "":
			return 0
		case r.Text == "":
			continue
		case agent == "claude":
			fmt.Fprintln(stderr, r.Text)
			return 2
		}
		if err := send(agent, session, r.Text); err != nil {
			_, _ = call(cfg, proto.Request{Op: "handoff_failed", Keys: r.Ids, Reason: err.Error(), NoSpawn: true})
		}
		return 0
	}
	return 0
}

// exitWithParent 在启动它的父进程没了之后退出，免得白等几个小时。
// Windows 上父进程编号不会变，那边靠应用结束时一并结束子进程。
func exitWithParent() {
	for parent := os.Getppid(); os.Getppid() == parent; {
		time.Sleep(2 * time.Second)
	}
	os.Exit(0)
}

// send 用对方自带的命令把消息送进会话。
func send(agent, session, text string) error {
	var cmd []string
	switch agent {
	case "codex":
		exe, err := findCodex()
		if err != nil {
			return err
		}
		cmd = []string{exe, "queue", "--thread", session, "--message", text}
	case "antigravity":
		api, err := agentAPI()
		if err != nil {
			return err
		}
		cmd = append(api, "send-message", session, text)
	default:
		return errors.New(i18n.T("unknown agent ", "不认识的 agent ") + agent)
	}
	return runAgentCmd(cmd)
}

func spawnAntigravity(title, prompt string) error {
	api, err := agentAPI()
	if err != nil {
		return err
	}
	cmd := append(api, "new-conversation")
	if title != "" {
		cmd = append(cmd, "--title="+title)
	}
	cmd = append(cmd, prompt)
	return runAgentCmd(cmd)
}

func runAgentCmd(cmd []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if r := []rune(msg); len(r) > 120 {
			msg = string(r[:120])
		}
		return fmt.Errorf(i18n.T("%s %s failed: %v %s", "%s %s 失败：%v %s"), filepath.Base(cmd[0]), cmd[1], err, msg)
	}
	return nil
}

// ancestor 沿父进程往上找指定名字的程序。只在 Linux 上可用。
func ancestor(name string) string {
	pid := os.Getppid()
	for i := 0; i < 8 && pid > 1; i++ {
		dir := "/proc/" + strconv.Itoa(pid)
		if exe, err := os.Readlink(dir + "/exe"); err == nil && filepath.Base(exe) == name {
			return exe
		}
		b, err := os.ReadFile(dir + "/stat")
		if err != nil {
			return ""
		}
		// 进程名在括号里，可能带空格，所以从右括号往后数。
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) < 2 {
			return ""
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return ""
}

func firstFile(paths ...string) string {
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// CodexEnv 是找到的 codex 路径传给监听进程用的环境变量。
const CodexEnv = "SWARM_BRIDGE_CODEX"

// findCodex 优先用调用本 hook 的那个 codex，它和会话用的是同一份。
func findCodex() (string, error) {
	if p := os.Getenv(CodexEnv); p != "" {
		return p, nil
	}
	if p := ancestor("codex"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "windows" {
		m, _ := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "OpenAI", "Codex", "bin", "*", "codex.exe"))
		if p := firstFile(m...); p != "" {
			return p, nil
		}
	}
	return "", errors.New(i18n.T("codex command not found", "找不到 codex 命令"))
}

// agentAPI 返回调用 agentapi 的命令开头。Antigravity 会给它启动的后台进程准备好这些。
func agentAPI() ([]string, error) {
	if p := os.Getenv("ANTIGRAVITY_AGENTAPI_EXE"); p != "" {
		return []string{p, "agentapi"}, nil
	}
	if p, err := exec.LookPath("agentapi"); err == nil {
		return []string{p}, nil
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity", "bin")
	if p := firstFile(filepath.Join(dir, "agentapi"), filepath.Join(dir, "agentapi.cmd"), filepath.Join(dir, "agentapi.exe"), filepath.Join(dir, "agentapi.bat")); p != "" {
		return []string{p}, nil
	}
	return nil, errors.New(i18n.T("agentapi not found", "找不到 agentapi"))
}

// Serve 是 Antigravity 的后台进程（sidecar）。发消息与新开对话要用的接口地址和认证信息只交给
// Antigravity 自己启动的进程，hook 拿不到，所以由它代管本环境里所有对话的唤醒与新开任务。
func Serve(out io.Writer) {
	go exitWithParent()
	cfg := config.Load()
	self, _ := os.Executable()
	installed := stampOf(self)
	q := proto.Request{Op: "deliver", Me: "antigravity", To: cfg.Env, Listener: fmt.Sprintf("%020d", time.Now().UnixNano()), Secs: pollSecs, NoSpawn: true}
	logf := func(format string, a ...any) {
		fmt.Fprintf(out, time.Now().Format("2006-01-02 15:04:05 ")+format+"\n", a...)
	}
	logf(i18n.T("Managing Antigravity wake/spawn for %s", "开始代管 %s 的 Antigravity 唤醒与新开会话"), cfg.Env)
	last := ""
	// 程序被升级换掉后退出，Antigravity 会用新程序重新启动。
	for stampOf(self) == installed {
		start := time.Now()
		r, err := call(cfg, q)
		switch {
		case err == nil && r.Text == "" && r.SpawnID == "" && time.Since(start) < time.Second:
			// 正常情况下中枢会让请求挂住；立刻空手回来说明哪里不对，别空转。
			time.Sleep(retryDelay)
		case err != nil:
			// 中枢没在运行是常事；同样的错误只记一次。
			if err.Error() != last {
				last = err.Error()
				logf(i18n.T("Hub temporarily unreachable: %v", "暂时连不上中枢：%v"), err)
			}
			time.Sleep(retryDelay)
			continue
		case r.SpawnID != "":
			if err := spawnAntigravity(r.SpawnTitle, r.SpawnPrompt); err != nil {
				logf(i18n.T("Failed to spawn %s: %v", "新开对话 %s 失败：%v"), r.SpawnID, err)
				_, _ = call(cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: false, Reason: err.Error(), NoSpawn: true})
			} else {
				logf(i18n.T("Spawned Antigravity conversation %s", "已新开 Antigravity 对话 %s"), r.SpawnID)
				_, _ = call(cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: true, NoSpawn: true})
			}
		case r.Text != "":
			if err := send("antigravity", r.Session, r.Text); err != nil {
				logf(i18n.T("Failed to wake %s: %v", "送给对话 %s 失败：%v"), r.Session, err)
				_, _ = call(cfg, proto.Request{Op: "handoff_failed", Keys: r.Ids, Reason: err.Error(), NoSpawn: true})
			} else {
				logf(i18n.T("Delivered to %s: %s", "已送给对话 %s：%s"), r.Session, strings.Join(r.Ids, " "))
			}
		}
		last = ""
	}
	logf(i18n.T("Binary updated; exiting so Antigravity restarts with the new version", "程序已更新，退出后由 Antigravity 重启"))
}

func stampOf(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprint(st.Size(), st.ModTime().UnixNano())
}

// Spawn 在后台启动监听进程（Codex 用）。在 hook 进程里调用：
// 环境变量和父进程信息只有这时拿得到。
func Spawn(agent, session string) error {
	p, err := findCodex()
	if err != nil {
		return err
	}
	os.Setenv(CodexEnv, p)
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return client.Detach(self, "listen", agent, session)
}
