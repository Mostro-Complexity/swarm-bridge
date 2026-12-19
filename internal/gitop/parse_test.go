package gitop

import (
	"path"
	"strings"
	"testing"
)

func kinds(cmd string) string {
	var k []string
	for _, o := range Find(cmd, "/r", func(d, p string) string {
		if path.IsAbs(p) {
			return p
		}
		return path.Join(d, p)
	}) {
		k = append(k, o.Kind)
	}
	return strings.Join(k, ",")
}

func TestFind(t *testing.T) {
	cases := map[string]string{
		"git add -A":                    "add",
		`git commit -m"fix the thing"`:  "commit",
		"git commit -h":                 "",
		"git add .":                     "add",
		"git add src/ x.go":             "add",
		"git add a.go b.go":             "add-path",
		"git commit -am 'fix'":          "commit-a",
		`git commit -m "add all"`:       "commit",
		"git stash":                     "tree",
		"git stash push -u":             "tree",
		"git stash list":                "",
		"git reset --hard HEAD~1":       "tree",
		"git reset HEAD a.go":           "",
		"git restore a.go":              "paths",
		"git restore --staged a.go":     "",
		"git checkout -- a.go":          "paths",
		"git checkout .":                "paths",
		"git checkout -b feature":       "tree",
		"git switch main":               "tree",
		"git pull --rebase":             "tree",
		"git clean -fd":                 "clean",
		"git clean -n":                  "",
		"git status && git diff":        "",
		"echo git stash":                "",
		`echo "git reset --hard"`:       "",
		"cd sub && git add -A; ls":      "add",
		"FOO=1 /usr/bin/git -C x stash": "tree",
		`bash -lc "git add -A"`:         "add",
		"git log 2>&1 | head":           "",
		"git commit -m \"$(cat <<'EOF'\nfix \"git reset --hard\"\ngit stash\nEOF\n)\"": "commit",
	}
	for cmd, want := range cases {
		if got := kinds(cmd); got != want {
			t.Errorf("%q: got %q want %q", cmd, got, want)
		}
	}
}
