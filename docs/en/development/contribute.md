# Contributing Guide

[English](./contribute.md) | [简体中文](../../zh/development/contribute.md)

## Development Environment

1. For a standalone Go smoke test in a fresh worktree, run `make test-local`. For builds and Go packages with third-party dependencies, prepare submodules and a writable module cache with network access. Repeat after dependency changes.

   ```sh
   git submodule update --init --recursive
   GOWORK=off go mod download
   ```

2. Enter the reproducible environment (`direnv allow` or `nix-shell`), then install workspace JS tooling and Git hooks:

   ```sh
   pnpm install --frozen-lockfile
   ```

   Without Nix, install Go 1.27.2+, Clang/LLVM 15+ (`clang`, `llvm-strip`), Node.js 26.13+, and Corepack `pnpm`.

## Code & Architecture Rules

- **Keep fast paths in eBPF**: Only explicitly matched proxy, DNS, `dnat`, `bump`, or MITM flows may enter userspace.
- **No legacy shims on unreleased interfaces**: Update callers and tests directly; reuse existing Prometheus metrics and stats across views without adding duplicate counters.
- **Dependency hygiene**: Keep first-party Go code in root `go.mod`. After changing `go.mod`, `go.sum`, or `pnpm-lock.yaml`, run `./nix/update-hashes.sh` and stage `nix/package.nix` (enforced automatically by `.husky/pre-commit`).
- **Grammar updates**: After editing `pkg/config_parser/grammar/kaguya_config.g4`, regenerate with `make config-parser` and verify with `make config-parser-check`.

## Rootless tests

Run pure Go tests directly in the development sandbox. `make test-local` reads the prepared module cache offline and writes compiled packages to `build/.cache/go-build`. Select packages and pass Go test flags as needed.

```sh
make test-local PKGS=./pkg/trie
make test-local PKGS=./pkg/trie CGO_ENABLED=1 TEST_ARGS=-race
```

With workspace JS dependencies installed, run `node --run test:unit` or `node --run typecheck` from `web/`. Both work with a read-only pnpm store.

For self-contained Go tests that open sockets or use network namespaces or eBPF, use a same-architecture Firecracker guest. On Linux x86-64 or ARM64, the host user needs access to `/dev/kvm` and unprivileged user namespaces for Bubblewrap. Prepare once per worktree with Nix. Image creation uses Python 3.11+, GNU cpio and, for kernel tests, Clang with a BPF target.

```sh
make test-vm-prepare
make test-vm PKG=./api/client RUN='^TestSettingsRequests$'
make test-vm RUN='^TestBridgeObserverVLANUpper$'
```

By default the guest runs `TestRouteConnectivitySnapshot` in `./control/kern/tests`; the build reuses little-endian BPF objects. Other packages compile with CGO disabled and the `no_webui,surge_nodejs` tags. The guest has loopback, bpffs, tracefs and cgroup v2. Embed any files the test needs at runtime.

### Running the guest from Codex

After `make test-vm-prepare`, inspect the rule generated for the immutable runner. To enable it, install the reviewed rule and restart Codex.

```sh
runner=$(readlink -f build/test-microvm-runner)
cat "$runner/share/kaguya-test-microvm/kaguya-test-microvm.rules"
install -Dm644 "$runner/share/kaguya-test-microvm/kaguya-test-microvm.rules" .codex/rules/kaguya-microvm.rules
```

Run `make test-vm-image PKG=./api/client RUN='^TestSettingsRequests$'` in the ordinary sandbox. It writes `build/vm-images/<sha256>.cpio` and prints the digest. In a **separate command**, invoke the **literal** `/nix/store/…/bin/kaguya-test-microvm` path from the rule with `run <sha256>`. The runner checks the image digest before booting it with KVM. The rule covers this store executable and subcommand. Prepare and review the new rule after moving the worktree or changing the runner.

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
node --run check-broken-link
node --run markdown-lint
node --run test-doc-tools
```

Also review [Commit Message Conventions](./commit-msg-guide.md) before opening a pull request.
