// Package install 安装、卸载和自检。只增删自己的条目，改文件前先备份。
package install

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/client"
	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/update"
)

type options struct {
	dry, noWSL, checkUpdate bool
	noPath                  bool
	relay, distro           string
	agents                  string
}

func binPath() string {
	name := "swarm-bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(config.Home(), "bin", name)
}

func newEnv(remove bool) (env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return env{}, err
	}
	ch := os.Getenv("CODEX_HOME")
	if ch == "" {
		ch = filepath.Join(home, ".codex")
	}
	return env{home: home, codexHome: ch, bin: filepath.ToSlash(binPath()), remove: remove}, nil
}

// writeFile 先备份再原子替换；内容没变就什么都不做。
func writeFile(path string, data []byte, stamp string) (bool, error) {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	old, err := os.ReadFile(path)
	mode := fs.FileMode(0o600)
	switch {
	case err == nil:
		if string(old) == string(data) {
			return false, nil
		}
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
		dir := filepath.Join(config.Home(), "backups", stamp)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return false, err
		}
		name := strings.NewReplacer("/", "_", `\`, "_", ":", "").Replace(strings.TrimLeft(path, `/\`))
		if err := os.WriteFile(filepath.Join(dir, name), old, 0o600); err != nil {
			return false, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	tmp := path + ".swarm-bridge.tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}

func apply(t target, dry bool, stamp string, out io.Writer) (failed bool) {
	for _, c := range t.changes {
		old, err := os.ReadFile(c.path)
		if errors.Is(err, fs.ErrNotExist) {
			old, err = nil, nil
		} else if old == nil {
			old = []byte{}
		}
		var data []byte
		if err == nil {
			data, err = c.edit(old)
		}
		var w *warn
		switch {
		case errors.Is(err, errRemove) && dry:
			fmt.Fprintln(out, i18n.T("  would remove ", "  会删除 ")+c.path)
		case errors.Is(err, errRemove):
			if err := os.Remove(c.path); err != nil {
				fmt.Fprintf(out, i18n.T("  failed to remove %s: %v\n", "  删除 %s 失败：%v\n"), c.path, err)
				failed = true
			} else {
				d := filepath.Dir(c.path)
				for range max(1, c.prune) {
					_ = os.Remove(d) // 目录空了才删得掉
					d = filepath.Dir(d)
				}
				fmt.Fprintln(out, i18n.T("  removed ", "  已删除 ")+c.path)
			}
		case errors.As(err, &w):
			fmt.Fprintln(out, i18n.T("  note: ", "  注意：")+w.msg)
		case err != nil:
			fmt.Fprintf(out, i18n.T("  skipped %s: %v (file unchanged)\n", "  跳过 %s：%v（文件没有改动）\n"), c.path, err)
			failed = true
		case data == nil || (old != nil && string(data) == string(old)):
			fmt.Fprintln(out, i18n.T("  unchanged ", "  无需改动 ")+c.path)
		case dry:
			fmt.Fprintln(out, i18n.T("  would update ", "  会修改 ")+c.path)
		default:
			if _, err := writeFile(c.path, data, stamp); err != nil {
				fmt.Fprintf(out, i18n.T("  failed to write %s: %v\n", "  写入 %s 失败：%v\n"), c.path, err)
				failed = true
			} else {
				fmt.Fprintln(out, i18n.T("  updated ", "  已修改 ")+c.path)
			}
		}
	}
	return failed
}

func stopHub() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = client.Direct(ctx, proto.Request{Op: "stop_hub"})
	time.Sleep(300 * time.Millisecond)
}

func copySelf(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	a, err1 := os.Stat(src)
	b, err2 := os.Stat(dst)
	if err1 == nil && err2 == nil && os.SameFile(a, b) {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	// Windows 上正在运行的程序不能覆盖，但可以改名。
	if runtime.GOOS == "windows" && exists(dst) {
		for _, f := range oldCopies(dst) {
			_ = os.Remove(f) // 仍在运行的删不掉，留到下次
		}
		if err := os.Rename(dst, fmt.Sprintf("%s.old-%d", dst, time.Now().UnixNano())); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

func oldCopies(dst string) []string {
	m, _ := filepath.Glob(dst + ".old*")
	return m
}

func wanted(o options, name string) bool {
	return o.agents == "" || strings.Contains(","+o.agents+",", ","+name+",")
}

// Run 执行 install、uninstall 或 doctor。
func Run(cmd string, args []string, out io.Writer) error {
	var o options
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	f.SetOutput(out)
	f.BoolVar(&o.dry, "dry-run", false, i18n.T("Preview changes without modifying files", "只显示会改什么"))
	f.BoolVar(&o.noWSL, "no-wsl", false, i18n.T("Skip WSL distros", "不处理 WSL 发行版"))
	f.BoolVar(&o.noPath, "no-path", false, i18n.T("Do not add swarm-bridge to PATH (also: SWARM_BRIDGE_NO_PATH=1)", "不把 swarm-bridge 加进 PATH（也可设 SWARM_BRIDGE_NO_PATH=1）"))
	f.BoolVar(&o.checkUpdate, "check-update", false, i18n.T("Check GitHub Releases for a newer version (doctor only)", "联网检查是否有新版本（仅 doctor）"))
	f.StringVar(&o.relay, "wsl-relay", "", i18n.T("Path to Windows binary from inside WSL", "Windows 版程序在 WSL 里的路径"))
	f.StringVar(&o.distro, "distro", "", i18n.T("WSL distro name", "WSL 发行版名"))
	f.StringVar(&o.agents, "agents", "", i18n.T("Limit to agents: claude,codex,antigravity", "只处理这些：claude,codex,antigravity"))
	if err := f.Parse(args); err != nil {
		return err
	}
	o.noPath = o.noPath || noPathFromEnv()
	e, err := newEnv(cmd == "uninstall")
	if err != nil {
		return err
	}
	switch cmd {
	case "doctor":
		return doctor(e, o, out)
	case "install":
		return install(e, o, out)
	}
	return uninstall(e, o, out)
}

func clientConfig(o options) config.Client {
	old := config.Load()
	c := config.Client{Env: old.Env, Relay: old.Relay, DriveMount: old.DriveMount, AntigravityPass: old.AntigravityPass, Lang: old.Lang}
	if o.distro != "" {
		c.Env = "wsl:" + o.distro
	}
	if o.relay != "" {
		c.Relay = o.relay
		// wslpath 的结果形如 /mnt/c/...，从中得到盘符挂载根目录。
		if p := strings.SplitN(o.relay, "/", 4); len(p) == 4 && len(p[2]) == 1 {
			c.DriveMount = "/" + p[1] + "/"
		} else if len(p) >= 2 && len(p[1]) == 1 {
			c.DriveMount = "/"
		}
	}
	return c
}

func install(e env, o options, out io.Writer) error {
	stamp := time.Now().Format("20060102-150405")
	cfg := clientConfig(o)
	if config.IsWSL() && cfg.Relay == "" {
		fmt.Fprintln(out, i18n.T(
			"Note: running inside WSL. A standalone WSL install only coordinates sessions within this distro; to coordinate with Windows sessions too, run the Windows installer.",
			"提示：这里是 WSL。单独安装只能看到本发行版里的会话；要和 Windows 上的会话互通，请在 Windows 上运行安装命令。",
		))
	}
	if !o.dry {
		if err := copySelf(filepath.FromSlash(e.bin)); err != nil {
			return fmt.Errorf(i18n.T("failed to copy binary: %w", "复制程序失败：%w"), err)
		}
		b, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(filepath.Join(config.Home(), "client.json"), b, 0o600); err != nil {
			return err
		}
		// 换完程序再停旧中枢：先停的话，正在用的 agent 可能马上用旧程序又拉起一个。
		if cfg.Relay == "" {
			stopHub()
		}
		fmt.Fprintln(out, i18n.T("Binary installed at: ", "程序位置：")+e.bin)
	}
	failed, found, codexFound := false, 0, false
	var expect []string
	for _, t := range e.targets() {
		if !wanted(o, t.name) {
			continue
		}
		if !t.detected {
			fmt.Fprintf(out, i18n.T("%s: not detected, skipping\n", "%s：没有检测到，跳过\n"), t.name)
			continue
		}
		found++
		codexFound = codexFound || t.name == "codex"
		fmt.Fprintln(out, t.name+i18n.T(":", "："))
		if apply(t, o.dry, stamp, out) {
			failed = true
		} else {
			expect = append(expect, t.name+"|"+cfg.Env)
		}
	}
	noteOthers(e, out)
	if !o.dry && expect != nil {
		tell(cfg, "expect", expect)
	}
	hint := fullPathHint()
	if !o.noPath {
		fmt.Fprintln(out, "PATH"+i18n.T(":", "："))
		var bad bool
		if hint, bad = setupPath(e, o.dry, stamp, out); bad {
			failed = true
		}
	}
	if runtime.GOOS == "windows" && !o.noWSL {
		if err := eachDistro("install", filepath.FromSlash(e.bin), o.agents, o.dry, out, distroExtra(o)...); err != nil {
			fmt.Fprintln(out, err)
			failed = true
		}
	}
	if o.dry {
		return nil
	}
	fmt.Fprintln(out, i18n.T("\nSelf-check:", "\n自检："))
	if err := ping(cfg); err != nil {
		fmt.Fprintln(out, i18n.T("  FAIL: hub not reachable (", "  失败：中枢没有响应（")+err.Error()+i18n.T("). Run `swarm-bridge doctor` to inspect.", "）。运行 swarm-bridge doctor 查看。"))
		failed = true
	} else {
		fmt.Fprintln(out, i18n.T("  Hub OK", "  中枢正常"))
	}
	if codexFound {
		reportTrust(e, out)
	}
	if found > 0 {
		fmt.Fprintln(out, i18n.T(
			"\nNote: session goals (first line of your latest prompt) and edited file paths may be shared with other local agents and sent to their model providers.\nExclude sensitive directories with: swarm-bridge exclude <dir>",
			"\n请注意：会话的目标（取自你最近一条提示的第一行）和正在改的文件名，可能被另一家 agent 查到，并随对话发给那一家的模型服务。\n不想参与的目录：swarm-bridge exclude <目录>",
		))
		fmt.Fprintln(out, i18n.T("Next step: restart any already-open agent applications.", "还需要：重启已经打开的 agent 应用。"))
		if expectsAgy(expect) {
			reportSidecar(e, out)
		}
	}
	fmt.Fprintln(out, "\n"+hint)
	if failed {
		return errors.New(i18n.T("some steps did not succeed; see messages above", "有步骤没有成功，见上面的说明"))
	}
	return nil
}

// tell 告诉中枢哪些 agent 应当有 hook 在运行。失败不影响安装结果。
func tell(cfg config.Client, op string, keys []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = client.Call(ctx, cfg, proto.Request{Op: op, Keys: keys})
}

func ping(cfg config.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // Windows 上新程序首次运行要等杀毒扫描
	defer cancel()
	_, err := client.Call(ctx, cfg, proto.Request{Op: "ping"})
	return err
}

func reportTrust(e env, out io.Writer) {
	codex := findCodex(e.home, e.codexHome)
	how := i18n.T(
		"run `codex`, enter `/hooks`, and trust entries containing `swarm-bridge` (or Settings > Hooks in Codex Desktop)",
		"在终端运行 codex，输入 /hooks，信任命令里带 swarm-bridge 的条目（Windows 桌面端也可以在设置 > Hooks 里找）",
	)
	if codex == "" {
		fmt.Fprintf(out, i18n.T("  Codex: codex CLI not found; cannot verify hook trust. Please %s.\n", "  Codex：没找到 codex 命令，无法检查信任状态。请%s。\n"), how)
		return
	}
	trusted, total, err := codexTrust(codex, e.codexHome, e.home)
	switch {
	case err != nil:
		fmt.Fprintf(out, i18n.T("  Codex: unable to read hook trust (%v). Please %s.\n", "  Codex：读不到信任状态（%v）。请%s。\n"), err, how)
	case total == 0:
		fmt.Fprintln(out, i18n.T("  Codex: swarm-bridge hooks not detected.", "  Codex：没有发现我们的 hook。"))
	case trusted < total:
		fmt.Fprintf(out, i18n.T("  Codex: only %d of %d hooks trusted; untrusted hooks are skipped. Please %s.\n", "  Codex：%d 个 hook 里只有 %d 个已信任，未信任的会被直接跳过。请%s。\n"), trustArgs(trusted, total, how)...)
	default:
		fmt.Fprintf(out, i18n.T("  Codex: all %d hooks trusted\n", "  Codex：%d 个 hook 都已信任\n"), total)
	}
}

func trustArgs(trusted, total int, how string) []any {
	if i18n.Current() == "zh" {
		return []any{total, trusted, how}
	}
	return []any{trusted, total, how}
}

func expectsAgy(keys []string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, "antigravity|") })
}

func reportSidecar(e env, out io.Writer) {
	if sidecarEnabled(e.home) {
		fmt.Fprintln(out, i18n.T("  Antigravity: idle-wake / spawn sidecar enabled", "  Antigravity：唤醒空闲对话已启用"))
		return
	}
	fmt.Fprintln(out, i18n.T(
		`  Antigravity: to wake idle sessions (or spawn new ones), enable "Swarm Bridge 唤醒" in Antigravity Automations (disabled by default; without it, messages arrive on the session's next turn).`,
		"  Antigravity：要让空闲对话能被消息唤醒，还需在它的 Automations 里启用“Swarm Bridge 唤醒”（默认停用；不启用时消息在对方下一次活动时送到）。",
	))
}

