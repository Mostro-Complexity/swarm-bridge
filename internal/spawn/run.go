package spawn

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// hubCall 是向中枢发请求的函数；测试里换成假的。
var hubCall = client.Call

// Request 是一次新开会话的请求。
type Request struct {
	Me     string // 发起方会话的代号；用户在命令行里发起时为空
	Agent  string // claude | codex | antigravity
	Dir    string // 目录，Windows、WSL、Linux 的写法都行；为空表示发起方自己的目录
	Title  string
	Prompt string
	ByUser bool   // 用户亲手发起：不查 allow-spawn
	Lang   string // 回给用户的文字用什么语言；空表示按设置

	Confirm client.Confirm // 目录没放行时，怎么当场问用户；nil 表示问不了
}

// Result 是 Run 的结果。
type Result struct {
	ID     string // 新开任务的编号；为空表示被拒绝，没有启动任何东西，原因在 Text 里
	Text   string // 被拒绝的原因，或者排队给 Antigravity 后台进程时的说明
	Queued bool   // 已排队，等 Antigravity 的后台进程来启动
	Agent  string
	Dir    string // 会话运行的目录，按目标环境的写法
	Env    string // 会话运行的环境
	Remote bool   // 会话在发起方以外的环境里启动
	Pid    int
	Log    string // 日志文件，按目标环境的写法
	Err    error  // 已经申请到许可，但启动失败
}

// Where 描述会话在哪里运行。
func (r Result) Where() string {
	if r.Remote {
		return r.Dir + " (" + EnvLabel(r.Env) + ")"
	}
	return r.Dir
}

// Run 向中枢申请新开一个会话，通过后在目录所属的环境里启动它，并把结果回报给中枢。
// 目录属于另一个环境时（比如 WSL 里的会话要在 Windows 的项目里开会话），交给那个环境自己的
// swarm-bridge 去启动，这样启动的是那一侧的 agent。放行规则一律由中枢决定，这里不绕过：
// 目录没放行时，只有 req.Confirm 问到用户同意，中枢才会批准。
// 返回的 error 只表示中枢没有响应；被拒绝和启动失败都体现在 Result 里。
func Run(cfg config.Client, req Request) (Result, error) {
	lang := req.Lang
	if lang == "" {
		lang = i18n.Resolve(cfg.Lang)
	}
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	q := proto.Request{
		Op: "spawn_prepare", Me: req.Me, Agent: agent, To: cfg.Env, Title: req.Title, Text: req.Prompt, ByUser: req.ByUser, Lang: lang,
	}
	target := cfg.Env
	if req.Dir != "" {
		cwd, _ := os.Getwd()
		loc := paths.Ctx{Env: cfg.Env, DriveMount: cfg.DriveMount}.LocateResolved(req.Dir, cwd)
		q.Dir, q.Path, q.To, target = loc.Path, loc.Key, loc.Env, loc.Env
		// Antigravity 由目标环境里的后台进程启动，不需要这边够得着。
		if agent != "antigravity" && !Reachable(cfg, target) {
			return Result{Text: fmt.Sprintf(i18n.TL(lang,
				"%[1]s is in the %[2]s environment, which cannot be reached from here (%[3]s), so nothing was started. Tell the user to start it from a terminal in that environment (do not launch the agent another way):  swarm-bridge spawn %[4]s \"%[1]s\" \"<task>\"",
				"%[1]s 属于 %[2]s 环境，从当前的 %[3]s 环境够不到，所以没有启动。请告诉用户到那个环境的终端里自己启动（不要换别的方式启动 agent）：  swarm-bridge spawn %[4]s \"%[1]s\" \"<任务>\"",
			), loc.Path, EnvLabel(target), EnvLabel(cfg.Env), agent)}, nil
		}
	}

	// 这一侧连程序都没有的话，先别去问用户：点了同意也启动不了。
	if !req.ByUser && SameEnv(target, cfg.Env) && !installed(agent) {
		return Result{Text: fmt.Sprintf(i18n.TL(lang,
			"Nothing was started: the %[1]s command is not installed in the %[2]s environment. New sessions use the command-line version of %[1]s, which has to be installed and signed in there once. Tell the user; do not launch the agent another way.",
			"没有启动：%[2]s 环境里没有安装 %[1]s 命令。新开会话用的是命令行版的 %[1]s，要先在那里安装并登录一次。请告诉用户，不要换别的方式启动 agent。",
		), agent, EnvLabel(cfg.Env))}, nil
	}

	r, err := client.WithConsent(func(q proto.Request) (proto.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return hubCall(ctx, cfg, q)
	}, q, req.Confirm)
	if err != nil {
		return Result{}, err
	}
	if r.SpawnID == "" {
		return Result{Text: r.Text}, nil
	}
	res := Result{ID: r.SpawnID, Agent: agent, Dir: r.SpawnDir, Env: target, Remote: !SameEnv(target, cfg.Env)}
	if r.SpawnMode == "sidecar" {
		res.Queued, res.Text = true, r.Text
		return res, nil
	}

	var o Outcome
	if res.Remote {
		sctx, scancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer scancel()
		var serr error
		if o, serr = StartIn(sctx, cfg, target, agent, r.SpawnID); serr != nil {
			o.Err = serr.Error()
		}
	} else {
		var lerr error
		if o.Log, o.Pid, lerr = Launch(agent, r.SpawnDir, r.SpawnID, r.SpawnPrompt); lerr != nil {
			o.Err = lerr.Error()
		}
	}

	rctx, rcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer rcancel()
	report := proto.Request{Op: "spawn_result", SpawnID: r.SpawnID, SpawnOK: o.Err == "", Reason: o.Err, Lang: lang}
	_, _ = hubCall(rctx, cfg, report)
	if o.Err != "" {
		res.Err = errors.New(o.Err)
		return res, nil
	}
	res.Pid, res.Log = o.Pid, o.Log
	return res, nil
}
