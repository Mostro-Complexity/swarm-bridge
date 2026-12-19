// Package hub 保存会话、占用和改动归属，并执行冲突规则。
package hub

import (
	"crypto/rand"
	"fmt"
	"sort"
	"strings"
	"time"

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
	Hops                      int    // 用户上次说话之后，消息已经转了几手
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
}

type State struct {
	Sessions  map[string]*Session
	Claims    map[string]*Claim // 文件 key
	Dirty     map[string]*Dirty // 文件 key + "|" + 会话
	Tickets   map[string]*Ticket
	Watchers  map[string]map[string]bool // 文件 key -> 等它释放的会话
	Agents    map[string]time.Time       // "agent|env" -> hook 最近一次运行
	Expected  map[string]time.Time       // "agent|env" -> 安装时间
	History   []Entry
	Messages  map[string]*Message
	Listeners map[string]*Listener
	Shared    []string // 允许别的 agent 读对话内容的目录
	WakeHours int      // 空闲多久内唤醒：0 默认，负数关闭
	Paused    bool
	Excluded  []string // 归一后的目录
	// ClaimMinutes 是用户设的占用超时，0 表示默认值。
	ClaimMinutes int

	now func() time.Time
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
	if s.now == nil {
		s.now = time.Now
	}
}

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
	s.History = append(s.History, Entry{s.now(), kind, who, what, why})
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
		return "另一个会话"
	}
	l := s.who(key)
	if g := x.quoted(); g != "" {
		l += "（对方自述在做：「" + g + "」）"
	}
	return l
}

// who 只含中枢自己掌握的信息，不带对方写的任何文字。
func (s *State) who(key string) string {
	x := s.Sessions[key]
	if x == nil {
		return "另一个会话"
	}
	return fmt.Sprintf("%s（%s）会话 %s", AgentName(x.Agent), EnvName(x.Env), x.Code)
}

// quoted 是给别的会话看的目标：对方可以随意填写，不能让它跳出引号或冒充系统标签。
func (x *Session) quoted() string {
	return proto.Defang(strings.NewReplacer("「", "『", "」", "』", "<", "‹", ">", "›").Replace(x.goal()))
}

func (x *Session) goal() string {
	if x.Goal != "" {
		return x.Goal
	}
	return x.Title
}

func (s *State) ago(t time.Time) string {
	d := s.now().Sub(t)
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
			s.note(w, fmt.Sprintf("Swarm Bridge：%s 已经释放，可以修改了。", c.File.Path))
		}
	}
	delete(s.Watchers, key)
}

// Sweep 清掉过期的占用、凭据、改动记录和会话。
func (s *State) Sweep() {
	now := s.now()
	s.sweepMessages()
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
			r.Notes = append(r.Notes, intro(x.Code))
		}
	case proto.Prompt:
		x.State = "running"
		// 本程序送进去的消息也会触发这个事件，它不算用户输入。
		if !e.Injected {
			x.Muted = false
			// Antigravity 每次调用模型都报同一句用户输入，只有变了才算新的。
			if e.Agent != "antigravity" || e.Title != x.Title {
				x.Hops = 0
			}
			if e.Title != "" && e.Title != x.Title {
				x.Title, x.Goal = e.Title, ""
			}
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
				r.Notes = append(r.Notes, intro(x.Code))
			}
		}
		if !s.Paused {
			texts, _ := s.hand(x, s.inbox(x.Key), Delivered)
			r.Notes = append(r.Notes, texts...)
		}
	}
	return r
}

