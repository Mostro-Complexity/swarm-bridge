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
- **Opt-in transcript reading**: With explicit per-directory consent (`swarm-bridge share <dir>`), an agent can inspect another session's recent turns via `swarm_read`. Disabled by default.
- **Local web panel**: Open a token-protected localhost dashboard (`swarm-bridge panel`) to inspect active sessions, message history, block/override logs, and pause/resume everything in one click.
- **Zero cloud relay & fail-open**: One local hub per machine on `127.0.0.1`, started on demand and automatically exiting after 10 minutes idle. If the hub is unreachable, hooks fail open so your agents are never stuck.

---

## Current Status (v0.2.0)

> [!IMPORTANT]
> **Honest verification status as of `v0.2.0`:**
> - **Implemented & tested**: Install/uninstall with automatic config backups, session awareness, file conflict guard, Git protection, cross-agent messaging, opt-in transcript reading, and local web panel (verified in browser). Automated unit tests and end-to-end suites pass.
> - **Idle session wake**:
>   - **Claude Desktop & Codex Desktop**: Verified in WSL sessions.
>   - **Antigravity**: Uses an opt-in background sidecar (`agentapi send-message`); currently **verified with mock commands only** and not yet confirmed end-to-end on a live Antigravity instance.
> - **Not yet verified end-to-end**: Native Windows agent sessions and Linux desktop apps.
> - **Not implemented yet**: Spawning a brand-new session for another agent (planned for a future version).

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

### Option 1: Prebuilt Releases (Recommended)

Download the latest release binary and `SHA256SUMS.txt` from the [GitHub Releases](https://github.com/Mostro-Complexity/swarm-bridge/releases) page (currently `x86-64` / `amd64`).

#### Windows (automatically configures Windows + all WSL 2 distros)

The Windows executable embeds the Linux binary, installs it into every detected WSL 2 distro, and configures cross-OS piping automatically.

```powershell
# Optional: verify checksum against SHA256SUMS.txt
Get-FileHash .\swarm-bridge-windows-amd64.exe -Algorithm SHA256

# Preview which agent config files will be modified (changes nothing)
.\swarm-bridge-windows-amd64.exe install --dry-run

# Install or upgrade
.\swarm-bridge-windows-amd64.exe install
```

#### Native Linux (x86-64)

```bash
curl -fLO https://github.com/Mostro-Complexity/swarm-bridge/releases/latest/download/swarm-bridge-linux-amd64
curl -fLO https://github.com/Mostro-Complexity/swarm-bridge/releases/latest/download/SHA256SUMS.txt
sha256sum --ignore-missing -c SHA256SUMS.txt

chmod +x swarm-bridge-linux-amd64
./swarm-bridge-linux-amd64 install --dry-run
./swarm-bridge-linux-amd64 install
```

### Option 2: Build from Source (Go 1.24+, zero external dependencies)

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
| `status` | Show active sessions, file locks, recent blocks/overrides, message summaries (without bodies), and hook health |
| `panel` | Open the token-protected local web panel (`127.0.0.1`) |
| `share <dir>` / `unshare <dir>` | Allow or revoke peer agents reading transcripts for sessions in `<dir>` (disabled by default) |
| `wake <1-24\|off>` | Configure max idle window (in hours) for waking sessions, or disable waking (`default: 4h`) |
| `pause` / `resume` | Globally pause or resume all conflict guards and messaging |
| `exclude <dir>` / `include <dir>` | Exclude a directory from Swarm Bridge coordination, or re-include it |
| `ttl [minutes]` | View or set file-claim inactivity timeout (`default: 10 min`) |
| `doctor` | Self-check installation, config integrity, hub responsiveness, Codex trust, and Antigravity sidecar state |
| `install` / `uninstall` | Install, repair, upgrade, or cleanly uninstall (`--dry-run`, `--no-wsl`, `--agents claude,codex,antigravity`) |
| `stop` | Stop the background Hub process |
| `version` | Print installed binary version |

---

## MCP Tools (Available to Agents)

Every configured agent receives a lightweight stdio MCP server (`swarm`) exposing 7 concise tools:

| Tool | Purpose |
| --- | --- |
| `swarm_status` | List other active sessions (directory, branch, goal, edited files); pass `me` to also pick up pending inbox messages |
| `swarm_send` | Send an async message to another session (`me`, `to`, `text`, optional `want_reply`) |
| `swarm_reply` | Reply to a received message (`me`, `id`, `text`) |
| `swarm_read` | Read recent turns of another session (only works if the user enabled `share <dir>` for that project) |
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

Swarm Bridge has **no cloud backend, no telemetry, and no external network calls**. State and config backups stay on local disk (`~/.swarm-bridge/`).

However, because Swarm Bridge shares coordination metadata *between* your local agents, the following fields may enter another agent's context — and thus be sent to **that agent's model provider**:
- Session goal (derived from the first line of your latest prompt, or set via `swarm_goal`)
- Paths of files currently being edited
- Cross-agent messages (`swarm_send` / `swarm_reply`)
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
| `go test` / `go vet` | Unit tests across all packages (Linux & Windows) | Yes |
| `scripts/e2e.py` | 3-agent hooks, file/Git conflict guard, MCP tools, fail-open | Yes |
| `scripts/e2e_msg.py` | Async messaging, wake listeners, Antigravity sidecar, transcripts, panel | Yes |
| `scripts/e2e_install.py` | Install, idempotent re-install, hot upgrade, doctor, uninstall | Yes (synthetic home) / Local (`--windows`) |
| `scripts/e2e_wsl.py` | Real WSL 2 → Windows process-pipe relay & path mapping | Local only (requires WSL 2 + Windows) |
| `scripts/e2e_claude.py` | Wake & delivery with real `claude` CLI against a local mock API | Local only (requires `claude`) |
| `scripts/e2e_codex.py` | Wake & delivery with real `codex app-server` against a local mock API | Local only (requires `codex`) |

### Versioning & Automated Releases

Swarm Bridge uses a **3-part version scheme (`X.Y.Z`)**:
- **Stable releases** increment the **second** digit (`0.2.0` → `0.3.0`, with `Z = 0`) and publish as the latest GitHub Release.
- **Test / pre-release builds** increment the **third** digit (`0.2.1`, `0.2.2`, … with `Z ≠ 0`) and publish as a GitHub Pre-release.

Pushing a version tag (`vX.Y.Z`) triggers `.github/workflows/release.yml` to test, build with `-trimpath` and tag-injected versions, generate `SHA256SUMS.txt`, and publish automatically. See [docs/releasing.md](docs/releasing.md) and [CHANGELOG.md](CHANGELOG.md) for the full release guide.

---

## License

[MIT](LICENSE)
