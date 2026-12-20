// Package i18n provides lightweight zero-dependency English/Chinese localization.
// Language resolution order:
//  1. Explicit SWARM_BRIDGE_LANG environment variable ("en" or "zh")
//  2. Configured language in ~/.swarm-bridge/client.json ("lang")
//  3. OS locale (LC_ALL / LC_MESSAGES / LANG, plus Windows UI language)
//  4. Default: "en"
package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mostro-Complexity/swarm-bridge/internal/config"
)

// Normalize maps a locale or language tag to "en", "zh", or "" if unrecognized.
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case s == "" || s == "auto" || s == "c" || s == "posix":
		return ""
	case strings.HasPrefix(s, "zh"):
		return "zh"
	case strings.HasPrefix(s, "en"):
		return "en"
	}
	return ""
}

// Current returns the effective UI language ("en" or "zh").
func Current() string {
	if l := Normalize(os.Getenv("SWARM_BRIDGE_LANG")); l != "" {
		return l
	}
	if b, err := os.ReadFile(filepath.Join(config.Home(), "client.json")); err == nil {
		var c struct {
			Lang string `json:"lang"`
		}
		if json.Unmarshal(b, &c) == nil {
			if l := Normalize(c.Lang); l != "" {
				return l
			}
		}
	}
	if l := detectOSLocale(); l != "" {
		return l
	}
	return "en"
}

// Resolve returns Normalize(lang) if specified, otherwise Current().
func Resolve(lang string) string {
	if l := Normalize(lang); l != "" {
		return l
	}
	return Current()
}

// IsZH reports whether the resolved language is Chinese.
func IsZH(lang string) bool { return Resolve(lang) == "zh" }

// T selects the English or Chinese string using Current().
func T(en, zh string) string {
	if Current() == "zh" {
		return zh
	}
	return en
}

// TL selects the English or Chinese string for an explicit language tag.
func TL(lang, en, zh string) string {
	if IsZH(lang) {
		return zh
	}
	return en
}

func envLocale() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			continue
		}
		if l := Normalize(v); l != "" {
			return l
		}
		if !strings.EqualFold(v, "C") && !strings.EqualFold(v, "POSIX") && !strings.HasPrefix(strings.ToUpper(v), "C.") {
			return "en"
		}
	}
	return ""
}
