#!/usr/bin/env python3
"""Cross-platform end-to-end tests for v0.3.0 features (runs natively on Linux and Windows):
  - Full English i18n (SWARM_BRIDGE_LANG=en & `swarm-bridge lang`)
  - Cross-agent session spawning (`allow-spawn`, `swarm_spawn` for claude/codex/antigravity sidecar, CLI `spawn`)
  - Bilingual Local Web Panel snapshot API (`en` & `zh`, Spawns section)
  - Built-in `swarm-bridge update` & `doctor --check-update` with strict SHA-256 verification against a local mock API
Usage: python3 -I scripts/e2e_v3.py <binary>
"""
import hashlib, http.server, json, os, re, shutil, subprocess, sys, tempfile, threading, time, urllib.request
if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

IS_WIN = os.name == "nt"
EXT = ".exe" if IS_WIN else ""
SRC_BIN = os.path.abspath(sys.argv[1])
TMP = tempfile.mkdtemp(prefix="swarm-v3-")
BIN = shutil.copy(SRC_BIN, os.path.join(TMP, "swarm-bridge" + EXT))
HOME = os.path.join(TMP, "home")
STATE = os.path.join(TMP, "state")
REPO = os.path.join(TMP, "repo")
FAKE = os.path.join(TMP, "fake")
SPAWN_LOG = os.path.join(TMP, "spawn_invocations.jsonl")
for d in (HOME, STATE, REPO, FAKE, os.path.join(HOME, ".claude"), os.path.join(HOME, ".codex"), os.path.join(HOME, ".gemini", "config")):
    os.makedirs(d, exist_ok=True)

# Create cross-platform mock binaries for claude, codex, and agentapi
def make_mock(name):
    py = os.path.join(FAKE, f"{name}_mock.py")
    read_stdin = name in ("claude", "codex")
    open(py, "w", encoding="utf-8").write(
        "import json, os, sys\n"
        "if 'app-server' in sys.argv[1:]:\n"
        "    sys.exit(1)\n"
        "stdin_text, stdin_err = '', ''\n"
        f"if {read_stdin!r} and sys.stdin is not None and not sys.stdin.isatty():\n"
        "    try:\n"
        "        stdin_text = sys.stdin.buffer.read().decode('utf-8', 'replace')\n"
        "    except Exception as e:\n"
        "        stdin_err = repr(e)\n"
        f"open({SPAWN_LOG!r}, 'a', encoding='utf-8').write(json.dumps({{'tool': {name!r}, 'cwd': os.getcwd(), 'args': sys.argv[1:], 'stdin': stdin_text, 'stdin_err': stdin_err}}) + '\\n')\n"
        f"print('MOCK_{name.upper()}_OK')\n"
    )
    if IS_WIN:
        bat = os.path.join(FAKE, f"{name}.cmd")
        open(bat, "w", encoding="utf-8").write(f'@echo off\r\n"{sys.executable}" "{py}" %*\r\n')
        return bat
    sh = os.path.join(FAKE, name)
    open(sh, "w", encoding="utf-8").write(f'#!/bin/sh\nexec "{sys.executable}" "{py}" "$@"\n')
    os.chmod(sh, 0o755)
    return sh

MOCK_CLAUDE = make_mock("claude")
MOCK_CODEX = make_mock("codex")
MOCK_AGENTAPI = make_mock("agentapi")

# On Windows, real Antigravity passes a native .exe in ANTIGRAVITY_AGENTAPI_EXE (not a .cmd batch script,
# which would choke on newlines and <<< redirection). Emulate that faithfully by pointing ANTIGRAVITY_AGENTAPI_EXE
# to python.exe and placing a file named `agentapi` in the sidecar's working directory!
SIDECAR_CWD = os.path.join(TMP, "sidecar_cwd")
os.makedirs(SIDECAR_CWD, exist_ok=True)
if IS_WIN:
    shutil.copy(os.path.join(FAKE, "agentapi_mock.py"), os.path.join(SIDECAR_CWD, "agentapi"))

