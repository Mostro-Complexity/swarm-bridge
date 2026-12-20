#!/usr/bin/env python3
"""在 WSL 里测跨系统路径：Linux 版经管道调用 Windows 版中枢。全部放在 Windows 临时目录里，不碰任何配置。
用法：python3 -I scripts/e2e_wsl.py <linux 可执行文件> <windows 可执行文件>"""
import json, os, shutil, subprocess, sys, tempfile, time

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
