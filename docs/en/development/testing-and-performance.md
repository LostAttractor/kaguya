# Testing & Performance Evaluation

[English](./testing-and-performance.md) | [简体中文](../../zh/development/testing-and-performance.md)

## Test Suites

### 1. Go, Plugin & Cgroup v2 Tests

For everyday work, start with [rootless tests](./contribute.md#rootless-tests). Pure Go packages run directly in the sandbox. Socket, netns and eBPF tests can use a local Firecracker guest.

```sh
# Standard suite + package boundaries:
make test

# Include optional first-party plugins (dns-cache, dns-router, surge):
cp plugins.cfg.example plugins.cfg # uncomment dns-cache and dns-router
make test PLUGINS_CONFIG=plugins.cfg

# Run Surge jq & Node.js worker pool tests with cgroup v2 memory delegation:
systemd-run --user --wait --pipe --collect   --property=Delegate=memory --property=DelegateSubgroup=daemon   --working-directory="$PWD" --   env PATH="$PATH" HOME="$HOME" GOWORK=off   go test -race ./plugins/surge/...

# Test Node.js Surge backend without CGO:
make test SURGE_RUNTIME=nodejs
```

### 2. eBPF Kernel & Static Verifier Audits

```sh
# Compile and run BPF_PROG_TEST_RUN packet & conntrack tests (requires root):
make ebpf-test-build
sudo make ebpf-test

# Static BPF instruction, PARAM ABI layout & 512-byte call-stack depth audit:
sudo make ebpf-audit
```

For each Clang version from 15 to 23, CI builds the BPF tests on Ubuntu 24.04 and starts that version's privileged kernel tests on Ubuntu 26.04 as soon as its build passes. The reference verifier audit builds its objects and loader on the host and loads them in a Linux 6.18 Firecracker guest. The `ebpf-audit-reference` artifact includes guest diagnostics.

The compiler matrix builds both BPF byte orders. In the Go matrix, the QuickJS job with the example plugins checks the stack and map layouts of both object sets. The other Go jobs and the release, musl and container builds generate only the little-endian objects used by their targets.

### 3. Web Frontend & Headless Chromium Suite

```sh
# Fast unit, URL-codec & dev-server checks:
pnpm --dir web run test:dev

# Targeted Chromium E2E test:
TEST_FILTER='traffic chart' pnpm --dir web test

# Full multi-worker Chromium E2E + NSS TLS trust suite:
make -C web test
```

### Kernel Test

On an x86-64 Linux Nix builder with KVM, run individual checks by name or all four together.

```sh
nix build -L --no-link --keep-going .#checks.x86_64-linux.{kernel-control-lts,kernel-control-latest,kernel-proxy,nixos}
```

| Check | Infrastructure and scope |
| --- | --- |
| `kernel-control-lts`, `kernel-control-latest` | Firecracker on Linux 6.18 LTS and the latest kernel in the flake lock. Each check starts two guests in parallel for the control and daemon test groups. |
| `nixos` | One NixOS QEMU/KVM machine exercises module startup, systemd reload, the Surge Node.js runtime and bridge-member routing without `br_netfilter`. |
| `kernel-proxy` | Three NixOS QEMU/KVM machines exercise IPv4 and IPv6 TCP/UDP, DNS and reloads across a client, gateway and sing-box peer. |

On pull requests, Kernel Test combines the checks required by each changed path.

- Go test files in `control`, `internal/daemon`, `component/clientset` and `internal/apiserver` select both control checks. Other Go test files select no kernel check.
- A NixOS module or systemd unit change selects both NixOS checks. Bridge metadata code exercised by the single-machine check selects that check and both control checks. A change confined to a check's own fixtures selects the checks using them.
- Web source and tests, translated documentation, documentation assets, Markdown and the test-status workflow add no kernel checks. Shared package inputs or unclassified runtime changes select all four. Triggering pushes to `main` and manual runs execute all four.

A change confined to `.github/workflows/test-status.yml` skips both Kernel Test and Musl Static Test. A PR confined to `web/tests/**/*.ts` runs Web checks and skips PR preview binaries, musl builds and Docker images. Cross-architecture executable smoke tests use QEMU user mode when the target cannot run natively on the runner.

The MIPS64 soft-float musl job caches its cross-compiler and sysroot for the same runner architecture, tool versions and build inputs. Cache hits still run the static binary, QuickJS and floating-point ABI checks.

## Offline Protocol & Queueing Benchmarks

Run reproducible in-memory throughput and latency benchmarks across all 17 built-in profiles (`relay`, `socks5`, `ss`, `ss2022`, `vmess`, `vless`, `vless-vision`, `trojan`, `anytls`, `hysteria2`, `tuic`, `juicity`, `mitm`, etc.) without root privileges:

```sh
./kaguya benchmark --duration 2s --parallel 4
./kaguya benchmark hysteria2 --duration 5s
```

For multiplex lane latency-under-load experiments (`smux` interactive UDP vs bulk TCP flows), run `scripts/tests/queueing/run.sh` (and `scripts/tests/queueing/matrix.sh`).
