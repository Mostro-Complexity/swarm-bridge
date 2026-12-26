// Package hub 保存会话、占用和改动归属，并执行冲突规则。
package hub

import (
	"crypto/rand"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

const (
	ClaimTTL   = 10 * time.Minute // 没有新修改就释放占用
	TicketTTL  = 10 * time.Minute
	DirtyTTL   = 7 * 24 * time.Hour
	SessionTTL = 12 * time.Hour
	maxHistory = 100
)

type Session struct {
	Key, ID, Agent, Env, Code string
	Cwd, CwdKey, Tree, Branch string
	Title, Goal, State        string
	Transcript                string // 会话记录文件，按它自己环境里的写法
	Hops                      int    // 用户上次说话之后，agent 之间已经转了几手（消息和新开会话都算）
	Depth                     int    // 由 agent 新开的会话是第几层；用户开的，或用户在里面说过话，就是 0
	Muted                     bool   // 用户刚打断过，不要唤醒
	Told                      bool   // 已经告诉过它自己的代号
	Ephemeral                 bool   // 一次性会话，没占用文件就不列出
	Started, Seen             time.Time
	Pending                   []string
	Uses                      map[string]*Use // 按 toolUse 记录，失败时撤销
}

// Use 记录一次修改新增了什么，修改失败时撤销。
type Use struct {
	Claims, Dirty []string
	Stamps        map[string]string
	At            time.Time
}

type Claim struct {
	File        proto.File
	Session     string
	Since, Last time.Time
}

type Dirty struct {
	File    proto.File
	Session string
	At      time.Time
}

type Ticket struct {
	ID, Session, Sig, Reason string
	Keys                     []string
	Approved                 bool
	At                       time.Time
}

type Entry struct {
	At                   time.Time
	Kind, Who, What, Why string
	Ref                  string   `json:",omitempty"` // 关联的消息 / 新开会话 ID
	Against              []string `json:",omitempty"` // 受影响的另一方（会话 key）：消息接收方、文件占用方等
}

type State struct {
	Sessions     map[string]*Session
	Claims       map[string]*Claim // 文件 key
	Dirty        map[string]*Dirty // 文件 key + "|" + 会话
	Tickets      map[string]*Ticket
	Watchers     map[string]map[string]bool // 文件 key -> 等它释放的会话
	Agents       map[string]time.Time       // "agent|env" -> hook 最近一次运行
	Expected     map[string]time.Time       // "agent|env" -> 安装时间
	History      []Entry
	Messages     map[string]*Message
	Listeners    map[string]*Listener
	Sidecars     map[string]time.Time // "agent|env" -> last sidecar heartbeat
	Spawns       map[string]*SpawnJob
	Asks         map[string]*Ask // 等用户在对话里点头的请求
	Shared       []string        // 允许别的 agent 读对话内容的目录
	SpawnAllowed []string        // 允许别的 agent 开新会话的目录
	WakeHours    int             // 空闲多久内唤醒：0 默认，负数关闭
	Paused       bool
	// NoUpdateCheck 是用户在面板里关掉了自动检查新版本。
	NoUpdateCheck bool
	Excluded      []string // 归一后的目录
	// ClaimMinutes 是用户设的占用超时，0 表示默认值。
	ClaimMinutes int

	now  func() time.Time
	lang string
}

func NewState() *State {
	s := &State{}
	s.init()
	return s
}

func (s *State) init() {
	if s.Sessions == nil {
		s.Sessions = map[string]*Session{}
	}
	if s.Claims == nil {
		s.Claims = map[string]*Claim{}
	}
	if s.Dirty == nil {
		s.Dirty = map[string]*Dirty{}
	}
	if s.Tickets == nil {
		s.Tickets = map[string]*Ticket{}
	}
	if s.Watchers == nil {
		s.Watchers = map[string]map[string]bool{}
	}
	if s.Agents == nil {
		s.Agents = map[string]time.Time{}
	}
	if s.Expected == nil {
		s.Expected = map[string]time.Time{}
	}
	if s.Messages == nil {
		s.Messages = map[string]*Message{}
	}
	if s.Listeners == nil {
		s.Listeners = map[string]*Listener{}
	}
	if s.Sidecars == nil {
		s.Sidecars = map[string]time.Time{}
	}
	if s.Spawns == nil {
		s.Spawns = map[string]*SpawnJob{}
	}
	if s.Asks == nil {
		s.Asks = map[string]*Ask{}
	}
	if s.now == nil {
		s.now = time.Now
	}
}

// SetLang updates the active response language for the current RPC call.
func (s *State) SetLang(lang string) {
	if l := i18n.Normalize(lang); l != "" {
		s.lang = l
	}
}

func (s *State) t(en, zh string) string { return i18n.TL(s.lang, en, zh) }
func (s *State) isZH() bool             { return i18n.IsZH(s.lang) }

const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func (s *State) log(kind, who, what, why string) {
	s.logx(kind, who, what, why, "")
}

// logx 记一条带关联对象的记录，面板据此画出谁影响了谁。
func (s *State) logx(kind, who, what, why, ref string, against ...string) {
	var other []string
	for _, a := range against {
		if a != "" && a != who && !slices.Contains(other, a) {
			other = append(other, a)
		}
	}
	sort.Strings(other)
	s.History = append(s.History, Entry{At: s.now(), Kind: kind, Who: who, What: what, Why: why, Ref: ref, Against: other})
	if len(s.History) > maxHistory {
		s.History = s.History[len(s.History)-maxHistory:]
	}
}

var agentNames = map[string]string{"claude": "Claude", "codex": "Codex", "antigravity": "Antigravity"}

func AgentName(a string) string {
	if n, ok := agentNames[a]; ok {
		return n
	}
	return a
}

func EnvName(e string) string {
	switch {
	case e == "windows":
		return "Windows"
	case e == "linux":
		return "Linux"
	case strings.HasPrefix(e, "wsl:"):
		return "WSL " + e[4:]
	}
	return e
}

func (s *State) label(key string) string {
	x := s.Sessions[key]
	if x == nil {
		return s.t("another session", "另一个会话")
	}
	l := s.who(key)
	if g := x.quoted(); g != "" {
		if s.isZH() {
			l += "（对方自述在做：「" + g + "」）"
		} else {
			l += ` (stated goal: "` + g + `")`
		}
	}
	return l
}

// who 只含中枢自己掌握的信息，不带对方写的任何文字。
func (s *State) who(key string) string {
	x := s.session(key)
	if x == nil {
		return s.t("another session", "另一个会话")
	}
	if s.isZH() {
		return fmt.Sprintf("%s（%s）会话 %s", AgentName(x.Agent), EnvName(x.Env), x.Code)
	}
	return fmt.Sprintf("%s (%s) session %s", AgentName(x.Agent), EnvName(x.Env), x.Code)
}

// quoted 是给别的会话看的目标：对方可以随意填写，不能让它跳出引号或冒充系统标签。
func (x *Session) quoted() string {
	return proto.Defang(strings.NewReplacer("「", "『", "」", "』", `"`, `'`, "<", "‹", ">", "›").Replace(x.goal()))
}

func (x *Session) goal() string {
	if x.Goal != "" {
		return x.Goal
	}
	return proto.CleanTitle(x.Title)
}

func (s *State) ago(t time.Time) string {
	d := s.now().Sub(t)
	if s.isZH() {
		switch {
		case d < time.Minute:
			return "刚刚"
		case d < time.Hour:
			return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
		case d < 48*time.Hour:
			return fmt.Sprintf("%d 小时前", int(d.Hours()))
		}
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func (s *State) note(session, text string) {
	if x := s.Sessions[session]; x != nil && x.State != "ended" {
		x.Pending = append(x.Pending, text)
		if len(x.Pending) > 8 {
			x.Pending = x.Pending[len(x.Pending)-8:]
		}
	}
}

func (s *State) claimTTL() time.Duration {
	if s.ClaimMinutes > 0 {
		return time.Duration(s.ClaimMinutes) * time.Minute
	}
	return ClaimTTL
}

// release 删掉占用，并通知等着这个文件的会话。
func (s *State) release(key string) {
	c := s.Claims[key]
	if c == nil {
		return
	}
	delete(s.Claims, key)
	for w := range s.Watchers[key] {
		if w != c.Session {
			s.note(w, fmt.Sprintf(s.t(
				"Swarm Bridge: %s has been released and is ready to edit.",
				"Swarm Bridge：%s 已经释放，可以修改了。",
			), c.File.Path))
		}
	}
	delete(s.Watchers, key)
}

// Sweep 清掉过期的占用、凭据、改动记录和会话。
func (s *State) Sweep() {
	now := s.now()
	s.sweepMessages()
	s.sweepSpawns()
	s.sweepAsks()
	for k, c := range s.Claims {
		if now.Sub(c.Last) > s.claimTTL() {
			s.release(k)
		}
	}
	for k, t := range s.Tickets {
		if now.Sub(t.At) > TicketTTL {
			delete(s.Tickets, k)
		}
	}
	for k, d := range s.Dirty {
		if now.Sub(d.At) > DirtyTTL {
			delete(s.Dirty, k)
		}
	}
	for k, x := range s.Sessions {
		idle := now.Sub(x.Seen)
		if idle > SessionTTL || (x.State == "ended" && idle > time.Hour) {
			delete(s.Sessions, k)
		}
		for id, u := range x.Uses {
			if now.Sub(u.At) > time.Hour {
				delete(x.Uses, id)
			}
		}
	}
}

func (s *State) newCode() string {
	for {
		c := randID(4)
		used := false
		for _, x := range s.Sessions {
			used = used || x.Code == c
		}
		if !used {
			return c
		}
	}
}

func (s *State) touch(e *proto.Event) *Session {
	key := e.Agent + ":" + e.Session
	x := s.Sessions[key]
	if x == nil {
		x = &Session{Key: key, ID: e.Session, Agent: e.Agent, Env: e.Env, Code: s.newCode(), Started: s.now(), State: "idle", Uses: map[string]*Use{}}
		s.Sessions[key] = x
	}
	if x.Uses == nil {
		x.Uses = map[string]*Use{}
	}
	x.Seen = s.now()
	if e.Cwd != "" {
		x.Cwd, x.CwdKey, x.Tree, x.Branch = e.Cwd, e.CwdKey, e.Tree, e.Branch
	}
	s.Agents[e.Agent+"|"+e.Env] = s.now()
	return x
}

func within(key, dir string) bool {
	return dir != "" && (key == dir || strings.HasPrefix(key, strings.TrimRight(dir, "/")+"/"))
}

func (s *State) excluded(key string) bool {
	for _, d := range s.Excluded {
		if within(key, d) {
			return true
		}
	}
	return false
}

// Apply 处理一个 hook 事件。
func (s *State) Apply(e *proto.Event) proto.Response {
	var r proto.Response
	s.Sweep()
	if s.excluded(e.CwdKey) {
		return r
	}
	x := s.touch(e)
	if e.Transcript != "" {
		x.Transcript = e.Transcript
	}
	x.Ephemeral = e.Ephemeral
	s.confirm(x, e)
	files := e.Files[:0:0]
	for _, f := range e.Files {
		if !s.excluded(f.Key) {
			files = append(files, f)
		}
	}

	switch e.Kind {
	case proto.SessionStart:
		x.State = "idle"
		x.Told = true
		if !x.Ephemeral {
			r.Notes = append(r.Notes, s.intro(x.Code))
		}
	case proto.Prompt:
		x.State = "running"
		// 本程序送进去的消息也会触发这个事件，它不算用户输入。
		if !e.Injected {
			x.Muted = false
			title := proto.CleanTitle(e.Title)
			// Antigravity 每次调用模型都报同一句用户输入，只有变了才算新的。
			if e.Agent != "antigravity" || (title != "" && title != x.Title) {
				x.Hops, x.Depth = 0, 0
				s.spoke(x.Key)
			}
			if title != "" && title != x.Title {
				x.Title, x.Goal = title, ""
			}
		} else if j := s.Spawns[e.Spawn]; j != nil && j.Session == "" && j.Agent == x.Agent && j.From != x.Key {
			// 新会话接着发起方的次数和层数算，否则一个开一个可以没完没了。
			j.Session, x.Hops, x.Depth = x.Key, max(x.Hops, j.Hops), j.Depth
		}
	case proto.Waiting:
		x.State = "waiting"
	case proto.Stop, proto.SessionEnd:
		x.State = "idle"
		x.Muted = x.Muted || e.Interrupted
		if e.Kind == proto.SessionEnd {
			x.State, x.Pending = "ended", nil
		}
		for k, c := range s.Claims {
			if c.Session == x.Key {
				s.release(k)
			}
		}
		x.Uses = map[string]*Use{}
		return r
	case proto.PreEdit:
		x.State = "running"
		if !s.Paused {
			s.preEdit(x, e, files, &r)
		}
	case proto.PostEdit:
		x.State = "running"
		s.postEdit(x, e, files)
	case proto.PreShell:
		x.State = "running"
		if !s.Paused {
			for _, c := range s.Claims {
				if c.Session != x.Key && (within(c.File.Key, e.Tree) || within(c.File.Key, e.CwdKey)) {
					r.Watch = append(r.Watch, c.File)
				}
			}
		}
	case proto.PostShell:
		x.State = "running"
		if u := x.Uses[e.ToolUse]; u != nil && u.Stamps != nil {
			r.Baseline = u.Stamps
			for k := range u.Stamps {
				if c := s.Claims[k]; c != nil {
					r.Watch = append(r.Watch, c.File)
				} else {
					r.Watch = append(r.Watch, proto.File{Key: k, Path: k})
				}
			}
			delete(x.Uses, e.ToolUse)
		}
	default:
		x.State = "running"
	}
	if e.CanNote {
		r.Notes = append(r.Notes, x.Pending...)
		x.Pending = nil
	} else {
		s.later(x, &r)
	}
	// 会话不知道自己的代号就没法发消息；装好之前就开着的会话在这里补上。
	if e.CanInbox {
		if !x.Told && !x.Ephemeral {
			x.Told = true
			if e.Kind != proto.SessionStart {
				r.Notes = append(r.Notes, s.intro(x.Code))
			}
		}
		if !s.Paused {
			texts, _ := s.hand(x, s.inbox(x.Key), Delivered)
			r.Notes = append(r.Notes, texts...)
		}
	}
	return r
}

func (s *State) intro(code string) string {
	return fmt.Sprintf(s.t(
		"Swarm Bridge is active; this session code is %s. Follow the prompt instructions if a file edit or git command is blocked; use swarm_status to inspect peers, swarm_send to message them (pass me=\"%s\"), swarm_spawn to launch a peer session, and swarm_goal to share a one-line objective. See the swarm-bridge skill for details; when the user asks to hand off to or start another agent, call swarm_spawn right away: if the directory is not allowed yet, the user is asked to confirm in this chat. If it is not approved, give the user the returned command instead of launching the agent another way.",
		"Swarm Bridge 已启用，本会话代号 %s。改文件或执行 git 操作被拦下时按提示处理；swarm_status 查看其他会话，swarm_send 给它们发消息（me 填本代号），swarm_spawn 可新开其他 agent 会话，swarm_goal 可写一句当前目标。详见 swarm-bridge skill；用户要把工作交给或新开另一个 agent 时直接调用 swarm_spawn，目录还没放行时会在对话里请用户确认；没有获准就把返回的命令交给用户，不要换别的方式启动。",
	), s.introArgs(code)...)
}

func (s *State) introArgs(code string) []any {
	if s.isZH() {
		return []any{code}
	}
	return []any{code, code}
}

// later 把这个回调带不出去的提醒留到下一次。
func (s *State) later(x *Session, r *proto.Response) {
	for _, n := range r.Notes {
		s.note(x.Key, n)
	}
	r.Notes = nil
}

func (s *State) preEdit(x *Session, e *proto.Event, files []proto.File, r *proto.Response) {
	var blocked []*Claim
	var keys []string
	for _, f := range files {
		if c := s.Claims[f.Key]; c != nil && c.Session != x.Key {
			blocked = append(blocked, c)
			keys = append(keys, f.Key)
		}
		if s.Claims[f.Key] != nil {
			continue
		}
		for _, c := range s.Claims {
			if c.Session != x.Key && f.Repo != "" && c.File.Repo == f.Repo && c.File.Rel == f.Rel && c.File.Tree != f.Tree {
				r.Notes = append(r.Notes, fmt.Sprintf(s.t(
					"Swarm Bridge notice: %s is editing %s in another worktree; merging later may conflict.",
					"Swarm Bridge 提示：%s 正在另一个 worktree 里修改 %s，将来合并时可能冲突。",
				), s.label(c.Session), f.Rel))
			}
		}
	}
	sort.Strings(keys)
	if len(blocked) > 0 {
		t := s.approved(x.Key, "", keys)
		if t == nil {
			t = s.ticket(x.Key, "", keys)
			var b strings.Builder
			b.WriteString(s.t(
				"Swarm Bridge blocked this edit because the file is currently being edited by another session:\n",
				"Swarm Bridge 拦下了这次修改，文件正在被另一个会话修改：\n",
			))
			for _, c := range blocked {
				if s.isZH() {
					fmt.Fprintf(&b, "- %s：%s，%s开始改\n", c.File.Path, s.label(c.Session), s.ago(c.Since))
				} else {
					fmt.Fprintf(&b, "- %s: %s (started %s)\n", c.File.Path, s.label(c.Session), s.ago(c.Since))
				}
				if s.Watchers[c.File.Key] == nil {
					s.Watchers[c.File.Key] = map[string]bool{}
				}
				s.Watchers[c.File.Key][x.Key] = true
			}
			fmt.Fprintf(&b, s.t(
				"Options:\n1. Wait for release: call swarm_wait, ticket=\"%s\"\n2. Work on something else — you will be notified on your next step once released\n3. Must edit now: call swarm_override, ticket=\"%s\", reason=\"...\" and retry the same edit (one-time pass)\nRetrying directly will still be blocked.",
				"可以：\n1. 等对方改完：调用 swarm_wait，ticket=\"%s\"\n2. 先做别的，文件释放后会在下一次操作时告诉你\n3. 确实要现在改：调用 swarm_override，ticket=\"%s\" 并写明理由，然后重新执行同一修改（只放行一次）\n直接重试仍会被拦下。",
			), t.ID, t.ID)
			r.Deny = b.String()
			s.logx("block", x.Key, keyNames(blocked), "", "", claimOwners(blocked)...)
			return
		}
		delete(s.Tickets, t.ID)
		for _, c := range blocked {
			s.note(c.Session, fmt.Sprintf(s.t(
				"Swarm Bridge: %s also edited %s after providing a reason. Reason: %s",
				"Swarm Bridge：%s 说明理由后也修改了 %s。理由：%s",
			), s.label(x.Key), c.File.Path, t.Reason))
			r.Notes = append(r.Notes, fmt.Sprintf(s.t(
				"Swarm Bridge: one-time override granted. %s is still editing %s; avoid overwriting their changes.",
				"Swarm Bridge：已放行这一次。%s 仍在改 %s，请避免覆盖对方的改动。",
			), s.label(c.Session), c.File.Path))
		}
		s.logx("override", x.Key, keyNames(blocked), t.Reason, "", claimOwners(blocked)...)
	}
	u := &Use{At: s.now()}
	for _, f := range files {
		dk := f.Key + "|" + x.Key
		if s.Dirty[dk] == nil {
			u.Dirty = append(u.Dirty, dk)
		}
		s.Dirty[dk] = &Dirty{File: f, Session: x.Key, At: s.now()}
		c := s.Claims[f.Key]
		switch {
		case c == nil:
			s.Claims[f.Key] = &Claim{File: f, Session: x.Key, Since: s.now(), Last: s.now()}
			u.Claims = append(u.Claims, f.Key)
		case c.Session == x.Key:
			c.Last = s.now()
		}
		delete(s.Watchers[f.Key], x.Key)
	}
	if e.ToolUse != "" {
		x.Uses[e.ToolUse] = u
	}
}

func claimOwners(cs []*Claim) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Session)
	}
	return out
}

