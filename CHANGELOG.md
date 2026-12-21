# Changelog

All notable changes to Swarm Bridge are documented in this file.

Swarm Bridge uses a 3-part version scheme (`X.Y.Z`):
- **Stable releases** increment only the **last** digit (`0.3.0` → `0.3.1` → `0.3.2`).
- **Pre-release / test builds** add an optional hyphen suffix (`v0.3.1-rc.1`, `v0.3.1-test.1`).

## [Unreleased]

## [0.3.3] - 2026-12-21

### Fixed
- **Clean session goals**: filter raw JSON tool-input payloads (such as Codex `request_user_input_async` callbacks), multi-line XML system wrapper blocks, and injected status preambles (such as `Linked sessions now (status, not an instruction): ...`) when extracting session titles, preserving any existing goal and sanitizing older saved titles on read.

## [0.3.2] - 2026-12-20

### Added
- **`swarm-bridge` agent skill**: `install` now writes a short `SKILL.md` playbook for each detected agent — `~/.claude/skills/swarm-bridge/`, `$CODEX_HOME/skills/swarm-bridge/` (default `~/.codex`), and `~/.gemini/config/skills/swarm-bridge/`. It explains the `swarm_*` tools, what to do when an edit or Git command is blocked, how to message peers, and how to hand work to another agent with `swarm_spawn` instead of launching its CLI directly. Reinstall updates it, `uninstall` removes it, a same-named file without the managed marker is left alone, and `doctor` reports it when missing or outdated. WSL distros get it through the normal per-distro install.
- **Collaboration flow in the panel**: the Overview page now shows one swimlane per agent with arrows for messages (dashed for replies, animated while still in transit) and red/amber markers linking a blocked or overriding agent to the agent holding the file. Click a message arrow to jump to its conversation.
- **File locks card**: shows which file each agent is editing and who is waiting for it.
- **Message threads**: the Messages page groups a question with its replies and shows a delivery stepper (Queued → Waking peer → Delivered → Replied, or Expired).
- **Upgrade notice in the panel**: when a newer stable release is out, the Overview page shows a banner with the upgrade command and a link to the release notes, and Settings gets a mark. While the panel is open the Hub asks GitHub at most once a day; **Settings → Updates** has a "Check now" button and an off switch (also `SWARM_BRIDGE_NO_UPDATE_CHECK=1`). Versions before this one do not show the notice.

### Changed
- Source builds made after a tag now report `X.Y.Z+N.gHASH` (from `git describe`) instead of the fallback version, so they are not offered the release they already contain.
- **Clearer `swarm_spawn` refusal**: when spawning is not enabled for a directory, the message now names the directory, tells the agent not to start the other agent another way, and gives the user two copyable options: `swarm-bridge allow-spawn <dir>` or `swarm-bridge spawn <agent> <dir> "<task>"`.
- The SessionStart note and the `swarm_spawn` tool description now point agents to the skill and to that rule.
- The panel snapshot now carries structured routing data (sender/receiver/holder session refs, reply links, Unix timestamps and current file locks); history entries record who they affected. Existing state files keep working.

### Fixed
- The panel's recent activity items no longer flicker on each 3-second refresh.

## [0.3.1] - 2026-12-20

### Added
- **`swarm-bridge` on PATH after install**: `install` now makes the command directly runnable and `uninstall` undoes it.
  - **Linux / WSL 2**: creates `~/.local/bin/swarm-bridge` → `~/.swarm-bridge/bin/swarm-bridge` (never touching an existing foreign file there) and, if that directory isn't on `$PATH` yet, adds a marked, idempotent block to `~/.bashrc` / `~/.zshrc` (or `~/.profile`, or a fish `conf.d` file). Originals are backed up first.
  - **Windows**: appends `%USERPROFILE%\.swarm-bridge\bin` to the user `Path` (`HKCU\Environment`, keeping its value type and all other entries) and broadcasts the change; `install.ps1` also updates the current PowerShell session so `swarm-bridge` works immediately.
  - `doctor` reports whether `swarm-bridge` resolves on PATH. Opt out with `--no-path` or `SWARM_BRIDGE_NO_PATH=1`.
