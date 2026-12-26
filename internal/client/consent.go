package client

import "github.com/Mostro-Complexity/swarm-bridge/internal/proto"

// Confirm 把确认框给用户看，返回结果：proto.Once、proto.Always、proto.Unseen，或空（没有同意）。
type Confirm func(proto.Ask) string

// WithConsent 用 call 发请求 q。中枢说这件事要用户点头、而调用方又能弹确认框时，先问用户，
// 把选择交给中枢；同意了就把原请求重发一次。没同意时返回中枢写给 agent 的说明。
func WithConsent(call func(proto.Request) (proto.Response, error), q proto.Request, confirm Confirm) (proto.Response, error) {
	r, err := call(q)
	if err != nil || r.Ask == nil || confirm == nil {
		return r, err
	}
	c, err := call(proto.Request{Op: "consent", Ticket: r.Ask.ID, Choice: confirm(*r.Ask), Lang: q.Lang})
	if err != nil || c.Text != "" {
		return c, err
	}
	return call(q)
}
