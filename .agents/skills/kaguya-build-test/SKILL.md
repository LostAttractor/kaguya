---
name: kaguya-build-test
description: Build and test kaguya (Go, eBPF, plugins, Surge runtimes, Web, Nix, config parser).
---

# kaguya Build and Test

## Build & eBPF

- `make` builds `./kaguya` (Go, eBPF, Web); see `Makefile` for targets/vars. `make ebpf` initializes missing submodules.
- After eBPF C changes, run `make ebpf-lint` and select the affected Firecracker guest test with `RUN=TestName`. The default runs a connectivity smoke test. `make ebpf-test-build` compiles the full kernel test binary. CI runs the kernel and compiler matrices.

## Go, Plugins & Runtimes

- Use `make test-local PKGS=./path` for short offline tests, adding `CGO_ENABLED=1 TEST_ARGS=-race` for relevant concurrency or lifecycle changes. Prepare Firecracker once with `make test-vm-prepare`. For self-contained socket or kernel tests in Codex, run `make test-vm-image PKG=./path RUN=TestName` in the ordinary sandbox, then invoke the approved absolute store launcher with `run <printed-sha256>` as a separate command. In a host shell, `make test-vm` builds and launches the same image. See [rootless tests](../../../docs/en/development/contribute.md#rootless-tests).
- Temporary plugin coverage: copy `plugins.cfg.example` (enable optional first-party plugins) and run `make test PLUGINS_CONFIG=/path/to/plugins.cfg`.
- Node backend without CGO: `make test SURGE_RUNTIME=nodejs` (combine with `PLUGINS_CONFIG` if needed).
- Run `make check-boundaries` on dependency/plugin boundary changes (included in `make test`) and `make client-test` on API/client changes.

## Web

- From `web/` with dependencies installed, run `node --run test:unit` for Web logic or `node --run typecheck` for TypeScript changes. Both work in the ordinary sandbox with a read-only pnpm store.
- During iteration, filter affected [Browser checks](../../../web/README.md#browser-checks) (e.g. `TEST_FILTER='traffic chart' pnpm --dir web test`); skip for unrelated changes.
- Run full `make -C web test` (unset `TEST_FILTER`) once when finishing cross-cutting or uncertain changes.

## Nix & Config Parser

- For Makefile invalidation and local test harness changes, run `python3 -B scripts/tests/test_incremental_build.py`, `python3 -B scripts/tests/test_vm.py`, `python3 -B scripts/tests/test_microvm.py` and the affected real target. Changes to Nix packaging, service behavior or cross-machine routing also need the relevant NixOS checks. CI runs the KVM matrix.
- After changing `pkg/config_parser/grammar/kaguya_config.g4`: run `make config-parser` and commit generated files (`make config-parser-check` verifies consistency).
