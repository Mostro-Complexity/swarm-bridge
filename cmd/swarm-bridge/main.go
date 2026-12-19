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
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hook"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/install"
	"github.com/Mostro-Complexity/swarm-bridge/internal/mcp"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/wake"
)

const usage = `swarm-bridge %s：让 Claude Code、Codex、Antigravity 互相知道对方在改什么

用户命令：
  status              会话、文件占用、最近的拦截和放行理由、保护是否生效
  pause | resume      暂停或恢复所有拦截
  exclude <目录>      这个目录不参与
  include <目录>      取消排除
  ttl [分钟]          多久没有新修改就释放占用（默认 10）
  install             安装或修复（--dry-run 只看会改什么）
  uninstall           卸载
  doctor              自检
  panel               打开本地面板：谁在做什么、发过什么消息，可暂停
  share <目录>        允许别的 agent 读这个项目里会话的对话内容（默认不允许）
  unshare <目录>      取消允许
  wake [小时|off]     空闲多久以内的会话会被消息唤醒（默认 4 小时）
  stop                停止后台中枢

内部命令：hub、hook <agent>、listen <agent>、sidecar antigravity、mcp、rpc
`

func ask(q proto.Request, d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	r, err := client.Call(ctx, config.Load(), q)
	if err != nil {
		fmt.Fprintln(os.Stderr, "中枢没有响应：", err)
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
		fmt.Fprintln(os.Stderr, "中枢没有响应：", err)
		os.Exit(1)
	}
	fmt.Println("面板地址：" + r.Text)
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
		fmt.Println("没能自动打开浏览器，请手动打开上面的地址。")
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
				fmt.Fprintln(os.Stderr, "用法：swarm-bridge wake <1-24 小时|off>")
				os.Exit(2)
			}
		}
		ask(q, 5*time.Second)
	case "exclude", "include", "share", "unshare":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "用法：swarm-bridge", cmd, "<目录>")
			os.Exit(2)
		}
		ask(proto.Request{Op: cmd, Path: dirKey(args[0])}, 5*time.Second)
	case "ttl":
		q := proto.Request{Op: "ttl"}
		if len(args) == 1 {
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 {
				fmt.Fprintln(os.Stderr, "用法：swarm-bridge ttl <分钟数>")
				os.Exit(2)
			}
			q.Secs = n * 60
		}
		ask(q, 5*time.Second)
	case "install", "uninstall", "doctor":
		if err := install.Run(cmd, args, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "失败：", err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Println(config.Version)
	default:
		fmt.Printf(usage, config.Version)
	}
}
