"""Select PR checks from the NUL-delimited paths in the tested merge diff."""

import json
import os
import sys


def kernel_checks(paths):
    control = proxy = nixos = False
    for path in paths:
        if path.startswith(("web/src/", "web/tests/", "docs/en/", "docs/zh/", "docs/assets/")) or path.endswith(".md"):
            continue
        if path in {
            ".github/workflows/test-status.yml", ".github/workflows/ebpf-audit.yml",
            "scripts/ebpf-audit.sh", "scripts/ci-ebpf-audit.py",
            "scripts/tests/test_ci_ebpf_audit.py",
            "nix/ebpf-audit-vm.nix", "nix/ebpf-audit-guest.sh",
        }:
            continue
        if path.startswith("nix/kernel-control/") or path in {
            "nix/kernel-control-test.nix", "nix/ci-microvm.nix", "nix/ci-microvm-init.sh", "nix/test-microvm-guest.nix",
        }:
            control = True
        elif path.startswith("nix/kernel-proxy/") or path in {"nix/kernel-proxy-test.nix", "nix/kernel-sing-box.nix"}:
            proxy = True
        elif path == "nix/test.nix":
            nixos = True
        elif path in {"nix/module.nix", "install/kaguya.service"}:
            nixos = proxy = True
        elif path.endswith("_test.go"):
            # Only the control guests compile test files. Both service checks run the packaged daemon.
            if os.path.dirname(path) in {"control", "internal/daemon", "component/clientset", "internal/apiserver"}:
                control = True
        elif path.startswith("internal/bridgeorigin/") or path in {
            "component/network/bridge_fdb.go", "control/kern/bridge.h",
            "control/kern/bridge_rx.c", "control/kern/bridge_rx.h",
        }:
            # The single-machine service check exercises bridge-member routing.
            control = nixos = True
        else:
            control = proxy = nixos = True
            break
    checks = ["kernel-control-lts", "kernel-control-latest"] if control else []
    if proxy:
        checks.append("kernel-proxy")
    if nixos:
        checks.append("nixos")
    return checks


if __name__ == "__main__":
    paths = os.fsdecode(sys.stdin.buffer.read()).split("\0")
    if len(paths) < 2 or paths.pop() != "" or "" in paths:
        sys.exit("expected NUL-terminated git paths")
    print("web-tests-only=" + str(all(p.startswith("web/tests/") for p in paths)).lower())
    print("kernel-checks=" + json.dumps(kernel_checks(paths)))
