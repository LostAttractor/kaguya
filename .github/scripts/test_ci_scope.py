import json
from pathlib import Path
import subprocess
import sys
import unittest


class ScopeTest(unittest.TestCase):
    def _run_scope(self, paths):
        script = Path(__file__).with_name("ci-scope.py")
        result = subprocess.check_output(
            [sys.executable, script], input="\0".join([*paths, ""]), text=True
        )
        return dict(line.split("=", 1) for line in result.splitlines())

    def test_selected_jobs(self):
        control = ["kernel-control-lts", "kernel-control-latest"]
        proxy = ["kernel-proxy"]
        nixos = ["nixos"]
        full = control + proxy + nixos
        cases = [
            (["web/tests/a\nb.ts"], True, []),
            (["web/src/panel.tsx", "docs/zh/guide.md"], False, []),
            ([".github/workflows/test-status.yml", "docs/assets/diagram.svg"], False, []),
            ([".github/workflows/ebpf-audit.yml", "nix/ebpf-audit-vm.nix", "scripts/tests/test_ci_ebpf_audit.py"], False, []),
            ([".github/workflows/codeql.yml", ".github/codeql/codeql-config.yml"], False, []),
            (["pkg/trie/trie_test.go"], False, []),
            (["internal/daemon/reload_test.go", "nix/kernel-control/run.sh"], False, control),
            (["nix/ci-microvm-init.sh", "nix/ci-microvm.nix", "nix/test-microvm-guest.nix"], False, control),
            (["control/bridge_kernel_test.go", "internal/daemon/startup_shutdown_test.go"], False, control),
            (["control/kern/bridge_rx.c", "internal/bridgeorigin/observer.go"], False, control + nixos),
            (["nix/test.nix"], False, nixos),
            (["nix/kernel-proxy/datapath.py", "nix/kernel-sing-box.nix"], False, proxy),
            (["nix/module.nix"], False, proxy + nixos),
            (["install/kaguya.service"], False, proxy + nixos),
            (["component/clientset/net_test.go", "install/kaguya.service"], False, full),
            ([".github/workflows/test-status.yml", "control/route.go"], False, full),
            (["web/tests/moved.ts", "control/old.go"], False, full),
            (["web/src/app.ts", "pnpm-lock.yaml"], False, full),
            (["nix/package.nix"], False, full),
            (["new-runtime-input"], False, full),
        ]
        for paths, web_only, checks in cases:
            with self.subTest(paths=paths):
                outputs = self._run_scope(paths)
                self.assertEqual(outputs["web-tests-only"], str(web_only).lower())
                self.assertEqual(json.loads(outputs["kernel-checks"]), checks)

    def test_suite_selection(self):
        cases = [
            (
                ["docs/en/guide.md"],
                {"go-test": "false", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "false", "lint": "false", "check-docs": "true"},
            ),
            (
                ["web/tests/a\nb.ts"],
                {"go-test": "true", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "false", "lint": "false", "check-docs": "false"},
            ),
            (
                ["pkg/trie/trie_test.go"],
                {"go-test": "true", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "true", "lint": "false", "check-docs": "false"},
            ),
            (
                ["control/kern/bridge_rx.c"],
                {"go-test": "true", "ebpf-audit": "true", "bpf-test": "true", "musl-test": "true", "lint": "true", "check-docs": "false"},
            ),
            (
                ["scripts/setup-musl.sh"],
                {"go-test": "false", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "true", "lint": "false", "check-docs": "false"},
            ),
            (
                ["scripts/tests/test_vm.py"],
                {"go-test": "true", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "false", "lint": "false", "check-docs": "false"},
            ),
            (
                ["README.zh.md"],
                {"go-test": "false", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "false", "lint": "false", "check-docs": "true"},
            ),
            (
                [".github/workflows/codeql.yml"],
                {"go-test": "false", "ebpf-audit": "false", "bpf-test": "false", "musl-test": "false", "lint": "false", "check-docs": "false"},
            ),
        ]
        for paths, expected in cases:
            with self.subTest(paths=paths):
                outputs = self._run_scope(paths)
                for suite, value in expected.items():
                    self.assertEqual(outputs[suite], value, suite)


if __name__ == "__main__":
    unittest.main()
