package mcp

import (
	"regexp"
	"slices"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/spawn"
)

// 后台会话里没人能批准工具调用。只查看、只传话的工具要标清楚（Codex 看标注，Claude 看启动时的放行名单），
// 两边必须一致；会新开会话或强行放行冲突的，仍然要先经过用户。
func TestOnlyTalkingToolsSkipApproval(t *testing.T) {
	var free []string
	for _, tool := range toolsFor("en") {
		a, _ := tool["annotations"].(map[string]any)
		if a["readOnlyHint"] == true || (a["destructiveHint"] == false && a["openWorldHint"] == false) {
			free = append(free, tool["name"].(string))
		}
	}
	want := slices.Clone(spawn.TalkTools)
	slices.Sort(free)
	slices.Sort(want)
	if !slices.Equal(free, want) {
		t.Errorf("tools that skip approval: %v, but new Claude sessions are given %v", free, want)
	}
	if slices.Contains(free, "swarm_spawn") || slices.Contains(free, "swarm_override") {
		t.Errorf("these must go through the user first: %v", free)
	}
}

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
