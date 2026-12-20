#!/usr/bin/env python3
"""用真实的 Claude Code 验证唤醒和送达。模型接口是本机的假服务，配置在临时目录里，不用任何账号。
用法：python3 -I scripts/e2e_claude.py <swarm-bridge 可执行文件> <claude 可执行文件>"""
import http.server, json, os, queue, shutil, subprocess, sys, tempfile, threading, time

BIN, CLAUDE = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
TMP = tempfile.mkdtemp(prefix="swarm-claude-")
MARK = "Swarm Bridge 消息 msg-"
requests = []  # 主循环发给“模型”的请求体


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
        self.reply(b"{}")

    do_HEAD = do_GET

    def do_POST(self):
        q = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        if "count_tokens" in self.path or not self.path.startswith("/v1/messages"):
            return self.reply(b'{"input_tokens":1}')
        block = {"type": "text", "text": "好的"}
        if q.get("tools"):
            requests.append(q)
            last = json.dumps(q["messages"][-1], ensure_ascii=False)
            if "RUNTOOL" in last and "tool_result" not in last:
                block = {"type": "tool_use", "id": "toolu_%d" % len(requests), "name": "Bash", "input": {"command": "sleep 3", "description": "wait"}}
        stop = "tool_use" if block["type"] == "tool_use" else "end_turn"
        msg = {"id": "msg_%d" % time.time_ns(), "type": "message", "role": "assistant", "model": q.get("model", "m"), "stop_sequence": None,
               "usage": {"input_tokens": 1, "output_tokens": 1}}
        if not q.get("stream"):
            return self.reply(json.dumps({**msg, "content": [block], "stop_reason": stop}).encode())
        start, delta = dict(block), None
        if block["type"] == "text":
            start["text"], delta = "", {"type": "text_delta", "text": block["text"]}
        else:
            start["input"], delta = {}, {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}
        events = [{"type": "message_start", "message": {**msg, "content": [], "stop_reason": None}},
                  {"type": "content_block_start", "index": 0, "content_block": start},
                  {"type": "content_block_delta", "index": 0, "delta": delta},
                  {"type": "content_block_stop", "index": 0},
                  {"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None}, "usage": {"output_tokens": 1}},
                  {"type": "message_stop"}]
        self.reply("".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in events).encode(), "text/event-stream")


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), API)
threading.Thread(target=server.serve_forever, daemon=True).start()

HOME, STATE, WORK = TMP + "/home", TMP + "/state", TMP + "/work"
for d in (HOME + "/.claude", WORK):
    os.makedirs(d)
# 从零构造环境：不带本机任何 Claude 的变量、令牌和配置
ENV = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": HOME, "CLAUDE_CONFIG_DIR": HOME + "/.claude", "SWARM_BRIDGE_HOME": STATE,
       "ANTHROPIC_BASE_URL": "http://127.0.0.1:%d" % server.server_port, "ANTHROPIC_API_KEY": "sk-ant-dummy-for-local-mock",
       "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1", "DISABLE_AUTOUPDATER": "1", "DISABLE_TELEMETRY": "1", "DISABLE_ERROR_REPORTING": "1",
       "WSL_DISTRO_NAME": "Test", "NO_PROXY": "127.0.0.1,localhost", "SWARM_BRIDGE_LANG": "zh"}
# 桌面端就是用流式输入输出跑 Claude Code 的，并把入口标成 claude-desktop
DESKTOP = {**ENV, "CLAUDE_CODE_ENTRYPOINT": "claude-desktop"}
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
    return subprocess.run([BIN, *args], input=None if payload is None else json.dumps(payload), env=ENV, capture_output=True, text=True, timeout=30).stdout


def state():
    try:
        return json.load(open(STATE + "/state.json"))
    except (OSError, ValueError):
        return {}


def listeners():
    return subprocess.run(["pgrep", "-af", "^" + STATE + "/bin/swarm-bridge listen"], capture_output=True, text=True).stdout.strip()


def seen(text):
    return sum(text in json.dumps(q["messages"], ensure_ascii=False) for q in requests)


