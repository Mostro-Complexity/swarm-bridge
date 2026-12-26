// Package gitop 从一条 shell 命令里认出会影响其他会话改动的 git 操作。
package gitop

import (
	"path"
	"regexp"
	"strings"
)

// 影响范围
const (
	AddBroad     = "add"      // 一次添加一大片
	AddNamed     = "add-path" // 按路径添加；路径是目录时等于添加一大片
	CommitAll    = "commit-a" // commit -a
	CommitStaged = "commit"   // 提交暂存区
	Paths        = "paths"    // 丢弃指定路径
	Clean        = "clean"    // 删除未跟踪文件
	Tree         = "tree"     // 改变整个工作目录
)

type Op struct {
	Kind  string
	Dir   string   // 命令执行目录（-C 或前面的 cd 之后）
	Paths []string // 相对 Dir
	Desc  string   // 给人看的命令
}

var heredoc = regexp.MustCompile(`<<-?\s*\\?['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?`)

func stripHeredocs(s string) string {
	lines := strings.Split(s, "\n")
	out := []string{}
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		for _, m := range heredoc.FindAllStringSubmatch(lines[i], -1) {
			for i+1 < len(lines) {
				i++
				if strings.TrimSpace(lines[i]) == m[1] {
					break
				}
			}
		}
	}
	return strings.Join(out, "\n")
}

// Split 把命令行拆成简单命令，每条是一组词。
func Split(s string) [][]string {
	s = stripHeredocs(s)
	var cmds [][]string
	var cur []string
	var word strings.Builder
	has, skip := false, false
	flushWord := func() {
		if has {
			if skip {
				skip = false
			} else {
				cur = append(cur, word.String())
			}
		}
		word.Reset()
		has = false
	}
	flushCmd := func() {
		flushWord()
		skip = false
		if len(cur) > 0 {
			cmds = append(cmds, cur)
		}
		cur = nil
	}
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		ch := r[i]
		switch ch {
		case '\'', '"':
			has = true
			for i++; i < len(r) && r[i] != ch; i++ {
				if ch == '"' && r[i] == '\\' && i+1 < len(r) && (r[i+1] == '"' || r[i+1] == '\\') {
					i++
				}
				word.WriteRune(r[i])
			}
		case '\\':
			if i+1 < len(r) && r[i+1] == '\n' {
				i++
			} else if i+1 < len(r) && strings.ContainsRune(" \"'\\;&|()<>", r[i+1]) {
				i++
				word.WriteRune(r[i])
				has = true
			} else {
				word.WriteRune(ch)
				has = true
			}
		case ' ', '\t', '\r':
			flushWord()
		case ';', '\n', '(', ')', '{', '}', '|', '&':
			flushCmd()
		case '>', '<':
			if has && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				has = false
			}
			flushWord()
			for i+1 < len(r) && (r[i+1] == '>' || r[i+1] == '<' || r[i+1] == '&') {
				i++
			}
			skip = true
		default:
			word.WriteRune(ch)
			has = true
		}
	}
	flushCmd()
	return cmds
}

