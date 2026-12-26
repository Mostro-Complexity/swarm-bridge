package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

type msg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"` // 只有客户端回答我们的请求时才有
}

// newest 是我们认识的最新协议版本。确认框（elicitation/create）是服务端发给客户端的请求，
// 再新的版本改了这类请求的做法，所以客户端要更新的版本时只答应到这个。
const newest = "2025-11-25"

// askWait 是最多等用户多久。要短于中枢的 hub.AskTTL，也要短于 Claude 对本地 MCP 工具 30 分钟的空闲上限。
var askWait = 10 * time.Minute

// glance 是人看见确认框再作答至少要花的时间。比这还快的“没同意”是应用自己回的，用户没有看到。
var glance = time.Second

// conn 是和一个客户端的连接。大多数时候是客户端发请求、我们回答；弹确认框时反过来。
type conn struct {
	cfg config.Client

	outMu sync.Mutex // 单独一把锁：客户端读得慢时，不能连带卡住取消请求
	out   io.Writer

	mu       sync.Mutex
	seq      int
	answers  map[string]chan json.RawMessage // 我们发出去、还没收到回答的请求
	calls    map[string]context.CancelFunc   // 正在执行、客户端还在等结果的工具调用
	canAsk   bool                            // 客户端声明过能弹确认框
	titled   bool                            // 选项用 oneOf 写法（2025-11-25 起），否则用 enumNames
	finished sync.WaitGroup
}

func (c *conn) write(m map[string]any) {
	m["jsonrpc"] = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	c.outMu.Lock()
	defer c.outMu.Unlock()
	_, _ = c.out.Write(append(b, '\n'))
}

func (c *conn) reply(id json.RawMessage, key string, v any) {
	c.write(map[string]any{"id": id, key: v})
}

// Serve 读写换行分隔的 JSON-RPC，直到客户端断开。
func Serve(in io.Reader, out io.Writer) error {
	c := &conn{cfg: config.Load(), out: out, answers: map[string]chan json.RawMessage{}, calls: map[string]context.CancelFunc{}}
	// 客户端断开时，还开着的确认框一律算没有同意，进程才能退出。
	all, hangUp := context.WithCancel(context.Background())
	defer c.finished.Wait()
	defer hangUp()
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method == "":
			c.answered(m)
		case len(m.ID) == 0:
			if m.Method == "notifications/cancelled" {
				c.cancelled(m.Params)
			}
		default:
			c.request(all, m)
		}
	}
	return sc.Err()
}

func (c *conn) request(all context.Context, m msg) {
	switch m.Method {
	case "initialize":
		c.reply(m.ID, "result", c.initialize(m.Params))
	case "ping":
		c.reply(m.ID, "result", map[string]any{})
	case "tools/list":
		c.reply(m.ID, "result", map[string]any{"tools": toolsFor(i18n.Resolve(c.cfg.Lang))})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(m.Params, &p)
		ctx, cancel := context.WithCancel(all)
		key := string(m.ID)
		c.mu.Lock()
		c.calls[key] = cancel
		c.mu.Unlock()
		c.finished.Add(1)
		go func() {
			defer c.finished.Done()
			text, err := call(c.cfg, p.Name, p.Arguments, c.confirm(ctx))
			if err != nil {
				text = i18n.TL(c.cfg.Lang, "Swarm Bridge hub not reachable: ", "Swarm Bridge 中枢没有响应：") + err.Error()
			}
			c.mu.Lock()
			_, wanted := c.calls[key]
			delete(c.calls, key)
			c.mu.Unlock()
			cancel()
			if wanted { // 客户端取消了的调用不用回答
				c.reply(m.ID, "result", map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil})
			}
		}()
	default:
		c.reply(m.ID, "error", map[string]any{"code": -32601, "message": "method not found"})
	}
}