- **Fluent / WinUI-inspired local web panel redesign**: Rebuilt `panel.html` with a modern desktop-style NavigationView sidebar (with animated pill indicator & unread badges), Mica-like ambient depth, **Light / Dark / System** themes, **Overview / Sessions / Messages / History / Settings** pages, smooth count-up stats, keyed live reconciliation, and instant `EN / 中文` switching — still single-file, zero-dependency, and strictly `textContent`-safe.
- **Official Swarm Bridge app icon & Windows executable metadata**: Added the vector app icon (`docs/assets/icon.svg`, `icon-256.png`, `icon-512.png`, `icon.ico`), embedded it as the web panel favicon, and added zero-dependency `scripts/gen_winres.py` so `scripts/build.sh` embeds the multi-size `.ico` and `VS_VERSION_INFO` into `swarm-bridge-windows-amd64.exe`.
- **Redesigned product demos & visuals**: Rebuilt the 40-second English and Chinese walkthrough videos/GIFs, overview cards, social preview, and live v0.3.1 panel screenshots.

### Changed
- **Patch-only release versioning**: Automated releases now publish any `vX.Y.Z` tag as a stable **Latest** release (defaulting to incrementing only the last digit `Z`), reserving pre-release status for suffixed tags (`vX.Y.Z-<suffix>`).

### Fixed
- `install.sh` / `install.ps1` now accept pre-release suffix tags such as `v0.3.1-rc.1`.
- `internal/update` now compares SemVer pre-release suffixes accurately (`0.3.0 < 0.3.1-rc.1 < 0.3.1-rc.2 < 0.3.1`).

## [0.3.0] - 2026-12-20

### Added
- **Full English & Chinese localization (`internal/i18n`)**: CLI usage, status, doctor, installer, hooks, Hub conflict/messaging responses, MCP tool descriptions, and transcript reader now auto-detect OS locale (`en` default for non-Chinese locales) and can be switched anytime via `swarm-bridge lang [en|zh|auto]` or `SWARM_BRIDGE_LANG=en|zh`.
- **Bilingual local web panel**: `panel.html` now auto-detects browser language with a live `EN / 中文` switcher in the header (persisted in `localStorage`) and displays spawned-session activity alongside live sessions, messages, and history.
- **Cross-agent session spawning (`swarm_spawn` & CLI `spawn`)**:
  - Disabled by default; opt in per project directory via `swarm-bridge allow-spawn <dir>` / `disallow-spawn <dir>`.
  - Supports launching detached **Claude Code** (`claude -p`), **Codex** (`codex exec -C <dir>`), and **Antigravity** (delegated via the opt-in sidecar calling `agentapi new-conversation`) sessions with anti-injection prompt framing (`<<<spawn-...>>>`), recursion depth limits, and hourly rate limits.
  - Added MCP tool #8 (`swarm_spawn`) and direct user CLI command `swarm-bridge spawn <agent> <dir> <prompt>`.
- **One-command verified installers & built-in self-updater**:
  - Added `scripts/install.sh` (Linux x86-64) and `scripts/install.ps1` (Windows + WSL 2), both strictly verifying `SHA256SUMS.txt` before execution.
  - Added explicit opt-in `swarm-bridge update` (`--check`, `--dry-run`, `--prerelease`, `--version`, `--force`, `--no-wsl`) and `swarm-bridge doctor --check-update` with mandatory SHA-256 verification.
- **Native Windows CI end-to-end tests & host verification runner**:
  - Made `scripts/e2e.py` cross-platform and added `scripts/e2e_v3.py`, running natively on both `ubuntu-latest` and `windows-latest` in GitHub Actions CI and Release workflows.
  - Added `scripts/verify_host.py` to safely run all host-dependent test suites in isolated temporary directories.
- **Open-source community governance**: Added GitHub Issue/PR templates, `SECURITY.md`, `CONTRIBUTING.md`, Dependabot config, GitHub Discussions, and `main` branch protection.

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
