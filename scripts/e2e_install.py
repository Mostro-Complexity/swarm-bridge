#!/usr/bin/env python3
"""在当前配置的副本上测安装、重复安装、卸载。原文件只读；副本放在临时目录，结束即删，不打印内容。
用法：python3 -I scripts/e2e_install.py <可执行文件> <原始用户目录> [--windows]"""
import json, os, shutil, subprocess, sys, tempfile, time, tomllib

BIN, SRC = os.path.abspath(sys.argv[1]), sys.argv[2]
WINDOWS = "--windows" in sys.argv
if WINDOWS and not BIN.lower().endswith(".exe"):
    # Windows 变体只靠 USERPROFILE 指到临时目录来隔离，对 Linux 程序不起作用：它会把东西装进真实的主目录。
    sys.exit("--windows 需要 Windows 版程序（swarm-bridge-windows-amd64.exe），传 Linux 版会装进真实的主目录")
FILES = [".claude/settings.json", ".claude.json", ".codex/config.toml", ".codex/hooks.json", ".gemini/config/hooks.json", ".gemini/config/mcp_config.json"]
if WINDOWS:
    wintmp = subprocess.run(["/mnt/c/Windows/System32/cmd.exe", "/c", "echo %TEMP%"], capture_output=True, cwd="/mnt/c").stdout.decode("utf-8", "replace").strip()
    root = subprocess.run(["wslpath", "-u", wintmp], capture_output=True, text=True).stdout.strip() + "/swarm-bridge-install-test"
    assert not os.path.exists(root)
    os.makedirs(root)
    BIN = shutil.copy(BIN, root + "/installer.exe")
else:
    root = tempfile.mkdtemp(prefix="swarm-install-")
home, orig = root + "/home", root + "/orig"
failures = []
present = []
for f in FILES:
    if os.path.exists(f"{SRC}/{f}"):
        present.append(f)
        for d in (home, orig):
            os.makedirs(os.path.dirname(f"{d}/{f}"), exist_ok=True)
            shutil.copyfile(f"{SRC}/{f}", f"{d}/{f}")
os.makedirs(home + "/.claude", exist_ok=True)
os.makedirs(home + "/.codex", exist_ok=True)
os.makedirs(home + "/.gemini/config", exist_ok=True)
if WINDOWS:
    # 本机测试不能改真实注册表里的用户 PATH
    env = dict(os.environ, USERPROFILE=home, WSLENV="USERPROFILE/p:SWARM_BRIDGE_LANG:SWARM_BRIDGE_NO_PATH", SWARM_BRIDGE_LANG="zh", SWARM_BRIDGE_NO_PATH="1")
    state = home + "/.swarm-bridge"
else:
    state = root + "/state"
    # PATH 里不含假 HOME 下的目录，这样安装会写 shell 启动文件
    path = os.pathsep.join(p for p in os.environ.get("PATH", "").split(os.pathsep) if p and not p.startswith(root))
    env = dict(os.environ, HOME=home, SWARM_BRIDGE_HOME=state, CODEX_HOME=home + "/.codex", SWARM_BRIDGE_LANG="zh", SHELL="/bin/bash", PATH=path)
    env.pop("SWARM_BRIDGE_NO_PATH", None)
SKILLS = [home + "/.claude/skills/swarm-bridge/SKILL.md", home + "/.codex/skills/swarm-bridge/SKILL.md", home + "/.gemini/config/skills/swarm-bridge/SKILL.md"]
skills = lambda: {p: open(p, "rb").read() for p in SKILLS if os.path.exists(p)}
link, bashrc, MARK = home + "/.local/bin/swarm-bridge", home + "/.bashrc", "# >>> swarm-bridge >>>"


def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:1500])


def run(*args):
    r = subprocess.run([BIN, *args], env=env, cwd=root, capture_output=True, timeout=90)
    return r.returncode, (r.stdout + r.stderr).decode("utf-8", "replace")


