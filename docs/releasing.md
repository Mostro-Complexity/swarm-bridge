# Release Process & Versioning Policy

Swarm Bridge uses a **3-part version scheme (`X.Y.Z`)** with automated GitHub Actions builds and releases.

## Version Number Rules

| Version Pattern | Meaning | GitHub Release Type | Example |
| --- | --- | --- | --- |
| `vX.Y.Z` | **Stable release** (default: increment only the last digit `Z`) | Latest / Stable release | `v0.3.0` → `v0.3.1` → `v0.3.2` |
| `vX.Y.Z-<suffix>` | **Test / pre-release build** (optional hyphen suffix) | Pre-release (`prerelease: true`) | `v0.3.1-rc.1`, `v0.3.1-test.1` |

- The default version in `internal/config/config.go` (`var Version`) is a fallback for unversioned local builds.
- During official builds (`scripts/build.sh` and GitHub Actions), the exact version from the git tag (`vX.Y.Z` without the leading `v`) is injected at compile time via `-trimpath` and `-ldflags "-s -w -X github.com/Mostro-Complexity/swarm-bridge/internal/config.Version=<version>"`.

---

## How to Publish a Release

### 1. Update `CHANGELOG.md` (for stable releases)

Add a section matching the exact version header before tagging:

```markdown
## [0.3.0] - YYYY-MM-DD

### Added
- ...

### Fixed
- ...
```

Commit and push to `main`, and wait for the **CI** workflow (`.github/workflows/ci.yml`) to pass on both Linux and Windows.

> If `CHANGELOG.md` does not have a matching `## [X.Y.Z]` section (for example on quick pre-release tags), the release workflow automatically falls back to listing commits since the previous tag.

### 2. Create and Push the Tag

You can use the helper script `scripts/release.sh` or standard `git tag` commands.

#### Option A: Using `scripts/release.sh`

```bash
# Default: increment only the last digit for a stable release (e.g., v0.3.0 -> v0.3.1)
./scripts/release.sh release --push

# Optional test pre-release: adds a suffix to the next version (e.g., v0.3.1-rc.1)
./scripts/release.sh test --push

# Explicit version
./scripts/release.sh 0.3.1 --push
```

Omit `--push` to create the annotated tag locally first and inspect it before pushing.

#### Option B: Plain Git Commands

```bash
# Stable release (increments the last digit)
git tag -a v0.3.1 -m "Release v0.3.1"
git push origin v0.3.1

# Optional test pre-release
git tag -a v0.3.1-rc.1 -m "Pre-release v0.3.1-rc.1"
git push origin v0.3.1-rc.1
```

Installed panels learn about a release through GitHub's "latest release", so only stable `vX.Y.Z` tags are offered as upgrades; suffixed pre-releases are not.

### 3. Automated GitHub Actions Pipeline

When a tag matching `v[0-9]+.[0-9]+.[0-9]+` (or `v[0-9]+.[0-9]+.[0-9]+-*`) is pushed, `.github/workflows/release.yml` automatically:

1. Runs `go test ./...`, `go vet ./...`, and native Windows E2E (`e2e.py`, `e2e_v3.py`) on `windows-latest`.
2. Runs `go test -race ./...`, `go vet ./...`, and `GOOS=windows go vet ./...` on `ubuntu-latest`.
3. Builds release binaries with `-trimpath` and the injected version from the tag:
   - `swarm-bridge-linux-amd64`
   - `swarm-bridge-windows-amd64.exe` (with `-tags embedlinux`, embedding the Linux binary for WSL 2 auto-install)
4. Verifies `swarm-bridge-linux-amd64 version` matches the tag.
5. Runs end-to-end test suites against the release binary (`e2e.py`, `e2e_msg.py`, `e2e_v3.py`, and `e2e_install.py` against a clean synthetic config copy).
6. Generates `SHA256SUMS.txt`.
7. Builds release notes (changelog + download table + checksums + install/upgrade steps + known limitations).
8. Creates the GitHub Release:
   - `vX.Y.Z` → marked as **Latest** (stable).
   - `vX.Y.Z-<suffix>` → marked as **Pre-release** with a warning banner.

---

## CI vs. Local Host-Dependent Tests

Not all end-to-end tests can run on GitHub-hosted runners:

| Test Suite | Runs in CI? | Why / How to Run Locally |
| --- | --- | --- |
| `go test -race ./...`, `go vet ./...`, `GOOS=windows go vet ./...` | Yes (Ubuntu + Windows) | Pure Go, zero external dependencies |
| `scripts/e2e.py` | Yes (Ubuntu + Windows) | Simulates all 3 agents' hook & MCP payloads in a temp dir |
| `scripts/e2e_msg.py` | Yes (Ubuntu) | Tests hub, listeners, sidecar, panel, transcripts with mock wake commands |
| `scripts/e2e_v3.py` | Yes (Ubuntu + Windows) | Tests English i18n, `lang`, `swarm_spawn`, bilingual panel, and SHA-256-verified `update` |
| `scripts/e2e_install.py` (synthetic home) | Yes (Ubuntu) | Verifies install, repeat install, hot upgrade, doctor, uninstall |
| `scripts/e2e_wsl.py` | Local only | Requires a live Windows + WSL 2 host |
| `scripts/e2e_install.py --windows` | Local only | Requires a Windows host / WSL interop |
| `scripts/e2e_claude.py` | Local only | Requires a real local `claude` CLI binary (uses mock API server) |
| `scripts/e2e_codex.py` | Local only | Requires a real local `codex` binary (uses mock API server) |

Before cutting a stable release (`vX.Y.Z`) with changes to WSL relay, installer, or wake adapters, run the safe host verification helper in isolated temporary directories:

```bash
python3 -I scripts/verify_host.py
```
