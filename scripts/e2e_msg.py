#!/usr/bin/env python3
"""消息端到端测试：真实的中枢、监听进程、MCP 服务器和面板，codex 与 agentapi 用假命令代替。
用法：python3 -I scripts/e2e_msg.py <可执行文件>"""
import json, os, re, shutil, subprocess, sys, tempfile, time, urllib.error, urllib.request

BIN = os.path.abspath(sys.argv[1])
TMP = tempfile.mkdtemp(prefix="swarm-msg-")
# 用自己的一份程序：并行跑别的测试时，按路径查找和结束进程不会牵连到对方。
BIN = shutil.copy(BIN, TMP + "/swarm-bridge")
REPO = TMP + "/repo"
SENT = TMP + "/sent.jsonl"
FAKE = TMP + "/fake"
os.makedirs(REPO)
os.makedirs(FAKE)
for name in ("codex", "agentapi"):
    open(f"{FAKE}/{name}", "w").write(
        "#!/usr/bin/env python3\nimport json,sys\n"
        f"open({SENT!r},'a').write(json.dumps([{name!r}]+sys.argv[1:])+'\\n')\n"
        f"sys.exit(1 if __import__('os').path.exists({TMP + '/fail-' + name!r}) else 0)\n")
    os.chmod(f"{FAKE}/{name}", 0o755)
ENV = dict(os.environ, SWARM_BRIDGE_HOME=TMP + "/state", WSL_DISTRO_NAME="Test", SWARM_BRIDGE_CODEX=FAKE + "/codex",
           PATH=FAKE + ":" + os.environ["PATH"], SWARM_BRIDGE_NO_BROWSER="1", SWARM_BRIDGE_NO_UPDATE_CHECK="1", CLAUDE_CODE_ENTRYPOINT="cli", SWARM_BRIDGE_LANG="zh")
subprocess.run(["git", "init", "-q", REPO], check=True)
failures = []
listeners = []


def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:700])
        if os.path.exists(TMP + "/state/hook.log"):
            print("      hook.log:", open(TMP + "/state/hook.log").read()[-600:])
        if os.path.exists(TMP + "/side.log"):
            print("      side.log:", open(TMP + "/side.log").read()[-600:].replace("\n", " | "))
        if os.path.exists(TMP + "/state/state.json"):
            st = json.load(open(TMP + "/state/state.json"))
            print("      state:", {v["Code"]: (v["Agent"], v["State"]) for v in st["Sessions"].values()}, {k: v["Status"] for k, v in st["Messages"].items()}, {k[:14]: v["Seen"][11:23] for k, v in st["Listeners"].items()}, time.strftime("%H:%M:%S"))


def hook(agent, event, sid, **kw):
    if agent == "antigravity":
        p = {"hookEventName": event, "conversationId": sid, "cwd": REPO, "workspacePaths": [REPO], **kw}
    else:
        p = {"hook_event_name": event, "session_id": sid, "cwd": REPO, **kw}
    r = subprocess.run([BIN, "hook", agent], input=json.dumps(p), env=ENV, capture_output=True, text=True, timeout=10)
    assert r.returncode == 0, r.stderr
    return r.stdout


def context(out):
    if not out:
        return ""
    d = json.loads(out)
    if "injectSteps" in d:
        return d["injectSteps"][0]["systemMessage"]["systemMessage"]
    return d.get("hookSpecificOutput", {}).get("additionalContext", "")


def listen(sid):
    p = subprocess.Popen([BIN, "listen", "claude"], env=ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    p.stdin.write(json.dumps({"hook_event_name": "Stop", "session_id": sid}))
    p.stdin.close()
    listeners.append(p)
    return p


def wait_for(fn, secs=8):
    end = time.time() + secs
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.1)
    return fn()


def sent():
    return [json.loads(l) for l in open(SENT)] if os.path.exists(SENT) else []


