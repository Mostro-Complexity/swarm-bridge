# Contributing to Swarm Bridge

Thanks for your interest in contributing! Swarm Bridge is intentionally small, fast, and **zero-dependency Go**.

## Design Principles

- **Zero third-party Go dependencies**: Keep `go.mod` standard-library only so builds are fast, reproducible, and easy to audit.
- **Fail-open hooks**: Hook invocations must never block or break normal agent operation if the Hub is unavailable or input is malformed.
- **Explicit opt-in for sensitive capabilities**: Reading transcripts (`share`), spawning peer sessions (`allow-spawn`), and checking for updates (`update`) are never enabled silently.
- **Bilingual support (`en` & `zh`)**: All user-facing CLI, hook, MCP, and web panel messages live in `internal/i18n` and must support both English and Chinese.

## Repository Layout

| Path | Responsibility |
| --- | --- |
| `cmd/swarm-bridge/` | CLI entrypoint and subcommand dispatch |
| `internal/config/` | State directory (`~/.swarm-bridge`), version var, client config (`client.json`) |
| `internal/i18n/` | English & Chinese localization (`SWARM_BRIDGE_LANG`, `client.json`, OS locale) |
| `internal/proto/` | Request/response/event structs and `<system-reminder>` defanging |
| `internal/paths/` | Cross-OS path normalization (Windows drives, UNC `\\wsl.localhost`, Linux) |
| `internal/gitop/` | Git command parser identifying broad vs. scoped operations |
| `internal/hook/` | Agent hook adapters (Claude Code, Codex, Antigravity) and Git guard execution |
| `internal/hub/` | Single-process localhost HTTP hub, file locks, Git gate, message broker, spawn gate, snapshot API |
| `internal/client/` | Hub discovery, auto-spawn, and WSL → Windows process-pipe relay |
| `internal/mcp/` | Stdio JSON-RPC MCP server exposing `swarm_*` tools |
| `internal/wake/` | Background idle-session wake listeners (Claude, Codex) and Antigravity sidecar |
| `internal/spawn/` | Detached cross-agent session launcher (`claude`, `codex`) and Antigravity sidecar delegation |
| `internal/transcript/` | Opt-in sanitized reader for agent `.jsonl` transcripts |
| `internal/panel/` | Embedded zero-dependency localhost web dashboard (`panel.html`) |
| `internal/install/` | Safe config editor (with automatic backups), WSL distro provisioning, `doctor` |
| `internal/update/` | Explicit user-invoked release checker and SHA-256-verified self-updater |
| `scripts/` | Build, release, installer, and end-to-end test scripts |

## Running Tests Locally

All test scripts run in isolated temporary directories and never modify `~/.swarm-bridge` or your real agent configs.

```bash
# Go unit tests & static checks
go test -race ./...
go vet ./...
GOOS=windows go vet ./...

# Build Linux + Windows binaries (Windows embeds Linux for WSL 2)
scripts/build.sh

# Portable end-to-end suites (also run in GitHub CI on Ubuntu & Windows)
L=$PWD/dist/swarm-bridge-linux-amd64
python3 -I scripts/e2e.py "$L"
python3 -I scripts/e2e_msg.py "$L"
python3 -I scripts/e2e_v3.py "$L"
```

Host-dependent end-to-end suites (run locally on Windows + WSL 2 or machines with real CLIs installed):

```bash
# Run all applicable host checks safely in temporary directories
python3 -I scripts/verify_host.py
```

## Pull Request Guidelines

1. Keep PRs focused and small.
2. Add or update unit tests (and e2e tests where applicable) for both English and Chinese behavior.
3. Verify no personal paths, usernames, real session codes, or tokens appear in code, tests, or screenshots.
4. For release mechanics and the `X.Y.Z` versioning policy, see [docs/releasing.md](docs/releasing.md).
