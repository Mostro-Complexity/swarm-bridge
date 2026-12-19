# Release Process & Versioning Policy

Swarm Bridge uses a **3-part version scheme (`X.Y.Z`)** with automated GitHub Actions builds and releases.

## Version Number Rules

| Version Pattern | Meaning | GitHub Release Type | Example |
| --- | --- | --- | --- |
| `vX.Y.0` (`Z = 0`) | **Stable release** (default: increment the second digit `Y`) | Latest / Stable release | `v0.2.0` → `v0.3.0` → `v0.4.0` |
| `vX.Y.Z` (`Z ≠ 0`) | **Test / pre-release build** (increment the third digit `Z`) | Pre-release (`prerelease: true`) | `v0.2.1`, `v0.2.2`, `v0.3.1` |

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

> If `CHANGELOG.md` does not have a matching `## [X.Y.Z]` section (for example on quick `Z ≠ 0` test tags), the release workflow automatically falls back to listing commits since the previous tag.

### 2. Create and Push the Tag

You can use the helper script `scripts/release.sh` or standard `git tag` commands.

#### Option A: Using `scripts/release.sh`

```bash
# Default: bump the second digit for a stable release (e.g., v0.2.0 -> v0.3.0)
./scripts/release.sh release --push

# Test pre-release: bump the third digit (e.g., v0.2.0 -> v0.2.1)
./scripts/release.sh test --push

# Explicit version
./scripts/release.sh 0.3.0 --push
```

Omit `--push` to create the annotated tag locally first and inspect it before pushing.

#### Option B: Plain Git Commands

```bash
# Stable release (Z = 0)
git tag -a v0.3.0 -m "Release v0.3.0"
git push origin v0.3.0

# Test pre-release (Z != 0)
git tag -a v0.2.1 -m "Test release v0.2.1"
git push origin v0.2.1
```

### 3. Automated GitHub Actions Pipeline

When a tag matching `v[0-9]+.[0-9]+.[0-9]+` is pushed, `.github/workflows/release.yml` automatically:

1. Runs `go test ./...` and `go vet ./...` on `windows-latest`.
2. Runs `go test -race ./...`, `go vet ./...`, and `GOOS=windows go vet ./...` on `ubuntu-latest`.
3. Builds release binaries with `-trimpath` and the injected version from the tag:
   - `swarm-bridge-linux-amd64`
   - `swarm-bridge-windows-amd64.exe` (with `-tags embedlinux`, embedding the Linux binary for WSL 2 auto-install)
4. Verifies `swarm-bridge-linux-amd64 version` matches the tag.
5. Runs end-to-end test suites against the release binary (`e2e.py`, `e2e_msg.py`, and `e2e_install.py` against a clean synthetic config copy).
6. Generates `SHA256SUMS.txt`.
7. Builds release notes (changelog + download table + checksums + install/upgrade steps + known limitations).
8. Creates the GitHub Release:
   - `Z = 0` → marked as **Latest** (stable).
   - `Z ≠ 0` → marked as **Pre-release** with a warning banner.

---

## CI vs. Local Host-Dependent Tests

Not all end-to-end tests can run on GitHub-hosted runners:

| Test Suite | Runs in CI? | Why / How to Run Locally |
| --- | --- | --- |
| `go test -race ./...`, `go vet ./...`, `GOOS=windows go vet ./...` | Yes (Ubuntu + Windows) | Pure Go, zero external dependencies |
| `scripts/e2e.py` | Yes (Ubuntu) | Simulates all 3 agents' hook & MCP payloads in a temp dir |
| `scripts/e2e_msg.py` | Yes (Ubuntu) | Tests hub, listeners, sidecar, panel, transcripts with mock wake commands |
| `scripts/e2e_install.py` (synthetic home) | Yes (Ubuntu) | Verifies install, repeat install, hot upgrade, doctor, uninstall |
| `scripts/e2e_wsl.py` | Local only | Requires a live Windows + WSL 2 host |
| `scripts/e2e_install.py --windows` | Local only | Requires a Windows host / WSL interop |
| `scripts/e2e_claude.py` | Local only | Requires a real local `claude` CLI binary (uses mock API server) |
| `scripts/e2e_codex.py` | Local only | Requires a real local `codex` binary (uses mock API server) |

Before cutting a stable release (`vX.Y.0`) with changes to WSL relay, installer, or wake adapters, run the host-dependent scripts locally in temporary directories:

```bash
scripts/build.sh
L="$PWD/dist/swarm-bridge-linux-amd64"
W="$PWD/dist/swarm-bridge-windows-amd64.exe"
python3 -I scripts/e2e_wsl.py "$L" "$W"
python3 -I scripts/e2e_claude.py "$L" "$(command -v claude)"
python3 -I scripts/e2e_codex.py "$L" "$(command -v codex)"
```