var assign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func base(w string) string {
	w = strings.ReplaceAll(w, `\`, "/")
	return strings.TrimSuffix(strings.ToLower(path.Base(w)), ".exe")
}

// Find 返回命令里所有有风险的 git 操作；join 负责把相对目录接到当前目录上。
func Find(command, cwd string, join func(dir, p string) string) []Op {
	var ops []Op
	walk(command, cwd, join, 0, func(w []string, dir string) {
		if base(w[0]) != "git" {
			return
		}
		if op, ok := classify(w[1:], dir, join); ok {
			op.Desc = "git " + strings.Join(w[1:], " ")
			ops = append(ops, op)
		}
	})
	return ops
}

// Runs 返回命令里每次直接运行 program 时给它的参数；只是提到它的名字不算。
func Runs(command, program string) [][]string {
	var runs [][]string
	walk(command, "", func(_, p string) string { return p }, 0, func(w []string, _ string) {
		if base(w[0]) == program {
			runs = append(runs, w[1:])
		}
	})
	return runs
}

// walk 对命令里的每条简单命令调用 visit：去掉 env、sudo 之类的前缀，拆开 bash -c 之类的外壳，
// 并跟着 cd 记住每条命令在哪个目录执行。
func walk(command, cwd string, join func(dir, p string) string, depth int, visit func(w []string, dir string)) {
	dir := cwd
	for _, w := range Split(command) {
		for len(w) > 0 {
			b := base(w[0])
			if assign.MatchString(w[0]) || b == "sudo" || b == "env" || b == "time" || b == "command" || b == "nohup" || b == "then" || b == "do" || b == "else" || b == "!" {
				w = w[1:]
				continue
			}
			break
		}
		if len(w) == 0 {
			continue
		}
		switch base(w[0]) {
		case "cd", "pushd", "set-location", "sl":
			args := w[1:]
			for len(args) > 0 && (strings.HasPrefix(args[0], "-") || strings.EqualFold(args[0], "/d")) {
				args = args[1:]
			}
			if len(args) > 0 {
				dir = join(dir, args[0])
			}
		case "bash", "sh", "zsh", "pwsh", "powershell", "cmd":
			if depth < 3 {
				for i := 1; i+1 < len(w); i++ {
					f := strings.ToLower(w[i])
					if f == "/c" || f == "-command" || (strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--") && strings.HasSuffix(f, "c")) {
						walk(strings.Join(w[i+1:], " "), dir, join, depth+1, visit)
						break
					}
				}
			}
		default:
			visit(w, dir)
		}
	}
}

// hasFlag 同时匹配长参数和合并在一起的短参数（如 -am）。
func hasFlag(args []string, long string, short byte) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == long && long != "" {
			return true
		}
		if short != 0 && len(a) > 1 && a[0] == '-' && a[1] != '-' {
			cluster := a[1:]
			if i := strings.IndexAny(cluster, "mF"); i >= 0 {
				cluster = cluster[:i+1] // 后面是附着的值，如 -m"fix the thing"
			}
			if strings.IndexByte(cluster, short) >= 0 {
				return true
			}
		}
	}
	return false
}

// positional 返回非选项参数；valued 里的选项会吃掉后面一个词。
func positional(args []string, valued ...string) []string {
	var out []string
	rest := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !rest && a == "--" {
			rest = true
			continue
		}
		if !rest && strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, v := range valued {
				if a == v || (len(v) == 2 && len(a) > 2 && a[1] != '-' && a[len(a)-1] == v[1]) {
					i++
					break
				}
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func classify(a []string, dir string, join func(string, string) string) (Op, bool) {
	for len(a) > 0 && strings.HasPrefix(a[0], "-") {
		switch {
		case a[0] == "-C" && len(a) > 1:
			dir = join(dir, a[1])
			a = a[2:]
		case (a[0] == "-c" || a[0] == "--git-dir" || a[0] == "--work-tree") && len(a) > 1:
			a = a[2:]
		default:
			a = a[1:]
		}
	}
	if len(a) == 0 {
		return Op{}, false
	}
	sub, args := a[0], a[1:]
	op := func(kind string, p []string) (Op, bool) { return Op{Kind: kind, Dir: dir, Paths: p}, true }
	no := func() (Op, bool) { return Op{}, false }
	if hasFlag(args, "--help", 'h') || hasFlag(args, "--dry-run", 0) {
		return no()
	}
	switch sub {
	case "add", "stage":
		if hasFlag(args, "", 'n') {
			return no()
		}
		p := positional(args)
		if hasFlag(args, "--all", 'A') || hasFlag(args, "--update", 'u') {
			return op(AddBroad, p)
		}
		var broad []string
		for _, x := range p {
			if x == "." || x == ":/" || x == ".." || strings.HasSuffix(x, "/") || strings.ContainsAny(x, "*?[") {
				broad = append(broad, x)
			}
		}
		if len(broad) > 0 {
			return op(AddBroad, broad)
		}
		if len(p) > 0 {
			return op(AddNamed, p)
		}
		return no()
	case "commit":
		if hasFlag(args, "--all", 'a') {
			return op(CommitAll, nil)
		}
		return op(CommitStaged, positional(args, "-m", "-F", "-C", "-c", "--message", "--file", "--author", "--date"))
	case "stash":
		if len(args) > 0 {
			switch args[0] {
			case "list", "show", "drop", "clear", "create", "store":
				return no()
			}
		}
		return op(Tree, nil)
	case "reset":
		if hasFlag(args, "--hard", 0) || hasFlag(args, "--merge", 0) || hasFlag(args, "--keep", 0) {
			return op(Tree, nil)
		}
		return no()
	case "restore":
		if hasFlag(args, "--staged", 'S') && !hasFlag(args, "--worktree", 'W') {
			return no()
		}
		return op(Paths, positional(args, "-s", "--source"))
	case "checkout":
		for i, x := range args {
			if x == "--" {
				return op(Paths, args[i+1:])
			}
		}
		p := positional(args, "-b", "-B", "--orphan")
		if len(p) == 1 && (p[0] == "." || strings.HasSuffix(p[0], "/")) {
			return op(Paths, p)
		}
		if len(args) == 0 {
			return no()
		}
		return op(Tree, nil)
	case "switch", "pull", "merge", "rebase", "cherry-pick", "revert":
		return op(Tree, nil)
	case "clean":
		if hasFlag(args, "", 'n') || !hasFlag(args, "--force", 'f') {
			return no()
		}
		return op(Clean, positional(args, "-e", "--exclude"))
	case "rm":
		if hasFlag(args, "--cached", 0) {
			return no()
		}
		return op(Paths, positional(args))
	}
	return no()
}
