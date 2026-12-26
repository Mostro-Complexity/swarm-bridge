package spawn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// Outcome 是另一个环境里启动的结果。spawn-launch 命令把它以一行 JSON 写到标准输出。
type Outcome struct {
	ID  string `json:"spawn"`         // 回答的是哪个任务
	Log string `json:"log,omitempty"` // 日志文件，路径按那个环境的写法
	Pid int    `json:"pid,omitempty"`
	Err string `json:"err,omitempty"`
}

// wslRun 在发行版里运行那边装好的 swarm-bridge：程序在它的主目录 ($SWARM_BRIDGE_HOME，默认
// ~/.swarm-bridge) 的 bin 里，和安装器放的位置一致。SWARM_BRIDGE_WSL_HOME 用来从 Windows 这一侧
// 指定发行版里的位置（自定义安装位置、测试用）；Windows 程序自己不能带 SWARM_BRIDGE_HOME，否则会改了它自己的主目录。
const wslRun = `if [ -n "$SWARM_BRIDGE_WSL_HOME" ]; then export SWARM_BRIDGE_HOME="$SWARM_BRIDGE_WSL_HOME"; fi; exec "${SWARM_BRIDGE_HOME:-$HOME/.swarm-bridge}/bin/swarm-bridge" "$@"`

// SameEnv 报告两个环境名是不是同一个环境。发行版名不区分大小写。
func SameEnv(a, b string) bool { return strings.EqualFold(a, b) }

// EnvLabel 是环境的显示名。
func EnvLabel(env string) string {
	switch {
	case strings.EqualFold(env, "windows"):
		return "Windows"
	case strings.EqualFold(env, "linux"):
		return "Linux"
	case len(env) > 4 && strings.EqualFold(env[:4], "wsl:"):
		return "WSL (" + env[4:] + ")"
	}
	return env
}

func isWSL(env string) bool { return len(env) > 4 && strings.EqualFold(env[:4], "wsl:") }

// Reachable 报告从 cfg 描述的环境出发，能不能在 target 环境里启动会话。
// 目前只有 WSL 通过 Windows 版程序到 Windows，以及 Windows 通过 wsl.exe 到发行版两条路。
func Reachable(cfg config.Client, target string) bool {
	switch {
	case SameEnv(cfg.Env, target):
		return true
	case strings.EqualFold(target, "windows") && isWSL(cfg.Env):
		return cfg.Relay != ""
	case strings.EqualFold(cfg.Env, "windows") && isWSL(target):
		_, err := exec.LookPath("wsl.exe")
		return err == nil
	}
	return false
}

// StartIn 在另一个环境里启动已经获批的任务：运行那个环境自己的 swarm-bridge（spawn-launch），
// 由它向中枢领任务、启动 agent。这样 Windows 上的 Codex 由 Windows 进程启动，用的是 Windows 的配置和信任设置。
func StartIn(ctx context.Context, cfg config.Client, target, agent, id string) (Outcome, error) {
	lang := i18n.Resolve(cfg.Lang)
	var cmd *exec.Cmd
	switch {
	case strings.EqualFold(target, "windows") && isWSL(cfg.Env) && cfg.Relay != "":
		cmd = exec.CommandContext(ctx, cfg.Relay, "spawn-launch", agent, id)
		cmd.Dir = filepath.Dir(cfg.Relay) // Windows 程序不能以 WSL 里的目录作为当前目录
	case strings.EqualFold(cfg.Env, "windows") && isWSL(target):
		cmd = exec.CommandContext(ctx, "wsl.exe", "-d", target[len("wsl:"):], "-e", "sh", "-c", wslRun, "sh", "spawn-launch", agent, id)
		cmd.Env = append(os.Environ(), "WSL_UTF8=1")
		hideWindow(cmd)
	default:
		return Outcome{}, fmt.Errorf(i18n.TL(lang, "cannot start a session in %s from %s", "从 %[2]s 无法在 %[1]s 里启动会话"), EnvLabel(target), EnvLabel(cfg.Env))
	}
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	if o, ok := parseOutcome(stdout.String(), id); ok {
		return o, nil
	}
	detail := strings.TrimSpace(strings.ReplaceAll(stderr.String()+" "+stdout.String(), "\x00", ""))
	if r := []rune(detail); len(r) > 200 {
		detail = string(r[:200])
	}
	return Outcome{}, fmt.Errorf(i18n.TL(lang,
		"the swarm-bridge on the %s side did not answer (an older version there cannot start sessions for other environments: run `swarm-bridge update` on that side). %s",
		"%s 一侧的 swarm-bridge 没有正常回答（那边版本太旧时无法替其它环境启动会话：请在那一侧运行 swarm-bridge update）。%s",
	), EnvLabel(target), detail)
}

// parseOutcome 从输出里找出回答 id 这个任务的那一行。别的输出（比如 wsl.exe 的提示）不管。
func parseOutcome(out, id string) (Outcome, bool) {
	lines := strings.Split(strings.ReplaceAll(out, "\x00", ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var o Outcome
		if json.Unmarshal([]byte(l), &o) == nil && o.ID == id {
			return o, true
		}
	}
	return Outcome{}, false
}

// ServeLaunch 是 spawn-launch 命令：另一个环境里的 swarm-bridge 请这一侧启动一个任务。
// 它只凭编号向中枢领任务，只能启动中枢已经批准的内容；结果以一行 JSON 写到 out。
func ServeLaunch(cfg config.Client, agent, id string, out io.Writer) {
	o := Outcome{ID: id}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// 中枢不在就算了：没有中枢也就没有可领的任务，不要为此拉起一个新的。
	r, err := hubCall(ctx, cfg, proto.Request{Op: "spawn_claim", Agent: agent, SpawnID: id, NoSpawn: true})
	switch {
	case err != nil:
		o.Err = err.Error()
	case r.SpawnID == "":
		o.Err = r.Text
		if o.Err == "" {
			o.Err = errors.New("hub did not hand out the job").Error()
		}
	default:
		if o.Log, o.Pid, err = Launch(agent, r.SpawnDir, r.SpawnID, r.SpawnPrompt); err != nil {
			o.Err = err.Error()
		}
	}
	_ = json.NewEncoder(out).Encode(o)
}
