#!/usr/bin/env python3
"""用真实的 codex app-server（桌面端和编辑器扩展背后跑的就是它）验证唤醒。
模型接口是本机的假服务，CODEX_HOME 是临时目录，不用任何账号。
用法：python3 -I scripts/e2e_codex.py <swarm-bridge 可执行文件> <codex 可执行文件>"""
import http.server, json, os, queue, re, shutil, subprocess, sys, tempfile, threading, time

BIN, CODEX = os.path.abspath(sys.argv[1]), os.path.realpath(sys.argv[2])
TMP = tempfile.mkdtemp(prefix="swarm-codex-")
requests = []


class API(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, body, ctype="application/json"):
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.reply(b'{"data":[],"models":[]}')

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.headers.get("Content-Encoding") or not self.path.endswith("/responses"):
            return self.reply(b"{}")
        q = json.loads(raw or b"{}")
        requests.append(q)
        item = {"type": "message", "role": "assistant", "id": "msg_%d" % len(requests), "content": [{"type": "output_text", "text": "好的"}]}
        usage = {"input_tokens": 1, "input_tokens_details": None, "output_tokens": 1, "output_tokens_details": None, "total_tokens": 2}
        rid = "resp_%d" % len(requests)
        events = [{"type": "response.created", "response": {"id": rid}},
                  {"type": "response.output_item.done", "output_index": 0, "item": item},
                  {"type": "response.completed", "response": {"id": rid, "usage": usage}}]
        self.reply("".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in events).encode(), "text/event-stream")


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), API)
threading.Thread(target=server.serve_forever, daemon=True).start()

HOME, STATE, WORK = TMP + "/home", TMP + "/state", TMP + "/work"
CH = HOME + "/.codex"
for d in (CH, WORK):
    os.makedirs(d)
subprocess.run(["git", "init", "-q", WORK], check=True)
ENV = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": HOME, "CODEX_HOME": CH, "SWARM_BRIDGE_HOME": STATE,
       "MOCK_KEY": "dummy-for-local-mock", "WSL_DISTRO_NAME": "Test", "NO_PROXY": "127.0.0.1,localhost", "RUST_LOG": "warn", "SWARM_BRIDGE_LANG": "zh"}
open(CH + "/config.toml", "w").write(f'''model = "gpt-5"
model_provider = "mock"
approval_policy = "never"
sandbox_mode = "read-only"
check_for_update_on_startup = false

[analytics]
enabled = false

[model_providers.mock]
name = "mock"
base_url = "http://127.0.0.1:{server.server_port}/v1"
env_key = "MOCK_KEY"
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 0

[projects."{WORK}"]
trust_level = "trusted"
''')
failures = []


def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:900])


def wait_for(fn, secs=15):
    end = time.time() + secs
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.1)
    return fn()


def ours(*args, payload=None):
    return subprocess.run([BIN, *args], input=None if payload is None else json.dumps(payload), env=ENV, capture_output=True, text=True, timeout=60).stdout


def state():
    try:
        return json.load(open(STATE + "/state.json"))
    except (OSError, ValueError):
        return {}


def listeners():
    return subprocess.run(["pgrep", "-af", "^" + STATE + "/bin/swarm-bridge listen"], capture_output=True, text=True).stdout.strip()


def seen(text):
    return sum(text in json.dumps(q.get("input"), ensure_ascii=False) for q in requests)