func intro(code string) string {
	return fmt.Sprintf("Swarm Bridge 已启用，本会话代号 %s。改文件或执行 git 操作被拦下时按提示处理；swarm_status 查看其他会话，swarm_send 给它们发消息（me 填本代号），swarm_goal 可写一句当前目标。", code)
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
				r.Notes = append(r.Notes, fmt.Sprintf("Swarm Bridge 提示：%s 正在另一个 worktree 里修改 %s，将来合并时可能冲突。", s.label(c.Session), f.Rel))
			}
		}
	}
	sort.Strings(keys)
	if len(blocked) > 0 {
		t := s.approved(x.Key, "", keys)
		if t == nil {
			t = s.ticket(x.Key, "", keys)
			var b strings.Builder
			b.WriteString("Swarm Bridge 拦下了这次修改，文件正在被另一个会话修改：\n")
			for _, c := range blocked {
				fmt.Fprintf(&b, "- %s：%s，%s开始改\n", c.File.Path, s.label(c.Session), s.ago(c.Since))
				if s.Watchers[c.File.Key] == nil {
					s.Watchers[c.File.Key] = map[string]bool{}
				}
				s.Watchers[c.File.Key][x.Key] = true
			}
			fmt.Fprintf(&b, "可以：\n1. 等对方改完：调用 swarm_wait，ticket=\"%s\"\n2. 先做别的，文件释放后会在下一次操作时告诉你\n3. 确实要现在改：调用 swarm_override，ticket=\"%s\" 并写明理由，然后重新执行同一修改（只放行一次）\n直接重试仍会被拦下。", t.ID, t.ID)
			r.Deny = b.String()
			s.log("拦下", x.Key, keyNames(blocked), "")
			return
		}
		delete(s.Tickets, t.ID)
		for _, c := range blocked {
			s.note(c.Session, fmt.Sprintf("Swarm Bridge：%s 说明理由后也修改了 %s。理由：%s", s.label(x.Key), c.File.Path, t.Reason))
			r.Notes = append(r.Notes, fmt.Sprintf("Swarm Bridge：已放行这一次。%s 仍在改 %s，请避免覆盖对方的改动。", s.label(c.Session), c.File.Path))
		}
		s.log("放行", x.Key, keyNames(blocked), t.Reason)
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
			s.note(o, fmt.Sprintf("Swarm Bridge：%s 说明理由后执行了 %s，你的这些改动可能受影响：%s。理由：%s", s.label(x.Key), desc, strings.Join(owners[o], ", "), t.Reason))
		}
		r.Notes = append(r.Notes, "Swarm Bridge：已放行这一次。")
		s.log("放行", x.Key, desc, t.Reason)
		return r
	}
	t := s.ticket(x.Key, sig, nil)
	var b strings.Builder
	fmt.Fprintf(&b, "Swarm Bridge 拦下了 %s：它会影响其他会话还没提交的改动。\n", desc)
	for _, o := range names {
		fmt.Fprintf(&b, "- %s：%s\n", s.label(o), strings.Join(owners[o], ", "))
	}
	fmt.Fprintf(&b, "提交时请按文件名添加自己改的文件（git add <文件>；git commit -- <文件>）。\n确实要执行：调用 swarm_override，ticket=\"%s\" 并写明理由，然后重新执行同一条命令（只放行一次）。直接重试仍会被拦下。", t.ID)
	r.Deny = b.String()
	s.log("拦下", x.Key, desc, "")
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
		r.Notes = append(r.Notes, fmt.Sprintf("Swarm Bridge 提醒：刚才的命令改动了 %s，而 %s 正在改它。请检查有没有覆盖对方的改动。", c.File.Path, s.label(c.Session)))
		s.note(c.Session, fmt.Sprintf("Swarm Bridge 提醒：%s 用命令改动了你正在改的 %s，请重新读取后再继续。", s.label(x.Key), c.File.Path))
		s.log("命令行改动", x.Key, c.File.Path, "")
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
			held = append(held, fmt.Sprintf("%s（%s）", c.File.Path, s.label(c.Session)))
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
		return "这个 ticket 不存在或已过期。重新执行被拦下的操作会得到新的。"
	case len([]rune(reason)) < 4:
		return "请写一句具体的理由。"
	}
	if r := []rune(reason); len(r) > 200 {
		reason = string(r[:200])
	}
	t.Approved, t.Reason, t.At = true, reason, s.now()
	return "已记录理由。现在重新执行同一个操作，只放行这一次。"
}

func (s *State) SetGoal(code, goal string) string {
	goal = strings.Join(strings.Fields(goal), " ")
	if r := []rune(goal); len(r) > 80 {
		goal = string(r[:80])
	}
	for _, x := range s.Sessions {
		if x.Code == code {
			x.Goal = goal
			return "已更新目标。"
		}
	}
	return "没有这个会话代号。"
}

