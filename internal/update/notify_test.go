package update

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

func fakeReleases(t *testing.T) (hits *atomic.Int32, tag *atomic.Value) {
	hits, tag = &atomic.Int32{}, &atomic.Value{}
	tag.Store("v0.4.0")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		v := tag.Load().(string)
		if v == "" || r.URL.Path != "/releases/latest" {
			http.Error(w, "no", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example.invalid/elsewhere"}`, v)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SWARM_BRIDGE_RELEASE_API", srv.URL)
	t.Setenv("SWARM_BRIDGE_NO_UPDATE_CHECK", "")
	old := config.Version
	config.Version = "0.3.1"
	t.Cleanup(func() { config.Version = old })
	return hits, tag
}

func settled(t *testing.T, k *Checker) Notice {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if n := k.Notice(false); !n.Busy {
			n.Auto = true
			return n
		}
	}
	t.Fatal("check did not finish")
	return Notice{}
}

func TestCheckerFindsNewReleaseAndCaches(t *testing.T) {
	hits, _ := fakeReleases(t)
	file := filepath.Join(t.TempDir(), "update-check.json")
	k := NewChecker(file)
	if n := k.Notice(true); !n.Busy || n.Newer {
		t.Fatalf("first call must not wait for the answer: %+v", n)
	}
	n := settled(t, k)
	if !n.Newer || n.Latest != "v0.4.0" || n.URL != releasePage+"v0.4.0" || n.Failed || n.Checked == 0 {
		t.Fatalf("%+v", n)
	}
	k.Notice(true)
	again := NewChecker(file) // a restarted hub
	if m := again.Notice(true); m.Busy || m.Latest != "v0.4.0" || !m.Newer {
		t.Fatalf("restart must reuse the stored answer: %+v", m)
	}
	if hits.Load() != 1 {
		t.Fatalf("asked %d times, want 1", hits.Load())
	}
	config.Version = "0.4.0" // upgraded
	if again.Notice(true).Newer {
		t.Fatal("notice must disappear after upgrading")
	}
}

func TestCheckerStaysOffline(t *testing.T) {
	hits, _ := fakeReleases(t)
	k := NewChecker(filepath.Join(t.TempDir(), "u.json"))
	if n := k.Notice(false); n.Auto || n.Busy {
		t.Fatalf("%+v", n)
	}
	t.Setenv("SWARM_BRIDGE_NO_UPDATE_CHECK", "1")
	k.Refresh()
	if n := k.Notice(true); n.Auto || n.Busy || !n.Locked {
		t.Fatalf("%+v", n)
	}
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatal("went online although checking is off")
	}
	t.Setenv("SWARM_BRIDGE_NO_UPDATE_CHECK", "")
	k.Refresh() // "Check now" works even with automatic checks off
	if n := settled(t, k); !n.Newer || hits.Load() != 1 {
		t.Fatalf("%+v", n)
	}
}

func TestCheckerFailureKeepsLastAnswerAndRetriesLater(t *testing.T) {
	hits, tag := fakeReleases(t)
	k := NewChecker(filepath.Join(t.TempDir(), "u.json"))
	k.Notice(true)
	good := settled(t, k)
	for _, bad := range []string{"", `v9.9.9/../../x`} {
		tag.Store(bad)
		k.Refresh()
		if n := settled(t, k); !n.Failed || n.Latest != "v0.4.0" || n.Checked != good.Checked {
			t.Fatalf("%q: %+v", bad, n)
		}
	}
	seen := hits.Load()
	if k.Notice(true).Busy {
		t.Fatal("retried immediately")
	}
	k.mu.Lock()
	k.s.Tried = time.Now().Add(-retryAfter - time.Second)
	k.mu.Unlock()
	tag.Store("v0.4.1")
	k.Notice(true)
	if n := settled(t, k); n.Failed || n.Latest != "v0.4.1" || hits.Load() != seen+1 {
		t.Fatalf("%+v", n)
	}
}

func TestCheckerIgnoresDamagedCache(t *testing.T) {
	fakeReleases(t)
	file := filepath.Join(t.TempDir(), "u.json")
	if err := os.WriteFile(file, []byte(`{"latest":"v9.9.9","ok":12`), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := NewChecker(file).Notice(false); n.Latest != "" || n.Newer {
		t.Fatalf("%+v", n)
	}
}
