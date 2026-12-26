#!/usr/bin/env python3
"""在 WSL 里测跨系统路径：Linux 版经管道调用 Windows 版中枢。全部放在 Windows 临时目录里，不碰任何配置。
用法：python3 -I scripts/e2e_wsl.py <linux 可执行文件> <windows 可执行文件>"""
import json, os, re, select, shutil, subprocess, sys, tempfile, time

LIN, WIN = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
CMD = "/mnt/c/Windows/System32/cmd.exe"
wintmp = subprocess.run([CMD, "/c", "echo %TEMP%"], capture_output=True, cwd="/mnt/c").stdout.decode("utf-8", "replace").strip()
base = subprocess.run(["wslpath", "-u", wintmp], capture_output=True, text=True).stdout.strip() + "/swarm-bridge-test"
assert not os.path.exists(base), base + " 已存在"
os.makedirs(base + "/userhome")
os.makedirs(base + "/repo/src")
for f in ("a.txt", "b.txt", "src/c.txt"):
    open(f"{base}/repo/{f}", "w").write("x\n")
for a in (["init", "-q", "-b", "main"], ["config", "user.email", "t@example.com"], ["config", "user.name", "t"],
          ["config", "core.autocrlf", "false"], ["config", "core.filemode", "false"], ["add", "."], ["commit", "-qm", "init"]):
    subprocess.run(["git", "-C", base + "/repo", *a], check=True, capture_output=True)
exe = base + "/swarm-bridge.exe"
shutil.copy(WIN, exe)
lin_home = tempfile.mkdtemp(prefix="swarm-wsl-")
distro = os.environ.get("WSL_DISTRO_NAME", "Ubuntu")
json.dump({"env": "wsl:" + distro, "relay": exe}, open(lin_home + "/client.json", "w"))
# USERPROFILE 经 WSLENV 传给 Windows 进程，让它用临时目录
env = dict(os.environ, SWARM_BRIDGE_HOME=lin_home, USERPROFILE=base + "/userhome", WSLENV="USERPROFILE/p:SWARM_BRIDGE_LANG", CLAUDE_CODE_ENTRYPOINT="cli", SWARM_BRIDGE_LANG="zh")
winrepo = subprocess.run(["wslpath", "-w", base + "/repo"], capture_output=True, text=True).stdout.strip()
failures = []


def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:600])


def run(args, payload=None, timeout=20):
    t = time.perf_counter()
    r = subprocess.run(args, input=None if payload is None else json.dumps(payload).encode(), env=env, cwd=base, capture_output=True, timeout=timeout)
    return r.stdout.decode("utf-8", "replace"), (time.perf_counter() - t) * 1000


def pre(sid, path, cwd, use):
    return {"hook_event_name": "PreToolUse", "session_id": sid, "cwd": cwd, "tool_name": "Write", "tool_input": {"file_path": path}, "tool_use_id": use}


