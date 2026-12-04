"""Select PR checks from the NUL-delimited paths in the tested merge diff."""

from functools import lru_cache
import json
import os
import re
import sys

SUITE_PATTERNS = {
    "go-test": [
        "**/*.go",
        "plugins/**",
        "**/*.g4",
        "client/**",
        "web/**",
        "plugins.cfg.*",
        "docs/api/**",
        "**/*.c",
        "**/*.h",
        "kern/headers",
        ".gitmodules",
        "third_party/**",
        "package.json",
        "pnpm-lock.yaml",
        "pnpm-workspace.yaml",
        "go.mod",
        "go.sum",
        ".github/workflows/go-test.yml",
        ".github/workflows/ci-scope.yml",
        ".github/workflows/pr-ci.yml",
        ".github/scripts/*scope*.py",
        "Makefile",
        ".github/actions/setup-llvm/**",
        "scripts/setup-llvm.sh",
        "scripts/update-http2.py",
        "scripts/generate-config-parser.py",
        "scripts/tests/test_incremental_build.py",
        "scripts/test-vm.py",
        "scripts/tests/test_vm.py",
        "scripts/test-microvm-run.py",
        "scripts/vm_test_result.py",
        "scripts/tests/test_microvm.py",
        "scripts/ablation.py",
        "scripts/runtime-ablation.py",
        "scripts/tests/test_runtime_ablation.py",
        "scripts/http2/**",
        "internal/http2/**",
    ],
    "ebpf-audit": [
        "third_party/**",
        "**/*.go",
        "!**/*_test.go",
        "**/*.c",
        "**/*.h",
        ".gitmodules",
        "go.mod",
        "go.sum",
        "Makefile",
        ".github/actions/setup-llvm/**",
        "scripts/setup-llvm.sh",
        "scripts/ebpf-audit.sh",
        "scripts/ci-ebpf-audit.py",
        "scripts/tests/test_ci_ebpf_audit.py",
        "flake.nix",
        "flake.lock",
        "nix/ci-microvm.nix",
        "nix/ci-microvm-init.sh",
        "nix/test-microvm-guest.nix",
        "nix/ebpf-audit-*",
        ".github/workflows/ebpf-audit.yml",
        "kern/headers",
    ],
    "bpf-test": [
        "**/*.c",
        "**/*.h",
        "go.mod",
        "go.sum",
        ".gitmodules",
        "Makefile",
        "control/kern/tests/*.go",
        "internal/bridgeorigin/*.go",
        "control/routing_codegen*.go",
        "control/routing_asm*.go",
        "control/routing_policy*.go",
        "control/control.go",
        ".github/workflows/bpf-test.yml",
        ".github/workflows/bpf-compiler.yml",
        "Dockerfile",
        ".github/dependabot.yml",
        ".github/buildkit/Dockerfile",
        ".github/actions/setup-llvm/**",
        "scripts/setup-llvm.sh",
        "kern/headers",
    ],
    "musl-test": [
        "**/*.go",
        "**/*.c",
        "**/*.h",
        "third_party/**",
        "plugins.cfg.*",
        "plugins/**",
        "pkg/config_parser/**",
        "package.json",
        "pnpm-lock.yaml",
        "pnpm-workspace.yaml",
        "go.mod",
        "go.sum",
        ".gitmodules",
        "Makefile",
        "web/**",
        "!web/tests/**/*.ts",
        "Dockerfile",
        "scripts/*",
        ".github/actions/**",
        ".github/workflows/musl-test.yml",
    ],
    "lint": [
        "**/*.c",
        "**/*.h",
        ".github/workflows/lint.yml",
    ],
    "check-docs": [
        "README*.md",
        "docs/**",
        "plugins/**/*.md",
        "pkg/outbound/README.md",
        "component/plugin/README.md",
        "hack/docs/**",
        "package.json",
        "pnpm-lock.yaml",
        "pnpm-workspace.yaml",
        "web/package.json",
        ".autocorrectrc",
        ".markdownlint.jsonc",
        ".github/workflows/check-docs.yml",
    ],
}


@lru_cache(maxsize=None)
def _compile_glob(pattern):
    parts = []
    i = 0
    n = len(pattern)
    while i < n:
        if pattern.startswith("**/", i):
            parts.append("(?:.*/)?")
            i += 3
        elif pattern.startswith("/**", i) and i + 3 == n:
            parts.append("/.*")
            i += 3
        elif pattern.startswith("**", i):
            parts.append(".*")
            i += 2
        elif pattern[i] == "*":
            parts.append("[^/]*")
            i += 1
        elif pattern[i] == "?":
            parts.append("[^/]")
            i += 1
        else:
            parts.append(re.escape(pattern[i]))
            i += 1
    return re.compile(r"\A" + "".join(parts) + r"\Z", re.DOTALL)


def _matches_path(path, patterns):
    matched = False
    for pattern in patterns:
        if pattern.startswith("!"):
            if matched and _compile_glob(pattern[1:]).match(path):
                matched = False
        elif not matched and _compile_glob(pattern).match(path):
            matched = True
    return matched


def matches_any(paths, patterns):
    return any(_matches_path(path, patterns) for path in paths)


def kernel_checks(paths):
    control = proxy = nixos = False
    for path in paths:
        if path.startswith(("web/src/", "web/tests/", "docs/en/", "docs/zh/", "docs/assets/", ".github/codeql/")) or path.endswith(".md"):
            continue
        if path in {
            ".github/workflows/test-status.yml", ".github/workflows/ebpf-audit.yml",
            ".github/workflows/codeql.yml", ".github/workflows/check-docs.yml",
            ".github/workflows/lint.yml",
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
    for suite, patterns in SUITE_PATTERNS.items():
        print(f"{suite}=" + str(matches_any(paths, patterns)).lower())
