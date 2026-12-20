//go:build windows

package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/Mostro-Complexity/swarm-bridge/internal/i18n"
)

// Windows：把程序目录追加到用户级 PATH（HKCU\Environment 的 Path），再广播 WM_SETTINGCHANGE，
// 之后新开的终端就能直接运行 swarm-bridge。只用标准库：syscall + advapi32/user32。

const (
	envSubkey    = "Environment"
	pathValue    = "Path"
	regOptionNV  = 0 // REG_OPTION_NON_VOLATILE
	hwndBroadcst = 0xffff
	wmSettingChg = 0x001A
	smtoAbortHng = 0x0002
)

var (
	advapi32                = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW     = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW      = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW     = advapi32.NewProc("RegDeleteValueW")
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

func regErr(r1 uintptr) error {
	if r1 == 0 {
		return nil
	}
	return syscall.Errno(r1)
}

// openUserKey 打开 HKCU 下的子键；write 时不存在就创建。
func openUserKey(sub string, write bool) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(sub)
	if err != nil {
		return 0, err
	}
	var h syscall.Handle
	if !write {
		return h, syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, p, 0, syscall.KEY_QUERY_VALUE, &h)
	}
	var disp uint32
	r1, _, _ := procRegCreateKeyExW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(p)), 0, 0,
		regOptionNV, uintptr(syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE), 0,
		uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&disp)))
	return h, regErr(r1)
}

// readString 读取字符串值，返回值、类型和是否存在。不截断任意长度的值。
func readString(h syscall.Handle, name string) (string, uint32, bool, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", 0, false, err
	}
	var typ, size uint32
	err = syscall.RegQueryValueEx(h, n, nil, &typ, nil, &size)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	for {
		buf := make([]uint16, size/2+2)
		got := uint32(len(buf) * 2)
		err = syscall.RegQueryValueEx(h, n, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &got)
		if errors.Is(err, syscall.ERROR_MORE_DATA) {
			size = got
			continue
		}
		if err != nil {
			return "", 0, false, err
		}
		if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
			return "", typ, true, fmt.Errorf(i18n.T("unexpected registry value type %d", "注册表值类型不对：%d"), typ)
		}
		return syscall.UTF16ToString(buf[:got/2]), typ, true, nil
	}
}

func writeString(h syscall.Handle, name, val string, typ uint32) error {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(val)
	if err != nil {
		return err
	}
	r1, _, _ := procRegSetValueExW.Call(uintptr(h), uintptr(unsafe.Pointer(n)), 0, uintptr(typ),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return regErr(r1)
}

func deleteValue(h syscall.Handle, name string) error {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	r1, _, _ := procRegDeleteValueW.Call(uintptr(h), uintptr(unsafe.Pointer(n)))
	if err := regErr(r1); err != nil && !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return err
	}
	return nil
}

// userPathHas 判断 HKCU\<sub> 的 Path 里是否已有 dir。
func userPathHas(sub, dir string) (bool, error) {
	h, err := openUserKey(sub, false)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(h)
	cur, _, _, err := readString(h, pathValue)
	if err != nil {
		return false, err
	}
	return winPathHas(cur, dir, expandWinEnv), nil
}

// addUserPath 把 dir 追加到 HKCU\<sub> 的 Path 末尾。保留原值类型；值不存在时按 REG_EXPAND_SZ 新建。
func addUserPath(sub, dir string) (bool, error) {
	h, err := openUserKey(sub, true)
	if err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(h)
	cur, typ, ok, err := readString(h, pathValue)
	if err != nil {
		return false, err
	}
	if !ok {
		typ = syscall.REG_EXPAND_SZ
	}
	next, changed := winPathAdd(cur, dir, expandWinEnv)
	if !changed {
		return false, nil
	}
	return true, writeString(h, pathValue, next, typ)
}

// removeUserPath 从 HKCU\<sub> 的 Path 里去掉 dir；去掉后为空就删除这个值。
func removeUserPath(sub, dir string) (bool, error) {
	h, err := openUserKey(sub, true)
	if err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(h)
	cur, typ, ok, err := readString(h, pathValue)
	if err != nil || !ok {
		return false, err
	}
	next, changed := winPathRemove(cur, dir, expandWinEnv)
	if !changed {
		return false, nil
	}
	if strings.Trim(next, "; ") == "" {
		return true, deleteValue(h, pathValue)
	}
	return true, writeString(h, pathValue, next, typ)
}

// broadcastEnvChange 通知资源管理器等程序环境变量变了，之后新开的终端才会拿到新 PATH。
func broadcastEnvChange() {
	p, _ := syscall.UTF16PtrFromString(envSubkey)
	var result uintptr
	_, _, _ = procSendMessageTimeoutW.Call(hwndBroadcst, wmSettingChg, 0, uintptr(unsafe.Pointer(p)),
		smtoAbortHng, 5000, uintptr(unsafe.Pointer(&result)))
}

const userPathName = `HKCU\Environment\Path`

func setupPath(e env, dry bool, stamp string, out io.Writer) (hint string, failed bool) {
	dir := filepath.Dir(binPath())
	if dry {
		has, err := userPathHas(envSubkey, dir)
		switch {
		case err != nil:
			fmt.Fprintf(out, i18n.T("  cannot read %s: %v\n", "  读不到 %s：%v\n"), userPathName, err)
		case has:
			fmt.Fprintf(out, i18n.T("  unchanged %s (already contains %s)\n", "  无需改动 %s（已包含 %s）\n"), userPathName, dir)
		default:
			fmt.Fprintf(out, i18n.T("  would add %s to %s\n", "  会把 %s 加进 %s\n"), dir, userPathName)
		}
		return "", false
	}
	changed, err := addUserPath(envSubkey, dir)
	switch {
	case err != nil:
		fmt.Fprintf(out, i18n.T("  failed to update %s: %v\n", "  修改 %s 失败：%v\n"), userPathName, err)
		return fullPathHint(), true
	case changed:
		broadcastEnvChange()
		fmt.Fprintf(out, i18n.T("  added %s to %s\n", "  已把 %s 加进 %s\n"), dir, userPathName)
	default:
		fmt.Fprintf(out, i18n.T("  unchanged %s (already contains %s)\n", "  无需改动 %s（已包含 %s）\n"), userPathName, dir)
	}
	if winPathHas(os.Getenv("PATH"), dir, expandWinEnv) {
		return readyHint(), false
	}
	return i18n.T("Open a new terminal and then run: swarm-bridge panel", "打开一个新终端后即可运行：swarm-bridge panel"), false
}

func removePath(e env, dry bool, stamp string, out io.Writer) (failed bool) {
	dir := filepath.Dir(binPath())
	if dry {
		if has, err := userPathHas(envSubkey, dir); err == nil && has {
			fmt.Fprintf(out, i18n.T("  would remove %s from %s\n", "  会从 %s 里去掉 %s\n"), pathArgs(dir)...)
		}
		return false
	}
	changed, err := removeUserPath(envSubkey, dir)
	switch {
	case err != nil:
		fmt.Fprintf(out, i18n.T("  failed to update %s: %v\n", "  修改 %s 失败：%v\n"), userPathName, err)
		return true
	case changed:
		broadcastEnvChange()
		fmt.Fprintf(out, i18n.T("  removed %s from %s\n", "  已从 %s 里去掉 %s\n"), pathArgs(dir)...)
	}
	return false
}

// pathArgs 让中英文句子里两个参数各就各位。
func pathArgs(dir string) []any {
	if i18n.Current() == "zh" {
		return []any{userPathName, dir}
	}
	return []any{dir, userPathName}
}
