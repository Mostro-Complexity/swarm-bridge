//go:build !windows

package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditRC(t *testing.T) {
	block := rcBlock("/h", "/h/.local/bin")
	for orig, back := range map[string]string{"": "", "a\n": "a\n", "a\n\n": "a\n\n", "a": "a\n", "x\r\ny\r\n": "x\r\ny\r\n"} {
		once, err := editRC(orig, block)
		if err != nil || strings.Count(once, rcBegin) != 1 || !strings.HasPrefix(once, orig) {
			t.Fatalf("插入 %q：%q %v", orig, once, err)
		}
		if twice, _ := editRC(once, block); twice != once {
			t.Fatalf("重复插入应无变化：%q", twice)
		}
		if got, _ := editRC(once, ""); got != back {
			t.Fatalf("删除后应复原：%q != %q", got, back)
		}
	}
	// 用户把这段挪到中间后，替换和删除都在原位进行，前后内容不变。
	mid := "a\n" + rcBlock("/h", "/old") + "b\n"
	if got, _ := editRC(mid, block); got != "a\n"+block+"b\n" {
		t.Fatalf("应原位替换：%q", got)
	}
	if got, _ := editRC(mid, ""); got != "a\nb\n" {
		t.Fatalf("应原位删除：%q", got)
	}
	if _, err := editRC("a\n"+rcBegin+"\nexport X=1\n", block); err == nil {
		t.Fatal("只有开始标记时不应改动")
	}
	if strings.Contains(block, "/h/") || !strings.Contains(block, `"$HOME/.local/bin:$PATH"`) {
		t.Fatalf("HOME 下的目录应写成 $HOME/...：%q", block)
	}
}

// pathHome 准备一个临时 HOME 和装好的程序，返回 env。
func pathHome(t *testing.T, shell string) (env, string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(filepath.Join(state, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SWARM_BRIDGE_HOME", state)
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", "/usr/bin:/bin")
	if err := os.WriteFile(binPath(), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return env{home: home, bin: binPath()}, home
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetupPathBash(t *testing.T) {
	e, home := pathHome(t, "/bin/bash")
	zshrc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(zshrc, []byte("# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, bad := setupPath(e, true, "s", &out); bad || exists(filepath.Join(home, ".local")) || exists(filepath.Join(home, ".bashrc")) || read(t, zshrc) != "# mine\n" {
		t.Fatalf("dry-run 不应改任何东西：%s", out.String())
	}
	hint, bad := setupPath(e, false, "s", &out)
	link := filepath.Join(home, ".local", "bin", "swarm-bridge")
	if dst, err := os.Readlink(link); bad || err != nil || dst != binPath() {
		t.Fatalf("软链接不对：%q %v %s", dst, err, out.String())
	}
	bashrc := read(t, filepath.Join(home, ".bashrc"))
	if strings.Count(bashrc, rcBegin) != 1 || !strings.Contains(bashrc, `"$HOME/.local/bin:$PATH"`) || strings.Contains(bashrc, home) {
		t.Fatalf(".bashrc 不对：%q", bashrc)
	}
	if z := read(t, zshrc); !strings.HasPrefix(z, "# mine\n") || strings.Count(z, rcBegin) != 1 {
		t.Fatalf("已有的 .zshrc 也应写入：%q", z)
	}
	if !strings.Contains(hint, "source ~/.bashrc") {
		t.Fatal(hint)
	}
	if exists(filepath.Join(home, ".profile")) {
		t.Fatal("有 bashrc 时不应写 .profile")
	}
	out.Reset()
	if _, bad := setupPath(e, false, "s2", &out); bad || read(t, filepath.Join(home, ".bashrc")) != bashrc || strings.Contains(out.String(), "updated") || strings.Contains(out.String(), "created") {
		t.Fatalf("重复安装应无变化：%s", out.String())
	}
	if exists(filepath.Join(os.Getenv("SWARM_BRIDGE_HOME"), "backups", "s2")) {
		t.Fatal("重复安装不应产生备份")
	}
	out.Reset()
	if removePath(e, true, "s3", &out) || !exists(link) {
		t.Fatalf("卸载 dry-run 不应改动：%s", out.String())
	}
	if removePath(e, false, "s3", &out) {
		t.Fatal(out.String())
	}
	if _, err := os.Lstat(link); err == nil {
		t.Fatal("软链接应删除")
	}
	if b := read(t, filepath.Join(home, ".bashrc")); b != "" {
		t.Fatalf("应删掉标记段：%q", b)
	}
	if z := read(t, zshrc); z != "# mine\n" {
		t.Fatalf(".zshrc 应复原：%q", z)
	}
}

func TestSetupPathForeignLink(t *testing.T) {
	e, home := pathHome(t, "/bin/zsh")
	link := filepath.Join(home, ".local", "bin", "swarm-bridge")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/somewhere/else", link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, bad := setupPath(e, false, "s", &out); bad || !strings.Contains(out.String(), "not ours") {
		t.Fatal(out.String())
	}
	if dst, _ := os.Readlink(link); dst != "/somewhere/else" {
		t.Fatal("别人的软链接不能动")
	}
	z := read(t, filepath.Join(home, ".zshrc"))
	if !strings.Contains(z, filepath.Dir(binPath())+":$PATH") {
		t.Fatalf("应改为把程序目录加进 PATH：%q", z)
	}
	if removePath(e, false, "s2", &out) {
		t.Fatal(out.String())
	}
	if dst, _ := os.Readlink(link); dst != "/somewhere/else" || read(t, filepath.Join(home, ".zshrc")) != "" {
		t.Fatal("卸载只删我们的东西")
	}
}

func TestSetupPathAlreadyOnPATH(t *testing.T) {
	e, home := pathHome(t, "/bin/bash")
	t.Setenv("PATH", filepath.Join(home, ".local", "bin")+":/usr/bin")
	var out bytes.Buffer
	hint, bad := setupPath(e, false, "s", &out)
	if bad || hint != readyHint() || exists(filepath.Join(home, ".bashrc")) {
		t.Fatalf("已在 PATH 里时不需要改启动文件：%q %s", hint, out.String())
	}
}

func TestSetupPathFishAndProfile(t *testing.T) {
	e, home := pathHome(t, "/usr/bin/fish")
	var out bytes.Buffer
	if _, bad := setupPath(e, false, "s", &out); bad {
		t.Fatal(out.String())
	}
	f := read(t, fishFile(home))
	if !strings.Contains(f, `fish_add_path -g "$HOME/.local/bin"`) || exists(filepath.Join(home, ".profile")) || exists(filepath.Join(home, ".bashrc")) {
		t.Fatalf("fish 用户只写 conf.d：%q", f)
	}
	if removePath(e, false, "s2", &out) || exists(fishFile(home)) {
		t.Fatal("fish 文件应删除", out.String())
	}

	e, home = pathHome(t, "")
	if _, bad := setupPath(e, false, "s", &out); bad || strings.Count(read(t, filepath.Join(home, ".profile")), rcBegin) != 1 {
		t.Fatal("没有可用的 rc 时写 .profile", out.String())
	}
	if removePath(e, false, "s2", &out) || read(t, filepath.Join(home, ".profile")) != "" {
		t.Fatal("卸载应清掉 .profile 里的标记段")
	}
}
