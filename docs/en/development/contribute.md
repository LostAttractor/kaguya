# Contributing Guide

[English](./contribute.md) | [简体中文](../../zh/development/contribute.md)

## Development Environment

1. Clone with submodules (or run in every Git worktree):

   ```sh
   git submodule update --init --recursive
   ```

2. Enter the reproducible environment (`direnv allow` or `nix-shell`), then install workspace JS tooling and Git hooks:

   ```sh
   pnpm install
   ```

   Without Nix, install Go 1.27.2+, Clang/LLVM 15+ (`clang`, `llvm-strip`), Node.js 26.13+, and Corepack `pnpm`.

## Code & Architecture Rules

- **Keep fast paths in eBPF**: Only explicitly matched proxy, DNS, `dnat`, `bump`, or MITM flows may enter userspace.
- **No legacy shims on unreleased interfaces**: Update callers and tests directly; reuse existing Prometheus metrics and stats across views without adding duplicate counters.
- **Dependency hygiene**: Keep first-party Go code in root `go.mod`. After changing `go.mod`, `go.sum`, or `pnpm-lock.yaml`, run `./nix/update-hashes.sh` and stage `nix/package.nix` (enforced automatically by `.husky/pre-commit`).
- **Grammar updates**: After editing `pkg/config_parser/grammar/kaguya_config.g4`, regenerate with `make config-parser` and verify with `make config-parser-check`.

## Pre-Submission Verification Checklist

Run the checks matching the subsystems you touched:

```sh
# 1. Build daemon & standalone client:
make
make client

# 2. eBPF C style & kernel test compilation (when touching control/kern or kern):
make ebpf-lint
make ebpf-test-build

# 3. Go unit tests, package boundaries & standalone client isolation:
make test
make client-test

# 4. Web type generation, strict TypeScript & Chromium checks (when touching web/ or docs/api/):
make -C web test

# 5. Documentation link & Markdown lint checks (when touching *.md):
pnpm run check-broken-link
pnpm run markdown-lint
pnpm run test-doc-tools
```

Also review [Commit Message Conventions](./commit-msg-guide.md) before opening a pull request.
