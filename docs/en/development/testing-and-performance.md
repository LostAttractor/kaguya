# Testing & Performance Evaluation

[English](./testing-and-performance.md) | [简体中文](../../zh/development/testing-and-performance.md)

## Test Suites

### 1. Go, Plugin & Cgroup v2 Tests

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

### 3. Web Frontend & Headless Chromium Suite

```sh
# Fast unit, URL-codec & dev-server checks:
pnpm --dir web run test:dev

# Targeted Chromium E2E test:
TEST_FILTER='traffic chart' pnpm --dir web test

# Full multi-worker Chromium E2E + NSS TLS trust suite:
make -C web test
```

### 4. Full-System NixOS KVM Integration Tests

```sh
git add -N .
nix flake check
```

Exercises end-to-end NixOS module startup, Netkit/TCX routing on LTS and latest kernels, MITM/Surge runtime execution, and daemon reload handoffs inside isolated QEMU/KVM virtual machines.

## Offline Protocol & Queueing Benchmarks

Run reproducible in-memory throughput and latency benchmarks across all 17 built-in profiles (`relay`, `socks5`, `ss`, `ss2022`, `vmess`, `vless`, `vless-vision`, `trojan`, `anytls`, `hysteria2`, `tuic`, `juicity`, `mitm`, etc.) without root privileges:

```sh
./kaguya benchmark --duration 2s --parallel 4
./kaguya benchmark hysteria2 --duration 5s
```

For multiplex lane latency-under-load experiments (`smux` interactive UDP vs bulk TCP flows), run `scripts/tests/queueing/run.sh` (and `scripts/tests/queueing/matrix.sh`).
