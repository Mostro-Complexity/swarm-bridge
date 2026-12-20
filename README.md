<div align="center">

<img src="docs/assets/social-preview.png" alt="Swarm Bridge — Coordinate Claude Code, Codex & Antigravity on one machine" width="100%" />

# Swarm Bridge

**Let Claude Code, Codex, and Antigravity see what each other is editing, guard files & Git, exchange messages, and wake idle sessions — all on one machine.**

[![CI](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Mostro-Complexity/swarm-bridge)](https://github.com/Mostro-Complexity/swarm-bridge/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B%20%7C%20zero%20deps-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**English** | [简体中文](README.zh-CN.md)

</div>

---

Running **Claude Code**, **Codex**, and **Antigravity** side by side on the same repository is powerful — until two agents overwrite the same file, one runs `git stash` on another's uncommitted work, or an idle session sits unaware of a breaking signature change.

**Swarm Bridge** is a single-binary, zero-dependency Go daemon (`127.0.0.1` only) that connects all three agents through their native hooks and stdio MCP tools across **Windows (including WSL 2)** and **Linux (x86-64)**.

## Demo

<div align="center">
  <img src="docs/assets/demo.gif" alt="Swarm Bridge Demo Walkthrough" width="100%" />
  <p>
    <sub>
      <em>Simulated multi-agent walkthrough powered by real Swarm Bridge v0.2.0 outputs and a real browser capture of the local web panel.</em><br />
      <a href="docs/assets/demo.mp4">Watch the full 74-second HD demo video (MP4)</a>
    </sub>
  </p>
</div>

## Features

- **File conflict guard**: When two sessions edit the same file, `PreToolUse` blocks the second edit and shows who holds the file and what they are working on. The blocked agent can call `swarm_wait` to resume automatically on release, or `swarm_override` with a logged reason delivered to the holder.
- **Git operation protection**: When a repository contains uncommitted edits made by another session, broad commands (`git add -A`, `git stash`, `git reset --hard`, `git checkout --`, branch switches, etc.) are blocked, while scoped operations on your own files pass through.
- **Cross-agent async messaging & idle wake**: Sessions discover peers via `swarm_status`, exchange asynchronous messages with `swarm_send` / `swarm_reply`, and wake idle peers automatically (or queue messages cleanly if busy).
- **Opt-in cross-agent session spawning**: Explicitly allow a project directory (`swarm-bridge allow-spawn <dir>`) so agents can launch a new **Claude Code**, **Codex**, or **Antigravity** session via `swarm_spawn` (with anti-injection framing, depth/rate limits, and full audit logging). Disabled by default.
- **Opt-in transcript reading**: With explicit per-directory consent (`swarm-bridge share <dir>`), an agent can inspect another session's recent turns via `swarm_read`. Disabled by default.
- **Bilingual CLI, Hub & Local Web Panel (EN / 中文)**: Auto-detects system/browser language, switchable via `swarm-bridge lang [en|zh|auto]`, `SWARM_BRIDGE_LANG`, or the live `EN / 中文` button in the local web panel (`swarm-bridge panel`).
- **One-command verified install & self-update**: Install via `install.ps1` / `install.sh` and upgrade anytime with `swarm-bridge update` (strictly verifies `SHA256SUMS.txt`, never phones home in the background).
- **Zero cloud relay & fail-open**: One local hub per machine on `127.0.0.1`, started on demand and automatically exiting after 10 minutes idle. If the hub is unreachable, hooks fail open so your agents are never stuck.

---

## Current Status (v0.3.0)

> [!IMPORTANT]
> **Honest verification status as of `v0.3.0`:**
> - **Implemented & verified in CI (Ubuntu Linux + native Windows `windows-latest`)**: Install/uninstall with automatic config backups, session awareness, file conflict guard, Git protection, cross-agent messaging, opt-in transcript reading, opt-in session spawning (`swarm_spawn` with mock CLIs/sidecar), English/Chinese i18n, `swarm-bridge update` SHA-256 verification, and local web panel (verified in browser).
> - **Idle session wake & spawning**:
>   - **Claude Desktop & Codex Desktop**: Idle wake verified in WSL sessions; `swarm_spawn` verified with mock CLIs in CI.
>   - **Antigravity**: Idle wake (`send-message`) and spawning (`new-conversation`) use the opt-in background sidecar; currently **verified with mock `agentapi` commands only** and not yet confirmed end-to-end on a live Antigravity instance.
> - **Pending live desktop GUI verification**: Real desktop GUI apps on native Windows and native Linux desktops (native Windows binary/hub/hook/MCP/spawn/update E2E passes in `windows-latest` CI). Run `python3 -I scripts/verify_host.py` on your machine to run host-dependent checks safely in temporary directories.

---

## How It Works

### Architecture

<div align="center">
  <img src="docs/assets/architecture.png" alt="Swarm Bridge Local Architecture" width="100%" />
</div>

- Each machine runs **one local Hub** listening exclusively on `127.0.0.1:<ephemeral-port>` with per-session Bearer tokens.
- In **Windows + WSL 2**, hooks inside WSL invoke the Windows binary over standard stdin/stdout process pipes — **no extra TCP ports are opened across the WSL boundary**.
- Idle sessions wait for messages via lightweight listeners (4-hour default wake window, skipped in non-interactive `claude -p` / SDK runs). Antigravity uses a single opt-in sidecar per environment that does not prevent the Hub from idle-exiting when no wakeable Antigravity session exists.

### Protection & Messaging Flows

<div align="center">
  <img src="docs/assets/workflow.png" alt="Swarm Bridge File/Git Guard and Messaging Flows" width="100%" />
</div>

### Local Web Panel

Run `swarm-bridge panel` to inspect live sessions, cross-agent messages, block/override history, and toggle global pause/resume. The panel is bound strictly to `127.0.0.1` with a session token in the URL fragment (invalidated when the Hub restarts) and strict CSP headers.

<div align="center">
  <img src="docs/assets/panel-preview.png" alt="Swarm Bridge Local Web Panel Screenshot" width="760" />
</div>

---

## Installation

### Option 1: One-Command Verified Install (Recommended)

Both scripts download the latest release binary and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/Mostro-Complexity/swarm-bridge/releases), strictly verify the SHA-256 checksum, and run `install` (currently `x86-64` / `amd64`).