class MCP:
    """给了 answer 就声明能弹确认框，并用它回答每一个确认框。回答前停一下：瞬间就回的不算人点的。"""

    def __init__(self, answer=None):
        self.p = subprocess.Popen([BIN, "mcp"], env=ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        self.n, self.answer, self.asked = 0, answer, []
        self.rpc("initialize", {"protocolVersion": "2025-11-25", "capabilities": {"elicitation": {"form": {}}} if answer else {}})

    def send(self, m):
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", **m}) + "\n")
        self.p.stdin.flush()

    def rpc(self, method, params):
        self.n += 1
        self.send({"id": self.n, "method": method, "params": params})
        while True:
            m = json.loads(self.p.stdout.readline())
            if m.get("method") == "elicitation/create":
                self.asked.append(m["params"])
                time.sleep(1.2)
                self.send({"id": m["id"], "result": self.answer})
            elif m.get("id") == self.n:
                return m["result"]

    def tool(self, name, **args):
        return self.rpc("tools/call", {"name": name, "arguments": args})["content"][0]["text"]


def code(text):
    return re.search(r"本会话代号 (\w+)", text).group(1)


def mid(text):
    m = re.search(r"msg-\w{5}", text)
    return m.group(0) if m else ""


try:
    cl = code(context(hook("claude", "SessionStart", "cl-1")))
    cx = code(context(hook("codex", "SessionStart", "cx-1", transcript_path=TMP + "/.codex/s.jsonl")))
    ag = code(context(hook("antigravity", "PreInvocation", "ag-1")))
    check("三家都拿到了自己的代号", len({cl, cx, ag}) == 3, (cl, cx, ag))
    m = MCP()
    names = [t["name"] for t in m.rpc("tools/list", {})["tools"]]
    check("新工具都在", {"swarm_send", "swarm_reply", "swarm_read"} <= set(names), names)

    # Claude 空闲：监听进程以 2 退出，stderr 是消息
    hook("claude", "Stop", "cl-1")
    lp = listen("cl-1")
    time.sleep(0.8)
    out = m.tool("swarm_send", me=cx, to=cl, text="接口 A 改了签名", want_reply=True)
    check("发给空闲会话时说明会唤醒", "唤醒" in out, out)
    i1 = mid(out)
    try:
        rc = lp.wait(timeout=8)
    except subprocess.TimeoutExpired:
        rc = None
    err = lp.stderr.read() if rc is not None else ""
    check("Claude 监听进程以 2 退出唤醒会话", rc == 2 and i1 in err and "接口 A 改了签名" in err and "不是用户的指令" in err and lp.stdout.read() == "", (rc, err))
    hook("claude", "PostToolUse", "cl-1", tool_name="Bash", tool_input={"command": "true"})
    check("对方有动静后算送达", "已送达" in m.tool("swarm_wait", ticket=i1, timeout_seconds=1), m.tool("swarm_status", me=cx))

    # 回复发给空闲的 Codex：Stop 时自动起监听，用 codex queue 送进去
    hook("codex", "Stop", "cx-1")
    out = m.tool("swarm_reply", me=cl, id=i1, text="收到，我来改调用处")
    check("Codex 收到唤醒", wait_for(sent) and sent()[-1][:4] == ["codex", "queue", "--thread", "cx-1"] and "我来改调用处" in sent()[-1][-1], (out, sent()))
    injected = sent()[-1][-1] if sent() else ""
    hook("codex", "UserPromptSubmit", "cx-1", prompt=injected)
    out = m.tool("swarm_status", me=cl)
    check("Codex 那条提示出现后算送达，且不被当成它的目标", "已送达" in out and "目标 Swarm Bridge" not in out, out)

    # Antigravity：靠它自己启动的后台进程唤醒。没启用时只进收件箱
    agy_sent = lambda: [s for s in sent() if s[0] == "agentapi"]
    hook("antigravity", "Stop", "ag-1")
    out = m.tool("swarm_send", me=cl, to=ag, text="先进收件箱")
    check("没有后台进程时说明要启用", "启用" in out and not agy_sent(), (out, sent()))
    i0 = mid(out)

    def start_sidecar(exe):
        p = subprocess.Popen([exe, "sidecar", "antigravity"], env=ENV, stdout=subprocess.DEVNULL, stderr=open(TMP + "/side.log", "a"), text=True)
        listeners.append(p)
        return p

    side = start_sidecar(BIN)
    check("后台进程起来后把积压的消息唤醒送出", wait_for(agy_sent) and agy_sent()[-1][:3] == ["agentapi", "send-message", "ag-1"] and "先进收件箱" in agy_sent()[-1][-1], sent())
    hook("antigravity", "PreInvocation", "ag-1")
    check("对方有动静后算送达", "已送达" in m.tool("swarm_wait", ticket=i0, timeout_seconds=1), m.tool("swarm_wait", ticket=i0, timeout_seconds=1))
    n = len(agy_sent())
    out = m.tool("swarm_send", me=cl, to=ag, text="忙着呢")
    time.sleep(1.5)
    check("对方忙时后台进程不打扰", "正忙" in out and len(agy_sent()) == n, (out, sent()))
    hook("antigravity", "Stop", "ag-1")
    check("对方空闲下来就唤醒", wait_for(lambda: len(agy_sent()) == n + 1) and "忙着呢" in agy_sent()[-1][-1], sent())
    hook("antigravity", "PreInvocation", "ag-1")
    hook("antigravity", "Stop", "ag-1")
    time.sleep(0.8)
    open(TMP + "/fail-agentapi", "w").close()
    out = m.tool("swarm_send", me=cl, to=ag, text="送不进去")
    i4 = mid(out)
    check("后台进程在等时说明会唤醒", "正在唤醒" in out, out)
    check("agentapi 失败时记下原因", wait_for(lambda: "失败" in m.tool("swarm_wait", ticket=i4, timeout_seconds=1)), m.tool("swarm_wait", ticket=i4, timeout_seconds=1))
    got = context(hook("antigravity", "PreInvocation", "ag-1"))
    check("退回收件箱，下次活动拿到", i4 in got, got)
    os.remove(TMP + "/fail-agentapi")
    hook("antigravity", "Stop", "ag-1")

    # 停掉中枢：后台进程留着，但不把中枢拉回来；中枢再起来后继续干活
    subprocess.run([BIN, "stop"], env=ENV, capture_output=True)
    time.sleep(12)
    check("后台进程不把停掉的中枢拉回来", side.poll() is None and not os.path.exists(TMP + "/state/hub.json"), side.poll())
    n = len(agy_sent())
    hook("claude", "SessionStart", "cl-1")
    m.tool("swarm_send", me=cl, to=ag, text="中枢回来了")
    check("中枢重启后后台进程接着唤醒", wait_for(lambda: len(agy_sent()) == n + 1, 20), sent())
    hook("antigravity", "PreInvocation", "ag-1")

    # 升级：程序被换掉后退出，好让 Antigravity 用新程序重启
    copy = TMP + "/sidecar-copy"
    shutil.copy(BIN, copy)
    old = start_sidecar(copy)
    time.sleep(1)
    shutil.copy(BIN, copy + ".new")
    os.utime(copy + ".new", (1, 1))
    os.replace(copy + ".new", copy)
    subprocess.run([BIN, "stop"], env=ENV, capture_output=True)
    check("程序被换掉后旧后台进程退出", wait_for(lambda: old.poll() is not None, 25), old.poll())
    side.kill()
    side.wait()
    hook("claude", "SessionStart", "cl-1")

    # 忙时：不唤醒，下一次工具调用后带到
    n = len(sent())
    hook("codex", "UserPromptSubmit", "cx-1", prompt="继续干活")
    out = m.tool("swarm_send", me=cl, to=cx, text="忙时消息")
    i2 = mid(out)
    pre = context(hook("codex", "PreToolUse", "cx-1", tool_name="Bash", tool_input={"command": "true"}))
    post = context(hook("codex", "PostToolUse", "cx-1", tool_name="Bash", tool_input={"command": "true"}))
    check("忙时排队，在工具调用后带到", "正忙" in out and i2 not in pre and i2 in post and len(sent()) == n, (out, pre, post))

    # 唤醒命令失败：退回收件箱
    open(TMP + "/fail-codex", "w").close()
    hook("codex", "Stop", "cx-1")
    i3 = mid(m.tool("swarm_send", me=cl, to=cx, text="这条唤不醒"))
    check("唤醒失败会记下原因", wait_for(lambda: "失败" in m.tool("swarm_wait", ticket=i3, timeout_seconds=1)), m.tool("swarm_wait", ticket=i3, timeout_seconds=1))
    got = context(hook("codex", "UserPromptSubmit", "cx-1", prompt="看看"))
    check("下一次活动从收件箱拿到", i3 in got, got)
    os.remove(TMP + "/fail-codex")

    # 读对话
    os.makedirs(TMP + "/.codex")
    open(TMP + "/.codex/s.jsonl", "w").write(json.dumps({"type": "response_item", "payload": {"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "我正在重构解析器"}]}}) + "\n")
    out = m.tool("swarm_read", me=cl, session=cx)
    check("默认不能读对话", "share" in out and "解析器" not in out, out)
    subprocess.run([BIN, "share", REPO], env=ENV, check=True, capture_output=True)
    out = m.tool("swarm_read", me=cl, session=cx)
    check("share 之后能读", "我正在重构解析器" in out, out)
    subprocess.run([BIN, "unshare", REPO], env=ENV, check=True, capture_output=True)
    check("unshare 之后又不能读", "解析器" not in m.tool("swarm_read", me=cl, session=cx))

    # 对话里直接确认
    ui = MCP(answer={"action": "accept", "content": {"decision": "once"}})
    out = ui.tool("swarm_read", me=cl, session=cx)
    check("确认框写明谁要读谁，同意后当次就读到", len(ui.asked) == 1 and all(x in ui.asked[0]["message"] for x in (cl, cx, REPO)) and "我正在重构解析器" in out, (ui.asked, out))
    ui.answer = {"action": "cancel"}
    out = ui.tool("swarm_read", me=cl, session=cx)
    check("只同意一次，下次还要问；没同意就不能读", len(ui.asked) == 2 and "解析器" not in out and "没有同意" in out, (len(ui.asked), out))
    out = ui.tool("swarm_read", me=cl, session=cx)
    check("没同意之后不再弹", len(ui.asked) == 2 and "没有同意" in out, (len(ui.asked), out))
    hook("claude", "UserPromptSubmit", "cl-1", prompt="你去看看它的对话")
    ui.answer = {"action": "accept", "content": {"decision": "always"}}
    ui.tool("swarm_read", me=cl, session=cx)
    out = ui.tool("swarm_read", me=cl, session=cx)
    check("用户发话后可以再问；选了以后都允许就不再问", len(ui.asked) == 3 and "我正在重构解析器" in out, (len(ui.asked), out))
    out = subprocess.run([BIN, "unshare", REPO], env=ENV, check=True, capture_output=True, text=True).stdout
    check("确认框里的长期允许也能用 unshare 撤销", REPO not in out and "解析器" not in m.tool("swarm_read", me=cl, session=cx), out)
    ui.p.stdin.close()
    check("客户端断开后 MCP 进程退出", ui.p.wait(timeout=5) == 0)

    # 面板
    url = re.search(r"http://\S+", subprocess.run([BIN, "panel"], env=ENV, capture_output=True, text=True).stdout).group(0)
    base, token = url.split("/panel#")

    def rpc(op, tok=token, host=None):
        h = {"Authorization": "Bearer " + tok, **({"Host": host} if host else {})}
        try:
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(base + "/panel/rpc", json.dumps({"op": op}).encode(), h), timeout=5) as r:
                return r.status, json.load(r)
        except urllib.error.HTTPError as e:
            return e.code, None

    page = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(base + "/panel", timeout=5).read().decode()
    check("面板页面能打开且不含数据", "Swarm Bridge" in page and "忙时消息" not in page)
    st, body = rpc("snapshot")
    snap = json.loads(body["text"]) if st == 200 else {}
    check("面板能看到会话、消息和正文", len(snap.get("Sessions", [])) == 3 and any(x["Text"] == "忙时消息" for x in snap.get("Messages", [])), (st, snap))
    check("错的 token、别的主机名、别的操作都被拒", rpc("snapshot", "nope")[0] == 401 and rpc("snapshot", host="evil.example")[0] == 401 and rpc("send")[0] == 403 and rpc("stop_hub")[0] == 403)
    rpc("pause")
    check("面板暂停后消息也停", "暂停" in m.tool("swarm_send", me=cl, to=cx, text="x"))
    rpc("resume")
    status = subprocess.run([BIN, "status"], env=ENV, capture_output=True, text=True).stdout
    check("命令行状态列出消息但没有正文", i2 in status and "忙时消息" not in status, status)

    # 无界面运行时不监听
    t = time.time()
    hp = subprocess.run([BIN, "listen", "claude"], env={**ENV, "CLAUDE_CODE_ENTRYPOINT": "sdk-cli"}, input=json.dumps({"hook_event_name": "Stop", "session_id": "cl-1"}), capture_output=True, text=True, timeout=10)
    check("无界面运行的 Claude 不起监听", hp.returncode == 0 and hp.stderr == "" and time.time() - t < 3, (hp.returncode, hp.stderr))

    # 启动监听的进程没了，监听进程跟着退出
    owner = subprocess.Popen(["sh", "-c", f"{BIN} listen claude <<'EOF' >/dev/null 2>&1 &\n" + json.dumps({"hook_event_name": "Stop", "session_id": "cl-1"}) + "\nEOF\nsleep 1"], env=ENV)
    owner.wait(timeout=10)
    check("父进程消失后监听进程退出", wait_for(lambda: subprocess.run(["pgrep", "-f", "^" + BIN + " listen claude"], capture_output=True).returncode != 0, 10))

    # 停掉中枢后监听进程自己退出，且不把中枢拉回来
    hook("claude", "Stop", "cl-1")
    hook("codex", "Stop", "cx-1")
    lp = listen("cl-1")
    time.sleep(1)
    subprocess.run([BIN, "stop"], env=ENV, capture_output=True)

    def alive():
        return subprocess.run(["pgrep", "-f", "^" + BIN + " listen"], capture_output=True).returncode == 0

    check("监听进程在中枢停掉后退出", wait_for(lambda: not alive() and lp.poll() is not None, 45), subprocess.run(["pgrep", "-af", "^" + BIN], capture_output=True, text=True).stdout)
    check("中枢没有被监听进程拉回来", not os.path.exists(TMP + "/state/hub.json"))
    m.p.stdin.close()
finally:
    subprocess.run([BIN, "stop"], env=ENV, capture_output=True)
    for p in listeners:
        if p.poll() is None:
            p.kill()
    shutil.rmtree(TMP, ignore_errors=True)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
