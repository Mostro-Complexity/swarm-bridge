package paths

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeyAcrossEnvs(t *testing.T) {
	win := Ctx{Env: "windows"}
	wsl := Ctx{Env: "wsl:Ubuntu-24.04", DriveMount: "/mnt/"}
	same := func(name string, a, b string) {
		t.Helper()
		if a != b {
			t.Errorf("%s: %q != %q", name, a, b)
		}
	}
	key := func(c Ctx, p, cwd string) string { return c.Key(c.Abs(p, cwd)) }
	same("drive", key(win, `C:\Users\Dev\a.ts`, ""), key(wsl, "/mnt/c/Users/Dev/a.ts", ""))
	same("drive case", key(win, `c:\users\dev\A.ts`, ""), key(win, `C:/Users/Dev/a.ts`, ""))
	same("unc", key(win, `\\wsl.localhost\Ubuntu-24.04\home\d\a.ts`, ""), key(wsl, "/home/d/a.ts", ""))
	same("unc dollar", key(win, `\\wsl$\ubuntu-24.04\home\d\a.ts`, ""), key(wsl, "a.ts", "/home/d"))
	same("unc mnt", key(win, `\\wsl.localhost\Ubuntu-24.04\mnt\c\x`, ""), key(win, `C:\x`, ""))
	same("relative", key(win, `sub\a.ts`, `C:\p`), key(wsl, "../p/sub/a.ts", "/mnt/c/p"))
	if key(wsl, "/home/d/A.ts", "") == key(wsl, "/home/d/a.ts", "") {
		t.Error("WSL 路径应区分大小写")
	}
	if p, ok := wsl.Local(key(win, `C:\x\y`, "")); !ok || p != "/mnt/c/x/y" {
		t.Errorf("Local: %q %v", p, ok)
	}
}

func TestMSYSPathsOnWindows(t *testing.T) {
	win := Ctx{Env: "windows"}
	for _, p := range []string{"/c/Users/Dev/repo", "/mnt/c/Users/Dev/repo", "/cygdrive/c/Users/Dev/repo"} {
		if got := win.Abs(p, `D:\x`); got != "c:/Users/Dev/repo" {
			t.Errorf("%s -> %s", p, got)
		}
	}
	if got := win.Abs("/c", ""); got != "c:/" {
		t.Error(got)
	}
	linux := Ctx{Env: "linux"}
	if got := linux.Abs("/c/x", ""); got != "/c/x" {
		t.Error("Linux 上不能改写", got)
	}
}

