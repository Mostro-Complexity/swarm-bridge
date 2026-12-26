# Security Policy

## Supported Versions

Only the latest stable release (`X.Y.Z`) receives security fixes. Pre-release test builds (`X.Y.Z-<suffix>`) are for testing only.

## Security Model & Boundaries

Swarm Bridge runs **strictly locally** on your machine and is designed around explicit opt-in boundaries:

- **Localhost-only Hub**: Listens exclusively on `127.0.0.1:<ephemeral-port>` with a fresh random Bearer token per Hub startup (`~/.swarm-bridge/hub.json`, mode `0600`). No Swarm Bridge cloud server or telemetry exists.
- **No extra WSL ports**: WSL 2 hooks and MCP calls relay to the Windows Hub over standard stdin/stdout process pipes.
- **Local Web Panel hardening**: Enforces strict `Host` header checking (mitigates DNS rebinding), requires a separate panel Bearer token (view, pause/resume and update-check controls only) in the URL fragment (`#token`, never sent in `Referer`), sets strict CSP headers (`default-src 'none'; frame-ancestors 'none'`), and renders all peer content strictly via `textContent`.
- **Cross-agent prompt-injection framing**: All peer messages (`swarm_send` / `swarm_reply`) and spawned tasks (`swarm_spawn`) are wrapped in unique boundary markers (`<<<msg-...>>>` / `<<<spawn-...>>>`), escape `<system-reminder>` tags, and explicitly state they are peer context — **not** user authorization.
- **Loop & spend guardrails**: Messages and new sessions together are limited to 6 consecutive agent-to-agent hops without user input; the one exception is a new session reporting to the session that started it, which cannot answer once over the limit. Messaging also has hourly rate limits (15/session, 30/global). Session spawning (`swarm_spawn`) never happens without the user's approval (see below) and is limited to 3 levels of sessions starting sessions, 4 per hour per session and 8 per hour overall. Starting a session on the other side of a Windows + WSL machine goes through that side's own `swarm-bridge spawn-launch`, which can only claim a job the Hub has already approved (each job once, within 10 minutes), so the same approvals and limits apply on both sides.
- **User approval for spawning and transcript reading**: Both need a per-directory opt-in by the user (`swarm-bridge allow-spawn <dir>`, `swarm-bridge share <dir>`) or a confirmation in the chat, which the MCP server requests from the app through MCP elicitation.
  - The Hub writes the question (who asks, directory, environment). The task is written by the requesting agent, so it is quoted, reduced to one line, stripped of invisible characters, and marked when shortened.
  - Only an explicit choice counts: an empty or automatic accept is treated as a no. "Just this once" is valid for that exact request, one time, for one minute. "Always" adds the directory to the same list as the command, and is not offered for a whole drive, network share or home directory.
  - The confirmation id is only given to the process that shows the question, never to the agent. If the app cannot show it, the request is refused, and logged as "confirmation not shown" rather than as your decision.
  - Hooks stop an agent that runs `swarm-bridge allow-spawn`, `share` or `spawn` from its own shell. This is a guard against shortcuts, not a sandbox: an agent with unrestricted shell access runs as your user and could still reach the Hub or its files.
- **What runs without asking**: `swarm_status`, `swarm_read`, `swarm_wait`, `swarm_send`, `swarm_reply` and `swarm_goal` only look, or pass text between sessions on this machine. They are marked that way with MCP tool annotations, so an app that goes by them (Codex) does not ask before each call, and a new background Claude session is started with these six allowed. `swarm_read` still needs the approval above. `swarm_spawn` and `swarm_override` are never marked or pre-approved, so a background session cannot use them unless your own settings allow it. This means an agent can send text to a peer on another model provider without asking you first; use `swarm-bridge exclude <dir>` where that must not happen.
- **Transcript reading** restricts reads strictly to `.jsonl` files under `.claude/`, `.codex/`, or `.gemini/` without path traversal.
- **Limited network calls**: `swarm-bridge update` and `doctor --check-update` run only when you invoke them; `update` verifies downloaded release binaries against `SHA256SUMS.txt` before execution. The one automatic call: while the local web panel is open, the Hub asks the GitHub releases API for the latest version at most once a day (hourly after a failure). It sends only a `User-Agent` with your version, downloads and installs nothing, links only to this repository's release pages, and can be turned off in the panel's Settings or with `SWARM_BRIDGE_NO_UPDATE_CHECK=1`.
- **Cross-provider data boundary**: Session goals (first line of latest prompt), edited file paths, cross-agent messages, and opted-in shared transcripts are delivered into the receiving agent's context and therefore sent to that agent's model provider. Use `swarm-bridge exclude <dir>` for sensitive projects.

## Reporting a Vulnerability

Please **do not** open a public GitHub Issue for security vulnerabilities.

Instead, use [GitHub Private Security Advisories](https://github.com/Mostro-Complexity/swarm-bridge/security/advisories/new) to report the issue privately with:

1. Affected version (`swarm-bridge version`) and platform (Windows / WSL 2 / Linux)
2. Description of the vulnerability and potential impact
3. Minimal steps to reproduce or proof-of-concept

We aim to acknowledge reports within 72 hours and coordinate a fix before public disclosure.
