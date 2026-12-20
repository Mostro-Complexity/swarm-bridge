package install

import (
	"strings"
	"testing"
)

func TestWinPathAddRemove(t *testing.T) {
	expand := func(s string) string { return strings.ReplaceAll(s, "%SB_TEST_ROOT%", `C:\Users\Someone`) }
	dir := `C:\Users\Someone\.swarm-bridge\bin`
	cases := []struct{ orig, added string }{
		{"", dir},
		{`C:\a`, `C:\a;` + dir},
		{`C:\a;`, `C:\a;` + dir},
		{`C:\a;;%SystemRoot%\x`, `C:\a;;%SystemRoot%\x;` + dir},
	}
	for _, c := range cases {
		got, changed := winPathAdd(c.orig, dir, expand)
		if !changed || got != c.added {
			t.Fatalf("add %q: got %q %v", c.orig, got, changed)
		}
		if again, changed := winPathAdd(got, dir, expand); changed || again != got {
			t.Fatalf("重复添加应无变化：%q", again)
		}
		back, changed := winPathRemove(got, dir, expand)
		if !changed || back != strings.TrimSuffix(c.orig, ";") {
			t.Fatalf("remove %q: got %q", got, back)
		}
	}
	// 大小写、末尾反斜杠、%VAR% 写法都算同一个目录。
	for _, same := range []string{`c:\users\someone\.SWARM-BRIDGE\bin\`, `%SB_TEST_ROOT%\.swarm-bridge\bin`, `"C:\Users\Someone\.swarm-bridge\bin"`} {
		list := `C:\a;` + same + `;C:\b`
		if _, changed := winPathAdd(list, dir, expand); changed {
			t.Fatalf("应识别为已存在：%q", same)
		}
		if got, changed := winPathRemove(list, dir, expand); !changed || got != `C:\a;C:\b` {
			t.Fatalf("应删掉 %q：%q", same, got)
		}
	}
	if got, changed := winPathRemove(`C:\a;C:\b`, dir, expand); changed || got != `C:\a;C:\b` {
		t.Fatal("没有我们的条目时不应改动", got)
	}
}

func TestNoPathEnv(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "yes": true, "true": true} {
		t.Setenv(noPathEnv, v)
		if noPathFromEnv() != want {
			t.Fatalf("%q", v)
		}
	}
}
