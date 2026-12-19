package install

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func findCodex(home, codexHome string) string {
	var c []string
	if runtime.GOOS == "windows" {
		c = append(c, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenAI", "Codex", "bin", "codex.exe"))
	} else {
		c = append(c, filepath.Join(home, ".local", "bin", "codex"))
	}
	for _, pat := range []string{"*/bin/codex", "*/codex"} {
		m, _ := filepath.Glob(filepath.Join(codexHome, "packages", "standalone", "releases", pat))
		c = append(c, m...)
	}
	if p, err := exec.LookPath("codex"); err == nil {
		c = append([]string{p}, c...)
	}
	for _, p := range c {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// codexTrust 通过 app-server 读取我们的 hook 是否已被信任。只读。
func codexTrust(codex, codexHome, cwd string) (trusted, total int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, codex, "app-server")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "CODEX_HOME="+codexHome)
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return 0, 0, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	send := func(v any) { _, _ = in.Write(append(enc(v), '\n')) }
	send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"clientInfo": map[string]any{"name": "swarm-bridge", "version": "0"}}})
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Data []struct {
					Hooks []struct {
						Command, TrustStatus string
					} `json:"hooks"`
				} `json:"data"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Error != nil {
			return 0, 0, errors.New(string(m.Error))
		}
		switch m.ID {
		case 1:
			send(map[string]any{"method": "initialized"})
			send(map[string]any{"id": 2, "method": "hooks/list", "params": map[string]any{"cwds": []string{cwd}}})
		case 2:
			for _, d := range m.Result.Data {
				for _, h := range d.Hooks {
					if strings.Contains(h.Command, "swarm-bridge") {
						total++
						if h.TrustStatus == "trusted" || h.TrustStatus == "managed" {
							trusted++
						}
					}
				}
			}
			return trusted, total, nil
		}
	}
	return 0, 0, errors.New("app-server 没有返回 hook 列表")
}
