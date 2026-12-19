package install

import (
	"encoding/json"
	"strings"
	"testing"
)

// Claude 运行中会重写 .claude.json：缩进、键顺序都可能变，不能报“配置缺失”，也不该再写一遍。
func TestReformattedConfigIsNotAChange(t *testing.T) {
	e := env{home: t.TempDir(), bin: "/x/.swarm-bridge/bin/swarm-bridge"}
	c := e.mcpJSON("x.json", map[string]any{"type": "stdio", "command": e.bin, "args": []string{"mcp"}})
	old := []byte("{\n    \"a\": 1,\n    \"mcpServers\": {\n        \"swarm\": {\"type\": \"stdio\", \"command\": \"/x/.swarm-bridge/bin/swarm-bridge\", \"args\": [\"mcp\"]}\n    }\n}\n")
	got, err := c.edit(old)
	if err != nil || string(got) != string(old) {
		t.Fatalf("不应改动: %v\n%s", err, got)
	}
	got, err = c.edit([]byte(strings.Replace(string(old), "\"mcp\"]", "\"old\"]", 1)))
	if err != nil || !strings.Contains(string(got), "\"mcp\"") || strings.Contains(string(got), "\"old\"") {
		t.Fatalf("内容过期时要更新: %v\n%s", err, got)
	}
}

// Codex 会把超过 3 秒的 Interrupt 超时截短，并在设置页报问题。
func TestCodexInterruptTimeout(t *testing.T) {
	e := env{home: t.TempDir(), bin: "/x/.swarm-bridge/bin/swarm-bridge"}
	c := e.hooksJSON("hooks.json", codexEvents, nil, map[string]any{"type": "command", "command": e.bin + " hook codex", "timeout": 10}, nil)
	got, err := c.edit(nil)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Hooks map[string][]struct {
			Hooks []struct{ Timeout int }
		}
	}
	if err := json.Unmarshal(got, &f); err != nil {
		t.Fatal(err)
	}
	for _, ev := range codexEvents {
		want := 10
		if ev == "Interrupt" {
			want = 3
		}
		if n := f.Hooks[ev][0].Hooks[0].Timeout; n != want {
			t.Fatal(ev, n)
		}
	}
}
