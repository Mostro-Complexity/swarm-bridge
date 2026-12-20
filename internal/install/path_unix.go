//go:build !windows

package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

// Linux / WSL：在 ~/.local/bin 放一个指向装好的程序的软链接；那里不能用时退回把程序目录加进 PATH。
// 目录不在当前 PATH 里时，往 shell 启动文件追加一段带标记的代码，卸载时按标记整段删掉。

const (
	rcBegin = "# >>> swarm-bridge >>>"
	rcEnd   = "# <<< swarm-bridge <<<"
)

func linkPath(home string) string { return filepath.Join(home, ".local", "bin", "swarm-bridge") }

func fishFile(home string) string {
	return filepath.Join(home, ".config", "fish", "conf.d", "swarm-bridge.fish")
}

type linkState int

const (
	linkMissing linkState = iota
	linkOurs
	linkForeign
)

// linkStatus 判断 link 是否是我们建的、指向 bin 的软链接。
func linkStatus(link, bin string) linkState {
	st, err := os.Lstat(link)
	if errors.Is(err, fs.ErrNotExist) {
		return linkMissing
	}
	if err != nil || st.Mode()&fs.ModeSymlink == 0 {
		return linkForeign
	}
	dst, err := os.Readlink(link)
	if err != nil {
		return linkForeign
	}
	if !filepath.IsAbs(dst) {
		dst = filepath.Join(filepath.Dir(link), dst)
	}
	if filepath.Clean(dst) == filepath.Clean(bin) {
		return linkOurs
	}
	a, err1 := filepath.EvalSymlinks(dst)
	b, err2 := filepath.EvalSymlinks(bin)
	if err1 == nil && err2 == nil && a == b {
		return linkOurs
	}
	return linkForeign
}

// onPATH 判断 dir 是否已在当前进程的 PATH 里。
func onPATH(dir string) bool {
	want := filepath.Clean(dir)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p != "" && filepath.Clean(p) == want {
			return true
		}
	}
	return false
}

// shellDir 把 HOME 下的目录写成 $HOME/...，避免把个人绝对路径写进配置文件。
func shellDir(home, dir string) string {
	if home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return "$HOME/" + filepath.ToSlash(rel)
		}
	}
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(dir)
}

func rcBlock(home, dir string) string {
	d := shellDir(home, dir)
	return rcBegin + "\n" +
		`case ":$PATH:" in *":` + d + `:"*) ;; *) export PATH="` + d + `:$PATH" ;; esac` + "\n" +
		rcEnd + "\n"
}

func fishContent(home, dir string) string {
	d := shellDir(home, dir)
	d = strings.ReplaceAll(d, "\\`", "`") // fish 的双引号里反引号不是特殊字符
	return "# Added by the swarm-bridge installer; removed by `swarm-bridge uninstall`.\n" +
		"if type -q fish_add_path\n" +
		"    fish_add_path -g \"" + d + "\"\n" +
		"else if not contains -- \"" + d + "\" $PATH\n" +
		"    set -gx PATH \"" + d + "\" $PATH\n" +
		"end\n"
}

// editRC 把带标记的一段换成 block；block 为空表示删掉这段。其余内容保持不变。
func editRC(old, block string) (string, error) {
	b := -1
	if strings.HasPrefix(old, rcBegin) {
		b = 0
	} else if i := strings.Index(old, "\n"+rcBegin); i >= 0 {
		b = i + 1
	}
	if b >= 0 {
		i := strings.Index(old[b:], rcEnd)
		if i < 0 {
			return "", errors.New(i18n.T("found a swarm-bridge start marker without an end marker", "找到了 swarm-bridge 开始标记，却没有结束标记"))
		}
		end := b + i + len(rcEnd)
		if strings.HasPrefix(old[end:], "\r\n") {
			end += 2
		} else if strings.HasPrefix(old[end:], "\n") {
			end++
		}
		if block != "" {
			return old[:b] + block + old[end:], nil
		}
		prefix := old[:b]
		if strings.HasSuffix(prefix, "\n\n") { // 安装时在前面补的空行
			prefix = prefix[:len(prefix)-1]
		}
		return prefix + old[end:], nil
	}
	switch {
	case block == "":
		return old, nil
	case old == "":
		return block, nil
	case strings.HasSuffix(old, "\n"):
		return old + "\n" + block, nil
	}
	return old + "\n\n" + block, nil
}

func rcChange(path, block string) change {
	return change{path: path, edit: func(old []byte) ([]byte, error) {
		if old == nil && block == "" {
			return nil, nil
		}
		s, err := editRC(string(old), block)
		if err != nil {
			return nil, err
		}
		return []byte(s), nil
	}}
}

