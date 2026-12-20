package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

func wslCmd(ctx context.Context, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "wsl.exe", args...)
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	cmd.WaitDelay = 2 * time.Second
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(strings.ReplaceAll(string(out), "\x00", "")), err
}

// distros 返回可用的 WSL 2 发行版。
func distros(list string) []string {
	var out []string
	for _, l := range strings.Split(list, "\n") {
		f := strings.Fields(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(l), "\ufeff"), "*", ""))
		if len(f) >= 3 && f[len(f)-1] == "2" && !strings.HasPrefix(f[0], "docker-desktop") {
			out = append(out, f[0])
		}
	}
	return out
}

const pushScript = `set -e; d="$HOME/.swarm-bridge/bin"; mkdir -p "$d"; cat > "$d/swarm-bridge.new"; chmod 755 "$d/swarm-bridge.new"; mv -f "$d/swarm-bridge.new" "$d/swarm-bridge"`
const runScript = `exec "$HOME/.swarm-bridge/bin/swarm-bridge" "$@"`

// eachDistro 在每个 WSL 2 发行版里安装或卸载。一个发行版失败不影响其他。
func eachDistro(cmd, winExe, agents string, dry bool, out io.Writer, extra ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	list, err := wslCmd(ctx, nil, "-l", "-v")
	if err != nil {
		fmt.Fprintln(out, i18n.T("WSL not detected, skipping.", "没有检测到 WSL，跳过。"))
		return nil
	}
	var failed []string
	for _, d := range distros(list) {
		fmt.Fprintf(out, i18n.T("\n== WSL distro %s\n", "\n== WSL 发行版 %s\n"), d)
		if err := oneDistro(ctx, cmd, d, winExe, agents, dry, out, extra...); err != nil {
			fmt.Fprintln(out, i18n.T("  failed: ", "  失败："), err)
			failed = append(failed, d)
		}
	}
	if failed != nil {
		return errors.New(i18n.T("failed distros: ", "这些发行版没有处理成功：") + strings.Join(failed, ", "))
	}
	return nil
}

// distroArgs 是在发行版里运行同一条命令的 wsl.exe 参数。
func distroArgs(cmd, d, agents string, extra ...string) []string {
	args := []string{"-d", d, "-e", "sh", "-c", runScript, "sh", cmd, "--distro", d}
	if agents != "" {
		args = append(args, "--agents", agents)
	}
	return append(args, extra...)
}

// distroExtra 是要原样传给发行版里那次 install/uninstall 的开关。
func distroExtra(o options) []string {
	if o.noPath {
		return []string{"--no-path"}
	}
	return nil
}

func oneDistro(ctx context.Context, cmd, d, winExe, agents string, dry bool, out io.Writer, extra ...string) error {
	args := distroArgs(cmd, d, agents, extra...)
	if cmd == "install" {
		if dry {
			fmt.Fprintln(out, i18n.T("  would install to ~/.swarm-bridge and configure detected agents in this distro", "  会安装到 ~/.swarm-bridge，并配置发行版里检测到的 agent"))
			return nil
		}
		if len(linuxPayload) == 0 {
			return errors.New(i18n.T("installer has no embedded Linux binary (build with scripts/build.sh)", "这个安装程序没有内嵌 Linux 版（需要用 scripts/build.sh 构建）"))
		}
		if o, err := wslCmd(ctx, linuxPayload, "-d", d, "-e", "sh", "-c", pushScript); err != nil {
			return fmt.Errorf(i18n.T("failed to write binary: %v %s", "写入程序失败：%v %s"), err, o)
		}
		relay, err := wslCmd(ctx, nil, "-d", d, "-e", "wslpath", "-u", winExe)
		if err != nil {
			return fmt.Errorf("wslpath：%v %s", err, relay)
		}
		args = append(args, "--wsl-relay", relay)
	}
	if dry {
		args = append(args, "--dry-run")
	}
	o, err := wslCmd(ctx, nil, args...)
	for _, l := range strings.Split(o, "\n") {
		fmt.Fprintln(out, "  "+l)
	}
	return err
}