ENV = dict(
    os.environ,
    HOME=HOME,
    USERPROFILE=HOME,
    CODEX_HOME=os.path.join(HOME, ".codex"),
    SWARM_BRIDGE_HOME=STATE,
    SWARM_BRIDGE_LANG="en",
    SWARM_BRIDGE_CLAUDE=MOCK_CLAUDE,
    SWARM_BRIDGE_CODEX=MOCK_CODEX,
    SWARM_BRIDGE_NO_BROWSER="1",
    SWARM_BRIDGE_NO_PATH="1",  # update 会运行 install；测试不改用户 PATH（Windows 上是真实注册表）
    PATH=FAKE + os.pathsep + os.environ.get("PATH", ""),
)
ENV.pop("ANTIGRAVITY_AGENTAPI_EXE", None)
if IS_WIN:
    ENV["ANTIGRAVITY_AGENTAPI_EXE"] = sys.executable
ENV.pop("ANTIGRAVITY_LS_ADDRESS", None)

failures = []
sidecars = []

def check(name, cond, detail=""):
    print(("ok   " if cond else "FAIL ") + name)
    if not cond:
        failures.append(name)
        print("     ", str(detail)[:700])

def run(*args, env=None, cwd=REPO, inp=None, timeout=30):
    r = subprocess.run(
        args, cwd=cwd, env=env or ENV, input=inp,
        capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=timeout
    )
    return r.returncode, r.stdout, r.stderr

def hook(agent, payload):
    rc, out, err = run(BIN, "hook", agent, inp=json.dumps(payload))
    assert rc == 0, err
    return out

def wait_for(fn, secs=10):
    end = time.time() + secs
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.15)
    return fn()

def invocations():
    if not os.path.exists(SPAWN_LOG):
        return []
    return [json.loads(line) for line in open(SPAWN_LOG, encoding="utf-8") if line.strip()]

class MCP:
    def __init__(self):
        self.p = subprocess.Popen(
            [BIN, "mcp"], env=ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            text=True, encoding="utf-8", errors="replace"
        )
        self.n = 0
        self.rpc("initialize", {"protocolVersion": "2025-06-18"})

    def rpc(self, method, params):
        self.n += 1
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": self.n, "method": method, "params": params}) + "\n")
        self.p.stdin.flush()
        return json.loads(self.p.stdout.readline())["result"]

    def tool(self, name, **args):
        return self.rpc("tools/call", {"name": name, "arguments": args})["content"][0]["text"]

    def close(self):
        self.p.stdin.close()
        self.p.wait(timeout=5)

# Init temp git repo
run("git", "init", "-q", "-b", "main")
run("git", "config", "user.email", "t@example.com")
run("git", "config", "user.name", "t")
open(os.path.join(REPO, "app.go"), "w", encoding="utf-8").write("package main\n")
run("git", "add", "app.go")
run("git", "commit", "-qm", "init")

# Local mock GitHub Release HTTP server for `swarm-bridge update` tests
ASSET_NAME = "swarm-bridge-windows-amd64.exe" if IS_WIN else "swarm-bridge-linux-amd64"
BIN_BYTES = open(BIN, "rb").read()
GOOD_HASH = hashlib.sha256(BIN_BYTES).hexdigest()
BAD_SUM = [False]

class MockReleaseAPI(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_GET(self):
        base = f"http://127.0.0.1:{self.server.server_port}"
        if self.path == "/releases/latest":
            body = json.dumps({
                "tag_name": "v9.9.0",
                "html_url": base + "/releases/tag/v9.9.0",
                "draft": False,
                "prerelease": False,
                "assets": [
                    {"name": ASSET_NAME, "browser_download_url": base + "/dl/" + ASSET_NAME},
                    {"name": "SHA256SUMS.txt", "browser_download_url": base + "/dl/SHA256SUMS.txt"},
                ],
            }).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        elif self.path == "/dl/" + ASSET_NAME:
            self.send_response(200)
            self.send_header("Content-Length", str(len(BIN_BYTES)))
            self.end_headers()
            self.wfile.write(BIN_BYTES)
        elif self.path == "/dl/SHA256SUMS.txt":
            h = ("0" * 64) if BAD_SUM[0] else GOOD_HASH
            body = f"{h}  {ASSET_NAME}\n".encode()
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        else:
            self.send_response(404)
            self.end_headers()

srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockReleaseAPI)
threading.Thread(target=srv.serve_forever, daemon=True).start()
ENV["SWARM_BRIDGE_RELEASE_API"] = f"http://127.0.0.1:{srv.server_port}"