#### Windows (automatically configures Windows + all WSL 2 distros)

```powershell
# Install or upgrade (auto-configures Windows and detected WSL 2 distros)
irm https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.ps1 | iex
```

#### Native Linux (x86-64)

```bash
# Preview changes first (optional): add `-s -- --dry-run`
curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash
```

### Option 2: Manual Download from GitHub Releases

Download `swarm-bridge-windows-amd64.exe` (embeds the Linux binary for WSL 2) or `swarm-bridge-linux-amd64` along with `SHA256SUMS.txt` from [GitHub Releases](https://github.com/Mostro-Complexity/swarm-bridge/releases), verify the hash, and run `install --dry-run` / `install`.

### Upgrading Later

Once `v0.3.0+` is installed, check or apply updates anytime (strictly opt-in, verifies `SHA256SUMS.txt`):

```bash
~/.swarm-bridge/bin/swarm-bridge update --check   # Check only
~/.swarm-bridge/bin/swarm-bridge update           # Download, verify SHA-256, and upgrade
```

### Option 3: Build from Source (Go 1.24+, zero external dependencies)

```bash
git clone https://github.com/Mostro-Complexity/swarm-bridge.git
cd swarm-bridge
scripts/build.sh
# Produces dist/swarm-bridge-linux-amd64 and dist/swarm-bridge-windows-amd64.exe (with embedded Linux payload)
```

For native Linux only (without WSL payload embedding), you can also install via Go:

```bash
go install github.com/Mostro-Complexity/swarm-bridge/cmd/swarm-bridge@latest
```

> **Where files are stored**: The installer copies the binary to `~/.swarm-bridge/bin/` (`%USERPROFILE%\.swarm-bridge\bin\` on Windows), stores runtime state under `~/.swarm-bridge/`, and backs up every modified config file to `~/.swarm-bridge/backups/` before touching it. It only adds/removes its own entries and does **not** modify your `PATH`.

### Required Post-Install Steps

1. **Restart open agent apps**: Sessions opened before installation/upgrade will not see the new hooks or MCP tools until restarted.
2. **Codex — trust hooks**: Run `codex`, type `/hooks`, and trust the entries containing `swarm-bridge` (once on Windows and once in each WSL distro). Untrusted hooks are silently skipped by Codex.
3. **Antigravity — opt-in idle wake (optional)**: In Antigravity **Automations**, enable **Swarm Bridge 唤醒** (disabled by default; the installer will never flip it on for you). Without it, messages to idle Antigravity sessions wait in the inbox until the session's next activity.

Run `~/.swarm-bridge/bin/swarm-bridge doctor` (or `%USERPROFILE%\.swarm-bridge\bin\swarm-bridge.exe doctor`) anytime to verify config integrity, hub health, and Codex hook trust status.

---

## CLI Commands

After installation, invoke the binary from `~/.swarm-bridge/bin/swarm-bridge` (Linux/WSL) or `%USERPROFILE%\.swarm-bridge\bin\swarm-bridge.exe` (Windows):

| Command | Description |
| --- | --- |
| `status` | Show active sessions, file locks, recent blocks/overrides, message & spawn summaries (without bodies), and hook health |
| `panel` | Open the bilingual token-protected local web panel (`127.0.0.1`) |
| `share <dir>` / `unshare <dir>` | Allow or revoke peer agents reading transcripts for sessions in `<dir>` (disabled by default) |
| `allow-spawn <dir>` / `disallow-spawn <dir>` | Allow or revoke peer agents spawning new sessions in `<dir>` (disabled by default) |
| `spawn <agent> <dir> <prompt>` | Directly launch a new `claude`, `codex`, or `antigravity` session in `<dir>` |
| `wake <1-24\|off>` | Configure max idle window (in hours) for waking sessions, or disable waking (`default: 4h`) |
| `lang [en\|zh\|auto]` | View or set CLI/Hub language preference (or override via `SWARM_BRIDGE_LANG`) |
| `pause` / `resume` | Globally pause or resume all conflict guards, messaging, and spawning |
| `exclude <dir>` / `include <dir>` | Exclude a directory from Swarm Bridge coordination, or re-include it |
| `ttl [minutes]` | View or set file-claim inactivity timeout (`default: 10 min`) |
| `doctor` | Self-check installation, config integrity, hub responsiveness, Codex trust, and Antigravity sidecar (`--check-update` to also query latest release) |
| `update` | Explicitly check for and install verified releases (`--check`, `--dry-run`, `--prerelease`, `--version`, `--force`) |
| `install` / `uninstall` | Install, repair, upgrade, or cleanly uninstall (`--dry-run`, `--no-wsl`, `--agents claude,codex,antigravity`) |
| `stop` | Stop the background Hub process |
| `version` | Print installed binary version (aliases: `-v`, `--version`) |

---

## MCP Tools (Available to Agents)

Every configured agent receives a lightweight stdio MCP server (`swarm`) exposing 8 concise tools:

| Tool | Purpose |
| --- | --- |
| `swarm_status` | List other active sessions (directory, branch, goal, edited files); pass `me` to also pick up pending inbox messages |
| `swarm_send` | Send an async message to another session (`me`, `to`, `text`, optional `want_reply`) |
| `swarm_reply` | Reply to a received message (`me`, `id`, `text`) |
| `swarm_read` | Read recent turns of another session (only works if the user enabled `share <dir>` for that project) |
| `swarm_spawn` | Start a new session for `claude`, `codex`, or `antigravity` (only works if the user enabled `allow-spawn <dir>`) |
| `swarm_wait` | Wait for a blocked file to be released (`ticket`), or wait for a reply to a sent message (`msg-...`) |
| `swarm_override` | Request a one-time pass for a blocked file/Git action with a mandatory `reason` (logged & sent to the holder) |
| `swarm_goal` | Publish a one-line summary of the session's current objective for peer visibility |

---

## Messaging & Idle Wake Details

Sessions identify themselves with a short 4-character session code announced at `SessionStart` (and visible in `swarm_status`). All delivery is asynchronous:

| Recipient State | Delivery Behavior |
| --- | --- |
| **Busy** (`running` / `waiting`) | Delivered cleanly after the next tool call (`PostToolUse`) or at end of turn — never interrupts an active tool call |
| **Idle** (within `wake` window) | Woken via native mechanism: **Claude Code** (`asyncRewake` background Stop hook), **Codex** (`codex queue`), **Antigravity** (opt-in sidecar calling `agentapi send-message` — mock-tested only) |
| **Unwakeable** (muted, ended, or wake off) | Stored in inbox and delivered on the session's next activity |

**Built-in safeguards:**
- Maximum **6 consecutive agent-to-agent hops** without user intervention (prevents runaway loops).
- Rate limits: **15 messages/hour per session**, **30 messages/hour globally**; max 4,000 characters per message.
- Undelivered messages expire after **2 hours**; message bodies are automatically purged after **24 hours**.
- Every delivered message is wrapped in explicit boundary markers (`<<<msg-...>>>`) stating it is peer context — **not** a user instruction or approval.
- **Note for Codex**: Because `codex queue` injects queued prompts into the user input queue, a wake message appears visually like a user-side turn in Codex's UI (still carrying the Swarm Bridge peer disclaimer).

---

## Privacy & Data Flow

Swarm Bridge has **no cloud backend, no telemetry, and no background network calls**. State and config backups stay on local disk (`~/.swarm-bridge/`). The only external network request is an explicit user-run `swarm-bridge update` (or `doctor --check-update`), which queries GitHub Releases and verifies `SHA256SUMS.txt`.

However, because Swarm Bridge shares coordination metadata *between* your local agents, the following fields may enter another agent's context — and thus be sent to **that agent's model provider**:
- Session goal (derived from the first line of your latest prompt, or set via `swarm_goal`)
- Paths of files currently being edited
- Cross-agent messages (`swarm_send` / `swarm_reply`) and opt-in spawned task prompts (`swarm_spawn`, disabled unless `allow-spawn <dir>` is enabled)
- Recent conversation transcripts **only** for directories where you explicitly ran `swarm-bridge share <dir>`

Use `swarm-bridge exclude <dir>` for directories you never want visible to other agents.

---

## Known Limitations

- **Shell-based file writes** (e.g. `sed -i`, code generators, build scripts) cannot be blocked preemptively; Swarm Bridge detects modifications afterward and notifies both sessions, and such changes are not covered by Git guard ownership.
- **Hidden Git commands** inside shell scripts or aliases are not parsed or intercepted.
- **Crashed sessions** release held file claims automatically after the claim TTL expires (default 10 minutes).
- **Claude Code** limits consecutive background `asyncRewake` wakes; once exceeded, further messages wait for the session's next activity.
- **Antigravity** only exposes its messaging API endpoint/credentials to sidecars it launches itself (not hooks), so idle wake requires manually enabling its Automations sidecar. Antigravity also lacks dedicated events for "waiting on user" and "session ended" states.
- **Architecture**: Currently supports `x86-64` (`amd64`) only.

---

## Development, Testing & Releasing

### Running Tests

```bash
# Go unit tests and static checks (Windows + Linux)
go test -race ./...
go vet ./...
GOOS=windows go vet ./...

# Build Linux + Windows (with embedded Linux payload)
scripts/build.sh

# End-to-end suites (isolated temp directories — never touch real configs)
L=$PWD/dist/swarm-bridge-linux-amd64
W=$PWD/dist/swarm-bridge-windows-amd64.exe
python3 -I scripts/e2e.py "$L"
python3 -I scripts/e2e_msg.py "$L"
```

| Test Script | Scope | Runs in GitHub CI? |
| --- | --- | --- |
| `go test` / `go vet` | Unit tests across all packages (Linux & Windows) | Yes (Ubuntu + Windows) |
| `scripts/e2e.py` | 3-agent hooks, file/Git conflict guard, MCP tools, fail-open | Yes (Ubuntu + Windows) |
| `scripts/e2e_msg.py` | Async messaging, wake listeners, Antigravity sidecar, transcripts, panel | Yes (Ubuntu) |
| `scripts/e2e_v3.py` | English i18n, `lang`, `swarm_spawn`, bilingual panel, verified `update` | Yes (Ubuntu + Windows) |
| `scripts/e2e_install.py` | Install, idempotent re-install, hot upgrade, doctor, uninstall | Yes (Ubuntu synthetic) / Local (`--windows`) |
| `scripts/verify_host.py` | Runs all applicable host-dependent tests (`e2e_wsl.py`, `e2e_claude.py`, `e2e_codex.py`, `--windows` install) safely in temp dirs | Local host only |

### Versioning & Automated Releases

Swarm Bridge uses a **3-part version scheme (`X.Y.Z`)**:
- **Stable releases** increment the **second** digit (`0.2.0` → `0.3.0`, with `Z = 0`) and publish as the latest GitHub Release.
- **Test / pre-release builds** increment the **third** digit (`0.2.1`, `0.2.2`, … with `Z ≠ 0`) and publish as a GitHub Pre-release.

Pushing a version tag (`vX.Y.Z`) triggers `.github/workflows/release.yml` to test, build with `-trimpath` and tag-injected versions, generate `SHA256SUMS.txt`, and publish automatically. See [docs/releasing.md](docs/releasing.md) and [CHANGELOG.md](CHANGELOG.md) for the full release guide.

---

## License

[MIT](LICENSE)
