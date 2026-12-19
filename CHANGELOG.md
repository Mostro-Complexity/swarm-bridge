# Changelog

All notable changes to Swarm Bridge are documented in this file.

Swarm Bridge uses a 3-part version scheme (`X.Y.Z`):
- **Stable releases** increment the **second** digit (`0.2.0` → `0.3.0`, with `Z = 0`).
- **Test / pre-release builds** increment the **third** digit (`0.2.1`, `0.2.2`, … with `Z ≠ 0`).

## [0.2.0] - 2026-12-20

First public open-source release of Swarm Bridge.

### Added
- **Multi-agent awareness & status**: Shared local hub (`127.0.0.1`) tracking active sessions across Claude Code, Codex, and Antigravity on Windows (including WSL 2) and Linux.
- **File conflict guard**: Blocks conflicting file writes/edits via `PreToolUse` hooks when another session is editing the same file, with `swarm_wait` (wait for release) and `swarm_override` (proceed with a recorded reason sent to the holder).
- **Git operation guard**: Protects uncommitted edits owned by other sessions against broad commands such as `git add -A`, `git stash`, `git reset --hard`, `git checkout --`, and branch switches.
- **Cross-agent asynchronous messaging**: MCP tools (`swarm_status`, `swarm_send`, `swarm_reply`, `swarm_read`, `swarm_wait`, `swarm_override`, `swarm_goal`) with hop limits, rate limits, message expiration, and prompt-injection framing.
- **Idle session wake**:
  - Claude Code via background `asyncRewake` Stop hook (verified in WSL desktop sessions).
  - Codex via background listener + `codex queue` (verified in WSL desktop sessions).
  - Antigravity via opt-in background sidecar using `agentapi send-message` (verified with mock commands; live verification pending).
- **Opt-in transcript reading**: Read recent conversation turns of another session only for explicitly shared directories (`swarm-bridge share <dir>`).
- **Local web panel**: Token-protected localhost dashboard (`swarm-bridge panel`) showing live sessions, messages, event history, and a pause/resume toggle.
- **Single-binary Windows + WSL 2 installer**: `swarm-bridge-windows-amd64.exe` embeds the Linux binary, configures Windows and WSL 2 distros automatically with config backups, and bridges WSL hooks to the Windows hub over process pipes without opening extra ports.
- **Automated CI/CD & releases**: GitHub Actions workflows for Linux & Windows testing, `-trimpath` builds with tag-injected versions, SHA-256 checksums, and automatic stable vs. pre-release publishing.