class AppServer:
    def __init__(self):
        self.p = subprocess.Popen([CODEX, "app-server"], cwd=WORK, env=ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.q, self.n, self.err, self.log = queue.Queue(), 0, [], []
        threading.Thread(target=lambda: [self.q.put(json.loads(l)) for l in self.p.stdout if l.startswith("{")], daemon=True).start()
        threading.Thread(target=lambda: self.err.extend(self.p.stderr), daemon=True).start()
        self.call("initialize", {"clientInfo": {"name": "swarm-test", "version": "0"}})
        self.send({"method": "initialized"})

    def send(self, m):
        self.p.stdin.write(json.dumps(m) + "\n")
        self.p.stdin.flush()

    def next(self, secs):
        try:
            m = self.q.get(timeout=secs)
        except queue.Empty:
            return None
        self.log.append(m.get("method") or m.get("id"))
        return m

    def call(self, method, params, secs=30):
        self.n += 1
        self.send({"id": self.n, "method": method, "params": params})
        end = time.time() + secs
        while time.time() < end:
            m = self.next(max(0.1, end - time.time()))
            if m and m.get("id") == self.n and "method" not in m:
                if "error" in m:
                    raise RuntimeError(f"{method}: {m['error']}")
                return m["result"]
        raise RuntimeError(method + " 超时 " + "".join(self.err)[-400:])

    def until(self, method, secs=30):
        end = time.time() + secs
        while time.time() < end:
            m = self.next(max(0.1, end - time.time()))
            if m and m.get("method") == method:
                return m
        return None

    def close(self):
        self.p.kill()
        self.p.wait()


def our_hooks(app):
    return [h for d in app.call("hooks/list", {"cwds": [WORK]})["data"] for h in d["hooks"] if "swarm-bridge" in h.get("command", "")]


app = None
try:
    ours("install", "--no-wsl", "--agents", "codex")
    # 临时配置里替测试用户信任这几个 hook（只是这份用完即删的配置）
    app = AppServer()
    hooks = our_hooks(app)
    app.close()
    check("codex 认得我们的 hook", len(hooks) == 7, hooks[:1])
    with open(CH + "/config.toml", "a") as f:
        for h in hooks:
            f.write(f'\n[hooks.state.{json.dumps(h["key"])}]\ntrusted_hash = {json.dumps(h["currentHash"])}\n')
    app = AppServer()
    st = [h["trustStatus"] for h in our_hooks(app)]
    check("hook 已信任", st == ["trusted"] * 7, st)

    tid = app.call("thread/start", {"cwd": WORK})["thread"]["id"]
    app.call("turn/start", {"threadId": tid, "input": [{"type": "text", "text": "帮我看看"}]})
    done = app.until("turn/completed", 40)
    check("codex 跑完一轮", done is not None and requests, ("".join(app.err)[-500:], app.log[-10:]))
    key = "codex:" + tid
    me = wait_for(lambda: state().get("Sessions", {}).get(key))
    check("会话登记到中枢，代号进了上下文", me and seen("本会话代号 " + me["Code"]) > 0, (me, list(state().get("Sessions", {}))))
    check("这一轮结束后有监听进程在等", wait_for(listeners), (listeners(), open(STATE + "/hook.log").read() if os.path.exists(STATE + "/hook.log") else ""))

    other = ours("hook", "claude", payload={"hook_event_name": "SessionStart", "session_id": "cl", "cwd": WORK}).split("本会话代号 ")[1][:4]

    def send(text):
        return json.loads(ours("rpc", payload={"op": "send", "me": other, "to": me["Code"], "text": text}))["text"]

    for i, label in enumerate(("第一次", "第二次")):
        t = time.time()
        send(f"唤醒内容{i}")
        woke = app.until("turn/completed", 25)
        ms = (time.time() - t) * 1000
        msgs = [(m["Status"], m.get("Note")) for m in state().get("Messages", {}).values()]
        check(f"{label}：codex queue 排进去的消息被 app-server 取走并处理（{ms:.0f} ms）", woke is not None and seen(f"唤醒内容{i}") > 0, (woke, msgs, app.log[-8:], "".join(app.err)[-500:]))
        wait_for(listeners)
    x = state()["Sessions"][key]
    check("唤醒不算用户输入：目标没变，转发计数没清零", x["Title"] == "帮我看看" and x["Hops"] >= 1, (x["Title"], x["Hops"]))
    st = [m["Status"] for m in state()["Messages"].values()]
    check("两条消息都记为已送达", st == ["delivered", "delivered"], st)
    check("送达后没有多余的轮次", app.until("turn/started", 3) is None)

    # 一次性会话（桌面端生成“下一句建议”就用它）不该冒充成一个会话。
    eid = app.call("thread/start", {"cwd": WORK, "ephemeral": True})["thread"]["id"]
    app.call("turn/start", {"threadId": eid, "input": [{"type": "text", "text": "一次性请求"}]})
    app.until("turn/completed", 40)
    time.sleep(1.5)
    e = state().get("Sessions", {}).get("codex:" + eid)
    check("一次性会话的 hook 确实跑过", e is not None, list(state().get("Sessions", {})))
    if e:
        listed = json.loads(ours("rpc", payload={"op": "status", "full": True}))["text"]
        check("一次性会话不出现在状态里", e["Code"] not in listed and me["Code"] in listed, listed)
        check("没给它注入引导语", seen("本会话代号 " + e["Code"]) == 0)
        check("没给它起监听进程", eid not in listeners(), listeners())
finally:
    if app:
        app.close()
    ours("stop")
    check("停掉中枢后监听进程都退出", wait_for(lambda: not listeners(), 45), listeners())
    server.shutdown()
    subprocess.run([CODEX, "app-server", "daemon", "stop"], env=ENV, capture_output=True, timeout=20)
    shutil.rmtree(TMP, ignore_errors=True)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