func (c *conn) initialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Elicitation map[string]json.RawMessage `json:"elicitation"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(params, &p)
	version := p.ProtocolVersion
	if version == "" {
		version = "2025-06-18"
	}
	version = min(version, newest) // 版本号是日期，可以直接比较
	// 声明里什么都不写也表示支持表单；只写了 url 就是只能打开网页，不能给选项。
	e := p.Capabilities.Elicitation
	_, form := e["form"]
	c.mu.Lock()
	c.canAsk = e != nil && (len(e) == 0 || form)
	c.titled = version >= newest
	c.mu.Unlock()
	return map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}},
		"serverInfo": map[string]any{"name": "swarm-bridge", "version": config.Version}}
}

// answered 收下客户端对我们请求的回答。出错的回答没有 result，按没有同意处理。
func (c *conn) answered(m msg) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.answers[string(m.ID)]; ch != nil {
		delete(c.answers, string(m.ID))
		ch <- m.Result
	}
}

// cancelled 在客户端取消一次工具调用时（比如用户按了停止）把它的确认框也收掉。
func (c *conn) cancelled(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	_ = json.Unmarshal(params, &p)
	c.mu.Lock()
	defer c.mu.Unlock()
	if cancel := c.calls[string(p.RequestID)]; cancel != nil {
		delete(c.calls, string(p.RequestID))
		cancel()
	}
}

// confirm 返回这次工具调用用来问用户的函数；客户端弹不了确认框时返回 nil。
func (c *conn) confirm(ctx context.Context) func(proto.Ask) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.canAsk {
		return nil
	}
	titled := c.titled
	return func(a proto.Ask) string {
		ctx, cancel := context.WithTimeout(ctx, askWait)
		defer cancel()
		ch := make(chan json.RawMessage, 1)
		c.mu.Lock()
		c.seq++
		id := fmt.Sprintf("swarm-ask-%d", c.seq)
		key := `"` + id + `"`
		c.answers[key] = ch
		c.mu.Unlock()
		c.write(map[string]any{"id": id, "method": "elicitation/create", "params": form(a, titled, i18n.Resolve(c.cfg.Lang))})
		asked := time.Now()
		select {
		case r := <-ch:
			if ctx.Err() == nil {
				d := choice(r, a)
				if d == "" && time.Since(asked) < glance {
					return proto.Unseen
				}
				return d
			}
		case <-ctx.Done():
			c.mu.Lock()
			delete(c.answers, key)
			c.mu.Unlock()
			c.write(map[string]any{"method": "notifications/cancelled", "params": map[string]any{"requestId": id, "reason": "no longer waiting for the user"}})
		}
		return ""
	}
}

// form 是确认框的内容。必须有一个必填的选项：有的客户端在完全放行的模式下会替用户同意空白的确认框，
// 只有真的选了某一项才能说明有人看过。
func form(a proto.Ask, titled bool, lang string) map[string]any {
	field := map[string]any{"type": "string", "title": i18n.TL(lang, "Allow this?", "允许吗？")}
	values, names := []string{proto.Once}, []string{a.Once}
	if a.Always != "" {
		values, names = append(values, proto.Always), append(names, a.Always)
	}
	if titled {
		var options []any
		for i, v := range values {
			options = append(options, map[string]any{"const": v, "title": names[i]})
		}
		field["oneOf"] = options
	} else {
		field["enum"], field["enumNames"] = values, names
	}
	return map[string]any{"message": a.Text, "requestedSchema": obj(map[string]any{"decision": field}, "decision")}
}

// choice 读出用户的选择。只有明确同意、而且选的是我们给出的选项才算数。
func choice(raw json.RawMessage, a proto.Ask) string {
	var r struct {
		Action  string `json:"action"`
		Content struct {
			Decision string `json:"decision"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Action != "accept" {
		return ""
	}
	if d := r.Content.Decision; d == proto.Once || (d == proto.Always && a.Always != "") {
		return d
	}
	return ""
}
