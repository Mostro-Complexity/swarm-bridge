package main

import (
	"context"
	"encoding/json"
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
	"github.com/Mostro-Complexity/swarm-bridge/internal/hook"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/install"
	"github.com/Mostro-Complexity/swarm-bridge/internal/mcp"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/spawn"
	"github.com/Mostro-Complexity/swarm-bridge/internal/update"
	"github.com/Mostro-Complexity/swarm-bridge/internal/wake"
)

func usageText() string {
	return i18n.T(`swarm-bridge %s: coordinate Claude Code, Codex, and Antigravity on one machine

User commands:
  status                    Sessions, file locks, recent blocks/overrides, and hook health
  pause | resume            Pause or resume all guards, messaging, and spawning
  exclude <dir>             Exclude a directory from Swarm Bridge
  include <dir>             Re-include an excluded directory
  ttl [minutes]             File-claim inactivity timeout (default 10)
  install                   Install, upgrade, or repair (--dry-run to preview)
  uninstall                 Uninstall cleanly (keeps pre-change backups)
  doctor                    Self-check (--check-update to also query GitHub Releases)
  update                    Download, verify SHA-256, and upgrade (--check / --dry-run / --prerelease)
  panel                     Open the local web panel (127.0.0.1)
  share <dir>               Allow peers to read transcripts for sessions in <dir> (off by default)
  unshare <dir>             Revoke transcript reading for <dir>
  allow-spawn <dir>         Allow peers to spawn new agent sessions in <dir> (off by default)
  disallow-spawn <dir>      Revoke peer session spawning for <dir>
  spawn <agent> <dir> <msg> Launch a new claude/codex/antigravity session in <dir>
  wake [1-24|off]           Idle window in hours for waking sessions (default 4)
  lang [en|zh|auto]         View or set CLI/Hub language preference
  stop                      Stop the background Hub process
  version                   Print binary version

Internal commands: hub, hook <agent>, listen <agent>, sidecar antigravity, mcp, rpc
`, `swarm-bridge %s：让 Claude Code、Codex、Antigravity 互相知道对方在改什么

用户命令：
  status                    会话、文件占用、最近的拦截和放行理由、保护是否生效
  pause | resume            暂停或恢复所有拦截、消息与新开会话
  exclude <目录>            这个目录不参与
  include <目录>            取消排除
  ttl [分钟]                多久没有新修改就释放占用（默认 10）
  install                   安装、升级或修复（--dry-run 只看会改什么）
  uninstall                 卸载（保留改写前的备份）
  doctor                    自检（加 --check-update 可顺带检查新版本）
  update                    联网校验 SHA-256 并升级（支持 --check / --dry-run / --prerelease）
  panel                     打开本地面板：谁在做什么、发过什么消息，可暂停与切换中英文
  share <目录>              允许别的 agent 读这个项目里会话的对话内容（默认不允许）
  unshare <目录>            取消允许
  allow-spawn <目录>        允许别的 agent 在该目录新开其他 agent 会话（默认不允许）
  disallow-spawn <目录>     取消允许新开会话
  spawn <agent> <目录> <任务> 手动在指定目录新开 claude/codex/antigravity 会话
  wake [小时|off]           空闲多久以内的会话会被消息唤醒（默认 4 小时）
  lang [en|zh|auto]         查看或设置显示语言（英文 / 中文 / 自动跟随系统）
  stop                      停止后台中枢
  version                   查看当前版本号

内部命令：hub、hook <agent>、listen <agent>、sidecar antigravity、mcp、rpc
`)
}

func ask(q proto.Request, d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	r, err := client.Call(ctx, config.Load(), q)
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("Hub not reachable: ", "中枢没有响应："), err)
		os.Exit(1)
	}
	fmt.Println(r.Text)
}

