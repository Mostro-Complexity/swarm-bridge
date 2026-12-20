#!/usr/bin/env python3
"""端到端测试：在临时目录里用三家的 hook 输入格式调用编译好的程序。用法：python3 -I scripts/e2e.py <可执行文件>"""
import json, os, re, shutil, signal, subprocess, sys, tempfile, threading, time
if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

BIN = os.path.abspath(sys.argv[1])
TMP = tempfile.mkdtemp(prefix="swarm-e2e-")
# 用自己的一份程序：并行跑别的测试时，按路径查找和结束进程不会牵连到对方。
EXT = ".exe" if os.name == "nt" else ""
BIN = shutil.copy(BIN, os.path.join(TMP, "swarm-bridge" + EXT))
# 不让测试碰到真的 codex 和 Antigravity 接口；显式指定 zh 测中文路径（英文由 e2e_v3.py 测）
ENV = dict(os.environ, SWARM_BRIDGE_HOME=os.path.join(TMP, "state"), WSL_DISTRO_NAME="Test", SWARM_BRIDGE_CODEX="/bin/true", SWARM_BRIDGE_LANG="zh")
ENV.pop("ANTIGRAVITY_LS_ADDRESS", None)
REPO = os.path.join(TMP, "repo")
failures = []
times = []


def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:600])


def sh(*a, cwd=REPO):
    return subprocess.run(a, cwd=cwd, env=ENV, capture_output=True, text=True, encoding="utf-8", errors="replace", check=True).stdout


def hook(agent, payload):
    t = time.perf_counter()
    r = subprocess.run([BIN, "hook", agent], input=json.dumps(payload), env=ENV, capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=10)
    times.append((time.perf_counter() - t) * 1000)
    assert r.returncode == 0, r.stderr
    return r.stdout


def cc(agent, event, tool=None, inp=None, use="u", sid=None, **kw):
    """Claude / Codex 格式"""
    p = {"hook_event_name": event, "session_id": sid or agent + "-s1", "cwd": REPO, "tool_use_id": use, **kw}
    if tool:
        p["tool_name"], p["tool_input"] = tool, inp
    return hook(agent, p)


def agy(event, name=None, args=None, step=1, **kw):
    p = {"hookEventName": event, "conversationId": "agy-s1", "rootConversationId": "agy-s1", "cwd": REPO,
         "workspacePaths": [REPO], "stepIdx": step, **kw}
    if name:
        p["toolCall"] = {"id": f"toolu_{step}", "name": name, "args": args}
    return hook("antigravity", p)


def deny_text(out):
    if not out:
        return ""
    d = json.loads(out)
    if d.get("decision") == "deny":
        return d["reason"]
    h = d.get("hookSpecificOutput", {})
    return h.get("permissionDecisionReason", "") if h.get("permissionDecision") == "deny" else ""


def ticket(text):
    m = re.search(r'ticket="(\w+)"', text)
    return m.group(1) if m else ""