// rcFiles 是安装时要写的 shell 启动文件，已存在的 bashrc/zshrc 都写，再加上 $SHELL 对应的那一个。
func rcFiles(home string) (files []string, fish bool) {
	add := func(p string) {
		for _, f := range files {
			if f == p {
				return
			}
		}
		files = append(files, p)
	}
	for _, n := range []string{".bashrc", ".zshrc"} {
		if p := filepath.Join(home, n); exists(p) {
			add(p)
		}
	}
	switch filepath.Base(os.Getenv("SHELL")) {
	case "bash":
		add(filepath.Join(home, ".bashrc"))
	case "zsh":
		add(filepath.Join(home, ".zshrc"))
	case "fish":
		fish = true
	}
	if len(files) == 0 && !fish {
		files = append(files, filepath.Join(home, ".profile"))
	}
	return files, fish
}

// sourceHint 是提示用户在当前终端执行的那个文件（写成 ~/...）。
func sourceHint(home string, files []string, fish bool) string {
	pick := ""
	switch filepath.Base(os.Getenv("SHELL")) {
	case "bash":
		pick = filepath.Join(home, ".bashrc")
	case "zsh":
		pick = filepath.Join(home, ".zshrc")
	case "fish":
		pick = fishFile(home)
	}
	if pick == "" && len(files) > 0 {
		pick = files[0]
	} else if pick == "" && fish {
		pick = fishFile(home)
	}
	if rel, err := filepath.Rel(home, pick); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return pick
}

// setupPath 让 swarm-bridge 能直接运行。返回装完后给用户的提示。
func setupPath(e env, dry bool, stamp string, out io.Writer) (hint string, failed bool) {
	bin := binPath()
	link := linkPath(e.home)
	dir := filepath.Dir(link)
	switch linkStatus(link, bin) {
	case linkOurs:
		fmt.Fprintln(out, i18n.T("  unchanged ", "  无需改动 ")+link)
	case linkMissing:
		if dry {
			fmt.Fprintf(out, i18n.T("  would create symlink %s -> %s\n", "  会创建软链接 %s -> %s\n"), link, bin)
			break
		}
		err := os.MkdirAll(dir, 0o755)
		if err == nil {
			err = os.Symlink(bin, link)
		}
		if err != nil {
			fmt.Fprintf(out, i18n.T("  note: could not create %s (%v); adding %s to PATH instead\n", "  注意：没能创建 %s（%v），改为把 %s 加进 PATH\n"), link, err, filepath.Dir(bin))
			dir = filepath.Dir(bin)
		} else {
			fmt.Fprintf(out, i18n.T("  created symlink %s -> %s\n", "  已创建软链接 %s -> %s\n"), link, bin)
		}
	default:
		fmt.Fprintf(out, i18n.T(
			"  note: %s already exists and is not ours; left it alone and adding %s to PATH instead\n",
			"  注意：%s 已经存在，不是本程序建的，没有动它；改为把 %s 加进 PATH\n",
		), link, filepath.Dir(bin))
		dir = filepath.Dir(bin)
	}
	if onPATH(dir) {
		return readyHint(), false
	}
	files, fish := rcFiles(e.home)
	block := rcBlock(e.home, dir)
	t := target{name: "PATH", detected: true}
	for _, f := range files {
		t.changes = append(t.changes, rcChange(f, block))
	}
	if fish {
		content := fishContent(e.home, dir)
		t.changes = append(t.changes, change{path: fishFile(e.home), edit: func([]byte) ([]byte, error) { return []byte(content), nil }})
	}
	if apply(t, dry, stamp, out) {
		return fullPathHint(), true
	}
	return fmt.Sprintf(i18n.T(
		"Open a new terminal (or run `source %s`) and then run: swarm-bridge panel",
		"打开一个新终端（或运行 `source %s`）后即可运行：swarm-bridge panel",
	), sourceHint(e.home, files, fish)), false
}

// removePath 撤销 setupPath 做的改动：只删指向我们程序的软链接和带标记的那段代码。
func removePath(e env, dry bool, stamp string, out io.Writer) (failed bool) {
	link := linkPath(e.home)
	if linkStatus(link, binPath()) == linkOurs {
		switch {
		case dry:
			fmt.Fprintln(out, i18n.T("  would remove ", "  会删除 ")+link)
		case os.Remove(link) != nil:
			fmt.Fprintf(out, i18n.T("  failed to remove %s\n", "  删除 %s 失败\n"), link)
			failed = true
		default:
			fmt.Fprintln(out, i18n.T("  removed ", "  已删除 ")+link)
		}
	}
	t := target{name: "PATH", detected: true}
	for _, n := range []string{".bashrc", ".zshrc", ".profile"} {
		p := filepath.Join(e.home, n)
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(string(b), rcBegin) {
			t.changes = append(t.changes, rcChange(p, ""))
		}
	}
	if f := fishFile(e.home); exists(f) {
		t.changes = append(t.changes, change{path: f, edit: func([]byte) ([]byte, error) { return nil, errRemove }})
	}
	return apply(t, dry, stamp, out) || failed
}