def load(p):
    b = open(p, "rb").read()
    return tomllib.loads(b.decode("utf-8-sig")) if p.endswith(".toml") else json.loads(b.decode("utf-8-sig") or "{}")


def strip_ours(v):
    """去掉我们加的部分后应与原内容一致"""
    if isinstance(v, dict):
        out = {}
        for k, x in v.items():
            if k in ("swarm", "swarm-bridge"):
                continue
            y = strip_ours(x)
            if y in ({}, []):  # 两边都忽略空容器
                continue
            out[k] = y
        return out
    if isinstance(v, list):
        out = []
        for x in v:
            if isinstance(x, dict) and "swarm-bridge" in json.dumps(x) and " hook " in " " + json.dumps(x).replace('", "', " ").replace('["', " ") + " ":
                continue
            out.append(strip_ours(x))
        return out
    return v


def left_behind(v):
    """还指向我们程序的条目"""
    if isinstance(v, dict):
        cmd = v.get("command")
        return (isinstance(cmd, str) and "bin/swarm-bridge" in cmd) or any(left_behind(x) for x in v.values())
    return isinstance(v, list) and any(left_behind(x) for x in v)


try:
    snapshot = lambda: {f: open(f"{home}/{f}", "rb").read() for f in FILES if os.path.exists(f"{home}/{f}")}
    before = snapshot()
    rc, out = run("install", "--dry-run", "--no-wsl")
    check("dry-run 不改任何文件", rc == 0 and snapshot() == before, out)
    if not WINDOWS:
        check("dry-run 不建 ~/.local/bin、不写 .bashrc", not os.path.exists(home + "/.local/bin") and not os.path.exists(bashrc), out)
        check("dry-run 预告会建软链接", "会创建软链接" in out, out)
        check("dry-run 不写 skill 文件", not skills() and all(("会修改 " + p) in out for p in SKILLS), out)
    rc, out = run("install", "--no-wsl")
    print("\n".join("     | " + l for l in out.strip().splitlines()))
    check("安装成功", rc == 0, out)
    if "Codex：" in out and "读不到" not in out and "没找到" not in out:
        check("Codex 本体认得我们的 7 个 hook", "7 个 hook" in out, out)
    after = snapshot()
    if not WINDOWS:
        installed_bin = state + "/bin/swarm-bridge"
        check("~/.local/bin/swarm-bridge 是指向装好的程序的软链接", os.path.islink(link) and os.readlink(link) == installed_bin, link)
        rc_text = open(bashrc).read() if os.path.exists(bashrc) else ""
        check(".bashrc 里恰好一段 PATH 设置，且不含个人绝对路径", rc_text.count(MARK) == 1 and '"$HOME/.local/bin:$PATH"' in rc_text and home not in rc_text, rc_text)
        check("安装结束提示打开新终端后直接运行", "source ~/.bashrc" in out and "swarm-bridge panel" in out, out)
        r = subprocess.run(["bash", "--norc", "--noprofile", "-c", ". ~/.bashrc; command -v swarm-bridge"], env=env, capture_output=True, text=True, timeout=30)
        check("新 bash 里能直接找到 swarm-bridge", r.stdout.strip() == link, (r.stdout, r.stderr))
    pid = json.load(open(state + "/hub.json"))["pid"]
    if WINDOWS:
        out = subprocess.run(["/mnt/c/Windows/System32/tasklist.exe", "/fi", f"PID eq {pid}", "/fo", "csv", "/nh"], capture_output=True).stdout.decode("utf-8", "replace")
    else:
        out = os.path.basename(os.readlink(f"/proc/{pid}/exe"))
    check("中枢是从装好的位置启动的，不占安装包", "swarm-bridge" in out and "installer" not in out, out)
    if not WINDOWS:
        sk = skills()
        check("三家 agent 都装了 swarm-bridge skill", len(sk) == 3 and all(b.startswith(b"---\nname: swarm-bridge\n") and b"managed by swarm-bridge install" in b for b in sk.values()), list(sk))
    check("写出的文件都能解析", all(load(f"{home}/{f}") is not None for f in after))
    sidecar = f"{home}/.gemini/config/sidecars/swarm-bridge-wake/sidecar.json"
    switches = f"{home}/.gemini/config/config.json"
    if "antigravity：" in out:
        s = load(sidecar) or {}
        check("装了 Antigravity 的后台进程配置", s.get("args") == ["sidecar", "antigravity"] and "swarm-bridge" in s.get("command", ""), s)
        check("没有替用户打开它", not os.path.exists(switches))
    for f in present:
        o, n = load(f"{orig}/{f}"), load(f"{home}/{f}")
        check(f"{f}：原有内容没变", strip_ours(n) == strip_ours(o))
    rc_before = open(bashrc, "rb").read() if os.path.exists(bashrc) else None
    rc, out = run("install", "--no-wsl")
    check("重复安装不再改配置", rc == 0 and snapshot() == after)
    if not WINDOWS:
        check("重复安装 skill 无需改动", skills() == sk and all(("无需改动 " + p) in out for p in SKILLS), out)
    if not WINDOWS:
        check("重复安装不再改 .bashrc", (open(bashrc, "rb").read() if os.path.exists(bashrc) else None) == rc_before and "已修改 " + bashrc not in out, out)
    # 模拟升级：agent 开着（MCP 进程正在运行装好的程序）时连装两次
    installed = state + "/bin/swarm-bridge" + (".exe" if WINDOWS else "")
    busy = subprocess.Popen([installed, "mcp"], env=env, cwd=root, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    busy.stdin.write(b'{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}\n')
    busy.stdin.flush()
    busy.stdout.readline()
    rcs = [run("install", "--no-wsl") for _ in range(2)]
    check("程序正在运行时连续升级两次都成功", all(r[0] == 0 for r in rcs), rcs[-1][1])
    busy.stdin.close()
    busy.wait(timeout=20)
    rc, out = run("doctor", "--no-wsl")
    check("doctor 认为配置完整", "配置缺失" not in out and "中枢正常" in out, out)
    rc, out = run("status")
    check("status 提示装好后还没运行过的 agent", "装好后 hook 还没运行过" in out and "配置缺失" not in out, out)
    rc, out = run("uninstall", "--no-wsl")
    check("卸载成功", rc == 0, out)
    for f in FILES:
        p = f"{home}/{f}"
        if f in present:
            # 取样的机器可能已经装过旧版，所以两边都先去掉我们的条目再比
            check(f"{f}：卸载后原有内容没变且没有残留", strip_ours(load(p)) == strip_ours(load(f"{orig}/{f}")) and not left_behind(load(p)))
        elif os.path.exists(p):
            left = open(p).read().strip()
            check(f"{f}（安装时新建）：卸载后不含我们的条目", "swarm" not in left, left)
    if not WINDOWS:
        check("卸载后 skill 连目录一起删掉", not skills() and not any(os.path.exists(os.path.dirname(p)) for p in SKILLS), out)
    check("后台进程配置连目录一起删掉", not os.path.exists(os.path.dirname(sidecar)))
    if not WINDOWS:
        check("卸载后软链接已删除", not os.path.lexists(link))
        check("卸载后 .bashrc 里没有 PATH 设置", not os.path.exists(bashrc) or MARK not in open(bashrc).read())
    check("程序和状态已删除", not os.path.exists(state + "/client.json") and not os.path.exists(state + "/bin"), os.listdir(state) if os.path.exists(state) else "")
finally:
    run("stop")
    for _ in range(10):  # Windows 上进程退出前文件可能还锁着
        shutil.rmtree(root, ignore_errors=True)
        if not os.path.exists(root):
            break
        time.sleep(1)
    print("临时副本已删除" if not os.path.exists(root) else "残留：" + root)
print("失败 %d 项" % len(failures))
sys.exit(1 if failures else 0)
