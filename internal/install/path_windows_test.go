//go:build windows

package install

import (
	"fmt"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var procRegDeleteKeyW = advapi32.NewProc("RegDeleteKeyW")

// 只在临时的 HKCU\Software\SwarmBridgeTest-<随机> 下测试，绝不碰 HKCU\Environment。
func TestUserPathRegistry(t *testing.T) {
	sub := fmt.Sprintf(`Software\SwarmBridgeTest-%d`, time.Now().UnixNano())
	if sub == envSubkey {
		t.Fatal("测试不能用 Environment")
	}
	t.Cleanup(func() {
		p, _ := syscall.UTF16PtrFromString(sub)
		procRegDeleteKeyW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(p)))
	})
	dir := `C:\Example\.swarm-bridge\bin`
	read := func() (string, uint32, bool) {
		h, err := openUserKey(sub, false)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.RegCloseKey(h)
		v, typ, ok, err := readString(h, pathValue)
		if err != nil {
			t.Fatal(err)
		}
		return v, typ, ok
	}

	// 值不存在：新建为 REG_EXPAND_SZ。
	if changed, err := addUserPath(sub, dir); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if v, typ, ok := read(); !ok || v != dir || typ != syscall.REG_EXPAND_SZ {
		t.Fatalf("%q %d %v", v, typ, ok)
	}
	if changed, err := removeUserPath(sub, dir); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if _, _, ok := read(); ok {
		t.Fatal("删空后应删除这个值")
	}

	// 已有 REG_SZ 值：保留类型和其余条目，追加在末尾；很长也不截断。
	h, err := openUserKey(sub, true)
	if err != nil {
		t.Fatal(err)
	}
	long := ""
	for i := 0; i < 300; i++ {
		long += fmt.Sprintf(`C:\Tools\Entry%03d;`, i)
	}
	orig := long + `%SystemRoot%\x`
	if err := writeString(h, pathValue, orig, syscall.REG_SZ); err != nil {
		t.Fatal(err)
	}
	syscall.RegCloseKey(h)
	if changed, err := addUserPath(sub, dir); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if v, typ, _ := read(); v != orig+";"+dir || typ != syscall.REG_SZ {
		t.Fatalf("追加不对：len=%d type=%d", len(v), typ)
	}
	if has, err := userPathHas(sub, `c:\example\.SWARM-BRIDGE\bin\`); err != nil || !has {
		t.Fatal("应不分大小写、忽略末尾反斜杠", err)
	}
	if changed, err := addUserPath(sub, dir+`\`); err != nil || changed {
		t.Fatal("重复添加应无变化", err)
	}
	if changed, err := removeUserPath(sub, dir); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if v, typ, _ := read(); v != orig || typ != syscall.REG_SZ {
		t.Fatalf("卸载后应复原：len=%d type=%d", len(v), typ)
	}
	if changed, err := removeUserPath(sub, dir); err != nil || changed {
		t.Fatal("没有我们的条目时不应改动", err)
	}
}
