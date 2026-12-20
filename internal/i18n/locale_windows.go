//go:build windows

package i18n

import "syscall"

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	getUserDefaultUILang   = kernel32.NewProc("GetUserDefaultUILanguage")
)

func detectOSLocale() string {
	if l := envLocale(); l != "" {
		return l
	}
	if getUserDefaultUILang.Find() == nil {
		r, _, _ := getUserDefaultUILang.Call()
		// Primary language ID is lower 10 bits; 0x04 is LANG_CHINESE.
		if (r & 0x3ff) == 0x04 {
			return "zh"
		}
	}
	return "en"
}
