package update

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

func TestCompareVersions(t *testing.T) {
	if CompareVersions("0.2.0", "v0.3.0") >= 0 {
		t.Fatal("0.2.0 should be < v0.3.0")
	}
	if CompareVersions("0.3.0", "v0.3.0") != 0 {
		t.Fatal("0.3.0 should equal v0.3.0")
	}
	if CompareVersions("0.3.1", "v0.3.0") <= 0 {
		t.Fatal("0.3.1 should be > v0.3.0")
	}
	if CompareVersions("0.3.1-rc.1", "v0.3.1") >= 0 {
		t.Fatal("0.3.1-rc.1 should be < v0.3.1")
	}
	if CompareVersions("0.3.1-rc.1", "v0.3.1-rc.2") >= 0 {
		t.Fatal("0.3.1-rc.1 should be < v0.3.1-rc.2")
	}
	if CompareVersions("0.3.1-rc.2", "v0.3.1-rc.10") >= 0 {
		t.Fatal("0.3.1-rc.2 should be < v0.3.1-rc.10")
	}
	if CompareVersions("0.3.0", "v0.3.1-rc.1") >= 0 {
		t.Fatal("0.3.0 should be < v0.3.1-rc.1")
	}
	if CompareVersions("0.2.0-ci", "v0.3.0") >= 0 {
		t.Fatal("0.2.0-ci should be < v0.3.0")
	}
}

func TestCheckAndChecksumVerification(t *testing.T) {
	t.Setenv("SWARM_BRIDGE_LANG", "en")
	oldVer := config.Version
	config.Version = "0.2.0"
	defer func() { config.Version = oldVer }()

	name, err := assetName()
	if err != nil {
		t.Skip(err)
	}
	fakeBin := []byte("not-a-real-binary-payload")
	sum := sha256.Sum256(fakeBin)
	goodHex := hex.EncodeToString(sum[:])
	badSums := false

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(release{
				TagName: "v0.3.0",
				HTMLURL: srv.URL + "/releases/tag/v0.3.0",
				Assets: []asset{
					{Name: name, BrowserDownloadURL: srv.URL + "/dl/" + name},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/dl/SHA256SUMS.txt"},
				},
			})
		case "/dl/" + name:
			_, _ = w.Write(fakeBin)
		case "/dl/SHA256SUMS.txt":
			h := goodHex
			if badSums {
				h = strings.Repeat("0", 64)
			}
			_, _ = w.Write([]byte(h + "  " + name + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("SWARM_BRIDGE_RELEASE_API", srv.URL)

	var buf bytes.Buffer
	if err := Run([]string{"--check"}, &buf); err != nil {
		t.Fatalf("--check failed: %v", err)
	}
	if !strings.Contains(buf.String(), "Update available") || !strings.Contains(buf.String(), "v0.3.0") {
		t.Fatalf("unexpected --check output:\n%s", buf.String())
	}

	buf.Reset()
	if err := Run([]string{"--dry-run"}, &buf); err != nil {
		t.Fatalf("--dry-run failed: %v", err)
	}
	if !strings.Contains(buf.String(), "Would download") {
		t.Fatalf("unexpected --dry-run output:\n%s", buf.String())
	}

	// Verify bad checksum is strictly rejected before executing anything
	badSums = true
	buf.Reset()
	err = Run([]string{"--no-wsl"}, &buf)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error (os=%s), got err=%v out=%s", runtime.GOOS, err, buf.String())
	}
}
