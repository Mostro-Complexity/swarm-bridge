package hub

import (
	"encoding/json"
	"sort"
	"time"
)

// Snapshot 是面板要显示的内容。
type Snapshot struct {
	At       time.Time
	Paused   bool
	Sessions []SnapshotSession
	Messages []SnapshotMessage // 新的在前
	History  []SnapshotEntry   // 新的在前
}

type SnapshotSession struct {
	Code, Agent, Env, State, Cwd, Branch, Goal, Seen string
	Files                                            []string
}

type SnapshotMessage struct{ At, ID, From, To, Status, Note, Text string }

type SnapshotEntry struct{ At, Kind, Who, What, Why string }

func (s *State) Snapshot() string {
	s.Sweep()
	v := Snapshot{At: s.now(), Paused: s.Paused}
	var list []*Session
	for _, x := range s.Sessions {
		if s.listed(x) {
			list = append(list, x)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Seen.After(list[j].Seen) })
	for _, x := range list {
		e := SnapshotSession{Code: x.Code, Agent: AgentName(x.Agent), Env: EnvName(x.Env), State: stateNames[x.State], Cwd: x.Cwd, Branch: x.Branch, Goal: x.goal(), Seen: s.ago(x.Seen)}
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
		v.Messages = append(v.Messages, SnapshotMessage{At: m.At.Format("01-02 15:04"), ID: m.ID, From: m.FromName, To: m.ToName, Status: statusNames[m.Status], Note: m.Note, Text: m.Text})
	}
	for i := len(s.History) - 1; i >= 0; i-- {
		h := s.History[i]
		who := h.Who
		if x := s.Sessions[h.Who]; x != nil {
			who = s.short(x)
		}
		v.History = append(v.History, SnapshotEntry{At: h.At.Format("01-02 15:04"), Kind: h.Kind, Who: who, What: h.What, Why: h.Why})
	}
	b, _ := json.Marshal(v)
	return string(b)
}
