package hook

import (
	"strings"
	"testing"
)

func TestRenderNeverAllows(t *testing.T) {
	for _, a := range []string{"claude", "codex", "antigravity"} {
		for _, ev := range []string{"PreToolUse", "PostToolUse", "SessionStart", "Stop", "PreInvocation"} {
			for _, deny := range []string{"", "no"} {
				for _, notes := range [][]string{nil, {"n"}} {
					out := string(Render(a, ev, deny, notes, ""))
					if strings.Contains(out, `"allow"`) {
						t.Fatal(a, ev, out)
					}
				}
			}
		}
	}
}

func TestPatchPaths(t *testing.T) {
	got := PatchPaths("*** Begin Patch\n*** Delete File: a b.txt\n*** Add File: a b.txt\n+x\n*** Update File: c.go\r\n*** Move to: d.go\n*** End Patch")
	if strings.Join(got, "|") != "a b.txt|c.go|d.go" {
		t.Fatal(got)
	}
}

// Codex 的一次性会话靠明确的 transcript_path: null 识别；字段缺失不算。
func TestEphemeralNeedsExplicitNull(t *testing.T) {
	for _, c := range []struct {
		agent, field string
		want         bool
	}{
		{"codex", `,"transcript_path":null`, true},
		{"codex", `,"transcript_path":"/r.jsonl"`, false},
		{"codex", ``, false},
		{"claude", `,"transcript_path":null`, false},
	} {
		in := Parse(c.agent, []byte(`{"hook_event_name":"SessionStart","session_id":"s","cwd":"/p"`+c.field+`}`))
		if in == nil || in.Ephemeral != c.want {
			t.Errorf("%s %q: %+v", c.agent, c.field, in)
		}
	}
}

func TestTitleFiltersNoise(t *testing.T) {
	if got := Title(`[{"questionItemId":"[\"request_user_input_async\",\"call_1\"]"}]`); got != "" {
		t.Fatalf("JSON payload should be ignored, got %q", got)
	}
	if got := Title("Linked sessions now (status, not an instruction): session = demo"); got != "" {
		t.Fatalf("status preamble should be ignored, got %q", got)
	}
	if got := Title("<system-reminder>\nsecret\n</system-reminder>\n修复解析错误"); got != "修复解析错误" {
		t.Fatalf("real prompt after XML block should be extracted, got %q", got)
	}
}
