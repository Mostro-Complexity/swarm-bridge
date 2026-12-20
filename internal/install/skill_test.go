package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillPaths(home string) []string {
	return []string{
		filepath.Join(home, ".claude", "skills", "swarm-bridge", "SKILL.md"),
		filepath.Join(home, ".codex", "skills", "swarm-bridge", "SKILL.md"),
		filepath.Join(home, ".gemini", "config", "skills", "swarm-bridge", "SKILL.md"),
	}
}

// skillTargets 只保留 skill 这一项，免得测试去写别的配置。
func skillTargets(e env) []target {
	var out []target
	for _, t := range e.targets() {
		for _, c := range t.changes {
			if strings.HasSuffix(c.path, filepath.Join(skillName, "SKILL.md")) {
				out = append(out, target{name: t.name, detected: true, changes: []change{c}})
			}
		}
	}
	return out
}

func TestSkillContent(t *testing.T) {
	s := string(skillMD)
	if !strings.HasPrefix(s, "---\nname: swarm-bridge\ndescription: ") || !strings.Contains(s, skillMarker) {
		t.Fatal("SKILL.md 的开头不对")
	}
	for _, tool := range []string{"swarm_status", "swarm_goal", "swarm_wait", "swarm_override", "swarm_send", "swarm_reply", "swarm_read", "swarm_spawn", "allow-spawn"} {
		if !strings.Contains(s, tool) {
			t.Error("SKILL.md 缺少", tool)
		}
	}
}

func TestSkillInstallUninstall(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_HOME", t.TempDir())
	home := t.TempDir()
	e := env{home: home, codexHome: filepath.Join(home, ".codex"), bin: "/h/swarm-bridge"}
	ts := skillTargets(e)
	if len(ts) != 3 {
		t.Fatalf("应有 3 个 skill 目标，得到 %d", len(ts))
	}
	// 别的 skill 不能动
	other := filepath.Join(home, ".claude", "skills", "other", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(e env, dry bool) string {
		var out bytes.Buffer
		for _, tg := range skillTargets(e) {
			if apply(tg, dry, "s", &out) {
				t.Fatal("apply 失败：", out.String())
			}
		}
		return out.String()
	}
	run(e, true)
	for _, p := range skillPaths(home) {
		if exists(p) {
			t.Fatal("dry-run 不该写文件", p)
		}
	}
	run(e, false)
	for _, p := range skillPaths(home) {
		if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, skillMD) {
			t.Fatal("没装上", p, err)
		}
	}
	if out := run(e, false); strings.Count(out, "unchanged")+strings.Count(out, "无需改动") != 3 {
		t.Fatal("重复安装应无变化：", out)
	}
	// 升级：旧版本的受管文件被覆盖
	p0 := skillPaths(home)[0]
	if err := os.WriteFile(p0, []byte("---\nname: swarm-bridge\n---\n"+skillMarker+"\nold\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(e, false)
	if b, _ := os.ReadFile(p0); !bytes.Equal(b, skillMD) {
		t.Fatal("升级时应覆盖旧内容")
	}
	e.remove = true
	run(e, false)
	for _, p := range skillPaths(home) {
		if exists(filepath.Dir(p)) {
			t.Fatal("卸载后应删掉目录", filepath.Dir(p))
		}
	}
	if exists(filepath.Join(home, ".codex", "skills")) || exists(filepath.Join(home, ".gemini", "config", "skills")) {
		t.Fatal("我们建的空 skills 目录应删掉")
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "x" {
		t.Fatal("别的 skill 被动了")
	}
}

func TestSkillForeignFileKept(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_HOME", t.TempDir())
	home := t.TempDir()
	e := env{home: home, codexHome: filepath.Join(home, ".codex"), bin: "/h/swarm-bridge"}
	p := skillPaths(home)[1]
	mine := []byte("---\nname: swarm-bridge\n---\nmy own notes\n")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, remove := range []bool{false, true} {
		e.remove = remove
		var out bytes.Buffer
		for _, tg := range skillTargets(e) {
			if tg.name == "codex" && apply(tg, false, "s", &out) {
				t.Fatal(out.String())
			}
		}
		if b, _ := os.ReadFile(p); !bytes.Equal(b, mine) {
			t.Fatal("别人写的 SKILL.md 不能动", remove)
		}
		if !remove && !strings.Contains(out.String(), p) {
			t.Fatal("应提示没有改动", out.String())
		}
	}
}
