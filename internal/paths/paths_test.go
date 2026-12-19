package paths

import "testing"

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
