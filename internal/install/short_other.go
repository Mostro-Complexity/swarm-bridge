//go:build !windows

package install

func shortPath(p string) string { return p }
