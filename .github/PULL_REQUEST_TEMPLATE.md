## Summary

<!-- Describe what this PR changes and why. -->

## Type of Change

- [ ] Bug fix
- [ ] New feature
- [ ] Documentation / visuals
- [ ] CI/CD or build tooling

## Checklist

- [ ] Zero third-party Go dependencies preserved (`go.mod` stays stdlib-only)
- [ ] Unit tests & static checks pass (`go test -race ./...`, `go vet ./...`, `GOOS=windows go vet ./...`)
- [ ] User-facing messages updated in both English and Chinese (`internal/i18n`) where applicable
- [ ] End-to-end scripts pass (`e2e.py`, `e2e_msg.py`, `e2e_install.py`, `e2e_v3.py`)
- [ ] Privacy check: no personal usernames, local paths, tokens, or real session IDs committed
- [ ] Documentation (`README.md`, `README.zh-CN.md`, `CHANGELOG.md`) updated if user-facing behavior changed