try:
    out, ms = run([exe, "status"])
    check(f"Windows 版自动启动中枢（首次 {ms:.0f} ms）", "会话" in out, out)
    time.sleep(1.5)
    info1 = json.load(open(base + "/userhome/.swarm-bridge/hub.json"))
    out, ms = run([exe, "status"])
    info2 = json.load(open(base + "/userhome/.swarm-bridge/hub.json"))
    check(f"调用方退出后中枢仍在运行（{ms:.0f} ms）", info1["pid"] == info2["pid"], (info1, info2))

    out, _ = run([exe, "hook", "claude"], pre("win", winrepo + "\\a.txt", winrepo, "1"))
    check("Windows 会话登记占用", out == "", out)
    out, ms = run([LIN, "hook", "codex"], {**pre("wsl", "a.txt", base + "/repo", "2"), "tool_name": "apply_patch", "tool_input": {"command": "*** Begin Patch\n*** Update File: a.txt\n+y\n*** End Patch"}})
    check(f"WSL 会话改同一文件被拦下（{ms:.0f} ms）", '"deny"' in out and "Windows" in out, out)

    # Windows 上的 git 保护：三种路径写法
    open(base + "/repo/a.txt", "a").write("changed by windows session\n")
    open(base + "/repo/src/c.txt", "a").write("changed by windows session\n")
    run([exe, "hook", "claude"], pre("win", winrepo + "\\src\\c.txt", winrepo, "g0"))

    def sh(who, cmd, cwd, use):
        p = {"hook_event_name": "PreToolUse", "session_id": who, "cwd": cwd, "tool_name": "Bash", "tool_input": {"command": cmd}, "tool_use_id": use}
        return run([exe if who.startswith("w2") else LIN, "hook", "codex"], p)

    msys = "/" + winrepo[0].lower() + winrepo[2:].replace("\\", "/")
    for i, (label, cmd) in enumerate([
        ("当前目录", "git add -A"),
        ("Git Bash 路径", f'cd {msys} && git stash'),
        ("Windows 路径带反斜杠", f'git -C "{winrepo}" add .\\src\\'),
    ]):
        out, ms = sh("w2", cmd, winrepo if i == 0 else winrepo[:3], f"g{i + 1}")
        check(f"Windows git 保护（{label}，{ms:.0f} ms）", '"deny"' in out and ("c.txt" in out or "a.txt" in out), out)
    out, _ = sh("w2", "git add b.txt && git status", winrepo, "g4")
    check("Windows 上无关的 git 命令放行", out == "", out)
    out, ms = sh("wsl", "git stash", base + "/repo", "g5")
    check(f"WSL 会话在 /mnt/c 仓库里同样受保护（{ms:.0f} ms）", '"deny"' in out and "a.txt" in out, out)

    ts = []
    for i in range(40):
        out, ms = run([LIN, "hook", "codex"], pre("wsl", base + "/repo/b.txt", base + "/repo", f"p{i}"))
        ts.append(ms)
    ts.sort()
    check(f"WSL 里改文件前检查：中位 {ts[20]:.0f} ms，95% {ts[37]:.0f} ms（要求 200 ms 内）", ts[37] < 200 and out == "", (ts[-3:], out))
    ts = []
    for i in range(20):
        _, ms = run([exe, "hook", "claude"], pre("win", winrepo + "\\c.txt", winrepo, f"w{i}"))
        ts.append(ms)
    ts.sort()
    print(f"     （从 WSL 启动 Windows 版 hook：中位 {ts[10]:.0f} ms，95% {ts[18]:.0f} ms，含跨系统启动开销）")

    out, _ = run([exe, "status"])
    check("状态里同时有 Windows 和 WSL 会话", "Windows" in out and "WSL " + distro in out, out)

    # 跨系统消息：WSL 里的监听进程经管道等消息，Windows 上的中枢读 WSL 里的会话记录
    def rpc(q):
        return json.loads(run([exe, "rpc"], q)[0])

    def code(out):
        return out.split("本会话代号 ")[1][:4]

    wcode = code(run([exe, "hook", "claude"], {"hook_event_name": "SessionStart", "session_id": "m-win", "cwd": winrepo})[0])
    os.makedirs(lin_home + "/.claude")
    open(lin_home + "/.claude/s.jsonl", "w").write(json.dumps({"type": "assistant", "message": {"content": [{"type": "text", "text": "WSL 这边的进展"}]}}) + "\n")
    lcode = code(run([LIN, "hook", "claude"], {"hook_event_name": "SessionStart", "session_id": "m-wsl", "cwd": base + "/repo", "transcript_path": lin_home + "/.claude/s.jsonl"})[0])
    run([LIN, "hook", "claude"], {"hook_event_name": "Stop", "session_id": "m-wsl", "cwd": base + "/repo"})
    lp = subprocess.Popen([LIN, "listen", "claude"], env=env, cwd=base, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    lp.stdin.write(json.dumps({"hook_event_name": "Stop", "session_id": "m-wsl"}).encode())
    lp.stdin.close()
    time.sleep(1.5)
    t = time.perf_counter()
    sent = rpc({"op": "send", "me": wcode, "to": lcode, "text": "来自 Windows 的问题"})["text"]
    try:
        rc = lp.wait(timeout=10)
    except subprocess.TimeoutExpired:
        lp.kill()
        rc = None
    ms = (time.perf_counter() - t) * 1000
    err = lp.stderr.read().decode("utf-8", "replace")
    check(f"Windows 发给空闲的 WSL 会话，监听进程被唤醒（{ms:.0f} ms）", rc == 2 and "来自 Windows 的问题" in err, (rc, sent, err))
    run([LIN, "share", base + "/repo"])
    got = rpc({"op": "read", "me": wcode, "to": lcode})["text"]
    check("Windows 上的中枢能读 WSL 里的会话记录", "WSL 这边的进展" in got, got)
    url = rpc({"op": "panel"})["text"]
    check("面板地址可用", url.startswith("http://127.0.0.1:") and "/panel#" in url, url)

    # ---- 跨系统新开会话：WSL 里的会话在 Windows 项目里开会话，以及反方向。全部用假的 codex，不会启动真的 agent。
    class MCP:
        """给了 answer 就声明能弹确认框，并用它回答每一个确认框。"""

        def __init__(self, argv, e, answer=None):
            self.p = subprocess.Popen(argv, env=e, cwd=base, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, encoding="utf-8", errors="replace")
            self.n, self.answer, self.asked = 0, answer, []
            self.rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {"elicitation": {}} if answer else {}})

        def send(self, m):
            self.p.stdin.write(json.dumps({"jsonrpc": "2.0", **m}) + "\n")
            self.p.stdin.flush()

        def rpc(self, method, params):
            self.n += 1
            self.send({"id": self.n, "method": method, "params": params})
            while True:
                if not select.select([self.p.stdout], [], [], 90)[0]:
                    raise TimeoutError(method)
                m = json.loads(self.p.stdout.readline())
                if m.get("method") == "elicitation/create":
                    self.asked.append(m["params"]["message"])
                    self.send({"id": m["id"], "result": self.answer})
                elif m.get("id") == self.n:
                    return m["result"]

        def tool(self, name, **args):
            return self.rpc("tools/call", {"name": name, "arguments": args})["content"][0]["text"]

        def close(self):
            self.p.stdin.close()
            try:
                self.p.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.p.kill()

    def spawn_log(home, sid, want, secs=10):
        """等假 codex 把内容写进日志，返回日志全文。"""
        p = f"{home}/spawns/{sid}.log"
        end = time.time() + secs
        while time.time() < end:
            if os.path.exists(p):
                txt = open(p, encoding="utf-8", errors="replace").read()
                if want in txt:
                    return txt
            time.sleep(0.2)
        return open(p, encoding="utf-8", errors="replace").read() if os.path.exists(p) else ""

    def spawn_id(out):
        m = re.search(r"spawn-[a-z0-9]{5}", out)
        return m.group(0) if m else ""

    win_home = base + "/userhome/.swarm-bridge"
    winrepo_slash = winrepo.replace("\\", "/")
    open(base + "/fake_codex.cmd", "w", newline="").write("@echo off\r\necho FAKE-CODEX-ARGS=%*\r\necho FAKE-CODEX-CWD=%CD%\r\nmore\r\n")
    lin_work = lin_home + "/work"
    os.makedirs(lin_work)
    os.makedirs(lin_home + "/bin")
    shutil.copy(LIN, lin_home + "/bin/swarm-bridge")
    os.chmod(lin_home + "/bin/swarm-bridge", 0o755)
    open(lin_home + "/fake_codex.sh", "w").write('#!/bin/sh\necho "FAKE-CODEX-ARGS=$*"\necho "FAKE-CODEX-CWD=$(pwd)"\ncat\n')
    os.chmod(lin_home + "/fake_codex.sh", 0o755)
    base_wslenv = env["WSLENV"]
    # 目标在 Windows：假 codex 是 Windows 的批处理文件，经 WSLENV 换成 Windows 路径传给 Windows 版程序
    env_to_win = dict(env, SWARM_BRIDGE_CODEX=base + "/fake_codex.cmd", SWARM_BRIDGE_CLAUDE=base + "/no-such-claude", WSLENV=base_wslenv + ":SWARM_BRIDGE_CODEX/p:SWARM_BRIDGE_CLAUDE/p")
    # 目标在 WSL：假 codex 是 Linux 脚本；发行版里的 swarm-bridge 用测试用的那份和测试用的主目录
    env_to_wsl = dict(env, SWARM_BRIDGE_CODEX=lin_home + "/fake_codex.sh", SWARM_BRIDGE_CLAUDE=base + "/no-such-claude",
                      SWARM_BRIDGE_WSL_HOME=lin_home, WSLENV=base_wslenv + ":SWARM_BRIDGE_CODEX/p:SWARM_BRIDGE_CLAUDE/p:SWARM_BRIDGE_WSL_HOME/p")

    def run_env(e, args, timeout=40):
        r = subprocess.run(args, env=e, cwd=base, capture_output=True, timeout=timeout)
        return r.stdout.decode("utf-8", "replace") + r.stderr.decode("utf-8", "replace")

    scode = code(run([LIN, "hook", "claude"], {"hook_event_name": "SessionStart", "session_id": "s-wsl", "cwd": base + "/repo"})[0])
    m1 = MCP([LIN, "mcp"], env_to_win)
    try:
        task = "list the files in this repository"
        out = m1.tool("swarm_spawn", me=scode, agent="codex", dir=winrepo, prompt=task)
        check("WSL 里给 Windows 路径：默认被拒绝，命令里的目录是正确的 Windows 路径",
              f'swarm-bridge allow-spawn "{winrepo_slash}"' in out and "/home/" not in out and "swarm-bridge/C:" not in out, out)
        out = run_env(env, [LIN, "allow-spawn", winrepo_slash])
        check("在 WSL 里照抄命令放行，记下的是 Windows 目录的 key", winrepo_slash.lower() in out, out)
        out = m1.tool("swarm_spawn", me=scode, agent="codex", dir=winrepo, prompt=task)
        sid = spawn_id(out)
        check("放行后从 WSL 在 Windows 项目里新开会话成功，并说明在 Windows 上", "已启动 Codex" in out and "(Windows)" in out and sid != "", out)
        log = spawn_log(win_home, sid, task)
        check("假 codex 是被 Windows 进程启动的：日志在 Windows 一侧，参数和目录都是 Windows 写法",
              f"FAKE-CODEX-ARGS=exec -C {winrepo} -" in log and f"FAKE-CODEX-CWD={winrepo}" in log and task in log and ("<<<" + sid) in log, log)
        check("WSL 一侧没有留下这次启动的文件", not os.path.exists(f"{lin_home}/spawns/{sid}.log"))
        out = m1.tool("swarm_spawn", me=scode, agent="codex", dir=winrepo.lower(), prompt=task + " again")
        check("盘符和大小写写法不同的同一个目录，同样放行", "已启动 Codex" in out, out)

        # 中枢只让启动它批准过的任务，而且每个任务只能领一次
        out = run_env(env, [exe, "spawn-launch", "codex", sid])
        check("已经启动过的任务不能再被领走", "已经启动过" in out and '"pid"' not in out, out)
        out = run_env(env, [exe, "spawn-launch", "codex", "spawn-zzzzz"])
        check("中枢没批准过的编号不能被启动", "没有这个新开任务" in out and '"pid"' not in out, out)

        # 目标环境里启动失败要如实回报
        bad = dict(env_to_win, SWARM_BRIDGE_CODEX=base + "/no-such-codex.cmd")
        m2 = MCP([LIN, "mcp"], bad)
        try:
            out = m2.tool("swarm_spawn", me=scode, agent="codex", dir=winrepo, prompt="x")
        finally:
            m2.close()
        check("Windows 一侧找不到 codex 时如实报告启动失败", "失败" in out and "已启动" not in out, out)

        # 同环境的启动保持原样：在 WSL 里启动 WSL 的 codex
        run_env(env, [LIN, "allow-spawn", lin_work])
        m3 = MCP([LIN, "mcp"], env_to_wsl)
        try:
            out = m3.tool("swarm_spawn", me=scode, agent="codex", dir=lin_work, prompt=task)
        finally:
            m3.close()
        lsid = spawn_id(out)
        llog = spawn_log(lin_home, lsid, task)
        check("目录在 WSL 里：仍由本进程在 WSL 里启动，不带环境后缀", "已启动 Codex" in out and "(Windows)" not in out and f"FAKE-CODEX-ARGS=exec -C {lin_work} -" in llog and f"FAKE-CODEX-CWD={lin_work}" in llog, (out, llog))

        # 用户亲手运行的命令行：不查 allow-spawn，同样能到 Windows
        run_env(env, [LIN, "disallow-spawn", winrepo_slash])
        ucode = code(run([LIN, "hook", "claude"], {"hook_event_name": "SessionStart", "session_id": "s-ui", "cwd": base + "/repo"})[0])
        out = m1.tool("swarm_spawn", me=ucode, agent="codex", dir=winrepo, prompt=task)
        check("撤销放行后又被拒绝", "没有开启新开会话" in out, out)

        # 能弹确认框的应用：用户在对话里点一下，不用去终端
        ui = MCP([LIN, "mcp"], env_to_win, answer={"action": "accept", "content": {"decision": "always"}})
        try:
            out = ui.tool("swarm_spawn", me=ucode, agent="codex", dir=winrepo, prompt="confirmed in chat")
        finally:
            ui.close()
        usid = spawn_id(out)
        ulog = spawn_log(win_home, usid, "confirmed in chat")
        check("WSL 里的会话要在 Windows 项目新开会话：确认框写明是 Windows 上的目录",
              len(ui.asked) == 1 and all(x in ui.asked[0] for x in (ucode, "Codex", winrepo_slash, "（Windows）", "「confirmed in chat」")), ui.asked)
        check("同意后同一次调用就在 Windows 上启动", "已启动 Codex" in out and "(Windows)" in out and f"FAKE-CODEX-ARGS=exec -C {winrepo} -" in ulog and "confirmed in chat" in ulog, (out, ulog))
        out = run_env(env, [LIN, "disallow-spawn", winrepo_slash])
        check("确认框里选的长期允许，和命令行用的是同一份名单，能照样撤销", winrepo_slash.lower() not in out, out)
        out = run_env(env_to_win, [LIN, "spawn", "codex", winrepo, "user task from cli"])
        csid = spawn_id(out)
        clog = spawn_log(win_home, csid, "user task from cli")
        check("命令行 spawn 同样能从 WSL 到 Windows 项目", "已启动 Codex" in out and "(Windows)" in out and f"FAKE-CODEX-ARGS=exec -C {winrepo} -" in clog and "user task from cli" in clog, (out, clog))
    finally:
        m1.close()

    # 反方向：Windows 里的会话在 WSL 项目里新开会话（经 wsl.exe 运行发行版里的 swarm-bridge）
    unc = "\\\\wsl.localhost\\" + distro + lin_work.replace("/", "\\")
    unc_slash = unc.replace("\\", "/")
    m4 = MCP([exe, "mcp"], env_to_wsl)
    try:
        # 前面在 WSL 里放行过这个目录：放行记录跨环境通用，Windows 里换成 UNC 写法也算放行；先撤销再测默认拒绝
        run_env(env, [LIN, "disallow-spawn", lin_work])
        out = m4.tool("swarm_spawn", me=wcode, agent="codex", dir=unc, prompt=task)
        check("Windows 里给 WSL 目录：默认被拒绝，命令里写的是 Windows 终端也能解析的 UNC 路径", f'swarm-bridge allow-spawn "{unc_slash}"' in out, out)
        ui = MCP([exe, "mcp"], env_to_wsl, answer={"action": "accept", "content": {"decision": "once"}})
        try:
            out = ui.tool("swarm_spawn", me=wcode, agent="codex", dir=unc, prompt="confirmed on windows")
        finally:
            ui.close()
        ulog = spawn_log(lin_home, spawn_id(out), "confirmed on windows", secs=20)
        check("Windows 里的会话要在 WSL 项目新开会话：确认框写明是哪个发行版，同意后当次就启动",
              len(ui.asked) == 1 and f"WSL {distro}" in ui.asked[0] and "实际位置" not in ui.asked[0] and "已启动 Codex" in out and "confirmed on windows" in ulog, (ui.asked, out, ulog))
        out = m4.tool("swarm_spawn", me=wcode, agent="codex", dir=unc, prompt="confirmed on windows")
        check("只同意一次：同样的请求下次仍要放行", "没有开启新开会话" in out, out)
        out = run_env(env_to_wsl, [exe, "allow-spawn", unc_slash])
        key = ("wsl:" + distro + ":" + lin_work).lower()
        check("在 Windows 终端里照抄命令放行，记下的 key 是发行版里的目录", key in out, out)
        out = run_env(env, [LIN, "allow-spawn", lin_work])
        check("在 WSL 里放行同一个目录得到同一个 key（不重复）", out.count(key) == 1, out)
        out = m4.tool("swarm_spawn", me=wcode, agent="codex", dir=unc, prompt=task + " from windows")
        wsid = spawn_id(out)
        wlog = spawn_log(lin_home, wsid, "from windows", secs=20)
        check("放行后从 Windows 在 WSL 项目里新开会话成功，并说明在 WSL 里", "已启动 Codex" in out and "WSL (" in out and wsid != "", out)
        check("假 codex 是在发行版里被启动的：参数和目录是 Linux 写法", f"FAKE-CODEX-ARGS=exec -C {lin_work} -" in wlog and f"FAKE-CODEX-CWD={lin_work}" in wlog and "from windows" in wlog, wlog)
    finally:
        m4.close()
    out = run_env(env_to_wsl, [exe, "spawn", "codex", unc, "cli from windows"])
    xsid = spawn_id(out)
    xlog = spawn_log(lin_home, xsid, "cli from windows", secs=20)
    check("Windows 上的命令行 spawn 也能到 WSL 项目", "已启动 Codex" in out and f"FAKE-CODEX-ARGS=exec -C {lin_work} -" in xlog, (out, xlog))

    # 在另一侧一启动就退出的会话，也要如实说没开成，并带回原因
    open(base + "/quit_codex.cmd", "w", newline="").write("@echo off\r\necho Not inside a trusted directory\r\nexit /b 4\r\n")
    open(lin_home + "/quit_codex.sh", "w").write("#!/bin/sh\necho 'Not inside a trusted directory'\nexit 4\n")
    os.chmod(lin_home + "/quit_codex.sh", 0o755)
    for name, e, args in (("WSL → Windows", dict(env_to_win, SWARM_BRIDGE_CODEX=base + "/quit_codex.cmd"), [LIN, "spawn", "codex", winrepo, "x"]),
                          ("Windows → WSL", dict(env_to_wsl, SWARM_BRIDGE_CODEX=lin_home + "/quit_codex.sh"), [exe, "spawn", "codex", unc, "x"])):
        out = run_env(e, args)
        check(name + "：一启动就退出的会话报告为失败，并说明原因", "失败" in out and "Not inside a trusted directory" in out and "已启动" not in out, out)

    run([LIN, "hook", "claude"], {"hook_event_name": "Stop", "session_id": "m-wsl", "cwd": base + "/repo"})
    lp = subprocess.Popen([LIN, "listen", "claude"], env=env, cwd=base, stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    lp.stdin.write(json.dumps({"hook_event_name": "Stop", "session_id": "m-wsl"}).encode())
    lp.stdin.close()
    time.sleep(1.5)
    run([exe, "stop"])
    try:
        rc = lp.wait(timeout=45)
    except subprocess.TimeoutExpired:
        lp.kill()
        rc = None
    check("中枢停掉后 WSL 监听进程退出，且没把中枢拉回来", rc == 0 and not os.path.exists(base + "/userhome/.swarm-bridge/hub.json"), rc)

    run([exe, "stop"])
    time.sleep(1)
    check("stop 后中枢退出", not os.path.exists(base + "/userhome/.swarm-bridge/hub.json"))
    out, ms = run([LIN, "hook", "codex"], pre("wsl", base + "/repo/b.txt", base + "/repo", "cold"))
    time.sleep(1.5)
    check(f"中枢未运行时 WSL hook 能把它拉起（或放行），耗时 {ms:.0f} ms", os.path.exists(base + "/userhome/.swarm-bridge/hub.json") and ms < 2500, out)
finally:
    run([exe, "stop"])
    time.sleep(1.5)
    shutil.rmtree(lin_home, ignore_errors=True)
    shutil.rmtree(base, ignore_errors=True)
    if os.path.exists(base):
        time.sleep(3)
        shutil.rmtree(base, ignore_errors=True)
    print("临时目录已删除" if not os.path.exists(base) else "临时目录残留：" + base)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