class MCP:
    def __init__(self):
        self.p = subprocess.Popen([BIN, "mcp"], env=ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8", errors="replace")
        self.n = 0
        self.rpc("initialize", {"protocolVersion": "2025-06-18"})

    def rpc(self, method, params):
        self.n += 1
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": self.n, "method": method, "params": params}) + "\n")
        self.p.stdin.flush()
        return json.loads(self.p.stdout.readline())["result"]

    def tool(self, name, **args):
        return self.rpc("tools/call", {"name": name, "arguments": args})["content"][0]["text"]


os.makedirs(REPO)
sh("git", "init", "-q", "-b", "main")
sh("git", "config", "user.email", "t@example.com")
sh("git", "config", "user.name", "t")
for f in ("a.txt", "b.txt"):
    open(f"{REPO}/{f}", "w").write("base\n")
sh("git", "add", "a.txt", "b.txt")
sh("git", "commit", "-qm", "init")

try:
    A = f"{REPO}/a.txt"
    start = cc("claude", "SessionStart")
    check("会话开始时给出代号", "本会话代号" in start, start)
    time.sleep(0.2)
    cc("claude", "UserPromptSubmit", prompt="重构登录\n细节")
    check("Claude 第一次改文件放行且无输出", cc("claude", "PreToolUse", "Edit", {"file_path": A}, "c1") == "")
    open(A, "w").write("claude\n")
    cc("claude", "PostToolUse", "Edit", {"file_path": A}, "c1")

    patch = "*** Begin Patch\n*** Update File: a.txt\n+x\n*** End Patch"
    d = deny_text(cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "x1"))
    check("Codex 改同一文件被拦下（相对路径）", "a.txt" in d and "重构登录" in d and "Claude" in d, d)
    check("直接重试仍被拦", deny_text(cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "x2")) != "")
    check("改别的文件放行", cc("codex", "PreToolUse", "apply_patch", {"command": patch.replace("a.txt", "c.txt")}, "x3") == "")
    open(f"{REPO}/c.txt", "w").write("codex\n")

    d2 = deny_text(agy("PreToolUse", "write_file", {"Path": A, "Content": "y"}, 1))
    check("Antigravity 被拦下", "a.txt" in d2, d2)
    check("Antigravity 读文件不输出决定", agy("PreToolUse", "read_file", {"Path": A}, 2) == "")

    m = MCP()
    names = [t["name"] for t in m.rpc("tools/list", {})["tools"]]
    check("MCP 提供 8 个工具（含 swarm_spawn）", len(names) == 8 and "swarm_spawn" in names, names)
    s = m.tool("swarm_status")
    check("状态里看得到三家、目标和正在改的文件", all(x in s for x in ("Claude", "Codex", "Antigravity", "重构登录", "a.txt", "main")), s)
    w = m.tool("swarm_wait", ticket=ticket(d), timeout_seconds=1)
    check("等待超时时说明仍被占用", "仍被占用" in w, w)
    m.tool("swarm_override", ticket=ticket(d), reason="修复编译错误")
    out = cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "x4")
    check("说明理由后放行", deny_text(out) == "" and "已放行" in out, out)
    out = cc("claude", "PostToolUse", "Edit", {"file_path": A}, "c9")
    check("占用者收到理由", "修复编译错误" in out, out)

    # git 保护：Claude 有未提交的 a.txt
    def git(cmd, use, agent="antigravity"):
        return deny_text(agy("PreToolUse", "run_command", {"CommandLine": cmd}, use))

    d3 = git("git add -A", 10)
    check("git add -A 被拦并列出别人的文件", "a.txt" in d3 and "git add -A" in d3, d3)
    check("git stash 被拦", git("git stash", 11) != "")
    check("git stash list 放行", git("git stash list", 12) == "")
    check("git add 指定文件放行", git("git add b.txt", 13) == "")
    check("git add 目录名（里面有别人的文件）被拦", git(f"git add ../repo", 131) != "")
    check("暂存区没有别人文件时 git commit 放行", git("git commit -m x", 14) == "")
    sh("git", "add", "a.txt")
    check("暂存区有别人文件时 git commit 被拦", "a.txt" in git("git commit -m x", 15))
    sh("git", "reset", "-q", "a.txt")
    check("git restore 别的文件放行", git("git restore b.txt", 16) == "")
    check("git checkout -- 别人的文件被拦", git("git checkout -- a.txt", 17) != "")

    # 命令行改了别人占用的文件
    cc("claude", "PreToolUse", "Edit", {"file_path": A}, "c2")
    cc("codex", "PreToolUse", "Bash", {"command": "sed -i s/x/y/ a.txt"}, "sh1")
    time.sleep(0.05)
    open(A, "a").write("changed by shell\n")
    out = cc("codex", "PostToolUse", "Bash", {"command": "sed -i s/x/y/ a.txt"}, "sh1")
    check("命令行改动后本会话收到提醒", "a.txt" in out and "Claude" in out, out)
    out = cc("claude", "PostToolUse", "Edit", {"file_path": A}, "c2")
    check("占用者也收到提醒", "用命令改动" in out, out)

    # 组合命令放行一次就够，不会来回拦
    both = "git stash && git pull --rebase"
    d4 = git(both, 30)
    check("组合命令被拦时给一个 ticket", d4.count('ticket="') == 1 and "git stash" in d4 and "git pull" in d4, d4)
    m.tool("swarm_override", ticket=ticket(d4), reason="需要先同步远端")
    check("放行后组合命令能执行", git(both, 31) == "")
    check("之后同一命令重新拦", git(both, 32) != "")

    # Antigravity 的工具回调带不了提醒，要在下一次调模型前送到
    agy("PreToolUse", "run_command", {"CommandLine": "sed -i s/a/b/ a.txt"}, 33)
    time.sleep(0.05)
    open(A, "a").write("agy shell\n")
    agy("PostToolUse", "run_command", {"CommandLine": "sed -i s/a/b/ a.txt"}, 33)
    out = agy("PreInvocation", invocationNum=1)
    check("Antigravity 命令行改动的提醒在下一次调模型前送到", "a.txt" in out and "injectSteps" in out, out)

    # 一轮结束释放；改动归属保留
    held = ticket(deny_text(agy("PreToolUse", "write_file", {"Path": A}, 19)))
    got = []
    t0 = time.perf_counter()
    th = threading.Thread(target=lambda: got.append(m.tool("swarm_wait", ticket=held, timeout_seconds=20)))
    th.start()
    time.sleep(0.7)
    cc("claude", "Stop")
    th.join(timeout=30)
    check("等待中的 agent 在文件释放后立即返回", got and "已经释放" in got[0] and time.perf_counter() - t0 < 5, (got, time.perf_counter() - t0))
    check("Claude 结束这一轮后别人可改", deny_text(agy("PreToolUse", "write_file", {"Path": A}, 20)) == "")
    agy("Stop")

    # 提交后不再保护
    sh("git", "add", "-A")
    sh("git", "commit", "-qm", "all")
    check("改动提交后 git stash 放行", git("git stash", 21) == "")

    cc("codex", "PermissionRequest", "Bash", {"command": "rm x"}, "w1")
    if os.name == "nt":
        env_label = "Windows"
    else:
        is_wsl = os.path.exists("/proc/sys/kernel/osrelease") and "microsoft" in open("/proc/sys/kernel/osrelease").read().lower()
        env_label = "WSL Test" if is_wsl else "Linux"
    check("Codex 等待批准时状态显示为等待用户", f"Codex · {env_label} · 等待用户" in sh(BIN, "status"), sh(BIN, "status"))
    check("改占用超时", "25 分钟" in sh(BIN, "ttl", "25") and "25 分钟" in sh(BIN, "ttl"))

    # 暂停与排除
    cc("claude", "PreToolUse", "Edit", {"file_path": A}, "c3")
    sh(BIN, "pause")
    check("暂停后不拦", deny_text(cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "p1")) == "")
    sh(BIN, "resume")
    check("恢复后照拦", deny_text(cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "p2")) != "")
    sh(BIN, "exclude", REPO)
    check("排除的目录不拦", cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "p3") == "")
    sh(BIN, "include", REPO)

    st = sh(BIN, "status")
    check("用户能查到放行理由和 hook 运行时间", "修复编译错误" in st and "hook 最近一次运行" in st, st)

    def kill_pid(pid):
        if os.name == "nt":
            subprocess.run(["taskkill", "/F", "/PID", str(pid)], capture_output=True)
        else:
            os.kill(pid, signal.SIGKILL)

    # 强制杀掉中枢：下一次调用要么重新拉起，要么放行，绝不能报错
    cc("claude", "PreToolUse", "Edit", {"file_path": A}, "c4")
    pid = json.load(open(os.path.join(TMP, "state", "hub.json")))["pid"]
    kill_pid(pid)
    time.sleep(0.2)
    out = cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "k1")
    check("中枢被杀后 hook 正常返回，占用记录仍在", deny_text(out) != "", out)

    kill_pid(json.load(open(os.path.join(TMP, "state", "hub.json")))["pid"])
    time.sleep(0.2)
    shutil.copy(BIN, os.path.join(TMP, "nohub" + EXT))
    os.remove(os.path.join(TMP, "state", "hub.json"))
    os.makedirs(os.path.join(TMP, "state", "hub.json"))  # 让中枢无法启动
    t = time.perf_counter()
    out = cc("codex", "PreToolUse", "apply_patch", {"command": patch}, "k2")
    dt = time.perf_counter() - t
    check("中枢起不来时放行，且 1.5 秒内返回", out == "" and dt < 1.5, (out, dt))
    check("无法解析的输入放行", subprocess.run([BIN, "hook", "claude"], input="not json", env=ENV, capture_output=True, text=True, encoding="utf-8", errors="replace").stdout == "")
finally:
    subprocess.run([BIN, "stop"], env=ENV, capture_output=True)
    if os.name != "nt":
        subprocess.run(["pkill", "-f", "-x", BIN + " hub"], capture_output=True)
    ts = sorted(times)
    if ts:
        print(f"hook 耗时：中位 {ts[len(ts)//2]:.0f} ms，95% {ts[int(len(ts)*.95)-1]:.0f} ms，最大 {ts[-1]:.0f} ms")
    shutil.rmtree(TMP, ignore_errors=True)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