ARGS = ["--mcp-config", HOME + "/.claude.json", "--allowedTools", "Bash", "--model", "claude-sonnet-4-5"]
proc = None
try:
    ours("install", "--no-wsl")
    proc = subprocess.Popen([CLAUDE, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", *ARGS],
                            cwd=WORK, env=DESKTOP, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    events, errs = queue.Queue(), []
    threading.Thread(target=lambda: [events.put(json.loads(l)) for l in proc.stdout if l.startswith("{")], daemon=True).start()
    threading.Thread(target=lambda: errs.extend(proc.stderr), daemon=True).start()

    def say(text):
        proc.stdin.write(json.dumps({"type": "user", "message": {"role": "user", "content": text}}) + "\n")
        proc.stdin.flush()

    def turn(secs=30):
        """读到这一轮结束"""
        end = time.time() + secs
        while time.time() < end:
            try:
                e = events.get(timeout=max(0.1, end - time.time()))
            except queue.Empty:
                break
            if e.get("type") == "result":
                return e
        return None

    say("帮我看看")
    first = turn(60)
    check("Claude Code 跑完一轮", first is not None and not first.get("is_error"), (first, "".join(errs)[-600:]))
    sid = first["session_id"]
    check("MCP 工具对模型可见", "mcp__swarm__swarm_send" in json.dumps(requests[0], ensure_ascii=False), [t["name"] for t in requests[0]["tools"]])
    me = wait_for(lambda: state().get("Sessions", {}).get("claude:" + sid))
    check("会话登记到中枢，代号进了上下文", me and seen("本会话代号 " + me["Code"]) > 0, me)
    check("这一轮结束后有监听进程在等", wait_for(listeners), listeners())

    other = ours("hook", "codex", payload={"hook_event_name": "SessionStart", "session_id": "cx", "cwd": WORK})
    other = other.split("本会话代号 ")[1][:4]

    def send(text):
        return json.loads(ours("rpc", payload={"op": "send", "me": other, "to": me["Code"], "text": text}))["text"]

    for i, label in enumerate(("第一次", "第二次")):
        n = len(requests)
        t = time.time()
        send(f"唤醒内容{i}")
        woke = turn(20)
        ms = (time.time() - t) * 1000
        check(f"{label}：空闲会话被唤醒并处理消息（{ms:.0f} ms）", woke is not None and len(requests) > n and seen(f"唤醒内容{i}") > 0, (woke, len(requests) - n, listeners(), "".join(errs)[-600:]))
        wait_for(listeners)
    check("唤醒带的是本程序的说明，不是默认的 Stop hook 字样", seen("Swarm Bridge 送来另一个 agent 会话的消息") > 0 and seen("Stop hook") == 0, [json.dumps(q["messages"][-1], ensure_ascii=False)[:500] for q in requests[1:2]])
    x = state()["Sessions"]["claude:" + sid]
    check("唤醒不算用户输入：目标没变，转发计数没清零", x["Title"] == "帮我看看" and x["Hops"] >= 1, (x["Title"], x["Hops"]))
    st = [m["Status"] for m in state()["Messages"].values()]
    check("两条消息都记为已送达", st == ["delivered", "delivered"], st)

    say("RUNTOOL 跑个命令")
    wait_for(lambda: state()["Sessions"]["claude:" + sid]["State"] == "running")
    time.sleep(1)
    out = send("忙时内容")
    done = turn(30)
    check("忙时排队，在工具结果后带进同一轮", "正忙" in out and done is not None and seen("忙时内容") > 0, (out, done))
    time.sleep(2)
    check("忙时送达后不会再唤醒一次", turn(2) is None)

    wait_for(listeners)
    t = time.time()
    proc.terminate()  # 应用关掉会话
    try:
        proc.wait(timeout=20)
        took = time.time() - t
    except subprocess.TimeoutExpired:
        took = None
    check(f"结束会话进程时 Claude Code 立刻退出（{'超过 20' if took is None else round(took, 1)} 秒），监听进程跟着退出", took is not None and took < 8 and wait_for(lambda: not listeners(), 6), listeners())

    t = time.time()
    try:
        r = subprocess.run([CLAUDE, "-p", "一次性任务", *ARGS], cwd=WORK, env=ENV, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=45)
        took, rc = time.time() - t, r.returncode
    except subprocess.TimeoutExpired:
        took, rc = None, None
    check(f"claude -p 一次性运行不被监听进程拖住（{'超过 45' if took is None else round(took, 1)} 秒）", took is not None and took < 30 and rc == 0, rc)
finally:
    if proc and proc.poll() is None:
        proc.kill()
    print("Claude 退出后还在的监听进程：", listeners() or "无")
    ours("stop")
    check("停掉中枢后监听进程都退出", wait_for(lambda: not listeners(), 45), listeners())
    server.shutdown()
    shutil.rmtree(TMP, ignore_errors=True)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
