// Package proto 是 hook、MCP、命令行和中枢之间传递的数据。
package proto

import "regexp"

type File struct {
	Key  string `json:"key"`            // 跨环境归一后的路径
	Path string `json:"path"`           // 给人看的原始路径
	Repo string `json:"repo,omitempty"` // git 公共目录的 key
	Rel  string `json:"rel,omitempty"`  // 仓库内相对路径
	Tree string `json:"tree,omitempty"` // 工作目录根的 key
}

// 事件种类
const (
	SessionStart = "session_start"
	Prompt       = "prompt"
	PreEdit      = "pre_edit"
	PostEdit     = "post_edit"
	PreShell     = "pre_shell"
	PostShell    = "post_shell"
	Touch        = "touch" // 只刷新活动时间、取走待发提醒
	Waiting      = "waiting"
	Stop         = "stop"
	SessionEnd   = "session_end"
)

type Event struct {
	Kind    string `json:"kind"`
	Agent   string `json:"agent"`
	Env     string `json:"env"`
	Session string `json:"session"`
	Cwd     string `json:"cwd,omitempty"`
	CwdKey  string `json:"cwdKey,omitempty"`
	Tree    string `json:"tree,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Title   string `json:"title,omitempty"`
	ToolUse string `json:"toolUse,omitempty"`
	Files   []File `json:"files,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
	CanNote bool   `json:"canNote,omitempty"` // 这个回调能否把提醒带给 agent
	// Transcript 是会话记录文件。
	Transcript string `json:"transcript,omitempty"`
	// Ephemeral 表示一次性会话（Codex 桌面端生成“下一句建议”之类的后台请求）。
	Ephemeral   bool `json:"ephemeral,omitempty"`
	CanInbox    bool `json:"canInbox,omitempty"`    // 这个回调能否带上收到的消息
	Injected    bool `json:"injected,omitempty"`    // 这次提示是本程序送进去的消息，不是用户输入
	Interrupted bool `json:"interrupted,omitempty"` // 用户主动打断了这一轮
}

type Request struct {
	Op     string            `json:"op"`
	Event  *Event            `json:"event,omitempty"`
	Tree   string            `json:"tree,omitempty"`
	Sig    string            `json:"sig,omitempty"`
	Desc   string            `json:"desc,omitempty"`
	Keys   []string          `json:"keys,omitempty"`
	Clean  []string          `json:"clean,omitempty"`
	Stamps map[string]string `json:"stamps,omitempty"`
	Ticket string            `json:"ticket,omitempty"`
	Reason string            `json:"reason,omitempty"`
	Me     string            `json:"me,omitempty"`
	Goal   string            `json:"goal,omitempty"`
	Path   string            `json:"path,omitempty"`
	Secs   int               `json:"secs,omitempty"`

	To        string `json:"to,omitempty"`
	Text      string `json:"text,omitempty"`
	WantReply bool   `json:"wantReply,omitempty"`
	Msg       string `json:"msg,omitempty"`
	Listener  string `json:"listener,omitempty"`
	NoSpawn   bool   `json:"noSpawn,omitempty"` // 中枢没在运行就算了，不要拉起来
	Lang      string `json:"lang,omitempty"`    // 调用方期望的语言（en | zh）

	// Cross-agent session spawn fields
	Agent    string `json:"agent,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Title    string `json:"title,omitempty"`
	SpawnID  string `json:"spawnId,omitempty"`
	SpawnOK  bool   `json:"spawnOk,omitempty"`
	ByUser   bool   `json:"byUser,omitempty"` // 直接由用户从 CLI 发起
}

type Response struct {
	Deny     string            `json:"deny,omitempty"`
	Notes    []string          `json:"notes,omitempty"`
	Text     string            `json:"text,omitempty"`
	Watch    []File            `json:"watch,omitempty"`
	Files    []File            `json:"files,omitempty"`
	Baseline map[string]string `json:"baseline,omitempty"`
	Err      string            `json:"err,omitempty"`
	Stop     string            `json:"stop,omitempty"`    // 监听进程该退出了
	Session  string            `json:"session,omitempty"` // deliver：消息该送给哪个会话
	Ids      []string          `json:"ids,omitempty"`

	// Cross-agent session spawn response fields
	SpawnID     string `json:"spawnId,omitempty"`
	SpawnMode   string `json:"spawnMode,omitempty"`   // "local" | "sidecar"
	SpawnPrompt string `json:"spawnPrompt,omitempty"` // framed prompt ready for execution
	SpawnDir    string `json:"spawnDir,omitempty"`
	SpawnTitle  string `json:"spawnTitle,omitempty"`
}

// Defang 让别处来的文字不能冒充系统提示的标签。
func Defang(s string) string {
	return systemTag.ReplaceAllString(s, "‹${1}system-reminder")
}

var systemTag = regexp.MustCompile(`(?i)<(\s*/?\s*)system-reminder`)