// noteOthers 发现同类工具时只提示，不动它。
func noteOthers(e env, out io.Writer) {
	for _, p := range []string{filepath.Join(e.home, ".claude", "settings.json"), filepath.Join(e.codexHome, "config.toml"), filepath.Join(e.home, ".gemini", "config", "mcp_config.json")} {
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "multi-agent-bridge") {
			fmt.Fprintf(out, i18n.T(
				"Note: multi-agent-bridge detected in %s (overlapping functionality). Swarm Bridge did not modify it.\n",
				"提示：%s 里装了 multi-agent-bridge，功能有重叠。本程序不会改动它。\n",
			), p)
		}
	}
}

func uninstall(e env, o options, out io.Writer) error {
	stamp := time.Now().Format("20060102-150405")
	failed := false
	for _, t := range e.targets() {
		if !wanted(o, t.name) || !t.detected {
			continue
		}
		fmt.Fprintln(out, t.name+i18n.T(":", "："))
		failed = apply(t, o.dry, stamp, out) || failed
	}
	// 只在整体卸载时撤销 PATH；只卸某几个 agent 时程序还在，命令也该留着。
	if o.agents == "" && !o.noPath {
		fmt.Fprintln(out, "PATH"+i18n.T(":", "："))
		failed = removePath(e, o.dry, stamp, out) || failed
	}
	if runtime.GOOS == "windows" && !o.noWSL {
		if err := eachDistro("uninstall", filepath.FromSlash(e.bin), o.agents, o.dry, out, distroExtra(o)...); err != nil {
			fmt.Fprintln(out, err)
			failed = true
		}
	}
	if failed {
		return errors.New(i18n.T("some configs could not be cleaned up; binary kept — fix above and rerun uninstall", "有配置没有清理干净，程序保留着；处理后再运行一次 uninstall"))
	}
	if o.dry {
		return nil
	}
	var gone []string
	for _, name := range []string{"claude", "codex", "antigravity"} {
		if wanted(o, name) {
			gone = append(gone, name+"|"+config.Load().Env)
		}
	}
	tell(config.Load(), "unexpect", gone)
	if o.agents != "" {
		return nil
	}
	if config.Load().Relay == "" {
		stopHub()
	}
	for _, n := range []string{"client.json", "state.json", "update-check.json", "hub.json", "hub.lock", "hook.log", "bin/swarm-bridge", "bin/swarm-bridge.exe"} {
		_ = os.Remove(filepath.Join(config.Home(), filepath.FromSlash(n)))
	}
	for _, f := range oldCopies(filepath.Join(config.Home(), "bin", "swarm-bridge.exe")) {
		_ = os.Remove(f)
	}
	if exists(filepath.FromSlash(e.bin)) {
		fmt.Fprintln(out, i18n.T("Binary is still in use and could not be removed; close agent apps and delete ", "程序文件还在使用中，没有删掉；关掉 agent 应用后可以手动删除 ")+e.bin)
	}
	_ = os.Remove(filepath.Join(config.Home(), "bin"))
	_ = os.Remove(config.Home())
	if exists(filepath.Join(config.Home(), "backups")) {
		fmt.Fprintln(out, i18n.T("Pre-change backups kept in ", "改动前的备份保留在 ")+filepath.Join(config.Home(), "backups"))
	}
	fmt.Fprintln(out, i18n.T("Uninstalled. Restart any already-open agent applications.", "已卸载。重启已经打开的 agent 应用。"))
	return nil
}

