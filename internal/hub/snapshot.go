package hub

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

// Snapshot 是面板要显示的内容。包含语言无关的代码字段，便于前端自由切换中英文。
type Snapshot struct {
	At           time.Time
	Version      string
	Paused       bool
	Lang         string
	Sessions     []SnapshotSession
	Messages     []SnapshotMessage // 新的在前
	Spawns       []SnapshotSpawn   // 新的在前
	History      []SnapshotEntry   // 新的在前
	Shared       []string
	SpawnAllowed []string
}

type SnapshotSession struct {
	Code, Agent, Env, State, StateCode, Cwd, Branch, Goal, Seen string
	AgeSecs                                                     int
	Files                                                       []string
}

type SnapshotMessage struct {
	At, ID, From, To, Status, StatusCode, Note, Text string
}

type SnapshotSpawn struct {
	At, ID, From, Agent, Env, Dir, Title, Status, StatusCode, Note string
}

type SnapshotEntry struct {
	At, Kind, KindCode, Who, What, Why string
}

func (s *State) Snapshot() string {
	s.Sweep()
	v := Snapshot{
		At:           s.now(),
		Version:      config.Version,
		Paused:       s.Paused,
		Lang:         s.lang,
		Shared:       s.Shared,
		SpawnAllowed: s.SpawnAllowed,
	}
	var list []*Session
	for _, x := range s.Sessions {
		if s.listed(x) {
			list = append(list, x)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Seen.After(list[j].Seen) })
	for _, x := range list {
		stCode := x.State
		if x.State == "running" && s.now().Sub(x.Seen) > s.claimTTL() {
			stCode = "inactive"
		}
		e := SnapshotSession{
			Code:      x.Code,
			Agent:     AgentName(x.Agent),
			Env:       EnvName(x.Env),
			State:     s.stateName(stCode),
			StateCode: stCode,
			Cwd:       x.Cwd,
			Branch:    x.Branch,
			Goal:      x.goal(),
			Seen:      s.ago(x.Seen),
			AgeSecs:   max(0, int(s.now().Sub(x.Seen).Seconds())),
		}
		for _, c := range s.Claims {
			if c.Session == x.Key {
				e.Files = append(e.Files, c.File.Path)
			}
		}
		sort.Strings(e.Files)
		v.Sessions = append(v.Sessions, e)
	}
	ms := s.sorted()
	for i := len(ms) - 1; i >= 0; i-- {
		m := ms[i]
		v.Messages = append(v.Messages, SnapshotMessage{
			At:         m.At.Format("01-02 15:04"),
			ID:         m.ID,
			From:       m.FromName,
			To:         m.ToName,
			Status:     s.statusName(m.Status),
			StatusCode: m.Status,
			Note:       m.Note,
			Text:       m.Text,
		})
	}
	sp := s.sortedSpawns()
	for i := len(sp) - 1; i >= 0; i-- {
		j := sp[i]
		v.Spawns = append(v.Spawns, SnapshotSpawn{
			At:         j.At.Format("01-02 15:04"),
			ID:         j.ID,
			From:       j.FromName,
			Agent:      AgentName(j.Agent),
			Env:        EnvName(j.Env),
			Dir:        j.Dir,
			Title:      j.Title,
			Status:     s.spawnStatusName(j.Status),
			StatusCode: j.Status,
			Note:       j.Note,
		})
	}
	for i := len(s.History) - 1; i >= 0; i-- {
		h := s.History[i]
		who := h.Who
		if who == "user" || who == "用户" {
			who = s.t("user", "用户")
		} else if x := s.Sessions[h.Who]; x != nil {
			who = s.short(x)
		}
		v.History = append(v.History, SnapshotEntry{
			At:       h.At.Format("01-02 15:04"),
			Kind:     s.kindName(h.Kind),
			KindCode: h.Kind,
			Who:      who,
			What:     h.What,
			Why:      h.Why,
		})
	}
	b, _ := json.Marshal(v)
	return string(b)
}
