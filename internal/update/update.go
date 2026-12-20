// Package update implements release checking and SHA-256-verified self-updates.
// Nothing is downloaded or installed unless the user runs `swarm-bridge update`. The only network call
// made on its own is the panel's once-a-day look at the latest release (notify.go), which can be turned off.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

const defaultAPIBase = "https://api.github.com/repos/Mostro-Complexity/swarm-bridge"

type release struct {
	TagName    string  `json:"tag_name"`
	HTMLURL    string  `json:"html_url"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func apiBase() string {
	if v := strings.TrimRight(os.Getenv("SWARM_BRIDGE_RELEASE_API"), "/"); v != "" {
		return v
	}
	return defaultAPIBase
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 60 * time.Second}
}

func fetchJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "swarm-bridge/"+config.Version)
	res, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d (%s)", res.StatusCode, url)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(dst)
}

func findRelease(ctx context.Context, wantVersion string, includePre bool) (release, error) {
	base := apiBase()
	if wantVersion != "" {
		tag := "v" + strings.TrimPrefix(strings.TrimSpace(wantVersion), "v")
		var r release
		return r, fetchJSON(ctx, base+"/releases/tags/"+tag, &r)
	}
	if includePre {
		var list []release
		if err := fetchJSON(ctx, base+"/releases?per_page=10", &list); err != nil {
			return release{}, err
		}
		for _, r := range list {
			if !r.Draft && r.TagName != "" {
				return r, nil
			}
		}
		return release{}, errors.New(i18n.T("no releases found", "没有找到可用的发布版本"))
	}
	var r release
	return r, fetchJSON(ctx, base+"/releases/latest", &r)
}

func assetName() (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", fmt.Errorf(i18n.T(
			"prebuilt binaries currently support x86-64 (amd64) only; detected %s/%s",
			"预编译发布包目前仅支持 x86-64（amd64）；当前架构为 %s/%s",
		), runtime.GOOS, runtime.GOARCH)
	}
	switch runtime.GOOS {
	case "linux":
		return "swarm-bridge-linux-amd64", nil
	case "windows":
		return "swarm-bridge-windows-amd64.exe", nil
	}
	return "", fmt.Errorf(i18n.T("unsupported OS for prebuilt update: %s", "当前系统暂无预编译更新包：%s"), runtime.GOOS)
}

func parseVersion(v string) ([3]int, string, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return [3]int{}, "", false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1 // stable > pre-release
	}
	if b == "" {
		return -1
	}
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil:
			if na < nb {
				return -1
			}
			return 1
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		default:
			return strings.Compare(pa[i], pb[i])
		}
	}
	if len(pa) < len(pb) {
		return -1
	}
	return 1
}

// CompareVersions compares two SemVer strings (X.Y.Z or X.Y.Z-pre); returns -1 if a < b, 0 if equal, 1 if a > b.
func CompareVersions(a, b string) int {
	pa, prea, oka := parseVersion(a)
	pb, preb, okb := parseVersion(b)
	if !oka || !okb {
		return strings.Compare(strings.TrimPrefix(a, "v"), strings.TrimPrefix(b, "v"))
	}
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return comparePrerelease(prea, preb)
}

// CheckLatest queries the release API and reports whether a newer version is available.
func CheckLatest(ctx context.Context, includePre bool) (latestTag, htmlURL string, newer bool, err error) {
	r, err := findRelease(ctx, "", includePre)
	if err != nil {
		return "", "", false, err
	}
	return r.TagName, r.HTMLURL, CompareVersions(config.Version, r.TagName) < 0, nil
}

func parseChecksum(body, name string) (string, error) {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf(i18n.T("checksum entry for %s not found in SHA256SUMS.txt", "SHA256SUMS.txt 中找不到 %s 的校验和"), name)
}

func downloadTo(ctx context.Context, url, dst string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "swarm-bridge/"+config.Version)
	res, err := httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d (%s)", res.StatusCode, url)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, 128<<20))
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func downloadText(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "swarm-bridge/"+config.Version)
	res, err := httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d (%s)", res.StatusCode, url)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return string(b), err
}

// Run executes `swarm-bridge update [flags]`.
func Run(args []string, out io.Writer) error {
	var checkOnly, dryRun, pre, force, noWSL bool
	var wantVer, agents string
	f := flag.NewFlagSet("update", flag.ContinueOnError)
	f.SetOutput(out)
	f.BoolVar(&checkOnly, "check", false, i18n.T("Only check for updates without downloading", "仅检查是否有新版本，不下载安装"))
	f.BoolVar(&dryRun, "dry-run", false, i18n.T("Preview what update would do without changing files", "预览更新操作，不改动任何文件"))
	f.BoolVar(&pre, "prerelease", false, i18n.T("Include pre-release builds (e.g. v0.3.1-rc.1)", "包含带后缀的测试预发布版本（如 v0.3.1-rc.1）"))
	f.BoolVar(&force, "force", false, i18n.T("Reinstall even if already on the latest version", "即使已是最新版也重新安装"))
	f.BoolVar(&noWSL, "no-wsl", false, i18n.T("Do not update WSL distros (Windows only)", "不处理 WSL 发行版（仅 Windows）"))
	f.StringVar(&wantVer, "version", "", i18n.T("Install a specific release tag (e.g. v0.3.1)", "安装指定版本号（如 v0.3.1）"))
	f.StringVar(&agents, "agents", "", i18n.T("Only configure selected agents: claude,codex,antigravity", "只处理指定 agent：claude,codex,antigravity"))
	if err := f.Parse(args); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rel, err := findRelease(ctx, wantVer, pre)
	if err != nil {
		return fmt.Errorf(i18n.T("failed to fetch release info: %w", "获取发布信息失败：%w"), err)
	}
	cmp := CompareVersions(config.Version, rel.TagName)
	fmt.Fprintf(out, i18n.T("Current version: v%s\nTarget release : %s", "当前版本：v%s\n目标版本：%s"), strings.TrimPrefix(config.Version, "v"), rel.TagName)
	if rel.Prerelease {
		fmt.Fprint(out, i18n.T(" (pre-release)", "（预发布）"))
	}
	fmt.Fprintln(out)
	if rel.HTMLURL != "" {
		fmt.Fprintf(out, i18n.T("Release page   : %s\n", "发布页地址：%s\n"), rel.HTMLURL)
	}

	if checkOnly {
		if cmp < 0 {
			fmt.Fprintln(out, i18n.T("Update available. Run `swarm-bridge update` to upgrade.", "发现新版本，运行 `swarm-bridge update` 即可升级。"))
		} else {
			fmt.Fprintln(out, i18n.T("You are already up to date.", "当前已是最新版本。"))
		}
		return nil
	}

	if cmp >= 0 && wantVer == "" && !force {
		fmt.Fprintln(out, i18n.T("Already up to date (use --force to reinstall).", "当前已是最新版本（如需重装请加 --force）。"))
		return nil
	}

	wantAsset, err := assetName()
	if err != nil {
		return err
	}
	var binURL, sumURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case wantAsset:
			binURL = a.BrowserDownloadURL
		case "SHA256SUMS.txt":
			sumURL = a.BrowserDownloadURL
		}
	}
	if binURL == "" {
		return fmt.Errorf(i18n.T("release %s does not include asset %s", "发布包 %s 中缺少文件 %s"), rel.TagName, wantAsset)
	}
	if sumURL == "" {
		return fmt.Errorf(i18n.T("release %s is missing SHA256SUMS.txt; refusing unverified download", "发布包 %s 缺少 SHA256SUMS.txt，拒绝跳过校验下载"), rel.TagName)
	}

	if dryRun {
		fmt.Fprintf(out, i18n.T("Would download %s, verify SHA-256, and run `install`.\n", "将下载 %s、校验 SHA-256 并运行 `install`。\n"), wantAsset)
		return nil
	}

	fmt.Fprintf(out, i18n.T("Downloading %s and verifying SHA-256...\n", "正在下载 %s 并校验 SHA-256...\n"), wantAsset)
	sums, err := downloadText(ctx, sumURL)
	if err != nil {
		return fmt.Errorf(i18n.T("failed to download SHA256SUMS.txt: %w", "下载 SHA256SUMS.txt 失败：%w"), err)
	}
	expected, err := parseChecksum(sums, wantAsset)
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "swarm-bridge-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	dst := filepath.Join(tmpDir, wantAsset)
	gotHash, err := downloadTo(ctx, binURL, dst)
	if err != nil {
		return fmt.Errorf(i18n.T("failed to download %s: %w", "下载 %s 失败：%w"), wantAsset, err)
	}
	if gotHash != expected {
		return fmt.Errorf(i18n.T("SHA-256 mismatch for %s: expected %s, got %s", "%s 的 SHA-256 校验失败：期望 %s，实际 %s"), wantAsset, expected, gotHash)
	}
	fmt.Fprintf(out, i18n.T("SHA-256 verified (%s).\nRunning installer...\n", "SHA-256 校验通过（%s）。\n正在执行安装升级...\n"), gotHash[:12])

	installArgs := []string{"install"}
	if noWSL {
		installArgs = append(installArgs, "--no-wsl")
	}
	if agents != "" {
		installArgs = append(installArgs, "--agents", agents)
	}
	cmd := exec.CommandContext(ctx, dst, installArgs...)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf(i18n.T("installer failed: %w", "升级安装失败：%w"), err)
	}
	fmt.Fprintf(out, i18n.T("Updated successfully to %s.\n", "已成功更新到 %s。\n"), rel.TagName)
	return nil
}