// configProblems 检查本环境里各 agent 的配置是否还在。只读文件，很快。
func configProblems(e env, o options, out io.Writer) (bad bool) {
	for _, t := range e.targets() {
		if !t.detected || !wanted(o, t.name) {
			continue
		}
		var missing []string
		for _, c := range t.changes {
			old, err := os.ReadFile(c.path)
			if err != nil {
				missing = append(missing, c.path)
				continue
			}
			var w *warn
			if data, err := c.edit(old); errors.As(err, &w) {
				continue
			} else if err != nil || string(data) != string(old) {
				missing = append(missing, c.path)
			}
		}
		if len(missing) > 0 {
			bad = true
			fmt.Fprintf(out, i18n.T(
				"Warning: %s config is missing or outdated (%s). Run `swarm-bridge install` to repair.\n",
				"注意：%s 的配置缺失或过期（%s），运行 swarm-bridge install 修复\n",
			), t.name, strings.Join(missing, ", "))
		}
	}
	if b, err := os.ReadFile(filepath.Join(e.home, ".claude", "settings.json")); err == nil {
		var s struct {
			DisableAllHooks bool `json:"disableAllHooks"`
		}
		if json.Unmarshal(b, &s) == nil && s.DisableAllHooks {
			bad = true
			fmt.Fprintln(out, i18n.T(
				"Warning: Claude settings has disableAllHooks=true; protection is inactive.",
				"注意：Claude 的设置里开了 disableAllHooks，保护没有生效",
			))
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		bad = true
		fmt.Fprintln(out, i18n.T(
			"Warning: git not found in PATH; Git operation guard is inactive.",
			"注意：找不到 git，git 操作保护不会生效",
		))
	}
	return bad
}

// Check 供 status 命令使用：装过才检查。
func Check(out io.Writer) {
	if e, err := newEnv(false); err == nil && exists(filepath.Join(config.Home(), "client.json")) {
		configProblems(e, options{}, out)
	}
}

func doctor(e env, o options, out io.Writer) error {
	cfg := config.Load()
	fmt.Fprintf(out, i18n.T("Version %s, env %s, lang %s\n", "版本 %s，环境 %s，语言 %s\n"), config.Version, cfg.Env, i18n.Resolve(cfg.Lang))
	bad := false
	if !exists(filepath.FromSlash(e.bin)) {
		fmt.Fprintln(out, i18n.T("Binary missing at ", "程序不在 ")+e.bin+i18n.T(": run `install`.", "：请运行 install。"))
		bad = true
	}
	if configProblems(e, o, out) {
		bad = true
	} else {
		fmt.Fprintln(out, i18n.T("Configuration complete", "配置完整"))
	}
	reportPath(out)
	for _, t := range e.targets() {
		if t.name == "codex" && t.detected && wanted(o, t.name) {
			reportTrust(e, out)
		}
		if t.name == "antigravity" && t.detected && wanted(o, t.name) {
			reportSidecar(e, out)
		}
	}
	if err := ping(cfg); err != nil {
		fmt.Fprintln(out, i18n.T("Hub not reachable: ", "中枢没有响应：")+err.Error())
		return errors.New(i18n.T("self-check failed", "自检没有通过"))
	}
	fmt.Fprintln(out, i18n.T("Hub OK", "中枢正常"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r, err := client.Call(ctx, cfg, proto.Request{Op: "status", Reason: "full"}); err == nil {
		for _, heading := range []string{"hook 最近一次运行", "Last hook activity"} {
			if i := strings.Index(r.Text, heading); i >= 0 {
				fmt.Fprint(out, r.Text[i:])
				break
			}
		}
	}
	if o.checkUpdate {
		uCtx, uCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer uCancel()
		if tag, url, newer, err := update.CheckLatest(uCtx, false); err != nil {
			fmt.Fprintf(out, i18n.T("Update check failed: %v\n", "检查更新失败：%v\n"), err)
		} else if newer {
			fmt.Fprintf(out, i18n.T("Update available: %s (%s). Run `swarm-bridge update`.\n", "发现新版本：%s（%s）。运行 `swarm-bridge update` 升级。\n"), tag, url)
		} else {
			fmt.Fprintf(out, i18n.T("Up to date (%s).\n", "已是最新版本（%s）。\n"), tag)
		}
	}
	if runtime.GOOS == "windows" && !o.noWSL {
		fmt.Fprintln(out, i18n.T(
			"To check WSL distros, run inside each distro: swarm-bridge doctor (or ~/.swarm-bridge/bin/swarm-bridge doctor)",
			"WSL 里的配置请在对应发行版运行：swarm-bridge doctor（或 ~/.swarm-bridge/bin/swarm-bridge doctor）",
		))
	}
	if bad {
		return errors.New(i18n.T("self-check failed", "自检没有通过"))
	}
	return nil
}
