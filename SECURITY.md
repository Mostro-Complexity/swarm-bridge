# Security Policy

## Supported Versions

Only the latest stable release (`X.Y.Z`) receives security fixes. Pre-release test builds (`X.Y.Z-<suffix>`) are for testing only.

## Security Model & Boundaries

Swarm Bridge runs **strictly locally** on your machine and is designed around explicit opt-in boundaries:

- **Localhost-only Hub**: Listens exclusively on `127.0.0.1:<ephemeral-port>` with a fresh random Bearer token per Hub startup (`~/.swarm-bridge/hub.json`, mode `0600`). No Swarm Bridge cloud server or telemetry exists.
- **No extra WSL ports**: WSL 2 hooks and MCP calls relay to the Windows Hub over standard stdin/stdout process pipes.
- **Local Web Panel hardening**: Enforces strict `Host` header checking (mitigates DNS rebinding), requires a separate panel Bearer token (view, pause/resume and update-check controls only) in the URL fragment (`#token`, never sent in `Referer`), sets strict CSP headers (`default-src 'none'; frame-ancestors 'none'`), and renders all peer content strictly via `textContent`.
- **Cross-agent prompt-injection framing**: All peer messages (`swarm_send` / `swarm_reply`) and spawned tasks (`swarm_spawn`) are wrapped in unique boundary markers (`<<<msg-...>>>` / `<<<spawn-...>>>`), escape `<system-reminder>` tags, and explicitly state they are peer context — **not** user authorization.
- **Loop & spend guardrails**: Messaging enforces max 6 consecutive agent-to-agent hops without user input and hourly rate limits (15/session, 30/global). Session spawning (`swarm_spawn`) is **disabled by default**, requires explicit per-directory opt-in (`swarm-bridge allow-spawn <dir>`), and enforces strict spawn depth and hourly rate limits.
- **Opt-in transcript reading**: Disabled by default; requires explicit per-directory opt-in (`swarm-bridge share <dir>`) and restricts reads strictly to `.jsonl` files under `.claude/`, `.codex/`, or `.gemini/` without path traversal.
- **Limited network calls**: `swarm-bridge update` and `doctor --check-update` run only when you invoke them; `update` verifies downloaded release binaries against `SHA256SUMS.txt` before execution. The one automatic call: while the local web panel is open, the Hub asks the GitHub releases API for the latest version at most once a day (hourly after a failure). It sends only a `User-Agent` with your version, downloads and installs nothing, links only to this repository's release pages, and can be turned off in the panel's Settings or with `SWARM_BRIDGE_NO_UPDATE_CHECK=1`.
- **Cross-provider data boundary**: Session goals (first line of latest prompt), edited file paths, cross-agent messages, and opted-in shared transcripts are delivered into the receiving agent's context and therefore sent to that agent's model provider. Use `swarm-bridge exclude <dir>` for sensitive projects.

## Reporting a Vulnerability

Please **do not** open a public GitHub Issue for security vulnerabilities.

Instead, use [GitHub Private Security Advisories](https://github.com/Mostro-Complexity/swarm-bridge/security/advisories/new) to report the issue privately with:

1. Affected version (`swarm-bridge version`) and platform (Windows / WSL 2 / Linux)
2. Description of the vulnerability and potential impact
3. Minimal steps to reproduce or proof-of-concept

We aim to acknowledge reports within 72 hours and coordinate a fix before public disclosure.