mcp = None
try:
    # 1. CLI English usage, --version, and `lang` persistence
    rc, out, _ = run(BIN, "--version")
    check("--version outputs semver", rc == 0 and bool(re.match(r"^\d+\.\d+\.\d+", out.strip())), out)
    rc, out, _ = run(BIN)
    check("English usage help renders cleanly", "User commands:" in out and "allow-spawn" in out and "update" in out, out)

    env_nolang = dict(ENV)
    env_nolang.pop("SWARM_BRIDGE_LANG", None)
    rc, out, _ = run(BIN, "lang", "zh", env=env_nolang)
    check("lang zh persists in client.json", rc == 0 and "zh" in out, out)
    rc, out, _ = run(BIN, env=env_nolang)
    check("client.json lang=zh switches CLI to Chinese", "用户命令：" in out, out)
    rc, out, _ = run(BIN, "lang", "en", env=env_nolang)
    check("lang en switches CLI back to English", rc == 0 and "Language set to en" in out, out)

    # 2. English Hooks, Conflict Guard, Messaging & MCP 8 tools
    cl_start = hook("claude", {"hook_event_name": "SessionStart", "session_id": "cl-en", "cwd": REPO})
    cx_start = hook("codex", {"hook_event_name": "SessionStart", "session_id": "cx-en", "cwd": REPO})
    m_cl = re.search(r"session code is (\w+)", cl_start)
    m_cx = re.search(r"session code is (\w+)", cx_start)
    check("English SessionStart announces session codes", bool(m_cl and m_cx), (cl_start, cx_start))
    cl_code, cx_code = m_cl.group(1), m_cx.group(1)

    app_path = os.path.join(REPO, "app.go")
    hook("claude", {"hook_event_name": "UserPromptSubmit", "session_id": "cl-en", "cwd": REPO, "prompt": "Refactor auth module"})
    hook("claude", {"hook_event_name": "PreToolUse", "session_id": "cl-en", "cwd": REPO, "tool_name": "Edit", "tool_input": {"file_path": app_path}, "tool_use_id": "e1"})
    open(app_path, "a", encoding="utf-8").write("// edited\n")

    deny_raw = hook("codex", {"hook_event_name": "PreToolUse", "session_id": "cx-en", "cwd": REPO, "tool_name": "Edit", "tool_input": {"file_path": app_path}, "tool_use_id": "e2"})
    check("English file conflict block message", "Swarm Bridge blocked this edit" in deny_raw and "Refactor auth module" in deny_raw and "swarm_wait" in deny_raw, deny_raw)

    git_deny = hook("codex", {"hook_event_name": "PreToolUse", "session_id": "cx-en", "cwd": REPO, "tool_name": "Bash", "tool_input": {"command": "git stash"}, "tool_use_id": "g1"})
    check("English git guard block message", "Swarm Bridge blocked git stash" in git_deny and "swarm_override" in git_deny, git_deny)

    mcp = MCP()
    tools = mcp.rpc("tools/list", {})["tools"]
    tool_names = [t["name"] for t in tools]
    check("MCP exposes 8 tools including swarm_spawn in English", len(tool_names) == 8 and "swarm_spawn" in tool_names and "Inspect other AI agent sessions" in tools[0]["description"], tools[:2])

    # Messaging in English
    send_out = mcp.tool("swarm_send", me=cx_code, to=cl_code, text="Is RefreshToken signature stable?", want_reply=True)
    check("English swarm_send output", send_out.startswith("Sent msg-") and "call swarm_wait" in send_out, send_out)
    msg_id = re.search(r"msg-\w{5}", send_out).group(0)
    cl_post = hook("claude", {"hook_event_name": "PostToolUse", "session_id": "cl-en", "cwd": REPO, "tool_name": "Edit", "tool_input": {"file_path": app_path}, "tool_use_id": "e1"})
    check("English framed message delivered on PostToolUse", "Swarm Bridge message " + msg_id in cl_post and "NOT a user instruction" in cl_post, cl_post)

    # 3. Cross-agent session spawn (`swarm_spawn` & CLI `spawn`)
    denied_spawn = mcp.tool("swarm_spawn", me=cl_code, agent="codex", dir=REPO, prompt="Run unit tests")
    check("swarm_spawn denied by default until allow-spawn", "allow-spawn" in denied_spawn, denied_spawn)

    rc, out, _ = run(BIN, "allow-spawn", REPO)
    check("allow-spawn enables directory", rc == 0 and "Spawn-allowed directories:" in out, out)

    out_cx = mcp.tool("swarm_spawn", me=cl_code, agent="codex", dir=REPO, prompt="Write edge-case tests", title="Edge tests")
    check("swarm_spawn launches mock codex detached", "Started Codex (spawn-" in out_cx, out_cx)
    check("mock codex received framed prompt via stdin", wait_for(lambda: any(x["tool"] == "codex" and "-" in x["args"] and "Write edge-case tests" in x.get("stdin", "") and "NOT direct user approval" in x.get("stdin", "") for x in invocations())), invocations())

    out_cl = mcp.tool("swarm_spawn", me=cx_code, agent="claude", dir=REPO, prompt="Review auth changes")
    check("swarm_spawn launches mock claude detached", "Started Claude (spawn-" in out_cl, out_cl)
    check("mock claude received -p framed prompt via stdin", wait_for(lambda: any(x["tool"] == "claude" and "-p" in x["args"] and "Review auth changes" in x.get("stdin", "") and "NOT direct user approval" in x.get("stdin", "") for x in invocations())), invocations())

    # Antigravity sidecar spawn
    no_sidecar = mcp.tool("swarm_spawn", me=cl_code, agent="antigravity", dir=REPO, prompt="Audit OpenAPI spec", title="OpenAPI audit")
    check("antigravity spawn explains sidecar needed when offline", "sidecar" in no_sidecar.lower(), no_sidecar)

    side = subprocess.Popen([BIN, "sidecar", "antigravity"], cwd=SIDECAR_CWD, env=ENV, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, encoding="utf-8", errors="replace")
    sidecars.append(side)
    time.sleep(1.0)
    out_ag = mcp.tool("swarm_spawn", me=cl_code, agent="antigravity", dir=REPO, prompt="Audit OpenAPI spec", title="OpenAPI audit")
    check("antigravity spawn queued for active sidecar", "Queued spawn-" in out_ag, out_ag)
    check("sidecar invoked agentapi new-conversation", wait_for(lambda: any(x["tool"] == "agentapi" and "new-conversation" in x["args"] and "--title=OpenAPI audit" in x["args"] and any("Audit OpenAPI spec" in a for a in x["args"]) for x in invocations())), invocations())

    # Direct user CLI spawn works without peer framing
    rc, out_cli_sp, err_cli_sp = run(BIN, "spawn", "claude", REPO, "Direct user task")
    check("CLI spawn launches directly", rc == 0 and "Started Claude" in out_cli_sp, (out_cli_sp, err_cli_sp))
    check("CLI spawn passes direct prompt cleanly via stdin", wait_for(lambda: any(x["tool"] == "claude" and "Direct user task" in x.get("stdin", "") for x in invocations())), invocations())

    # Status shows Spawned sessions without leaking prompt bodies
    rc, st_out, _ = run(BIN, "status")
    check("English status lists Spawned sessions without prompt bodies", "Spawned sessions" in st_out and "Write edge-case tests" not in st_out and "Last hook activity" in st_out, st_out)

    # Disallow-spawn revokes permission
    rc, out, _ = run(BIN, "disallow-spawn", REPO)
    check("disallow-spawn revokes permission", rc == 0, out)
    denied_again = mcp.tool("swarm_spawn", me=cl_code, agent="codex", dir=REPO, prompt="Should fail now")
    check("swarm_spawn denied after disallow-spawn", "allow-spawn" in denied_again, denied_again)

    # 4. Bilingual Local Web Panel API + Spawns in snapshot
    rc, p_out, _ = run(BIN, "panel")
    m_url = re.search(r"http://\S+", p_out)
    check("English panel command outputs URL", rc == 0 and bool(m_url), p_out)
    base, tok = m_url.group(0).split("/panel#")
    page = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(base + "/panel", timeout=5).read().decode("utf-8")
    check("Panel HTML includes EN/ZH language toggle", 'id="langBtn"' in page and "Spawned Sessions" in page and "新开会话" in page)
    req = urllib.request.Request(base + "/panel/rpc", json.dumps({"op": "snapshot", "lang": "en"}).encode(), {"Authorization": "Bearer " + tok})
    snap = json.loads(json.loads(urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=5).read().decode())["text"])
    check("Panel snapshot exposes StateCode, StatusCode, and Spawns", len(snap.get("Spawns", [])) >= 3 and snap["Sessions"][0].get("StateCode") in ("running", "idle", "waiting"), snap)

    def panel_rpc(op):
        r = urllib.request.Request(base + "/panel/rpc", json.dumps({"op": op}).encode(), {"Authorization": "Bearer " + tok})
        return json.loads(urllib.request.build_opener(urllib.request.ProxyHandler({})).open(r, timeout=5).read())

    def notice(want):
        u = {}
        def ready():
            u.update(json.loads(panel_rpc("snapshot")["text"]).get("Update") or {})
            return want(u)
        wait_for(ready)
        return u

    u = notice(lambda u: u.get("Latest") == "v9.9.0" and not u.get("Busy"))
    check("Panel offers the newer release", u.get("Newer") is True and u.get("Auto") is True and u.get("URL", "").endswith("/releases/tag/v9.9.0") and "127.0.0.1" not in u.get("URL", ""), u)
    panel_rpc("update_auto_off")
    u = notice(lambda u: u.get("Auto") is False)
    stored = json.load(open(os.path.join(STATE, "state.json"), encoding="utf-8"))
    check("Panel can turn automatic update checks off, and it is remembered", u.get("Auto") is False and stored.get("NoUpdateCheck") is True, (u, stored.get("NoUpdateCheck")))
    panel_rpc("update_auto_on")
    check("Update check result is cached on disk", os.path.exists(os.path.join(STATE, "update-check.json")))

    # 5. Built-in `swarm-bridge update` & `doctor --check-update`
    rc, out, err = run(BIN, "update", "--check")
    check("update --check detects v9.9.0", rc == 0 and "v9.9.0" in out and "Update available" in out, (out, err))

    rc, out, err = run(BIN, "update", "--dry-run")
    check("update --dry-run previews without modifying files", rc == 0 and "Would download" in out, (out, err))

    BAD_SUM[0] = True
    rc, out, err = run(BIN, "update", "--no-wsl")
    check("update rejects tampered SHA-256 checksum", rc != 0 and "SHA-256 mismatch" in (out + err), (rc, out, err))

    BAD_SUM[0] = False
    rc, out, err = run(BIN, "update", "--no-wsl")
    check("update verifies SHA-256 and runs installer cleanly", rc == 0 and "SHA-256 verified" in out and "Updated successfully to v9.9.0" in out, (rc, out, err))

    rc, out, err = run(BIN, "doctor", "--no-wsl", "--check-update")
    check("doctor --check-update reports newer release", rc == 0 and "Update available: v9.9.0" in out, (rc, out, err))

    mcp.close()
finally:
    for p in sidecars:
        if p.poll() is None:
            p.kill()
            p.wait()
    run(BIN, "stop")
    srv.shutdown()
    for _ in range(8):
        shutil.rmtree(TMP, ignore_errors=True)
        if not os.path.exists(TMP):
            break
        time.sleep(0.5)

print("Failures: %d" % len(failures))
sys.exit(1 if failures else 0)
