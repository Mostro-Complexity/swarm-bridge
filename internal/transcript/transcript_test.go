package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "zh")
	cases := map[string]string{
		"claude": `{"type":"user","message":{"role":"user","content":"问一"}}
{"type":"user","isMeta":true,"message":{"content":"隐藏甲"}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"隐藏乙"}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"答一"},{"type":"tool_use","name":"Bash"}]}}
{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"隐藏丙"}]}}
`,
		"codex": `{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"隐藏甲"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>隐藏乙"},{"type":"input_text","text":"问一"}]}}
{"type":"response_item","payload":{"type":"function_call_output","output":"隐藏丙"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"答一"}]}}
`,
		"antigravity": `{"source":"USER_EXPLICIT","type":"USER_INPUT","content":"<USER_REQUEST>\n问一\n</USER_REQUEST>\n<ADDITIONAL_METADATA>隐藏甲</ADDITIONAL_METADATA>"}
{"source":"MODEL","type":"GENERIC","content":"隐藏乙"}
{"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","content":"隐藏丙"}
{"source":"MODEL","type":"PLANNER_RESPONSE","content":"答一"}
`,
	}
	dirs := map[string]string{"claude": ".claude", "codex": ".codex", "antigravity": ".gemini"}
	for agent, body := range cases {
		dir := filepath.Join(t.TempDir(), dirs[agent])
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "s.jsonl")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Read(agent, p)
		if err != nil || !strings.Contains(got, "[用户] 问一") || !strings.Contains(got, "[agent] 答一") || strings.Contains(got, "隐藏") {
			t.Errorf("%s：%v\n%s", agent, err, got)
		}
		gotEn, err := ReadLang(agent, p, "en")
		if err != nil || !strings.Contains(gotEn, "[user] 问一") || !strings.Contains(gotEn, "[agent] 答一") || !strings.Contains(gotEn, "reference context") {
			t.Errorf("%s en：%v\n%s", agent, err, gotEn)
		}
		long := strings.Repeat(body, 2000)
		_ = os.WriteFile(p, []byte(long), 0o600)
		if got, err := Read(agent, p); err != nil || len([]rune(got)) > maxTotal+1000 {
			t.Errorf("%s 长记录应截短：%d %v", agent, len([]rune(got)), err)
		}
	}
	for _, p := range []string{"/etc/passwd", "/h/x.jsonl", "/h/.claude/../x.jsonl", "/h/.claude/credentials.json"} {
		if _, err := Read("claude", p); err == nil {
			t.Error("不该读", p)
		}
	}
}

func TestHostPath(t *testing.T) {
	for _, c := range [][4]string{
		{"/home/u/.claude/a.jsonl", "wsl:Ubuntu", "windows", `\\wsl.localhost\Ubuntu\home\u\.claude\a.jsonl`},
		{"/mnt/c/Users/u/.codex/a.jsonl", "wsl:Ubuntu", "windows", `C:\Users\u\.codex\a.jsonl`},
		{"C:/Users/u/a.jsonl", "windows", "windows", "C:/Users/u/a.jsonl"},
		{"/home/u/a.jsonl", "wsl:Ubuntu", "linux", "/home/u/a.jsonl"},
	} {
		if got := HostPath(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v -> %q", c, got)
		}
	}
}
