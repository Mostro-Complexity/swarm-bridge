package hub

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Mostro-Complexity/swarm-bridge/internal/paths"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

const (
	// AskTTL 是等用户回答的上限，也是没有同意以后不再弹框的时间（用户再次发话会提前结束）。
	AskTTL = 15 * time.Minute
	// 用户点头以后，原请求要在这段时间内重发。
	grantTTL = time.Minute
	// 确认框里最多显示这么多字的任务内容。
	maxAskTask = 300
)

const (
	askSpawn = "spawn"
	askRead  = "read"

	askOpen     = "open"
	askGranted  = "granted"
	askDeclined = "declined"
	askUnseen   = "unseen"
)

// Ask 是一次要用户点头的请求。编号只交给弹确认框的进程，不出现在给 agent 的文字里；
// 任务正文不存，只留摘要。
type Ask struct {
	ID      string
	Kind    string // spawn | read
	Session string // 发起方
	Dir     string // 写进命令里的目录，哪个终端都能解析
	DirKey  string // 放行针对的目录
	Agent   string `json:",omitempty"` // spawn：要启动哪家
	Peer    string `json:",omitempty"` // read：要读的会话
	Sig     string // 请求内容的摘要：同意只对一模一样的请求有效
	State   string
	At      time.Time
}

// signature 把请求内容压成摘要。
func signature(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))[:32]
}

// permit 处理一个没有长期放行的请求。用户刚同意过这个请求就返回 true，并把这次同意用掉；
// 否则返回给 agent 的说明，以及能弹确认框时要弹的内容。用户刚刚没同意过的，不再弹。
func (s *State) permit(a Ask, text string) (ok bool, ask *proto.Ask, problem string) {
	for id, g := range s.Asks {
		if g.State == askGranted && g.Session == a.Session && g.Kind == a.Kind && g.Sig == a.Sig {
			delete(s.Asks, id)
			return true, nil, ""
		}
	}
	for _, d := range s.Asks {
		if d.refused() && d.Session == a.Session && d.Kind == a.Kind && (d.DirKey == a.DirKey || within(a.DirKey, d.DirKey)) {
			a.State = d.State
			return false, nil, s.refusal(&a)
		}
	}
	a.ID, a.State, a.At = "ask-"+randID(16), askOpen, s.now()
	s.Asks[a.ID] = &a
	ask = &proto.Ask{ID: a.ID, Text: text, Once: s.t("Just this once", "只这一次")}
	switch {
	case broad(a.DirKey):
		ask.Text += s.t(
			"\nThis is a whole drive, network share or home directory, so it can only be allowed once.",
			"\n这是整个磁盘、网络共享或主目录，只能允许这一次。",
		)
	case a.Kind == askRead:
		ask.Always = s.t("Always allow reading sessions in this directory (and below)", "这个目录（含子目录）里的会话以后都能读")
	default:
		ask.Always = s.t("Always allow new sessions in this directory (and below)", "这个目录（含子目录）以后都允许新开会话")
	}
	return false, ask, s.refusal(&a)
}

// refused 报告这次请求是不是已经问过、没有得到同意。
func (a *Ask) refused() bool { return a.State == askDeclined || a.State == askUnseen }

// Consent 记下用户在确认框里的选择。同意时返回空，原请求可以重发；否则返回给 agent 的说明。
func (s *State) Consent(id, choice string) string {
	s.Sweep()
	a := s.Asks[id]
	if a == nil || a.State != askOpen {
		return s.t("This confirmation has expired. Ask the user before trying again.", "这次确认已经过期。再试之前先问用户。")
	}
	what := a.Peer
	if a.Kind == askSpawn {
		what = AgentName(a.Agent)
	}
	what += " (" + a.Dir + ")"
	if choice == proto.Unseen { // 不是用户的决定，记在发起方名下
		a.State, a.At = askUnseen, s.now()
		s.log("unseen", a.Session, what, "")
		return s.refusal(a)
	}
	if x := s.Sessions[a.Session]; x != nil {
		what = s.short(x) + " → " + what
	}
	switch {
	case choice == proto.Once:
		a.State, a.At = askGranted, s.now()
		s.log("approve", "user", what, "")
		return ""
	case choice == proto.Always && !broad(a.DirKey):
		if a.Kind == askRead {
			s.Shared = setDir(s.Shared, a.DirKey, true)
			s.log("share", "user", a.DirKey, "")
		} else {
			s.SpawnAllowed = setDir(s.SpawnAllowed, a.DirKey, true)
			s.log("allow_spawn", "user", a.DirKey, "")
		}
		delete(s.Asks, id)
		return ""
	}
	a.State, a.At = askDeclined, s.now()
	s.log("decline", "user", what, "")
	return s.refusal(a)
}

