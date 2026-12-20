package install

import (
	"strings"
	"testing"
)

func TestDistros(t *testing.T) {
	list := "\ufeff  NAME              STATE           VERSION\r\n* Ubuntu-24.04      Running         2\r\n  docker-desktop    Stopped         2\r\n  Old               Stopped         1\r\n  Debian            \u5df2\u505c\u6b62          2\r\n"
	if got := strings.Join(distros(list), ","); got != "Ubuntu-24.04,Debian" {
		t.Fatal(got)
	}
}

func TestAgentsPassedToDistro(t *testing.T) {
	got := strings.Join(distroArgs("uninstall", "Ubuntu", "codex"), " ")
	if !strings.HasSuffix(got, "uninstall --distro Ubuntu --agents codex") {
		t.Fatal(got)
	}
}

func TestNoPathPassedToDistro(t *testing.T) {
	got := strings.Join(distroArgs("install", "Ubuntu", "", distroExtra(options{noPath: true})...), " ")
	if !strings.HasSuffix(got, "install --distro Ubuntu --no-path") {
		t.Fatal(got)
	}
	if len(distroExtra(options{})) != 0 {
		t.Fatal("默认不传 --no-path")
	}
}
