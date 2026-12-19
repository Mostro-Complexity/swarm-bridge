package hub

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/panel"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
	"github.com/Mostro-Complexity/swarm-bridge/internal/transcript"
)

// Info 写在 hub.json 里，客户端靠它找到中枢。
type Info struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
	Version string `json:"version"`
}

var (
	idleExit = 10 * time.Minute
	tick     = time.Minute
)

type server struct {
	mu      sync.Mutex
	st      *State
	file    string
	last    time.Time
	waiting int
	quit    chan struct{}
	addr    string
	panel   string // 面板专用的 token，只能查看、暂停和恢复
}

func (h *server) save() {
	b, err := json.Marshal(h.st)
	if err != nil {
		return
	}
	tmp := h.file + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, h.file)
	}
}

func (h *server) handle(q proto.Request) proto.Response {
	switch {
	case q.Op == "wait" && strings.HasPrefix(q.Ticket, "msg-"):
		return h.waitReply(q)
	case q.Op == "wait":
		return h.wait(q)
	case q.Op == "listen":
		return h.listen(q)
	case q.Op == "deliver":
		return h.deliver(q)
	case q.Op == "read":
		return h.read(q)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = time.Now()
	st := h.st
	var r proto.Response
	needsEvent := q.Op == "event" || q.Op == "candidates" || q.Op == "gate" || q.Op == "baseline" || q.Op == "changed"
	if needsEvent && q.Event == nil {
		return proto.Response{Err: "missing event"}
	}
	switch q.Op {
	case "ping":
		return proto.Response{Text: config.Version}
	case "event":
		r = st.Apply(q.Event)
	case "candidates":
		return proto.Response{Files: st.Candidates(q.Event, q.Tree)}
	case "gate":
		r = st.GitGate(q.Event, q.Sig, q.Desc, q.Keys, q.Clean)
	case "baseline":
		st.Baseline(q.Event, q.Stamps)
	case "changed":
		r = st.Changed(q.Event, q.Keys)
	case "override":
		r.Text = st.Override(q.Ticket, q.Reason)
	case "goal":
		r.Text = st.SetGoal(q.Me, q.Goal)
	case "status":
		return proto.Response{Text: st.Describe(q.Me, q.Path, q.Reason == "full")}
	case "pause", "resume":
		st.Paused = q.Op == "pause"
		st.log(q.Op, "用户", "", "")
		r.Text = map[bool]string{true: "已暂停所有拦截。", false: "已恢复拦截。"}[st.Paused]
	case "exclude", "include":
		var kept []string
		for _, d := range st.Excluded {
			if d != q.Path {
				kept = append(kept, d)
			}
		}
		if q.Op == "exclude" && q.Path != "" {
			kept = append(kept, q.Path)
			for k := range st.Claims {
				if within(k, q.Path) {
					st.release(k)
				}
			}
		}
		st.Excluded = kept
		r.Text = "不参与的目录：" + strings.Join(kept, ", ")
	case "ttl":
		if q.Secs > 0 {
			st.ClaimMinutes = min(q.Secs/60, 24*60)
		}
		r.Text = fmt.Sprintf("占用在 %d 分钟没有新修改后释放。", int(st.claimTTL().Minutes()))
	case "send":
		r.Text = st.Send(q.Me, q.To, q.Text, q.WantReply)
	case "reply":
		r.Text = st.Reply(q.Me, q.Msg, q.Text)
	case "handoff_failed":
		st.HandoffFailed(q.Keys, q.Reason)
	case "panel":
		return proto.Response{Text: "http://" + h.addr + "/panel#" + h.panel}
	case "share", "unshare":
		var kept []string
		for _, d := range st.Shared {
			if d != q.Path {
				kept = append(kept, d)
			}
		}
		if q.Op == "share" && q.Path != "" {
			kept = append(kept, q.Path)
		}
		st.Shared = kept
		st.log(q.Op, "用户", q.Path, "")
		r.Text = "允许别的 agent 读对话内容的目录：" + strings.Join(kept, ", ")
	case "wake":
		if q.Secs != 0 {
			st.WakeHours = max(-1, min(q.Secs/3600, 24))
		}
		if d := st.wakeWindow(); d > 0 {
			r.Text = fmt.Sprintf("空闲不超过 %d 小时的会话会被消息唤醒。", int(d.Hours()))
		} else {
			r.Text = "不唤醒空闲会话，消息只在对方下一次活动时送到。"
		}
	case "expect", "unexpect":
		st.Expect(q.Keys, q.Op == "expect")
	case "stop_hub":
		defer func() { go func() { time.Sleep(100 * time.Millisecond); h.stop() }() }()
		r.Text = "中枢已停止。"
	default:
		return proto.Response{Err: "unknown op " + q.Op}
	}
	h.save()
	return r
}

// poll 反复尝试直到 try 返回 true 或超时；期间中枢不空闲退出。
func (h *server) poll(secs int, try func(last bool) bool) {
	if secs <= 0 {
		secs = 45
	}
	end := time.Now().Add(time.Duration(min(secs, 100)) * time.Second)
	h.mu.Lock()
	h.waiting++
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.waiting--
		h.last = time.Now()
		h.save()
		h.mu.Unlock()
	}()
	for {
		h.mu.Lock()
		done := try(time.Now().After(end))
		h.mu.Unlock()
		if done {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitReply 等一条消息的回复。
func (h *server) waitReply(q proto.Request) (r proto.Response) {
	h.poll(q.Secs, func(last bool) bool {
		text, done := h.st.Answer(q.Ticket)
		switch {
		case done:
			r.Text = text
		case last:
			r.Text = text + "。还没有回复：可以再次调用 swarm_wait，或先做别的，回复会自动送到。"
		}
		return done || last
	})
	return r
}

// listen 是空闲会话的监听进程在等消息。
func (h *server) listen(q proto.Request) (r proto.Response) {
	h.poll(q.Secs, func(last bool) bool {
		texts, ids, stop := h.st.Listen(q.Me, q.Listener)
		r.Stop, r.Ids, r.Text = stop, ids, strings.Join(texts, "\n\n")
		return stop != "" || r.Text != "" || last
	})
	return r
}

// deliver 和 listen 类似，但一个进程管整个环境。它常年在等，所以只有真有会话可唤醒时
// 才算中枢有事做，否则不妨碍空闲退出。
func (h *server) deliver(q proto.Request) (r proto.Response) {
	end := time.Now().Add(time.Duration(min(max(q.Secs, 0), 100)) * time.Second)
	for {
		h.mu.Lock()
		session, texts, ids, quiet := h.st.Deliver(q.Me, q.To, q.Listener)
		if !quiet {
			h.last = time.Now()
		}
		done := len(texts) > 0 || time.Now().After(end)
		if done {
			r.Session, r.Ids, r.Text = session, ids, strings.Join(texts, "\n\n")
			h.save()
		}
		h.mu.Unlock()
		if done {
			return r
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (h *server) read(q proto.Request) proto.Response {
	h.mu.Lock()
	h.last = time.Now()
	agent, env, path, problem := h.st.ReadTarget(q.Me, q.To)
	h.save()
	h.mu.Unlock()
	if problem != "" {
		return proto.Response{Text: problem}
	}
	text, err := transcript.Read(agent, transcript.HostPath(path, env, runtime.GOOS))
	if err != nil {
		return proto.Response{Text: "读不了对方的会话记录：" + err.Error()}
	}
	return proto.Response{Text: text}
}

// wait 轮询直到凭据涉及的文件释放，或超时。
func (h *server) wait(q proto.Request) proto.Response {
	secs := q.Secs
	if secs <= 0 {
		secs = 45
	}
	if secs > 100 {
		secs = 100
	}
	end := time.Now().Add(time.Duration(secs) * time.Second)
	h.mu.Lock()
	h.waiting++
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.waiting--
		h.last = time.Now()
		h.mu.Unlock()
	}()
	for {
		h.mu.Lock()
		held, known, git := h.st.Held(q.Ticket)
		h.mu.Unlock()
		switch {
		case !known:
			return proto.Response{Text: "这个 ticket 不存在或已过期。重新执行被拦下的操作即可。"}
		case git:
			return proto.Response{Text: "git 操作不支持等待：请让对方先提交，或用 swarm_override 说明理由。"}
		case len(held) == 0:
			return proto.Response{Text: "文件已经释放，重新读取后再修改。"}
		case time.Now().After(end):
			return proto.Response{Text: "仍被占用：" + strings.Join(held, "；") + "。可以再次调用 swarm_wait，或先做别的。"}
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (h *server) stop() {
	select {
	case h.quit <- struct{}{}:
	default:
	}
}

// servePanel 提供本地面板。页面本身不含数据，数据接口要面板 token。
func (h *server) servePanel(mux *http.ServeMux) {
	local := func(req *http.Request) bool { return req.Host == h.addr } // 挡 DNS 重绑定
	mux.HandleFunc("GET /panel", func(w http.ResponseWriter, req *http.Request) {
		if !local(req) {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write(panel.Page)
	})
	mux.HandleFunc("POST /panel/rpc", func(w http.ResponseWriter, req *http.Request) {
		if !local(req) || subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+h.panel)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var q proto.Request
		if err := json.NewDecoder(io.LimitReader(req.Body, 4<<10)).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var r proto.Response
		switch q.Op {
		case "snapshot":
			h.mu.Lock()
			h.last = time.Now()
			r.Text = h.st.Snapshot()
			h.mu.Unlock()
		case "pause", "resume":
			r = h.handle(proto.Request{Op: q.Op})
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(r)
	})
}

// Serve 运行中枢直到空闲退出。已有中枢在运行时直接返回。
func Serve() error {
	home := config.Home()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	lk, err := lock(filepath.Join(home, "hub.lock"))
	if err != nil {
		return nil // 已经有一个中枢
	}
	defer lk.Close()

	h := &server{st: &State{}, file: filepath.Join(home, "state.json"), last: time.Now(), quit: make(chan struct{}, 1)}
	if b, err := os.ReadFile(h.file); err == nil {
		if json.Unmarshal(b, h.st) != nil {
			h.st = &State{}
		}
	}
	h.st.init()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	info := Info{Addr: ln.Addr().String(), Token: randID(32), PID: os.Getpid(), Version: config.Version}
	b, _ := json.Marshal(info)
	infoFile := filepath.Join(home, "hub.json")
	if err := os.WriteFile(infoFile, b, 0o600); err != nil {
		return err
	}
	defer os.Remove(infoFile)

	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", func(w http.ResponseWriter, req *http.Request) {
		if subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+info.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var q proto.Request
		if err := json.NewDecoder(io.LimitReader(req.Body, 4<<20)).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(h.handle(q))
	})
	h.addr, h.panel = info.Addr, randID(32)
	h.servePanel(mux)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for range t.C {
			h.mu.Lock()
			h.st.Sweep()
			idle := h.waiting == 0 && len(h.st.Claims) == 0 && time.Since(h.last) > idleExit
			h.save()
			h.mu.Unlock()
			if idle {
				h.stop()
				return
			}
		}
	}()
	go func() { <-h.quit; srv.Close() }()
	if err := srv.Serve(ln); err != http.ErrServerClosed {
		return fmt.Errorf("hub: %w", err)
	}
	return nil
}
