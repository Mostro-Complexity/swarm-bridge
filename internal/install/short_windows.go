//go:build windows

package install

import (
	"path/filepath"
	"syscall"
)

// shortPath 返回 8.3 短路径；取不到就原样返回。
func shortPath(p string) string {
	in, err := syscall.UTF16PtrFromString(filepath.FromSlash(p))
	if err != nil {
		return p
	}
	buf := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || n > uint32(len(buf)) {
		return p
	}
	return filepath.ToSlash(syscall.UTF16ToString(buf[:n]))
}
