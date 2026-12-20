// Package config 决定状态目录和本进程怎样连到中枢。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Version 是程序版本号；正式发布构建时会通过 -ldflags "-X ..." 注入 git 标签版本。
var Version = "0.3.0"

type Client struct {
	Env        string `json:"env"`             // windows | linux | wsl:<发行版>
	Relay      string `json:"relay,omitempty"` // WSL 里指向 Windows 版可执行文件
	DriveMount string `json:"driveMount,omitempty"`
	// Antigravity 放行时的输出："" 表示什么都不写，"object" 表示写 {}。
	AntigravityPass string `json:"antigravityPass,omitempty"`
	// Lang overrides auto-detected display language ("en", "zh", or "" for auto).
	Lang string `json:"lang,omitempty"`
}

// Home 是存放程序、状态、日志和客户端配置的目录。
// Windows 上不能用 %LOCALAPPDATA%：从打包应用（如 Claude 桌面端）里启动的程序写那里会被
// 重定向到应用私有目录，别的 agent 看不到，还会各跑各的中枢。
func Home() string {
	if v := os.Getenv("SWARM_BRIDGE_HOME"); v != "" {
		return v
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".swarm-bridge")
}

func IsWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

func Load() Client {
	c := Client{}
	if b, err := os.ReadFile(filepath.Join(Home(), "client.json")); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.Env == "" {
		switch {
		case runtime.GOOS == "windows":
			c.Env = "windows"
		case IsWSL():
			d := os.Getenv("WSL_DISTRO_NAME")
			if d == "" {
				d = "default"
			}
			c.Env = "wsl:" + d
		default:
			c.Env = "linux"
		}
	}
	if c.DriveMount == "" {
		c.DriveMount = "/mnt/"
	}
	return c
}
