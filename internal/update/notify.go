package update

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

// The panel's "new version" notice. Unlike `swarm-bridge update` it goes online on its own, so it only
// does so while someone has the panel open, keeps the answer on disk, and can be turned off.

// Notice is what the panel shows about releases.
type Notice struct {
	Latest  string `json:",omitempty"` // newest stable tag, vX.Y.Z
	URL     string `json:",omitempty"` // its release page
	Newer   bool   // Latest is newer than the running hub
	Auto    bool   // automatic checking is on
	Locked  bool   `json:",omitempty"` // turned off by SWARM_BRIDGE_NO_UPDATE_CHECK
	Busy    bool   `json:",omitempty"`
	Failed  bool   `json:",omitempty"` // the last attempt did not get an answer
	Checked int64  `json:",omitempty"` // Unix time of the last successful check
	Windows bool   `json:",omitempty"` // the hub runs on Windows, so the upgrade runs there
}

var (
	checkEvery = 24 * time.Hour // after a successful check
	retryAfter = time.Hour      // after a failed one
)

// The tag ends up in a link on the panel, so anything that is not a plain version is rejected.
var stableTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

const releasePage = "https://github.com/Mostro-Complexity/swarm-bridge/releases/tag/"

type checkState struct {
	Latest string    `json:"latest,omitempty"`
	OK     time.Time `json:"ok"`    // last successful check
	Tried  time.Time `json:"tried"` // last attempt
	Failed bool      `json:"failed,omitempty"`
}

// Checker remembers the newest release and refreshes it in the background.
type Checker struct {
	file string
	mu   sync.Mutex
	s    checkState
	busy bool
}

// NewChecker loads the previous answer from file, if any.
func NewChecker(file string) *Checker {
	k := &Checker{file: file}
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &k.s) != nil {
		k.s = checkState{}
	}
	return k
}

func disabledByEnv() bool {
	v := os.Getenv("SWARM_BRIDGE_NO_UPDATE_CHECK")
	return v != "" && v != "0"
}

// Notice returns what is known without blocking. With auto set, a stale answer starts a background check.
func (k *Checker) Notice(auto bool) Notice {
	locked := disabledByEnv()
	auto = auto && !locked
	k.mu.Lock()
	defer k.mu.Unlock()
	if auto && k.due() {
		k.start()
	}
	n := Notice{Auto: auto, Locked: locked, Busy: k.busy, Failed: k.s.Failed, Windows: runtime.GOOS == "windows"}
	if stableTag.MatchString(k.s.Latest) {
		n.Latest, n.URL = k.s.Latest, releasePage+k.s.Latest
		n.Newer = CompareVersions(config.Version, k.s.Latest) < 0
	}
	if !k.s.OK.IsZero() {
		n.Checked = k.s.OK.Unix()
	}
	return n
}

// Refresh checks now regardless of the schedule (the panel's "Check now").
func (k *Checker) Refresh() {
	if disabledByEnv() {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.start()
}

func (k *Checker) due() bool {
	wait := checkEvery
	if k.s.Failed {
		wait = retryAfter
	}
	age := time.Since(k.s.Tried)
	return age >= wait || age < -time.Minute // the clock was set back
}

// start must be called with k.mu held.
func (k *Checker) start() {
	if k.busy {
		return
	}
	k.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := findRelease(ctx, "", false)
		if err == nil && !stableTag.MatchString(r.TagName) {
			err = fmt.Errorf("unexpected tag %q", r.TagName)
		}
		k.mu.Lock()
		defer k.mu.Unlock()
		k.busy = false
		k.s.Tried, k.s.Failed = time.Now(), err != nil
		if err == nil {
			k.s.Latest, k.s.OK = r.TagName, k.s.Tried
		}
		if b, err := json.Marshal(k.s); err == nil {
			_ = os.WriteFile(k.file, b, 0o600)
		}
	}()
}