// unseen 是确认框没给用户看到时的说明。桌面端只在用户自己发话的那一轮里弹确认框，
// 所以被别的 agent 唤醒、或由别的会话发起的那一轮里会这样。
func (s *State) unseen() string {
	return s.t(
		"Nothing was done, and the user has not seen the question: this app closed it right away. Apps show it only in a turn that the user started by writing in this chat, not in one started by another agent, another session or a schedule. Tell the user so. When they write here again, repeat this call and the question will appear. If it is closed again even then, this app cannot show it in its current mode, and only the command below is left.",
		"什么都没有做，用户也没有看到确认框：应用一收到就把它关掉了。应用只在用户自己在这个对话里发话的那一轮里弹确认框，由别的 agent、别的会话或定时任务引起的轮次里不弹。请把这一点告诉用户；用户在这里回话以后，再调用一次就会弹出来。如果那时还是被关掉，说明应用在当前模式下弹不了，只能用下面的命令。",
	)
}

// refusal 是不能照做时给 agent 的说明。
func (s *State) refusal(a *Ask) string {
	if a.Kind == askRead {
		lead := s.t("Reading transcripts is not enabled for this directory.", "用户没有允许读取这个目录里的对话。")
		switch a.State {
		case askUnseen:
			lead = s.unseen()
		case askDeclined:
			lead = s.t(
				"The user did not approve reading conversations in this directory (declined, or no answer). Do not ask again until the user brings it up.",
				"用户没有同意读取这个目录里的对话（点了拒绝，或没有回应）。用户再次提起之前不要重试。",
			)
		}
		return lead + fmt.Sprintf(s.t(
			" Do not change this setting yourself. Use swarm_send to ask the peer directly, or tell the user they can allow it in a terminal:  swarm-bridge share \"%s\"",
			"不要自己改这项设置。可以改用 swarm_send 直接问对方，或者告诉用户可以在终端里放行：  swarm-bridge share \"%s\"",
		), a.Dir)
	}
	lead := fmt.Sprintf(s.t("Spawning new sessions is not enabled for %s.", "%s 没有开启新开会话。"), a.Dir)
	switch a.State {
	case askUnseen:
		lead = s.unseen()
	case askDeclined:
		lead = fmt.Sprintf(s.t(
			"The user did not approve a new session in %s (declined, or no answer). Do not ask again until the user brings it up.",
			"用户没有同意在 %s 新开会话（点了拒绝，或没有回应）。用户再次提起之前不要重试。",
		), a.Dir)
	}
	return lead + fmt.Sprintf(s.t(
		" Do not start the agent another way (no direct codex/claude/Antigravity launch) and do not change this setting yourself. Tell the user they can either:\n1. Allow it for this directory, then ask again:  swarm-bridge allow-spawn \"%[1]s\"\n2. Start it themselves:  swarm-bridge spawn %[2]s \"%[1]s\" \"<task>\"",
		"不要换别的方式启动 agent（不要直接运行 codex、claude 或调用 Antigravity），也不要自己改这项设置。请告诉用户可以二选一：\n1. 对这个目录开启后再让我试一次：  swarm-bridge allow-spawn \"%[1]s\"\n2. 自己启动：  swarm-bridge spawn %[2]s \"%[1]s\" \"<任务>\"",
	), a.Dir, a.Agent)
}