func TestLocate(t *testing.T) {
	win := Ctx{Env: "windows"}
	wsl := Ctx{Env: "wsl:Ubuntu-24.04", DriveMount: "/mnt/"}
	lin := Ctx{Env: "linux"}
	for _, tc := range []struct {
		name           string
		c              Ctx
		in, cwd        string
		env, path, key string
	}{
		// 在 WSL 里给出 Windows 路径：以前会被当成相对路径拼到当前目录后面。
		{"WSL 里的 Windows 反斜杠路径", wsl, `C:\Projects\Demo2024-3`, "/home/u/work", "windows", "C:/Projects/Demo2024-3", "c:/projects/demo2024-3"},
		{"WSL 里的 Windows 斜杠路径", wsl, "C:/Projects/Demo2024-3/", "/home/u/work", "windows", "C:/Projects/Demo2024-3", "c:/projects/demo2024-3"},
		{"WSL 里的小写盘符和 ..", wsl, `d:\x\..\y`, "/", "windows", "D:/y", "d:/y"},
		{"WSL 里的 /mnt/c 路径仍属于 WSL", wsl, "/mnt/c/Projects/Demo2024-3", "/", "wsl:Ubuntu-24.04", "/mnt/c/Projects/Demo2024-3", "c:/projects/demo2024-3"},
		{"WSL 里的相对路径", wsl, "sub", "/home/u/work", "wsl:Ubuntu-24.04", "/home/u/work/sub", "wsl:ubuntu-24.04:/home/u/work/sub"},
		{"WSL 里的 UNC 指回自己的发行版", wsl, `\\wsl.localhost\ubuntu-24.04\home\u\p`, "/", "wsl:Ubuntu-24.04", "/home/u/p", "wsl:ubuntu-24.04:/home/u/p"},
		// Windows 一侧
		{"Windows 里的盘符路径", win, `c:\Projects\x`, `C:\Users\u`, "windows", "C:/Projects/x", "c:/projects/x"},
		{"Windows 里的相对路径", win, `sub\x`, `C:\Users\u`, "windows", "C:/Users/u/sub/x", "c:/users/u/sub/x"},
		{"Windows 里的 Git Bash 写法", win, "/c/Projects/x", `C:\Users\u`, "windows", "C:/Projects/x", "c:/projects/x"},
		{"Windows 里的 /mnt/c 写法", win, "/mnt/c/Projects/x", `C:\Users\u`, "windows", "C:/Projects/x", "c:/projects/x"},
		{"Windows 里指向 WSL 的 UNC", win, `\\wsl.localhost\Ubuntu\home\u\p`, `C:\`, "wsl:Ubuntu", "/home/u/p", "wsl:ubuntu:/home/u/p"},
		{"Windows 里指向 WSL 的 UNC（$ 写法）", win, `\\wsl$\Ubuntu\home\u\p`, `C:\`, "wsl:Ubuntu", "/home/u/p", "wsl:ubuntu:/home/u/p"},
		{"Windows 里指向 WSL 根目录的 UNC", win, `\\wsl.localhost\Ubuntu`, `C:\`, "wsl:Ubuntu", "/", "wsl:ubuntu:/"},
		{"WSL 的 UNC 里的 mnt 其实是 Windows 的盘", win, `\\wsl.localhost\Ubuntu\mnt\c\x`, `C:\`, "windows", "C:/x", "c:/x"},
		{"Windows 的网络共享", win, `\\srv\share\x`, `C:\`, "windows", "//srv/share/x", "//srv/share/x"},
		// 没有 Windows 的机器上也能认出 Windows 路径，以便明确地说“到不了”。
		{"Linux 里的 Windows 路径", lin, `C:\x`, "/home/u", "windows", "C:/x", "c:/x"},
		{"Linux 里的普通路径", lin, "/srv/app", "/", "linux", "/srv/app", "/srv/app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.c.Locate(tc.in, tc.cwd)
			if got.Env != tc.env || got.Path != tc.path || got.Key != tc.key {
				t.Errorf("Locate(%q) = {Env:%q Path:%q Key:%q}，期望 {%q %q %q}", tc.in, got.Env, got.Path, got.Key, tc.env, tc.path, tc.key)
			}
		})
	}
	if d := wsl.Locate("", "/x"); d != (Dir{}) {
		t.Errorf("空路径应返回空值：%+v", d)
	}
	// 同一个目录从两边写出来，key 必须一样，设置才对得上。
	a := wsl.Locate(`C:\Projects\Demo2024-3`, "/").Key
	b := win.Locate(`c:/projects/demo2024-3`, `C:\`).Key
	c := wsl.Locate("/mnt/c/Projects/Demo2024-3", "/").Key
	if a != b || a != c {
		t.Errorf("同一目录的 key 不一致：%q %q %q", a, b, c)
	}
}

// 还没建好的路径，解析结果也要和建好以后一样：放行和占用都记在它名下。
func TestResolveMissingPath(t *testing.T) {
	root := "/"
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(t.TempDir()) + "/"
	}
	for _, p := range []string{root, root + "swarm-no-such-dir", root + "swarm-no-such-dir/sub/new.go"} {
		if got := Resolve(p); !strings.EqualFold(got, p) {
			t.Errorf("Resolve(%q) = %q", p, got)
		}
	}
}
