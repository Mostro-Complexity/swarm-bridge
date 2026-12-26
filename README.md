<div align="center">

<img src="docs/assets/social-preview.png" alt="Swarm Bridge — Coordinate Claude Code, Codex & Antigravity on one machine" width="100%" />

# Swarm Bridge

**Run Claude Code, Codex, and Antigravity on the same repo — without overwriting each other's code, ruining Git state, or copy-pasting between chat windows.**

[![CI](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Mostro-Complexity/swarm-bridge)](https://github.com/Mostro-Complexity/swarm-bridge/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B%20%7C%20zero%20deps-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**English** | [简体中文](README.zh-CN.md)

</div>

---

<div align="center">
  <img src="docs/assets/demo.gif" alt="Swarm Bridge 3-second visual demo" width="100%" />
  <p>
    <sub>
      <em>Illustrated walkthrough of Swarm Bridge v0.3.1.</em> · <a href="docs/assets/demo.mp4">Watch full 40-second HD video (MP4)</a>
    </sub>
  </p>
</div>

## Install in One Line

Supports **Windows (auto-configures Windows + all WSL 2 distros)** and **Linux** (`x86-64`). Both scripts automatically verify `SHA256SUMS.txt` before installing.

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.ps1 | iex
```

**Linux:**
```bash
curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash
```

> Want to preview what will change first? Pass `-DryRun` (PowerShell) or `-s -- --dry-run` (bash). Existing configs are always backed up to `~/.swarm-bridge/backups/`, and `swarm-bridge uninstall` removes everything cleanly. The installer also puts `swarm-bridge` on your PATH, so you can run it directly afterwards (Windows: immediately, in the same PowerShell; Linux/WSL: in a new terminal if it isn't already on PATH).

### 3 Quick Steps After Installing

1. **Restart** any already-open Claude Code, Codex, or Antigravity windows.
2. **Codex users**: run `codex`, type `/hooks`, and trust the `swarm-bridge` entries (once on Windows and once per WSL distro).
3. **Antigravity users (optional)**: to let sleeping Antigravity chats wake up automatically, enable **Swarm Bridge 唤醒** in Antigravity Automations.

---

## Why Use Swarm Bridge?

| Without Swarm Bridge | With Swarm Bridge |
| --- | --- |
| Two AIs edit `login.go` at the same time — one silently overwrites the other | The second AI pauses automatically and resumes the moment the first finishes |
| One AI runs `git stash` or `git add -A` and sweeps up another AI's unfinished work | Broad Git commands touching another AI's edits are blocked; commits on its own files pass |
| You manually copy-paste API changes between open AI windows | AIs message each other directly — and wake up idle peers to reply |

<div align="center">
  <img src="docs/assets/overview.png" alt="3 Things Swarm Bridge Solves" width="100%" />
</div>

## What It Does

- **Stops file overwrites** — When Claude is editing a file, Codex is politely paused with a clear note on who is editing it, then resumes automatically as soon as it's free (or can proceed if urgent with a logged reason).
- **Protects unsaved Git work** — Blocks risky repo-wide Git commands (`git stash`, `git add -A`, `git reset --hard`, branch switches) whenever another AI has uncommitted edits, while letting each AI commit its own files normally.
- **Lets your AIs talk & wake each other up** — Instead of you playing messenger between windows, AIs send quick async messages to each other; idle sessions wake up automatically to answer.
- **Lets one AI bring in another — with your OK** — One AI can start a fresh Claude, Codex, or Antigravity session to help with a subtask. It asks you first, right in the chat: allow it once, or always for that folder.
- **Teaches your AIs how to use it** — Installs a small `swarm-bridge` skill for Claude Code, Codex, and Antigravity, so they know what to do when an edit is blocked or when you say "hand this to Codex" (instead of working around Swarm Bridge).
- **One sleek dashboard & one-click pause** — Run `swarm-bridge panel` to open a Fluent-inspired local dashboard with Light/Dark themes, sidebar navigation, live activity timeline, **EN / 中文** toggle, and a big **Protection On/Off** switch whenever you want to step in. When a newer release is out, the panel says so and shows the command to upgrade.
- **100% local & safe** — Runs quietly on your own computer (`127.0.0.1`), requires no cloud account, backs up your configs before installing, and never blocks your AIs if it isn't running.

<div align="center">
  <img src="docs/assets/panel-preview.png" alt="Swarm Bridge Local Browser Dashboard" width="100%" />
</div>

### Everyday Commands

```bash
# Open the browser dashboard (EN / 中文 switchable)
swarm-bridge panel

# See who is editing what right now
swarm-bridge status

# Pause or resume everything
swarm-bridge pause
swarm-bridge resume

# Switch CLI language anytime (auto-detects your OS by default)
swarm-bridge lang en   # or zh / auto

# Check for or install updates (always verifies SHA-256)
swarm-bridge update --check
swarm-bridge update
```

*(The installer puts `swarm-bridge` on your PATH: on Windows it works right away in the same PowerShell window; on Linux/WSL open a new terminal if it isn't found yet. Opted out with `--no-path`? Use `~/.swarm-bridge/bin/swarm-bridge` instead.)*

---

## Current Status (v0.3.1)

> [!IMPORTANT]
> **What is verified today vs. what is still experimental:**
> - **Verified automatically on both Linux and native Windows CI**: file & Git conflict protection, cross-agent messaging, opt-in transcript reading, opt-in new session launching (tested with mock CLIs), English/Chinese UI, browser dashboard (verified in Chromium), installer/uninstaller, and SHA-256-verified self-updates.
> - **Idle session wake**: Verified on real **Claude Desktop** and **Codex Desktop** in WSL sessions. **Antigravity** idle wake & session spawning use its opt-in background sidecar and are currently **verified with mock commands only** (live Antigravity host check pending).
> - **Confirming in the chat**: Verified with the real Claude Code (2.1.353) and Codex (0.179.0) programs, both in their terminal UI and over the interface their desktop apps use, and by a person in **Claude Desktop** (a WSL session starting Codex in a Windows project). How it looks in Codex Desktop has not been checked yet.
> - **Real desktop GUI apps** on native Windows and Linux desktops have not yet been verified end-to-end (native Windows CLI/Hub/Hook/MCP/update tests pass on `windows-latest` CI).

---

## Technical Details & Reference

<details>
<summary><strong>How it works under the hood (Architecture diagram)</strong></summary>

<br />

<div align="center">
  <img src="docs/assets/architecture.png" alt="Swarm Bridge Local Architecture" width="100%" />
</div>

- Each machine runs **one local Hub** on `127.0.0.1:<ephemeral-port>` with per-session Bearer tokens, started on demand and auto-exiting after 10 minutes idle.
- In **Windows + WSL 2**, WSL hooks call the Windows binary over stdin/stdout pipes — **zero extra open ports**.
- If the Hub is unreachable, hooks **fail open** so your agents are never stuck.

</details>

<details>
<summary><strong>All CLI commands</strong></summary>

| Command | Description |
| --- | --- |
| `status` | Active sessions, file locks, recent blocks/overrides, message & spawn summaries (without bodies), hook health |
| `panel` | Open the token-protected local web panel (`127.0.0.1`) with live `EN / 中文` switch |
| `share <dir>` / `unshare <dir>` | Always let peers read recent conversation turns in `<dir>`, or stop doing so. Without it you are asked in the chat each time |
| `allow-spawn <dir>` / `disallow-spawn <dir>` | Always let peers start new agent sessions in `<dir>`, or stop doing so. Without it you are asked in the chat each time |
| `spawn <agent> <dir> <prompt>` | Directly launch a new `claude`, `codex`, or `antigravity` session in `<dir>` (on the Windows or WSL side, whichever owns the path) |
| `wake <1-24\|off>` | Max idle hours for waking sessions, or disable waking (`default: 4h`) |
| `lang [en\|zh\|auto]` | Set display language (or temporarily override with `SWARM_BRIDGE_LANG=en\|zh`) |
| `pause` / `resume` | Globally pause or resume all guards, messaging, and spawning |
| `exclude <dir>` / `include <dir>` | Exclude a directory from Swarm Bridge completely |
| `ttl [minutes]` | File-lock inactivity timeout (`default: 10 min`) |
| `doctor` | Self-check config integrity, hub health, Codex hook trust, Antigravity sidecar (`--check-update` to query releases) |
| `update` | Check and install SHA-256-verified releases (`--check`, `--dry-run`, `--prerelease`, `--version`, `--force`) |
| `install` / `uninstall` | Install, upgrade, repair, or uninstall (`--dry-run`, `--no-wsl`, `--agents claude,codex,antigravity`) |
| `stop` / `version` | Stop the Hub / print installed version (`-v`, `--version`) |

</details>

<details>
<summary><strong>All 8 MCP tools exposed to agents</strong></summary>

| Tool | Purpose |
| --- | --- |
| `swarm_status` | List other active sessions (dir, branch, goal, edited files); pass `me` to pick up pending messages |
| `swarm_send` | Send an async message (`me`, `to`, `text`, optional `want_reply`) |
| `swarm_reply` | Reply to a received message (`me`, `id`, `text`) |
| `swarm_read` | Read recent turns of a peer session (you confirm in the chat, unless `share <dir>` covers it) |
| `swarm_spawn` | Start a new `claude`, `codex`, or `antigravity` session (you confirm in the chat, unless `allow-spawn <dir>` covers it). It starts in the environment that owns `dir`: a Windows path such as `C:\proj` starts it on Windows even from WSL, and `\\wsl.localhost\<distro>\…` starts it in that distro from Windows |
| `swarm_wait` | Wait for a blocked file to release (`ticket`) or wait for a reply (`msg-...`) |
| `swarm_override` | Request a one-time pass for a blocked edit/Git command with a logged `reason` sent to the holder |
| `swarm_goal` | Share a one-line summary of the session's current objective |

**Safety guardrails**:
- Busy agents receive messages after their next tool call without interruption; idle agents wake via Claude `asyncRewake`, Codex `codex queue` (note: appears visually as a user-side message in Codex UI), or Antigravity's opt-in sidecar.
- Max **6 consecutive agent-to-agent hops** without user input, counting messages and new sessions; **15 msgs/h** per session (**30/h** total); 2h undelivered expiry; 24h body deletion.
- Starting a session or reading a peer's conversation needs your OK. The app shows who asks, the directory (Windows or which WSL distro) and the task, and you pick **just this once** or **always for this directory**. A whole drive or home directory can only be allowed once. After a no, that session does not ask about the same directory again until you write something or 15 minutes pass.
- The app may first ask its own question, whether the agent may use the `swarm_spawn` tool at all. Choose "always allow" there and only the directory question remains.
- Where the app cannot show that question (Antigravity, Codex with approvals set to `never`, unattended runs), nothing is started or read, and the agent gives you the `allow-spawn` / `share` command instead. An agent that runs those commands itself is stopped by the hook.
- Claude Desktop shows the question only in a turn you started by writing in that chat. When an agent was woken by another agent or a schedule, the app closes the question unseen and the agent tells you so: write anything there, such as "try again", and it comes up.
- A new Claude or Codex session runs in the background, without a window, using that agent's command-line version (`claude`, `codex`), which must be installed and signed in on that side. Nobody can approve anything there, so it can only do what its own settings allow without asking: Claude edits files only if your permission rules allow it, Codex only in a project you have trusted. Codex also needs the directory to be a Git repository. A session that quits right after starting is reported as failed, with the reason.
- A new session sends its result to the session that asked for it, even when the hop limit has been reached. For that, Swarm Bridge's own status and message tools work there without approval; starting further sessions (`swarm_spawn`) and forcing a way past a block (`swarm_override`) do not.
- Sessions that start sessions may go **3 levels** deep. Spawning is also limited to **4/h** per session (**8/h** total), and tasks are passed over stdin (no prompt content in process lists).
- All peer messages & spawned tasks are wrapped in explicit `<<<...>>>` markers stating they are peer context — **not** user authorization.

</details>

<details>
<summary><strong>The installed agent skill</strong></summary>

`install` writes a short playbook, `SKILL.md`, for each detected agent:

| Agent | Location |
| --- | --- |
| Claude Code | `~/.claude/skills/swarm-bridge/SKILL.md` |
| Codex | `$CODEX_HOME/skills/swarm-bridge/SKILL.md` (default `~/.codex`) |
| Antigravity | `~/.gemini/config/skills/swarm-bridge/SKILL.md` |

- It tells the agent how to use the 8 `swarm_*` tools: check peers and set a goal at the start, wait instead of working around a blocked edit or Git command, write self-contained messages, and treat peer messages as context rather than user approval.
- When you ask an agent to hand work to (or start) another agent, it calls `swarm_spawn`, and the app asks you to confirm if that folder is not allowed yet. If you say no, or the app cannot ask, it stops and shows you the two commands to choose from (`swarm-bridge allow-spawn <dir>`, or `swarm-bridge spawn <agent> <dir> "<task>"`) instead of launching the other agent's CLI itself.
- The file carries a `<!-- managed by swarm-bridge install -->` line. Reinstalling updates it; `uninstall` removes it. A `swarm-bridge/SKILL.md` without that line is yours and is never touched. Other skills are never touched. `doctor` reports a missing or outdated skill.

</details>

<details>
<summary><strong>Privacy, data flow & known limitations</strong></summary>

- **No cloud backend, no telemetry.** Swarm Bridge goes online in two cases only: you run `swarm-bridge update` (or `doctor --check-update`), or the web panel is open, in which case it asks GitHub for the latest release at most once a day so it can offer an upgrade. That request carries just your version number, nothing is downloaded or installed, and you can turn it off in the panel under **Settings → Updates** (or with `SWARM_BRIDGE_NO_UPDATE_CHECK=1`).
- Because agents coordinate locally, session goals (first line of latest prompt), edited file paths, cross-agent messages, and the spawn prompts and transcripts you approved enter the receiving agent's context — and therefore go to **that agent's model provider**. Exclude sensitive projects via `swarm-bridge exclude <dir>`.
- **Known limitations**:
  - Direct shell file edits (`sed -i`, code generators) cannot be blocked beforehand (notified after the fact, not tracked by Git guard).
  - Git commands hidden inside scripts or aliases are not intercepted.
  - Crashed sessions release held file locks after the TTL expires (default 10 min).
  - Claude Code caps consecutive background `asyncRewake` wakes; Antigravity lacks "waiting on user" / "ended" events.
  - Currently `x86-64` (`amd64`) only.

</details>

<details>
<summary><strong>Build from source, testing & release process</strong></summary>

Zero external Go dependencies (Go 1.24+):

```bash
git clone https://github.com/Mostro-Complexity/swarm-bridge.git
cd swarm-bridge
go test -race ./... && go vet ./... && GOOS=windows go vet ./...
scripts/build.sh
```

Or install on native Linux via `go install github.com/Mostro-Complexity/swarm-bridge/cmd/swarm-bridge@latest` (note: Windows + WSL 2 users should use the Release binary or `scripts/build.sh` so the Linux payload is embedded).

- Portable CI suites (`e2e.py`, `e2e_msg.py`, `e2e_v3.py`, `e2e_install.py`) run on Ubuntu and native Windows (`windows-latest`).
- Host-dependent suites (`e2e_wsl.py`, `e2e_claude.py`, `e2e_codex.py`, `--windows` install) can be run safely in temp dirs via `python3 -I scripts/verify_host.py`.
- **Versioning (`X.Y.Z`)**: Updates increment only the **last** digit (`0.3.0` → `0.3.1` → `0.3.2`); optional test pre-releases use a hyphen suffix (`v0.3.1-rc.1`). See [docs/releasing.md](docs/releasing.md) and [CHANGELOG.md](CHANGELOG.md).

</details>

---

## License

[MIT](LICENSE)
