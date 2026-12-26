// Package client 连到中枢，需要时把它启动起来。
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
	"github.com/Mostro-Complexity/swarm-bridge/internal/hub"
	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
	"github.com/Mostro-Complexity/swarm-bridge/internal/proto"
)

var errNoHub = errors.New("hub not reachable")

// Call 在 ctx 期限内向中枢发一个请求。WSL 里通过 Windows 版程序的管道转发。
func Call(ctx context.Context, cfg config.Client, q proto.Request) (proto.Response, error) {
	if q.Lang == "" {
		q.Lang = i18n.Resolve(cfg.Lang)
	}
	if cfg.Relay != "" {
		return relay(ctx, cfg.Relay, q)
	}
	return Direct(ctx, q)
}

func relay(ctx context.Context, exe string, q proto.Request) (proto.Response, error) {
	var r proto.Response
	in, err := json.Marshal(q)
	if err != nil {
		return r, err
	}
	cmd := exec.CommandContext(ctx, exe, "rpc")
	cmd.Stdin = bytes.NewReader(in)
	cmd.Dir = filepath.Dir(exe) // Windows 程序不能以 WSL 里的目录作为当前目录
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return r, err
	}
	if r.Err != "" {
		return r, errors.New(r.Err)
	}
	return r, nil
}

// hubExe 是用来启动中枢的程序：装过就用装好的那份，免得中枢一直占着安装包。
func hubExe() (string, error) {
	name := "swarm-bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(config.Home(), "bin", name)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p, nil
	}
	return os.Executable()
}

// Direct 连本机中枢；连不上就启动一个再试。
func Direct(ctx context.Context, q proto.Request) (proto.Response, error) {
	r, err := post(ctx, q)
	if !errors.Is(err, errNoHub) {
		return r, err
	}
	if q.Op == "stop_hub" {
		return proto.Response{Text: i18n.TL(q.Lang, "Hub is not running.", "中枢没有在运行。")}, nil
	}
	if q.NoSpawn {
		return r, err
	}
	exe, err := hubExe()
	if err != nil {
		return r, err
	}
	if err := Detach(exe, "hub"); err != nil {
		return r, err
	}
	for {
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
		if r, err = post(ctx, q); !errors.Is(err, errNoHub) {
			return r, err
		}
	}
}

func post(ctx context.Context, q proto.Request) (proto.Response, error) {
	var r proto.Response
	b, err := os.ReadFile(filepath.Join(config.Home(), "hub.json"))
	if err != nil {
		return r, errNoHub
	}
	var info hub.Info
	if json.Unmarshal(b, &info) != nil || info.Addr == "" {
		return r, errNoHub
	}
	body, err := json.Marshal(q)
	if err != nil {
		return r, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+info.Addr+"/rpc", bytes.NewReader(body))
	if err != nil {
		return r, err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	// 不走系统代理：中枢只在本机回环地址上。
	res, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		return r, fmt.Errorf("%w（%v）", errNoHub, err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return r, errNoHub // hub.json 是旧的
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return r, err
	}
	if r.Err != "" {
		return r, errors.New(r.Err)
	}
	return r, nil
}

// reap 在后台等进程结束，把结果放进返回的通道。
func reap(cmd *exec.Cmd) <-chan error {
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited
}
