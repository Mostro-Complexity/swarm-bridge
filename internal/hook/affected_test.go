package hook

import (
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/gitop"
	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// 在真实仓库里核对每种命令会动到别人的哪些文件。
func TestAffected(t *testing.T) {
	dir := paths.Resolve(t.TempDir())
	run := func(a ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(a, string(out))
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(dir+"/"+p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Mkdir(dir+"/src", 0o700)
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}} {
		run(a...)
	}
	write("tracked.txt", "1")
	write("src/staged.txt", "1")
	write("clean.txt", "1")
	run("add", ".")
	run("commit", "-qm", "init")
	write("tracked.txt", "2")
	write("src/staged.txt", "2")
	run("add", "src/staged.txt")
	write("src/new.txt", "n")

	var cand []proto.File
	for _, p := range []string{"tracked.txt", "src/staged.txt", "src/new.txt", "clean.txt"} {
		cand = append(cand, proto.File{Key: p, Rel: p})
	}
	join := (&runner{ctx: paths.Ctx{Env: "linux"}}).join
	cases := map[string]string{
		"git add -A":                  "src/new.txt src/staged.txt tracked.txt",
		"git add src":                 "src/new.txt src/staged.txt",
		"git add tracked.txt":         "",
		"git add src/new.txt":         "",
		"cd src && git add .":         "src/new.txt src/staged.txt",
		"git commit -m x":             "src/staged.txt",
		"git commit -am x":            "src/staged.txt tracked.txt",
		"git commit tracked.txt -m x": "tracked.txt",
		"git checkout -- tracked.txt": "tracked.txt",
		"git restore src":             "src/new.txt src/staged.txt",
		"git clean -fd":               "src/new.txt",
		"git stash":                   "src/new.txt src/staged.txt tracked.txt",
	}
	for cmd, want := range cases {
		var got []string
		for _, op := range gitop.Find(cmd, dir, join) {
			for i, p := range op.Paths {
				if !magic(p) {
					op.Paths[i] = join(op.Dir, p)
				}
			}
			keys, clean, err := Affected(context.Background(), op, dir, op.Dir, cand)
			if err != nil {
				t.Fatal(cmd, err)
			}
			if strings.Join(clean, " ") != "clean.txt" {
				t.Errorf("%s: 干净文件 %v", cmd, clean)
			}
			got = append(got, keys...)
		}
		sort.Strings(got)
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%s: got %q want %q", cmd, g, want)
		}
	}
}