func openPanel() {
	cfg := config.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := client.Call(ctx, cfg, proto.Request{Op: "panel"})
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("Hub not reachable: ", "中枢没有响应："), err)
		os.Exit(1)
	}
	fmt.Println(i18n.T("Panel URL: ", "面板地址：") + r.Text)
	var open *exec.Cmd
	switch {
	case os.Getenv("SWARM_BRIDGE_NO_BROWSER") != "":
		return
	case cfg.Relay != "":
		open = exec.Command("cmd.exe", "/c", "start", "", r.Text)
		open.Dir = filepath.Dir(cfg.Relay)
	case runtime.GOOS == "windows":
		open = exec.Command("cmd", "/c", "start", "", r.Text)
	default:
		open = exec.Command("xdg-open", r.Text)
	}
	if err := open.Run(); err != nil {
		fmt.Println(i18n.T("Could not open browser automatically; open the URL above manually.", "没能自动打开浏览器，请手动打开上面的地址。"))
	}
}

func dirKey(p string) string {
	cfg := config.Load()
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	c := paths.Ctx{Env: cfg.Env, DriveMount: cfg.DriveMount}
	s := filepath.ToSlash(abs)
	return c.Key(paths.Resolve(c.Abs(s, s)))
}

func handleLang(args []string) {
	cfg := config.Load()
	if len(args) == 0 {
		saved := cfg.Lang
		if saved == "" {
			saved = "auto"
		}
		fmt.Printf(i18n.T("Language: %s (effective: %s)\n", "语言设置：%s（当前生效：%s）\n"), saved, i18n.Resolve(cfg.Lang))
		return
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge lang [en|zh|auto]", "用法：swarm-bridge lang [en|zh|auto]"))
		os.Exit(2)
	}
	v := strings.ToLower(strings.TrimSpace(args[0]))
	switch v {
	case "en", "zh":
		cfg.Lang = v
	case "auto":
		cfg.Lang = ""
	default:
		fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge lang [en|zh|auto]", "用法：swarm-bridge lang [en|zh|auto]"))
		os.Exit(2)
	}
	if err := os.MkdirAll(config.Home(), 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(config.Home(), "client.json"), b, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf(i18n.TL(cfg.Lang, "Language set to %s (effective: %s).\n", "语言已设置为 %s（当前生效：%s）。\n"), v, i18n.Resolve(cfg.Lang))
}

func handleSpawn(args []string) {
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, i18n.T(
			"Usage: swarm-bridge spawn <claude|codex|antigravity> <dir> <prompt>",
			"用法：swarm-bridge spawn <claude|codex|antigravity> <目录> <任务提示>",
		))
		os.Exit(2)
	}
	agent := strings.ToLower(strings.TrimSpace(args[0]))
	absDir, err := filepath.Abs(args[1])
	if err != nil {
		absDir = args[1]
	}
	prompt := strings.Join(args[2:], " ")
	cfg := config.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := client.Call(ctx, cfg, proto.Request{
		Op: "spawn_prepare", Agent: agent, Dir: absDir, Path: dirKey(absDir), To: cfg.Env, Text: prompt, ByUser: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("Hub not reachable: ", "中枢没有响应："), err)
		os.Exit(1)
	}
	if r.SpawnID == "" {
		fmt.Fprintln(os.Stderr, r.Text)
		os.Exit(1)
	}
	if r.SpawnMode == "sidecar" {
		fmt.Println(r.Text)
		return
	}
	logPath, pid, err := spawn.Launch(agent, r.SpawnDir, r.SpawnID, r.SpawnPrompt)
	rCtx, rCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer rCancel()
	if err != nil {
		_, _ = client.Call(rCtx, cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: false, Reason: err.Error()})
		fmt.Fprintf(os.Stderr, i18n.T("Failed to launch %s (%s): %v\n", "启动 %s（%s）失败：%v\n"), hub.AgentName(agent), r.SpawnID, err)
		os.Exit(1)
	}
	_, _ = client.Call(rCtx, cfg, proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: true})
	fmt.Printf(i18n.T("Started %s (%s, pid %d) in %s\nLog: %s\n", "已启动 %s（%s，pid %d），目录：%s\n日志：%s\n"),
		hub.AgentName(agent), r.SpawnID, pid, r.SpawnDir, logPath)
}

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "hook":
		// 任何情况都以 0 退出：hook 出错不能挡住 agent。
		if len(args) == 0 {
			return
		}
		data, _ := io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
		os.Stdout.Write(hook.Run(args[0], data))
	case "mcp":
		if err := mcp.Serve(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "rpc":
		var q proto.Request
		var r proto.Response
		if err := json.NewDecoder(os.Stdin).Decode(&q); err != nil {
			r.Err = err.Error()
		} else {
			d := 3 * time.Second
			switch q.Op {
			case "wait", "listen", "deliver":
				d = 110 * time.Second
			case "read":
				d = 15 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			// 走 Call：在 WSL 里直接运行这条命令时也要经转发，不能另起一个中枢。
			if r, err = client.Call(ctx, config.Load(), q); err != nil {
				r.Err = err.Error()
			}
		}
		_ = json.NewEncoder(os.Stdout).Encode(r)
	case "hub":
		if err := hub.Serve(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "status":
		ask(proto.Request{Op: "status", Reason: "full"}, 5*time.Second)
		install.Check(os.Stdout)
	case "pause", "resume":
		ask(proto.Request{Op: cmd}, 5*time.Second)
	case "stop":
		ask(proto.Request{Op: "stop_hub"}, 5*time.Second)
	case "listen":
		// Claude 从 stdin 传 hook 输入；另外两家由 hook 直接把会话编号作为参数传来。
		if len(args) == 0 {
			return
		}
		session := ""
		if len(args) > 1 {
			session = args[1]
		} else {
			data, _ := io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
			if in := hook.Parse(args[0], data); in != nil && !in.Sub {
				session = in.Session
			}
		}
		if session != "" {
			os.Exit(wake.Listen(args[0], session, os.Stderr))
		}
	case "sidecar":
		if len(args) > 0 && args[0] == "antigravity" {
			wake.Serve(os.Stderr)
		}
	case "panel":
		openPanel()
	case "wake":
		q := proto.Request{Op: "wake"}
		if len(args) == 1 {
			n, err := strconv.Atoi(args[0])
			switch {
			case args[0] == "off":
				q.Secs = -3600
			case err == nil && n >= 1 && n <= 24:
				q.Secs = n * 3600
			default:
				fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge wake <1-24 hours|off>", "用法：swarm-bridge wake <1-24 小时|off>"))
				os.Exit(2)
			}
		}
		ask(q, 5*time.Second)
	case "exclude", "include", "share", "unshare":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge ", "用法：swarm-bridge "), cmd, i18n.T("<dir>", "<目录>"))
			os.Exit(2)
		}
		ask(proto.Request{Op: cmd, Path: dirKey(args[0])}, 5*time.Second)
	case "allow-spawn", "disallow-spawn":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge ", "用法：swarm-bridge "), cmd, i18n.T("<dir>", "<目录>"))
			os.Exit(2)
		}
		op := strings.ReplaceAll(cmd, "-", "_")
		ask(proto.Request{Op: op, Path: dirKey(args[0])}, 5*time.Second)
	case "spawn":
		handleSpawn(args)
	case "lang":
		handleLang(args)
	case "ttl":
		q := proto.Request{Op: "ttl"}
		if len(args) == 1 {
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 {
				fmt.Fprintln(os.Stderr, i18n.T("Usage: swarm-bridge ttl <minutes>", "用法：swarm-bridge ttl <分钟数>"))
				os.Exit(2)
			}
			q.Secs = n * 60
		}
		ask(q, 5*time.Second)
	case "install", "uninstall", "doctor":
		if err := install.Run(cmd, args, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("Failed: ", "失败："), err)
			os.Exit(1)
		}
	case "update":
		if err := update.Run(args, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("Failed: ", "失败："), err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Println(config.Version)
	default:
		fmt.Printf(usageText(), config.Version)
	}
}