var stateNames = map[string]string{"running": "运行中", "waiting": "等待用户", "idle": "空闲", "ended": "已结束"}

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
		b.WriteString("保护已暂停（运行 swarm-bridge resume 恢复）。\n")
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
	fmt.Fprintf(&b, "会话 %d 个\n", len(list))
	shown := len(list)
	if !full && shown > 12 {
		shown = 12
	}
	for _, x := range list[:shown] {
		state := stateNames[x.State]
		if x.State == "running" && s.now().Sub(x.Seen) > s.claimTTL() {
			state = "无活动"
		}
		you := ""
		if x.Code == me {
			you = "（本会话）"
		}
		fmt.Fprintf(&b, "- %s%s %s · %s · %s · %s\n", x.Code, you, AgentName(x.Agent), EnvName(x.Env), state, s.ago(x.Seen))
		if x.Cwd != "" {
			branch := ""
			if x.Branch != "" {
				branch = "（分支 " + x.Branch + "）"
			}
			fmt.Fprintf(&b, "  目录 %s%s\n", x.Cwd, branch)
		}
		if g := x.goal(); g != "" {
			fmt.Fprintf(&b, "  目标 %s\n", g)
		}
		var files []string
		for _, c := range s.Claims {
			if c.Session == x.Key {
				files = append(files, c.File.Path)
			}
		}
		sort.Strings(files)
		if len(files) > 0 {
			fmt.Fprintf(&b, "  正在改 %s\n", strings.Join(files, ", "))
		}
	}
	for _, k := range s.silent() {
		a, env, _ := strings.Cut(k, "|")
		hint := "重启应用后新开一个会话。"
		if a == "codex" {
			hint = "先在 codex 里用 /hooks 信任，再重启应用。"
		}
		fmt.Fprintf(&b, "注意：%s · %s 装好后 hook 还没运行过，它的改动现在没有保护。%s\n", AgentName(a), EnvName(env), hint)
	}
	if x := s.byCode(me); x != nil {
		b.WriteString(s.mine(x))
	}
	if !full {
		return b.String()
	}
	if ms := s.sorted(); len(ms) > 0 {
		b.WriteString("\n消息（不含正文，详情见 swarm-bridge panel）\n")
		for _, m := range ms[max(0, len(ms)-10):] {
			fmt.Fprintf(&b, "- %s %s %s → %s：%s\n", m.At.Format("01-02 15:04"), m.ID, m.FromName, m.ToName, statusNames[m.Status])
		}
	}
	if len(s.Shared) > 0 {
		fmt.Fprintf(&b, "\n允许读对话内容的目录：%s\n", strings.Join(s.Shared, ", "))
	}
	if len(s.History) > 0 {
		b.WriteString("\n最近记录\n")
		from := len(s.History) - 15
		if from < 0 {
			from = 0
		}
		for _, h := range s.History[from:] {
			who := h.Who
			if x := s.Sessions[h.Who]; x != nil {
				who = AgentName(x.Agent) + " " + x.Code
			}
			why := ""
			if h.Why != "" {
				why = "  理由：" + h.Why
			}
			fmt.Fprintf(&b, "- %s %s %s %s%s\n", h.At.Format("01-02 15:04"), h.Kind, who, h.What, why)
		}
	}
	b.WriteString("\nhook 最近一次运行\n")
	var keys []string
	for k := range s.Agents {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a, env, _ := strings.Cut(k, "|")
		fmt.Fprintf(&b, "- %s · %s：%s\n", AgentName(a), EnvName(env), s.ago(s.Agents[k]))
	}
	if len(keys) == 0 {
		b.WriteString("- 还没有任何 agent 调用过。运行 swarm-bridge doctor 检查。\n")
	}
	if len(s.Excluded) > 0 {
		fmt.Fprintf(&b, "\n不参与的目录：%s\n", strings.Join(s.Excluded, ", "))
	}
	return b.String()
}
