package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolutionOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SWARM_BRIDGE_HOME", home)
	t.Setenv("SWARM_BRIDGE_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "zh_CN.UTF-8")

	if got := Current(); got != "zh" {
		t.Fatalf("expected zh from LANG, got %q", got)
	}
	if got := T("hello", "你好"); got != "你好" {
		t.Fatalf("expected zh text, got %q", got)
	}

	// client.json overrides OS locale
	if err := os.WriteFile(filepath.Join(home, "client.json"), []byte(`{"lang":"en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Current(); got != "en" {
		t.Fatalf("expected en from client.json, got %q", got)
	}
	if got := T("hello", "你好"); got != "hello" {
		t.Fatalf("expected en text, got %q", got)
	}

	// SWARM_BRIDGE_LANG overrides client.json
	t.Setenv("SWARM_BRIDGE_LANG", "zh")
	if got := Current(); got != "zh" {
		t.Fatalf("expected zh from SWARM_BRIDGE_LANG, got %q", got)
	}
	if got := TL("en", "hello", "你好"); got != "hello" {
		t.Fatalf("expected explicit en override, got %q", got)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"en":          "en",
		"en_US.UTF-8": "en",
		"EN-gb":       "en",
		"zh":          "zh",
		"zh_CN.UTF-8": "zh",
		"zh-Hans":     "zh",
		"auto":        "",
		"C":           "",
		"POSIX":       "",
		"":            "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