// spawnText 是新开会话的确认框正文。目录和 agent 由中枢填写，任务是 agent 写的，只能待在引号里。
func (s *State) spawnText(from *Session, agent, dir, dirKey, env, prompt string) string {
	lead := s.t("%s wants to start a new %s session in the background.", "%s 想在后台新开一个 %s 会话。")
	if agent == "antigravity" { // 只有它会在应用里打开一个看得见的对话
		lead = s.t("%s wants to start a new %s session.", "%s 想新开一个 %s 会话。")
	}
	return fmt.Sprintf(lead+s.t("\nDirectory: %s\nTask it wrote: %s", "\n目录：%s\n它写的任务：%s"),
		s.who(from.Key), AgentName(agent), s.place(dir, dirKey, env), s.excerpt(prompt))
}

// readText 是读对话的确认框正文。
func (s *State) readText(from, t *Session) string {
	text := fmt.Sprintf(s.t(
		"%s wants to read the recent conversation of %s.\nDirectory: %s",
		"%s 想读取 %s 最近的对话。\n目录：%s",
	), s.who(from.Key), s.who(t.Key), s.place(t.Cwd, t.CwdKey, t.Env))
	if g := oneLine(t.quoted()); g != "" {
		text += s.t("\nThat session's stated goal: \"", "\n对方自述在做：「") + g + s.t("\"", "」")
	}
	return text
}

// place 写出目录和它所在的环境。路径经过符号链接时把真实位置也写出来：放行针对的是真实位置。
func (s *State) place(dir, key, env string) string {
	p := oneLine(dir) + s.t(" (", "（") + EnvName(env) + s.t(")", "）")
	if c := (paths.Ctx{Env: env}); key != "" && c.Key(dir) != key {
		p += s.t(", actually at ", "，实际位置是 ") + oneLine(keyPath(key))
	}
	return p
}

// excerpt 引用 agent 写的任务：压成一行，太长只留开头并说明总长度。
func (s *State) excerpt(text string) string {
	text = strings.NewReplacer("「", "『", "」", "』", `"`, "'").Replace(oneLine(text))
	r, note := []rune(text), ""
	if len(r) > maxAskTask {
		note = fmt.Sprintf(s.t(" (first %d of %d characters)", "（共 %[2]d 字，只显示前 %[1]d 字）"), maxAskTask, len(r))
		text = string(r[:maxAskTask]) + "…"
	}
	return s.t(`"`, "「") + text + s.t(`"`, "」") + note
}

// oneLine 把文字压成一行，并去掉控制字符和看不见的排版字符，免得它在确认框里伪装成别的内容。
func oneLine(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)), " ")
}

// keyPath 去掉 key 里的发行版前缀，只留路径。
func keyPath(key string) string {
	if rest, ok := strings.CutPrefix(key, "wsl:"); ok {
		if _, p, ok := strings.Cut(rest, ":"); ok {
			return p
		}
	}
	return key
}

// broad 报告目录是不是大到不该长期放行：磁盘根、网络共享的根，以及用户主目录和它的上级。
func broad(key string) bool {
	p := strings.ToLower(keyPath(key))
	share := strings.HasPrefix(p, "//")
	if len(p) > 1 && p[1] == ':' {
		p = p[2:]
	}
	parts := strings.FieldsFunc(p, func(r rune) bool { return r == '/' })
	switch {
	case len(parts) == 0:
		return true
	case share, parts[0] == "home", parts[0] == "users":
		return len(parts) <= 2
	}
	return parts[0] == "root" && len(parts) == 1
}

// setDir 把目录加进名单，或从名单里去掉。
func setDir(list []string, dir string, on bool) []string {
	var kept []string
	for _, d := range list {
		if d != dir {
			kept = append(kept, d)
		}
	}
	if on && dir != "" {
		kept = append(kept, dir)
	}
	return kept
}

// spoke 在用户亲自发话时调用：之前没同意过的请求可以重新问了。
func (s *State) spoke(session string) {
	for id, a := range s.Asks {
		if a.Session == session && a.refused() {
			delete(s.Asks, id)
		}
	}
}

func (s *State) sweepAsks() {
	for id, a := range s.Asks {
		ttl := AskTTL
		if a.State == askGranted {
			ttl = grantTTL
		}
		if s.now().Sub(a.At) > ttl {
			delete(s.Asks, id)
		}
	}
}
