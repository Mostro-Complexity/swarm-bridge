package hub

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/update"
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
	Locks        []SnapshotLock    // 正在被占用的文件
	Shared       []string
	SpawnAllowed []string
	Update       *update.Notice `json:",omitempty"` // 新版本提示
}

type SnapshotSession struct {
	Code, Agent, Env, State, StateCode, Cwd, Branch, Goal, Seen string
	AgeSecs                                                     int
	Files                                                       []string
}

type SnapshotMessage struct {
	At, ID, From, To, Status, StatusCode, Note, Text string
	FromRef, ToRef                                   SnapshotRef
	ReplyTo                                          string `json:",omitempty"`
	AtUnix, UpdatedUnix                              int64
}

// SnapshotRef 指向一个会话，供面板画连线。Code 为空表示会话已不存在。
type SnapshotRef struct {
	Code, Agent, Name string
}

// SnapshotLock 是一个被占用的文件：谁在改，谁在等。
type SnapshotLock struct {
	Path, Rel string
	Holder    SnapshotRef
	SinceSecs int
	Waiters   []SnapshotRef `json:",omitempty"`
}

type SnapshotSpawn struct {
	At, ID, From, Agent, Env, Dir, Title, Status, StatusCode, Note string
}

type SnapshotEntry struct {
	At, Kind, KindCode, Who, What, Why string
	WhoRef                             SnapshotRef
	Ref                                string        `json:",omitempty"`
	Against                            []SnapshotRef `json:",omitempty"`
	AtUnix                             int64
}

func (s *State) ref(key string) SnapshotRef {
	x := s.Sessions[key]
	if x == nil {
		return SnapshotRef{}
	}
	return SnapshotRef{Code: x.Code, Agent: AgentName(x.Agent), Name: s.short(x)}
}

func (s *State) Snapshot(notice *update.Notice) string {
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
			At:          m.At.Format("01-02 15:04"),
			ID:          m.ID,
			From:        m.FromName,
			To:          m.ToName,
			Status:      s.statusName(m.Status),
			StatusCode:  m.Status,
			Note:        m.Note,
			Text:        m.Text,
			FromRef:     s.ref(m.From),
			ToRef:       s.ref(m.To),
			ReplyTo:     m.ReplyTo,
			AtUnix:      m.At.Unix(),
			UpdatedUnix: m.Updated.Unix(),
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
		var against []SnapshotRef
		for _, a := range h.Against {
			against = append(against, s.ref(a))
		}
		v.History = append(v.History, SnapshotEntry{
			At:       h.At.Format("01-02 15:04"),
			Kind:     s.kindName(h.Kind),
			KindCode: h.Kind,
			Who:      who,
			What:     h.What,
			Why:      h.Why,
			WhoRef:   s.ref(h.Who),
			Ref:      h.Ref,
			Against:  against,
			AtUnix:   h.At.Unix(),
		})
	}
	for _, c := range s.Claims {
		l := SnapshotLock{Path: c.File.Path, Rel: c.File.Rel, Holder: s.ref(c.Session), SinceSecs: max(0, int(s.now().Sub(c.Since).Seconds()))}
		for w := range s.Watchers[c.File.Key] {
			if w != c.Session {
				l.Waiters = append(l.Waiters, s.ref(w))
			}
		}
		sort.Slice(l.Waiters, func(i, j int) bool { return l.Waiters[i].Code < l.Waiters[j].Code })
		v.Locks = append(v.Locks, l)
	}
	sort.Slice(v.Locks, func(i, j int) bool { return v.Locks[i].Path < v.Locks[j].Path })
	v.Update = notice
	b, _ := json.Marshal(v)
	return string(b)
}
