package install

// 让用户装完就能直接敲 swarm-bridge。这里放各平台共用的部分；
// 具体怎么改 PATH 见 path_unix.go（软链接 + shell 启动文件）和 path_windows.go（HKCU\Environment）。

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

// noPathEnv 设为 1 时完全不碰 PATH（等同 --no-path）。
const noPathEnv = "SWARM_BRIDGE_NO_PATH"

func noPathFromEnv() bool {
	v := strings.TrimSpace(os.Getenv(noPathEnv))
	return v != "" && v != "0" && !strings.EqualFold(v, "false") && !strings.EqualFold(v, "no")
}

func readyHint() string {
	return i18n.T("`swarm-bridge` is ready — try: swarm-bridge panel", "`swarm-bridge` 命令已经可以直接用了，试试：swarm-bridge panel")
}

func fullPathHint() string {
	return fmt.Sprintf(i18n.T("Run it with the full path: %s panel", "请用完整路径运行：%s panel"), binPath())
}

// reportPath 供 doctor 使用：看看当前 shell 能不能直接找到 swarm-bridge。只提示，不算自检失败。
func reportPath(out io.Writer) {
	bin := binPath()
	p, err := exec.LookPath("swarm-bridge")
	if err != nil {
		fmt.Fprintf(out, i18n.T(
			"Note: `swarm-bridge` is not on PATH in this shell. Open a new terminal, or run `%s install` to set it up again.\n",
			"注意：当前终端找不到 `swarm-bridge` 命令。请打开一个新终端，或运行 `%s install` 重新设置。\n",
		), bin)
		return
	}
	a, err1 := os.Stat(p)
	b, err2 := os.Stat(bin)
	if err1 == nil && err2 == nil && os.SameFile(a, b) {
		fmt.Fprintln(out, i18n.T("`swarm-bridge` on PATH: ", "`swarm-bridge` 命令位置：")+p)
		return
	}
	fmt.Fprintf(out, i18n.T(
		"Note: `swarm-bridge` on PATH resolves to %s, not the installed %s.\n",
		"注意：PATH 里的 `swarm-bridge` 指向 %s，不是装好的 %s。\n",
	), p, bin)
}

var winVarRe = regexp.MustCompile(`%([^%;]+)%`)

// expandWinEnv 展开 %VAR%；没定义的变量原样保留。
func expandWinEnv(s string) string {
	return winVarRe.ReplaceAllStringFunc(s, func(m string) string {
		if v := os.Getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
}

// winPathKey 是比较 Windows PATH 条目用的形式：展开变量、去引号、统一分隔符、去掉末尾的 \、不分大小写。
func winPathKey(entry string, expand func(string) string) string {
	e := strings.Trim(strings.TrimSpace(entry), `"`)
	if expand != nil {
		e = expand(e)
	}
	e = strings.TrimRight(strings.ReplaceAll(e, "/", `\`), `\`)
	return strings.ToLower(e)
}

func winPathHas(list, dir string, expand func(string) string) bool {
	want := winPathKey(dir, expand)
	for _, e := range strings.Split(list, ";") {
		if strings.TrimSpace(e) != "" && winPathKey(e, expand) == want {
			return true
		}
	}
	return false
}

// winPathAdd 把 dir 追加到 Windows 风格的 PATH 列表末尾；已经有了就原样返回。其余条目和顺序不变。
func winPathAdd(list, dir string, expand func(string) string) (string, bool) {
	if winPathHas(list, dir, expand) {
		return list, false
	}
	switch {
	case strings.TrimSpace(list) == "":
		return dir, true
	case strings.HasSuffix(list, ";"):
		return list + dir, true
	}
	return list + ";" + dir, true
}

// winPathRemove 去掉所有指向 dir 的条目，其余条目和顺序不变。
func winPathRemove(list, dir string, expand func(string) string) (string, bool) {
	want := winPathKey(dir, expand)
	parts := strings.Split(list, ";")
	kept := parts[:0:0]
	for _, e := range parts {
		if strings.TrimSpace(e) != "" && winPathKey(e, expand) == want {
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == len(parts) {
		return list, false
	}
	return strings.Join(kept, ";"), true
}
