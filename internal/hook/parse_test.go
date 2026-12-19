package hook

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

// testdata 里是三家在 Windows 和 WSL 上真实发来的 PreToolUse 输入（已脱敏）。
func TestRealPayloads(t *testing.T) {
	f, err := os.Open("testdata/pretooluse.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for ; sc.Scan(); n++ {
		var rec struct {
			Agent, From, Tool string
			Input             json.RawMessage
		}
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		in := Parse(rec.Agent, rec.Input)
		if in == nil || in.Session == "" || in.Cwd == "" || in.ToolUse == "" {
			t.Fatalf("%s %s: %+v", rec.From, rec.Tool, in)
		}
		switch rec.Tool {
		case "Write", "Edit", "apply_patch", "edit_file", "write_file":
			if in.Kind != proto.PreEdit || len(in.Paths) != 1 {
				t.Errorf("%s %s 应认出一个被改的文件: %+v", rec.From, rec.Tool, in)
			}
		case "Bash", "run_command":
			if in.Kind != proto.PreShell || in.Command == "" {
				t.Errorf("%s %s 应认出命令: %+v", rec.From, rec.Tool, in)
			}
		default:
			if in.Kind != proto.Touch || len(in.Paths) != 0 {
				t.Errorf("%s %s 不应当作修改: %+v", rec.From, rec.Tool, in)
			}
		}
	}
	if n < 20 {
		t.Fatal("夹具不全", n)
	}
}
