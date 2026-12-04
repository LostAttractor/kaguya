# AGENTS.md

## Setup

- For the standalone Go smoke tests, start with `make test-local` in a fresh worktree.
- When a package needs third-party modules, run `git submodule update --init --recursive` and `GOWORK=off go mod download` during setup with network access and a writable module cache. Repeat after dependency changes.
- For socket and kernel tests, prepare the Firecracker runner and base image in this worktree with `make test-vm-prepare` (Nix). Launching requires KVM.
- Use `direnv allow` or `nix-shell` (without Nix: Go 1.27.2+, Clang/LLVM with BPF backend, Node.js 26.13+, Corepack + `corepack enable pnpm`).
- For frontend or documentation work, prepare JS dependencies once with `pnpm install --frozen-lockfile`.

## Workflow

- Run affected pure Go tests in the ordinary sandbox with `make test-local PKGS=./path/to/package`. The `test-local`, `test-vm-image` and `test-vm` targets read the prepared module cache offline and write compiled Go packages to `build/.cache/go-build`. For a direct Go command from the repository root, set `GOCACHE="$PWD/build/.cache/go-build"` if the default cache is read-only.
- From `web/` with dependencies installed, run `node --run test:unit` or `node --run typecheck` in the ordinary sandbox. These scripts use local dependencies without writing to the pnpm store.
- For Markdown edits, run `node --run markdown-lint` and `node --run check-broken-link` from the repository root after JS setup.
- From a host shell, run `make test-vm PKG=./api/client RUN=TestSettingsRequests` or `make test-vm RUN=TestBridgeObserverVLANUpper` to build and launch a guest in one step.
- In Codex, run self-contained socket, netns or eBPF tests with `make test-vm-image` and the same `PKG` and `RUN` in the ordinary sandbox. As a separate command, invoke the literal store executable from the reviewed `.codex/rules/kaguya-microvm.rules` with `run <printed-sha256>`. See [Codex guest setup](docs/en/development/contribute.md#running-the-guest-from-codex).
- GitHub Actions runs the Go/runtime matrix, full Web checks and privileged BPF unit tests on Ubuntu runners. Firecracker runs the Linux 6.18 verifier audit and cross-kernel control suites. For NixOS module or systemd unit changes, run the single-machine `nixos` check and three-machine `kernel-proxy` check. Shared package changes select all four kernel checks. Release workflows publish binaries to GitHub Releases and container images to GHCR. Report which checks ran. See [CI coverage](docs/en/development/testing-and-performance.md#kernel-test).
- Change unreleased features directly; skip compatibility shims and migration code/docs.
- Reuse existing Prometheus metrics and stats across views (`status`, `--recent`, etc.); avoid duplicate counters.
- Keep first-party Go code in root `go.mod` and update all `plugins/` on plugin API changes (external plugins use `plugins.cfg` / `go.work`).
- Use minimal self-written test fixtures; do not add third-party scripts, modules, or blobs without permission.
- After editing `go.mod`, `go.sum`, or `pnpm-lock.yaml`, run `nix/update-hashes.sh` and commit `nix/package.nix` (handled by `.husky/pre-commit`).

## Design Goal

Keep work in eBPF; send only explicitly matched proxy, DNS, or MITM traffic to userspace.
