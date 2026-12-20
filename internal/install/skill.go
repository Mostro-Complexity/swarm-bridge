package install

import (
	_ "embed"
	"path/filepath"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

// skillMD 是装给各家 agent 的使用说明（agent skill）。
//
//go:embed skill/SKILL.md
var skillMD []byte

// skillMarker 标明这个 SKILL.md 是本程序写的；没有这行的同名文件不动。
const skillMarker = "<!-- managed by swarm-bridge install -->"

// skillName 是 skill 目录名；只碰这一个目录。
const skillName = "swarm-bridge"

// skillChange 管理 <skills>/swarm-bridge/SKILL.md。
func (e env) skillChange(skillsDir string) change {
	path := filepath.Join(skillsDir, skillName, "SKILL.md")
	return change{path: path, prune: 2, edit: func(old []byte) ([]byte, error) {
		ours := old != nil && strings.Contains(string(old), skillMarker)
		if e.remove {
			if ours {
				return nil, errRemove
			}
			return nil, nil
		}
		if old != nil && !ours {
			return nil, &warn{path + i18n.T(" was not written by Swarm Bridge; left untouched", " 不是 Swarm Bridge 写的，没有改动它")}
		}
		return skillMD, nil
	}}
}
