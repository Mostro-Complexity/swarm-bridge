package install

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	tomlHeader = regexp.MustCompile(`^\s*\[`)
	ourHeader  = regexp.MustCompile(`^\s*\[mcp_servers\.(?:swarm|"swarm"|'swarm')(?:\.|\])`)
	inlineMCP  = regexp.MustCompile(`(?m)^\s*mcp_servers\s*=`)
)

func tomlString(s string) string {
	if !strings.ContainsAny(s, "'\n") {
		return "'" + s + "'"
	}
	return strconv.Quote(s)
}

// editTOML 只处理 [mcp_servers.swarm] 这一节，其余内容一个字节都不动。bin 为空表示删除。
func editTOML(src, bin string) (out string, conflict bool) {
	lines := strings.SplitAfter(src, "\n")
	var kept, section []string
	inside := false
	at := -1
	for _, l := range lines {
		if tomlHeader.MatchString(l) {
			inside = ourHeader.MatchString(l)
			if inside && at < 0 {
				at = len(kept)
			}
		}
		if inside {
			section = append(section, l)
		} else {
			kept = append(kept, l)
		}
	}
	old := strings.Join(section, "")
	if old != "" && !strings.Contains(old, "swarm-bridge") || inlineMCP.MatchString(src) {
		return src, bin != ""
	}
	if bin == "" {
		if old == "" {
			return src, false
		}
		s := strings.Join(kept, "")
		// 去掉安装时加的那个空行
		if at == len(kept) && strings.HasSuffix(s, "\n\n") {
			s = s[:len(s)-1]
		}
		return s, false
	}
	block := "[mcp_servers.swarm]\ncommand = " + tomlString(bin) + "\nargs = [\"mcp\"]\ntool_timeout_sec = 120\n"
	if old != "" {
		if strings.Contains(old, tomlString(bin)) {
			return src, false
		}
		if at < len(kept) {
			block += "\n"
		}
		return strings.Join(kept[:at], "") + block + strings.Join(kept[at:], ""), false
	}
	if src != "" && !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	if src != "" {
		src += "\n"
	}
	return src + block, false
}
