package hook

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/gitop"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/wake"
)

// 超过这个时间就放行，不耽误 agent 干活。
const (
	callTimeout = time.Second
	totalBudget = 4 * time.Second
)

type runner struct {
	cfg   config.Client
	ctx   paths.Ctx
	all   context.Context
	event proto.Event
	notes []string
}

func (r *runner) call(q proto.Request) (proto.Response, error) {
	c, cancel := context.WithTimeout(r.all, callTimeout)
	defer cancel()
	res, err := client.Call(c, r.cfg, q)
	if err != nil {
		logError(q.Op, err)
	}
	r.notes = append(r.notes, res.Notes...)
	return res, err
}

func logError(op string, err error) {
	f, e := os.OpenFile(filepath.Join(config.Home(), "hook.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if e != nil {
		return
	}
	defer f.Close()
	if st, e := f.Stat(); e == nil && st.Size() > 1<<20 {
		_ = f.Truncate(0)
	}
	log.New(f, "", log.LstdFlags).Printf("放行（%s 失败）：%v", op, err)
}

func (r *runner) join(dir, p string) string {
	for _, home := range []string{"~", "$HOME", "${HOME}"} {
		if p == home || strings.HasPrefix(p, home+"/") {
			if h, err := os.UserHomeDir(); err == nil {
				p = filepath.ToSlash(h) + p[len(home):]
			}
		}
	}
	return r.ctx.Abs(p, dir)
}

func (r *runner) file(p, cwd string) proto.File {
	abs := r.ctx.Abs(p, cwd)
	real := paths.Resolve(abs)
	f := proto.File{Key: r.ctx.Key(real), Path: abs}
	if repo, ok := paths.FindRepo(path.Dir(real)); ok {
		f.Tree = r.ctx.Key(repo.Root)
		f.Repo = r.ctx.Key(repo.CommonDir)
		f.Rel = strings.TrimPrefix(strings.TrimPrefix(real[min(len(repo.Root), len(real)):], "/"), "/")
	}
	return f
}

// ours 认出本程序送进会话的提示：别的会话发来的消息，或者新开会话的任务（括号里是任务编号）。
var ours = regexp.MustCompile(regexp.QuoteMeta(hub.Marker) + `(?:(?:message|消息) msg-|(?:task|任务) (spawn-\w+))`)

// Run 处理一次 hook 调用并返回要写到标准输出的内容。任何内部错误都放行。
func Run(agent string, data []byte) (out []byte) {
	cfg := config.Load()
	in := Parse(agent, data)
	event := ""
	if in != nil {
		event = in.Event
	}
	defer func() {
		if p := recover(); p != nil {
			logError("hook", fmt.Errorf("panic: %v", p))
			out = Render(agent, event, "", nil, cfg.AntigravityPass)
		}
	}()
	if in == nil || in.Kind == "" {
		return nil
	}
	all, cancel := context.WithTimeout(context.Background(), totalBudget)
	defer cancel()
	r := &runner{cfg: cfg, ctx: paths.Ctx{Env: cfg.Env, DriveMount: cfg.DriveMount}, all: all}
	cwd := r.ctx.Abs(in.Cwd, in.Cwd)
	r.event = proto.Event{
		Kind: in.Kind, Agent: agent, Env: cfg.Env, Session: in.Session, Cwd: cwd,
		ToolUse: in.ToolUse, Failed: in.Failed, CanNote: CanNote(agent, in.Event),
		CanInbox: CanInbox(agent, in.Event), Transcript: in.Transcript, Interrupted: in.Interrupted, Ephemeral: in.Ephemeral,
	}
	// 子代理里的回调不能把消息带走，留给主会话。
	if in.Sub {
		r.event.CanInbox = false
	}
	if in.ToolUse == "" && in.Command+strings.Join(in.Paths, "") != "" {
		r.event.ToolUse = fmt.Sprintf("%x", sha256.Sum256([]byte(in.Command+strings.Join(in.Paths, "\x00"))))[:16]
	}
	if cwd != "" {
		r.event.CwdKey = r.ctx.Key(paths.Resolve(cwd))
		if repo, ok := paths.FindRepo(paths.Resolve(cwd)); ok {
			r.event.Tree, r.event.Branch = r.ctx.Key(repo.Root), repo.Branch
		}
	}
	if in.Prompt != "" && in.Kind == proto.Prompt {
		if m := ours.FindStringSubmatch(in.Prompt); m != nil {
			r.event.Injected, r.event.Spawn = true, m[1]
		} else {
			r.event.Title = Title(in.Prompt)
		}
	}
	for _, p := range in.Paths {
		r.event.Files = append(r.event.Files, r.file(p, cwd))
	}

	deny := ""
	res, err := r.call(proto.Request{Op: "event", Event: &r.event})
	if err == nil {
		deny = res.Deny
		switch in.Kind {
		case proto.PreShell:
			if deny = r.gitGate(in.Command, cwd); deny == "" && len(res.Watch) > 0 {
				_, _ = r.call(proto.Request{Op: "baseline", Event: &r.event, Stamps: r.stamps(res.Watch)})
			}
		case proto.PostShell:
			r.changed(res)
		case proto.Stop:
			// 只有 Codex 在这里启动监听进程：Claude 的是单独一条 asyncRewake hook，
			// Antigravity 的是它自己启动的后台进程。
			if agent == "codex" && in.Event == "Stop" && !in.Interrupted && !in.Ephemeral {
				if err := wake.Spawn(agent, in.Session); err != nil {
					logError("wake", err)
				}
			}
		}
	}
	if in.Kind == proto.PreShell && deny == "" {
		deny = selfApproval(in.Command, cfg.Lang)
	}
	return Render(agent, in.Event, deny, r.notes, cfg.AntigravityPass)
}

// selfApproval 拦下 agent 自己运行放行命令：该由用户在确认框里点头，或者自己到终端里运行。
// 不经过中枢判断，这样中枢没响应时也拦得住。
func selfApproval(command, lang string) string {
	for _, args := range gitop.Runs(command, "swarm-bridge") {
		if len(args) == 0 {
			continue
		}
		tool := "swarm_spawn"
		switch args[0] {
		case "allow-spawn", "spawn":
		case "share":
			tool = "swarm_read"
		default:
			continue
		}
		return fmt.Sprintf(i18n.TL(lang,
			"Swarm Bridge blocked this command: `swarm-bridge %s` is the user's decision, so an agent cannot run it. Call the %s tool instead, which asks the user to confirm in this chat when the app supports it. Otherwise show the user the command and let them run it in a terminal.",
			"Swarm Bridge 拦下了这条命令：`swarm-bridge %s` 要由用户决定，agent 不能自己运行。请改用 %s 工具，应用支持时它会在对话里请用户确认；不支持就把命令告诉用户，由用户在终端里运行。",
		), args[0], tool)
	}
	return ""
}

func (r *runner) stamps(files []proto.File) map[string]string {
	m := map[string]string{}
	for _, f := range files {
		if p, ok := r.ctx.Local(f.Key); ok {
			m[f.Key] = stamp(p)
		}
	}
	return m
}

func stamp(p string) string {
	st, err := os.Stat(p)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", st.ModTime().UnixNano(), st.Size())
}

func (r *runner) changed(res proto.Response) {
	var keys []string
	for k, before := range res.Baseline {
		if p, ok := r.ctx.Local(k); ok && stamp(p) != before {
			keys = append(keys, k)
		}
	}
	if len(keys) > 0 {
		_, _ = r.call(proto.Request{Op: "changed", Event: &r.event, Keys: keys})
	}
}

// gitGate 检查命令里所有有风险的 git 操作，返回拦截理由。
// 整条命令只过一次闸：逐个拦的话，"git stash && git pull" 放行一次后永远凑不齐。
func (r *runner) gitGate(command, cwd string) string {
	var keys, clean, descs []string
	seen := map[string]bool{}
	for _, op := range gitop.Find(command, cwd, r.join) {
		dir := paths.Resolve(op.Dir)
		repo, ok := paths.FindRepo(dir)
		if !ok {
			continue
		}
		cand, err := r.call(proto.Request{Op: "candidates", Event: &r.event, Tree: r.ctx.Key(repo.Root)})
		if err != nil || len(cand.Files) == 0 {
			continue
		}
		for i, p := range op.Paths {
			if !magic(p) {
				op.Paths[i] = r.join(dir, p)
			}
		}
		affected, done, err := Affected(r.all, op, repo.Root, dir, cand.Files)
		if err != nil {
			logError("git", err)
			continue
		}
		clean = append(clean, done...)
		if len(affected) > 0 {
			descs = append(descs, op.Desc)
		}
		for _, k := range affected {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	if len(keys)+len(clean) == 0 {
		return ""
	}
	desc := strings.Join(strings.Fields(strings.Join(descs, "；")), " ")
	if d := []rune(desc); len(d) > 100 {
		desc = string(d[:100]) + "…"
	}
	sig := fmt.Sprintf("%x", sha256.Sum256([]byte(r.event.CwdKey+"\x00"+command)))[:16]
	res, err := r.call(proto.Request{Op: "gate", Event: &r.event, Sig: sig, Desc: desc, Keys: keys, Clean: clean})
	if err != nil {
		return ""
	}
	return res.Deny
}

// magic 报告这个参数是不是通配或 git 的特殊写法。
func magic(p string) bool { return strings.HasPrefix(p, ":") || strings.ContainsAny(p, "*?[") }

func git(ctx context.Context, root string, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "git", append([]string{"-C", root, "-c", "core.quotepath=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return string(out), err
}

// Affected 用 git 的实际状态筛出这次操作会动到的、别人的文件（keys），以及已经干净的文件。
func Affected(ctx context.Context, op gitop.Op, root, dir string, cand []proto.File) (keys, clean []string, err error) {
	fold := len(root) > 1 && root[1] == ':'
	norm := func(s string) string {
		if fold {
			return strings.ToLower(s)
		}
		return s
	}
	args := []string{"status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--"}
	size, fixed := 0, len(args)
	for _, f := range cand {
		if f.Rel != "" {
			args = append(args, f.Rel)
			size += len(f.Rel) + 1
		}
	}
	if size > 8000 { // Windows 命令行长度有限，改为查整个仓库
		args = args[:fixed]
	}
	out, err := git(ctx, root, args...)
	if err != nil {
		return nil, nil, err
	}
	status := map[string]string{}
	for _, e := range strings.Split(out, "\x00") {
		if len(e) > 3 {
			status[norm(e[3:])] = e[:2]
		}
	}
	staged := map[string]bool{}
	if op.Kind == gitop.CommitStaged && len(op.Paths) == 0 {
		s, err := git(ctx, root, "diff", "--cached", "--name-only", "-z", "--no-renames")
		if err != nil {
			return nil, nil, err
		}
		for _, p := range strings.Split(s, "\x00") {
			staged[norm(p)] = true
		}
	}
	// 把命令里的路径换成仓库内相对路径；"" 代表整个仓库。
	var specs []string
	for _, p := range op.Paths {
		if magic(p) {
			specs = append(specs, "")
			continue
		}
		abs := path.Join(dir, p)
		if path.IsAbs(p) || (len(p) > 1 && p[1] == ':') {
			abs = path.Clean(p)
		}
		switch {
		case strings.EqualFold(abs, root):
			specs = append(specs, "")
		case len(abs) > len(root) && strings.EqualFold(abs[:len(root)+1], root+"/"):
			specs = append(specs, norm(abs[len(root)+1:]))
		}
	}
	under := func(rel string) bool {
		for _, s := range specs {
			if s == "" || rel == s || strings.HasPrefix(rel, s+"/") {
				return true
			}
		}
		return false
	}
	for _, f := range cand {
		rel := norm(f.Rel)
		st, dirty := status[rel]
		if !dirty {
			clean = append(clean, f.Key)
			continue
		}
		hit := false
		switch op.Kind {
		case gitop.Tree:
			hit = true
		case gitop.AddBroad:
			hit = len(op.Paths) == 0 || under(rel)
		case gitop.AddNamed: // 点名添加某个文件是明确的意图，只拦目录
			hit = under(rel) && !slices.Contains(specs, rel)
		case gitop.CommitAll:
			hit = st != "??"
		case gitop.CommitStaged:
			if len(op.Paths) > 0 {
				hit = under(rel)
			} else {
				hit = staged[rel]
			}
		case gitop.Paths:
			hit = under(rel)
		case gitop.Clean:
			hit = st == "??" && (len(op.Paths) == 0 || under(rel))
		}
		if hit {
			keys = append(keys, f.Key)
		}
	}
	return keys, clean, nil
}
