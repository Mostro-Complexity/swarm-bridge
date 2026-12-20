package mcp

import (
	"regexp"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// 提示文字里让 agent 填的参数名，必须是工具真的有的（中英文都检查）。
func TestHintsUseRealParameterNames(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("SWARM_BRIDGE_LANG", lang)
			s := hub.NewState()
			s.SetLang(lang)
			for _, a := range []string{"claude", "codex"} {
				s.Apply(&proto.Event{Agent: a, Session: a, Kind: proto.Stop, Env: "linux", Cwd: "/p", CwdKey: "/p"})
			}
			from, to := s.Sessions["claude:claude"].Code, s.Sessions["codex:codex"].Code
			sent := s.Send(from, to, "x", true)
			got := s.Apply(&proto.Event{Agent: "codex", Session: "codex", Kind: proto.Prompt, Env: "linux", CanNote: true, CanInbox: true})
			text := sent
			for _, n := range got.Notes {
				text += "\n" + n
			}
			params := map[string]map[string]any{}
			for _, tool := range toolsFor(lang) {
				params[tool["name"].(string)] = tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
			}
			calls := regexp.MustCompile(`(swarm_\w+)[，,]\s*((?:\w+="[^"]*"(?:[，,]\s*)?)+)`).FindAllStringSubmatch(text, -1)
			if len(calls) < 2 {
				t.Fatalf("[%s] 没找到调用提示：%s", lang, text)
			}
			for _, c := range calls {
				for _, p := range regexp.MustCompile(`(\w+)="`).FindAllStringSubmatch(c[2], -1) {
					if params[c[1]][p[1]] == nil {
						t.Errorf("[%s] %s 没有参数 %s", lang, c[1], p[1])
					}
				}
			}
		})
	}
}
