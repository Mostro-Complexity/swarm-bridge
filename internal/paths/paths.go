// Package paths 把同一个文件在 Windows、WSL、Linux 下的不同写法归成一个 key。
package paths

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type Ctx struct {
	Env        string // windows | linux | wsl:<发行版>
	DriveMount string // WSL 挂载 Windows 盘的根目录
}

var (
	uncWSL = regexp.MustCompile(`(?i)^//(?:wsl\.localhost|wsl\$)/([^/]+)(/.*)?$`)
	drive  = regexp.MustCompile(`^[A-Za-z]:(/.*)?$`)
	gbash  = regexp.MustCompile(`^(?:/mnt|/cygdrive)?/([A-Za-z])(/.*)?$`)
)

func (c Ctx) distro() string { return strings.TrimPrefix(c.Env, "wsl:") }
func (c Ctx) isWSL() bool    { return strings.HasPrefix(c.Env, "wsl:") }

func (c Ctx) slash(p string) string {
	p = strings.TrimSpace(p)
	if c.Env == "windows" || strings.HasPrefix(p, `\\`) || (len(p) > 2 && p[1] == ':' && p[2] == '\\') {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	return p
}

func clean(p string) string {
	if strings.HasPrefix(p, "//") {
		return "/" + path.Clean(p[1:])
	}
	if drive.MatchString(p) {
		rest := path.Clean("/" + p[2:])
		return p[:2] + rest
	}
	return path.Clean(p)
}

// Abs 返回斜杠形式的绝对路径，相对路径按 cwd 展开。
func (c Ctx) Abs(p, cwd string) string {
	p = c.slash(p)
	if p == "" {
		return ""
	}
	// Windows 上的命令常用 Git Bash 写法 /c/Users/…，系统本身打不开。
	if m := gbash.FindStringSubmatch(p); m != nil && c.Env == "windows" {
		p = m[1] + ":/" + strings.TrimPrefix(m[2], "/")
	}
	if !strings.HasPrefix(p, "/") && !(len(p) >= 2 && p[1] == ':') {
		p = strings.TrimRight(c.slash(cwd), "/") + "/" + p
	}
	return clean(p)
}

// Key 返回跨环境唯一的归一路径。
func (c Ctx) Key(abs string) string {
	a := c.slash(abs)
	if a == "" {
		return ""
	}
	a = clean(a)
	if m := uncWSL.FindStringSubmatch(a); m != nil {
		rest := m[2]
		if rest == "" {
			rest = "/"
		}
		if k, ok := c.mounted(rest, "/mnt/"); ok {
			return k
		}
		return "wsl:" + strings.ToLower(m[1]) + ":" + rest
	}
	if drive.MatchString(a) || strings.HasPrefix(a, "//") {
		return strings.ToLower(a)
	}
	if c.isWSL() {
		if k, ok := c.mounted(a, c.DriveMount); ok {
			return k
		}
		return "wsl:" + strings.ToLower(c.distro()) + ":" + a
	}
	if c.Env == "windows" {
		if m := gbash.FindStringSubmatch(a); m != nil {
			rest := m[2]
			if rest == "" {
				rest = "/"
			}
			return strings.ToLower(m[1] + ":" + rest)
		}
	}
	return a
}

func (c Ctx) mounted(p, root string) (string, bool) {
	if root == "" {
		root = "/mnt/"
	}
	root = strings.TrimRight(root, "/") + "/"
	if !strings.HasPrefix(p, root) {
		return "", false
	}
	rest := p[len(root):]
	if len(rest) == 0 || (len(rest) > 1 && rest[1] != '/') {
		return "", false
	}
	tail := rest[1:]
	if tail == "" {
		tail = "/"
	}
	return strings.ToLower(rest[:1] + ":" + tail), true
}

// Local 把 key 换成本进程能访问的路径；别的发行版里的文件访问不到时返回 false。
func (c Ctx) Local(key string) (string, bool) {
	if strings.HasPrefix(key, "wsl:") {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) == 3 && c.isWSL() && strings.EqualFold(parts[1], c.distro()) {
			return parts[2], true
		}
		return "", false
	}
	if len(key) > 2 && key[1] == ':' {
		if c.Env == "windows" {
			return key, true
		}
		if c.isWSL() {
			return strings.TrimRight(c.DriveMount, "/") + "/" + key[:1] + key[2:], true
		}
		return "", false
	}
	if c.Env == "windows" {
		return "", false
	}
	return key, true
}

// Native 报告 abs 是不是本进程操作系统能直接打开的路径。
func Native(abs string) bool {
	if runtime.GOOS == "windows" {
		return drive.MatchString(abs) || strings.HasPrefix(abs, "//")
	}
	return strings.HasPrefix(abs, "/") && !strings.HasPrefix(abs, "//")
}

// Resolve 解开已存在部分里的符号链接，新文件保留剩下的部分。
func Resolve(abs string) string {
	if !Native(abs) {
		return abs
	}
	head, tail := abs, ""
	for {
		if r, err := filepath.EvalSymlinks(head); err == nil {
			return clean(filepath.ToSlash(r) + tail)
		}
		parent := path.Dir(head)
		if parent == head || parent == "." {
			return abs
		}
		tail = "/" + path.Base(head) + tail
		head = parent
	}
}

type Repo struct {
	Root, GitDir, CommonDir, Branch string
}

// FindRepo 只读 .git 里的文件来定位仓库，不启动 git。
func FindRepo(dir string) (Repo, bool) {
	if !Native(dir) {
		return Repo{}, false
	}
	for {
		dot := path.Join(dir, ".git")
		if strings.HasPrefix(dir, "//") {
			dot = dir + "/.git"
		}
		if st, err := os.Stat(dot); err == nil {
			r := Repo{Root: dir, GitDir: dot, CommonDir: dot}
			if !st.IsDir() {
				b, err := os.ReadFile(dot)
				if err != nil {
					return Repo{}, false
				}
				g := filepath.ToSlash(strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:")))
				if !strings.HasPrefix(g, "/") && !(len(g) > 1 && g[1] == ':') {
					g = path.Join(dir, g)
				}
				r.GitDir, r.CommonDir = g, g
				if c, err := os.ReadFile(path.Join(g, "commondir")); err == nil {
					cd := filepath.ToSlash(strings.TrimSpace(string(c)))
					if !strings.HasPrefix(cd, "/") && !(len(cd) > 1 && cd[1] == ':') {
						cd = path.Join(g, cd)
					}
					r.CommonDir = cd
				}
			}
			if h, err := os.ReadFile(path.Join(r.GitDir, "HEAD")); err == nil {
				s := strings.TrimSpace(string(h))
				if b, ok := strings.CutPrefix(s, "ref: refs/heads/"); ok {
					r.Branch = b
				} else if len(s) >= 8 {
					r.Branch = s[:8]
				}
			}
			return r, true
		}
		parent := path.Dir(dir)
		if parent == dir || parent == "." {
			return Repo{}, false
		}
		dir = parent
	}
}
