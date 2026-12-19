package install

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// 装两次等于装一次；卸载后和原来语义完全一致；别人的 hook 位置不变。
func TestHooksRoundTrip(t *testing.T) {
	orig := `{"z":1,"big":12345678901234567890,"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"C:/u/.orca/codex-hook.cmd","timeout":10}]}],"Stop":[{"hooks":[{"type":"command","command":"x <y> & z"}]}]},"env":{"A":"\u4e2d"}}`
	e := env{bin: "/h/.swarm-bridge/bin/swarm-bridge"}
	hook := map[string]any{"type": "command", "command": e.command("codex")}
	add := e.hooksJSON("p", codexEvents, map[string]string{"PreToolUse": "Bash"}, hook, nil)
	once, err := add.edit([]byte(orig))
	if err != nil {
		t.Fatal(err)
	}
	twice, err := add.edit(once)
	if err != nil || string(once) != string(twice) {
		t.Fatal("重复安装应无变化", err)
	}
	for _, s := range []string{"12345678901234567890", "x <y> & z", `\u4e2d`} {
		if !strings.Contains(string(once), s) {
			t.Error("原内容被改写：", s)
		}
	}
	var m struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal(once, &m); err != nil {
		t.Fatal(err)
	}
	pre := m.Hooks["PreToolUse"]
	if len(pre) != 2 || !strings.Contains(pre[0].Hooks[0].Command, "orca") {
		t.Fatal("我们的条目应追加在后面", pre)
	}
	e.remove = true
	out, err := e.hooksJSON("p", codexEvents, nil, nil, nil).edit(once)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	_ = json.Unmarshal([]byte(orig), &a)
	_ = json.Unmarshal(out, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("卸载后内容变了：%s", out)
	}
}

func TestTOML(t *testing.T) {
	for _, orig := range []string{"", "model = 'x'\n", "model = 'x'\n\n[mcp_servers.other]\ncommand = 'a'\n\n[tui]\nk = 1\n"} {
		once, conflict := editTOML(orig, "/h/swarm-bridge")
		if conflict || !strings.Contains(once, "[mcp_servers.swarm]") {
			t.Fatal("没写进去", once)
		}
		if twice, _ := editTOML(once, "/h/swarm-bridge"); twice != once {
			t.Fatalf("重复安装应无变化：%q %q", once, twice)
		}
		if back, _ := editTOML(once, ""); back != orig {
			t.Fatalf("卸载后应复原：%q != %q", back, orig)
		}
	}
	other := "[mcp_servers.swarm]\ncommand = 'mine'\n"
	if out, conflict := editTOML(other, "/h/swarm-bridge"); !conflict || out != other {
		t.Fatal("别人的同名服务器不能动")
	}
}

func TestEmptyHooksKeyKept(t *testing.T) {
	orig := []byte("{\n  \"hooks\": {}\n}\n")
	e := env{bin: "/h/swarm-bridge"}
	once, err := e.hooksJSON("/h/.codex/hooks.json", codexEvents, nil, map[string]any{"type": "command", "command": e.command("codex")}, nil).edit(orig)
	if err != nil {
		t.Fatal(err)
	}
	e.remove = true
	out, err := e.hooksJSON("/h/.codex/hooks.json", codexEvents, nil, nil, nil).edit(once)
	if err != nil || string(out) != string(orig) {
		t.Fatalf("应原样复原：%q %v", out, err)
	}
}

// Claude 的 Stop 上多挂一条后台监听；卸载要一起清掉。
func TestClaudeWakeHook(t *testing.T) {
	e := env{bin: "/h/swarm-bridge", home: t.TempDir()}
	out, err := e.targets()[0].changes[0].edit(nil)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Args        []string
				AsyncRewake bool
			}
		}
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	stop := m.Hooks["Stop"]
	if len(stop) != 1 || len(stop[0].Hooks) != 2 || !stop[0].Hooks[1].AsyncRewake || stop[0].Hooks[1].Args[0] != "listen" || stop[0].Hooks[0].AsyncRewake {
		t.Fatalf("Stop 上的 hook 不对：%s", out)
	}
	if again, err := e.targets()[0].changes[0].edit(out); err != nil || string(again) != string(out) {
		t.Fatal("重复安装应无变化", err)
	}
	e.remove = true
	if back, err := e.targets()[0].changes[0].edit(out); err != nil || strings.Contains(string(back), "swarm-bridge") {
		t.Fatalf("没有卸干净：%s %v", back, err)
	}
}
