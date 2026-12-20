#!/usr/bin/env python3
"""Safe local host verification runner for host-dependent Swarm Bridge tests.
Runs all applicable host tests in isolated temporary directories without touching ~/.swarm-bridge
or any running user Hub / agent apps.

Usage:
  python3 -I scripts/verify_host.py
  python3 -I scripts/verify_host.py --bin-linux dist/swarm-bridge-linux-amd64 --bin-win dist/swarm-bridge-windows-amd64.exe
"""
import argparse, os, platform, shutil, subprocess, sys
if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

def is_wsl():
    try:
        return "microsoft" in open("/proc/sys/kernel/osrelease", encoding="utf-8").read().lower()
    except OSError:
        return False

def run_suite(label, cmd):
    print(f"\n=== {label} ===")
    print("$", " ".join(cmd))
    r = subprocess.run(cmd, cwd=ROOT)
    ok = r.returncode == 0
    print(f"-> {'PASS' if ok else 'FAIL'} ({label})")
    return ok

def main():
    ap = argparse.ArgumentParser(description="Run host-dependent Swarm Bridge verification safely in temp dirs.")
    ap.add_argument("--bin-linux", default=os.path.join(ROOT, "dist", "swarm-bridge-linux-amd64"))
    ap.add_argument("--bin-win", default=os.path.join(ROOT, "dist", "swarm-bridge-windows-amd64.exe"))
    ap.add_argument("--skip-build", action="store_true")
    args = ap.parse_args()

    if not args.skip_build and (not os.path.exists(args.bin_linux) or not os.path.exists(args.bin_win)):
        print("Building binaries via scripts/build.sh...")
        if subprocess.run(["bash", os.path.join(ROOT, "scripts", "build.sh")], cwd=ROOT).returncode != 0:
            sys.exit(1)

    results = []
    py = [sys.executable, "-I"]

    if os.path.exists(args.bin_linux):
        results.append(("e2e.py (Linux/WSL)", run_suite("Core E2E", [*py, "scripts/e2e.py", args.bin_linux])))
        results.append(("e2e_msg.py (Linux/WSL)", run_suite("Messaging & Panel E2E", [*py, "scripts/e2e_msg.py", args.bin_linux])))
        results.append(("e2e_v3.py (EN i18n, spawn, update)", run_suite("v0.3 E2E", [*py, "scripts/e2e_v3.py", args.bin_linux])))
        results.append(("e2e_install.py (copy of $HOME)", run_suite("Install copy E2E", [*py, "scripts/e2e_install.py", args.bin_linux, os.path.expanduser("~")])))

    if is_wsl() and os.path.exists(args.bin_linux) and os.path.exists(args.bin_win):
        results.append(("e2e_wsl.py (WSL <-> Windows)", run_suite("WSL Relay E2E", [*py, "scripts/e2e_wsl.py", args.bin_linux, args.bin_win])))
        win_profile = subprocess.run(["/mnt/c/Windows/System32/cmd.exe", "/c", "echo %USERPROFILE%"], capture_output=True, cwd="/mnt/c").stdout.decode("utf-8", "replace").strip()
        if win_profile:
            wsl_profile = subprocess.run(["wslpath", "-u", win_profile], capture_output=True, text=True).stdout.strip()
            if os.path.isdir(wsl_profile):
                results.append(("e2e_install.py --windows", run_suite("Windows Install Copy E2E", [*py, "scripts/e2e_install.py", args.bin_win, wsl_profile, "--windows"])))
    else:
        print("\n[SKIP] WSL <-> Windows tests (not running inside WSL 2 or Windows binary missing)")

    claude = shutil.which("claude")
    if claude and os.path.exists(args.bin_linux):
        results.append(("e2e_claude.py (real claude CLI)", run_suite("Real Claude Wake E2E", [*py, "scripts/e2e_claude.py", args.bin_linux, claude])))
    else:
        print("\n[SKIP] e2e_claude.py (claude CLI not found in PATH)")

    codex = shutil.which("codex")
    if codex and os.path.exists(args.bin_linux):
        results.append(("e2e_codex.py (real codex CLI)", run_suite("Real Codex Wake E2E", [*py, "scripts/e2e_codex.py", args.bin_linux, codex])))
    else:
        print("\n[SKIP] e2e_codex.py (codex CLI not found in PATH)")

    print("\n=== Summary ===")
    failed = 0
    for name, ok in results:
        print(f"  [{'PASS' if ok else 'FAIL'}] {name}")
        if not ok:
            failed += 1
    print(f"Host: {platform.system()} {platform.machine()} (WSL={is_wsl()})")
    print("Note: Live Antigravity sidecar verification still requires enabling 'Swarm Bridge 唤醒' in Antigravity Automations and sending a test message between two demo sessions.")
    sys.exit(1 if failed else 0)

if __name__ == "__main__":
    main()