func keyNames(cs []*Claim) string {
	var n []string
	for _, c := range cs {
		n = append(n, c.File.Path)
	}
	return strings.Join(n, ", ")
}

func (s *State) postEdit(x *Session, e *proto.Event, files []proto.File) {
	u := x.Uses[e.ToolUse]
	delete(x.Uses, e.ToolUse)
	if e.Failed {
		if u != nil {
			for _, k := range u.Claims {
				if c := s.Claims[k]; c != nil && c.Session == x.Key {
					s.release(k)
				}
			}
			for _, k := range u.Dirty {
				delete(s.Dirty, k)
			}
		}
		return
	}
	for _, f := range files {
		if c := s.Claims[f.Key]; c != nil && c.Session == x.Key {
			c.Last = s.now()
		}
	}
}

func same(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

// ticket 为一次拦截发凭据；同一会话对同一目标复用。
func (s *State) ticket(session, sig string, keys []string) *Ticket {
	for _, t := range s.Tickets {
		if t.Session == session && t.Sig == sig && same(t.Keys, keys) && !t.Approved {
			t.At = s.now()
			return t
		}
	}
	t := &Ticket{ID: randID(6), Session: session, Sig: sig, Keys: keys, At: s.now()}
	s.Tickets[t.ID] = t
	return t
}

func (s *State) approved(session, sig string, keys []string) *Ticket {
	for _, t := range s.Tickets {
		if t.Approved && t.Session == session && t.Sig == sig && (sig != "" || covers(t.Keys, keys)) {
			return t
		}
	}
	return nil
}

func covers(have, want []string) bool {
	m := map[string]bool{}
	for _, k := range have {
		m[k] = true
	}
	for _, k := range want {
		if !m[k] {
			return false
		}
	}
	return true
}

// Candidates 返回同一工作目录里其他会话留下改动的文件。
func (s *State) Candidates(e *proto.Event, tree string) []proto.File {
	me := e.Agent + ":" + e.Session
	seen := map[string]bool{}
	var out []proto.File
	if s.Paused || s.excluded(tree) {
		return out
	}
	for _, d := range s.Dirty {
		if d.Session != me && d.File.Tree == tree && !seen[d.File.Key] {
			seen[d.File.Key] = true
			out = append(out, d.File)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// GitGate 决定一个 git 操作能不能执行。keys 是确实会受影响的文件，clean 是已经提交或撤销的。
func (s *State) GitGate(e *proto.Event, sig, desc string, keys, clean []string) proto.Response {
	var r proto.Response
	me := e.Agent + ":" + e.Session
	for _, k := range clean {
		if c := s.Claims[k]; c != nil {
			continue // 占用还在，可能只是还没写入
		}
		for dk, d := range s.Dirty {
			if d.File.Key == k {
				delete(s.Dirty, dk)
			}
		}
	}
	if len(keys) == 0 || s.Paused {
		return r
	}
	x := s.touch(e)
	owners := map[string][]string{}
	for _, k := range keys {
		for _, d := range s.Dirty {
			if d.File.Key == k && d.Session != me {
				owners[d.Session] = append(owners[d.Session], d.File.Path)
			}
		}
	}
	if len(owners) == 0 {
		return r
	}
	var names []string
	for o := range owners {
		names = append(names, o)
	}
	sort.Strings(names)
	if t := s.approved(x.Key, sig, nil); t != nil {
		delete(s.Tickets, t.ID)
		for _, o := range names {
			s.note(o, fmt.Sprintf(s.t(
				"Swarm Bridge: %s ran %s after providing a reason; your uncommitted edits may be affected: %s. Reason: %s",
				"Swarm Bridge：%s 说明理由后执行了 %s，你的这些改动可能受影响：%s。理由：%s",
			), s.label(x.Key), desc, strings.Join(owners[o], ", "), t.Reason))
		}
		r.Notes = append(r.Notes, s.t("Swarm Bridge: one-time override granted.", "Swarm Bridge：已放行这一次。"))
		s.logx("override", x.Key, desc, t.Reason, "", names...)
		return r
	}
	t := s.ticket(x.Key, sig, nil)
	var b strings.Builder
	fmt.Fprintf(&b, s.t(
		"Swarm Bridge blocked %s: it would affect uncommitted edits owned by another session.\n",
		"Swarm Bridge 拦下了 %s：它会影响其他会话还没提交的改动。\n",
	), desc)
	for _, o := range names {
		if s.isZH() {
			fmt.Fprintf(&b, "- %s：%s\n", s.label(o), strings.Join(owners[o], ", "))
		} else {
			fmt.Fprintf(&b, "- %s: %s\n", s.label(o), strings.Join(owners[o], ", "))
		}
	}
	fmt.Fprintf(&b, s.t(
		"Stage and commit only your own files by path (git add <file>; git commit -- <file>).\nTo proceed anyway: call swarm_override, ticket=\"%s\", reason=\"...\" and rerun the exact same command (one-time pass). Retrying directly will still be blocked.",
		"提交时请按文件名添加自己改的文件（git add <文件>；git commit -- <文件>）。\n确实要执行：调用 swarm_override，ticket=\"%s\" 并写明理由，然后重新执行同一条命令（只放行一次）。直接重试仍会被拦下。",
	), t.ID)
	r.Deny = b.String()
	s.logx("block", x.Key, desc, "", "", names...)
	return r
}

// Baseline 记下命令执行前别人正在改的文件的状态。
func (s *State) Baseline(e *proto.Event, stamps map[string]string) {
	x := s.touch(e)
	if e.ToolUse != "" {
		x.Uses[e.ToolUse] = &Use{Stamps: stamps, At: s.now()}
	}
}

// Changed 处理命令行改了别人占用的文件：事后通知双方。
func (s *State) Changed(e *proto.Event, keys []string) proto.Response {
	var r proto.Response
	x := s.touch(e)
	for _, k := range keys {
		c := s.Claims[k]
		if c == nil || c.Session == x.Key {
			continue
		}
		r.Notes = append(r.Notes, fmt.Sprintf(s.t(
			"Swarm Bridge warning: the shell command just modified %s while %s is editing it. Check whether you overwrote their changes.",
			"Swarm Bridge 提醒：刚才的命令改动了 %s，而 %s 正在改它。请检查有没有覆盖对方的改动。",
		), c.File.Path, s.label(c.Session)))
		s.note(c.Session, fmt.Sprintf(s.t(
			"Swarm Bridge warning: %s modified %s via a shell command while you are editing it. Re-read the file before continuing.",
			"Swarm Bridge 提醒：%s 用命令改动了你正在改的 %s，请重新读取后再继续。",
		), s.label(x.Key), c.File.Path))
		s.logx("shell_edit", x.Key, c.File.Path, "", "", c.Session)
	}
	if !e.CanNote {
		s.later(x, &r)
	}
	return r
}

// Held 返回凭据涉及的文件里仍被别人占用的那些。
func (s *State) Held(id string) (held []string, known, git bool) {
	s.Sweep()
	t := s.Tickets[id]
	if t == nil {
		return nil, false, false
	}
	t.At = s.now()
	if t.Sig != "" {
		return nil, true, true
	}
	for _, k := range t.Keys {
		if c := s.Claims[k]; c != nil && c.Session != t.Session {
			if s.isZH() {
				held = append(held, fmt.Sprintf("%s（%s）", c.File.Path, s.label(c.Session)))
			} else {
				held = append(held, fmt.Sprintf("%s (%s)", c.File.Path, s.label(c.Session)))
			}
		}
	}
	return held, true, false
}

func (s *State) Override(id, reason string) string {
	s.Sweep()
	reason = strings.TrimSpace(reason)
	t := s.Tickets[id]
	switch {
	case t == nil:
		return s.t(
			"Ticket not found or expired. Re-run the blocked action to get a new ticket.",
			"这个 ticket 不存在或已过期。重新执行被拦下的操作会得到新的。",
		)
	case len([]rune(reason)) < 4:
		return s.t("Please provide a specific reason.", "请写一句具体的理由。")
	}
	if r := []rune(reason); len(r) > 200 {
		reason = string(r[:200])
	}
	t.Approved, t.Reason, t.At = true, reason, s.now()
	return s.t(
		"Reason recorded. Retry the exact same action now for a one-time pass.",
		"已记录理由。现在重新执行同一个操作，只放行这一次。",
	)
}

func (s *State) SetGoal(code, goal string) string {
	goal = strings.Join(strings.Fields(goal), " ")
	if r := []rune(goal); len(r) > 80 {
		goal = string(r[:80])
	}
	for _, x := range s.Sessions {
		if x.Code == code {
			x.Goal = goal
			return s.t("Goal updated.", "已更新目标。")
		}
	}
	return s.t("Session code not found.", "没有这个会话代号。")
}

func (s *State) stateName(st string) string {
	if s.isZH() {
		switch st {
		case "running":
			return "运行中"
		case "waiting":
			return "等待用户"
		case "idle":
			return "空闲"
		case "ended":
			return "已结束"
		case "inactive":
			return "无活动"
		}
		return st
	}
	switch st {
	case "running":
		return "running"
	case "waiting":
		return "waiting on user"
	case "idle":
		return "idle"
	case "ended":
		return "ended"
	case "inactive":
		return "inactive"
	}
	return st
}

func (s *State) kindName(k string) string {
	if s.isZH() {
		switch k {
		case "block", "拦下":
			return "拦下"
		case "override", "放行":
			return "放行"
		case "shell_edit", "命令行改动":
			return "命令行改动"
		case "send", "发消息":
			return "发消息"
		case "wake_failed", "唤醒失败":
			return "唤醒失败"
		case "limit", "达到上限":
			return "达到上限"
		case "read", "读对话":
			return "读对话"
		case "spawn", "开新会话":
			return "开新会话"
		case "spawn_failed", "开新会话失败":
			return "开新会话失败"
		case "approve":
			return "同意一次"
		case "decline":
			return "未获同意"
		case "unseen":
			return "确认框没显示"
		}
		return k
	}
	switch k {
	case "block", "拦下":
		return "blocked"
	case "override", "放行":
		return "override"
	case "shell_edit", "命令行改动":
		return "shell edit"
	case "send", "发消息":
		return "message"
	case "wake_failed", "唤醒失败":
		return "wake failed"
	case "limit", "达到上限":
		return "rate limit"
	case "read", "读对话":
		return "read transcript"
	case "spawn", "开新会话":
		return "spawn"
	case "spawn_failed", "开新会话失败":
		return "spawn failed"
	case "approve":
		return "allowed once"
	case "decline":
		return "not approved"
	case "unseen":
		return "confirmation not shown"
	}
	return k
}

// silent 返回装了但从没调用过中枢的 agent。
func (s *State) silent() []string {
	var out []string
	for k := range s.Expected {
		if _, ok := s.Agents[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Expect 记录或取消应当运行 hook 的 agent。升级重装不清掉“已经运行过”的记录，
// 否则还没来得及再跑的 agent 会被误报成没有保护；卸载才清。
func (s *State) Expect(keys []string, on bool) {
	for _, k := range keys {
		if on {
			s.Expected[k] = s.now()
		} else {
			delete(s.Agents, k)
			delete(s.Expected, k)
		}
	}
}

// listed 报告会话该不该出现在状态和面板里。一次性会话只在占着文件时才算数。
func (s *State) listed(x *Session) bool {
	if !x.Ephemeral {
		return true
	}
	for _, c := range s.Claims {
		if c.Session == x.Key {
			return true
		}
	}
	return false
}

// Describe 生成给 agent 和用户看的状态文字。me 是查询者的代号，dir 只看某个目录。
func (s *State) Describe(me, dir string, full bool) string {
	s.Sweep()
	var b strings.Builder
	if s.Paused {
		b.WriteString(s.t(
			"Protection is paused (run swarm-bridge resume to re-enable).\n",
			"保护已暂停（运行 swarm-bridge resume 恢复）。\n",
		))
	}
	var list []*Session
	for _, x := range s.Sessions {
		if !s.listed(x) {
			continue
		}
		if dir == "" || within(x.CwdKey, dir) || within(dir, x.CwdKey) {
			list = append(list, x)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Seen.After(list[j].Seen) })
	fmt.Fprintf(&b, s.t("Sessions (%d)\n", "会话 %d 个\n"), len(list))
	shown := len(list)
	if !full && shown > 12 {
		shown = 12
	}
	for _, x := range list[:shown] {
		stCode := x.State
		if x.State == "running" && s.now().Sub(x.Seen) > s.claimTTL() {
			stCode = "inactive"
		}
		you := ""
		if x.Code == me {
			you = s.t(" (this session)", "（本会话）")
		}
		fmt.Fprintf(&b, "- %s%s %s · %s · %s · %s\n", x.Code, you, AgentName(x.Agent), EnvName(x.Env), s.stateName(stCode), s.ago(x.Seen))
		if x.Cwd != "" {
			branch := ""
			if x.Branch != "" {
				if s.isZH() {
					branch = "（分支 " + x.Branch + "）"
				} else {
					branch = " (branch " + x.Branch + ")"
				}
			}
			fmt.Fprintf(&b, s.t("  dir %s%s\n", "  目录 %s%s\n"), x.Cwd, branch)
		}
		if g := x.goal(); g != "" {
			fmt.Fprintf(&b, s.t("  goal %s\n", "  目标 %s\n"), g)
		}
		var files []string
		for _, c := range s.Claims {
			if c.Session == x.Key {
				files = append(files, c.File.Path)
			}
		}
		sort.Strings(files)
		if len(files) > 0 {
			fmt.Fprintf(&b, s.t("  editing %s\n", "  正在改 %s\n"), strings.Join(files, ", "))
		}
	}
	for _, k := range s.silent() {
		a, env, _ := strings.Cut(k, "|")
		hint := s.t("Restart the app and start a new session.", "重启应用后新开一个会话。")
		if a == "codex" {
			hint = s.t("Trust hooks in codex via /hooks first, then restart the app.", "先在 codex 里用 /hooks 信任，再重启应用。")
		}
		fmt.Fprintf(&b, s.t(
			"Notice: %s · %s hooks have not fired since install; its edits are not protected yet. %s\n",
			"注意：%s · %s 装好后 hook 还没运行过，它的改动现在没有保护。%s\n",
		), AgentName(a), EnvName(env), hint)
	}
	if x := s.byCode(me); x != nil {
		b.WriteString(s.mine(x))
	}
	if !full {
		return b.String()
	}
	if ms := s.sorted(); len(ms) > 0 {
		b.WriteString(s.t("\nMessages (bodies hidden; see swarm-bridge panel)\n", "\n消息（不含正文，详情见 swarm-bridge panel）\n"))
		for _, m := range ms[max(0, len(ms)-10):] {
			if s.isZH() {
				fmt.Fprintf(&b, "- %s %s %s → %s：%s\n", m.At.Format("01-02 15:04"), m.ID, m.FromName, m.ToName, s.statusName(m.Status))
			} else {
				fmt.Fprintf(&b, "- %s %s %s -> %s: %s\n", m.At.Format("01-02 15:04"), m.ID, m.FromName, m.ToName, s.statusName(m.Status))
			}
		}
	}
	if sp := s.sortedSpawns(); len(sp) > 0 {
		b.WriteString(s.t("\nSpawned sessions (prompts hidden; see swarm-bridge panel)\n", "\n新开会话记录（不含提示正文，详情见 swarm-bridge panel）\n"))
		for _, j := range sp[max(0, len(sp)-10):] {
			if s.isZH() {
				fmt.Fprintf(&b, "- %s %s %s → %s（%s）：%s\n", j.At.Format("01-02 15:04"), j.ID, j.FromName, AgentName(j.Agent), j.Dir, s.spawnStatusName(j.Status))
			} else {
				fmt.Fprintf(&b, "- %s %s %s -> %s (%s): %s\n", j.At.Format("01-02 15:04"), j.ID, j.FromName, AgentName(j.Agent), j.Dir, s.spawnStatusName(j.Status))
			}
		}
	}
	if len(s.Shared) > 0 {
		fmt.Fprintf(&b, s.t("\nTranscript-shared directories: %s\n", "\n允许读对话内容的目录：%s\n"), strings.Join(s.Shared, ", "))
	}
	if len(s.SpawnAllowed) > 0 {
		fmt.Fprintf(&b, s.t("\nSpawn-allowed directories: %s\n", "\n允许新开会话的目录：%s\n"), strings.Join(s.SpawnAllowed, ", "))
	}
	if len(s.History) > 0 {
		b.WriteString(s.t("\nRecent history\n", "\n最近记录\n"))
		from := len(s.History) - 15
		if from < 0 {
			from = 0
		}
		for _, h := range s.History[from:] {
			who := h.Who
			if who == "user" || who == "用户" {
				who = s.t("user", "用户")
			} else if x := s.session(h.Who); x != nil {
				who = AgentName(x.Agent) + " " + x.Code
			}
			why := ""
			if h.Why != "" {
				why = s.t("  reason: ", "  理由：") + h.Why
			}
			fmt.Fprintf(&b, "- %s %s %s %s%s\n", h.At.Format("01-02 15:04"), s.kindName(h.Kind), who, h.What, why)
		}
	}
	b.WriteString(s.t("\nLast hook activity\n", "\nhook 最近一次运行\n"))
	var keys []string
	for k := range s.Agents {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a, env, _ := strings.Cut(k, "|")
		if s.isZH() {
			fmt.Fprintf(&b, "- %s · %s：%s\n", AgentName(a), EnvName(env), s.ago(s.Agents[k]))
		} else {
			fmt.Fprintf(&b, "- %s · %s: %s\n", AgentName(a), EnvName(env), s.ago(s.Agents[k]))
		}
	}
	if len(keys) == 0 {
		b.WriteString(s.t(
			"- No agent has reported in yet. Run swarm-bridge doctor to check.\n",
			"- 还没有任何 agent 调用过。运行 swarm-bridge doctor 检查。\n",
		))
	}
	if len(s.Excluded) > 0 {
		fmt.Fprintf(&b, s.t("\nExcluded directories: %s\n", "\n不参与的目录：%s\n"), strings.Join(s.Excluded, ", "))
	}
	return b.String()
}
