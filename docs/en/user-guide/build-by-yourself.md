# Build from Source

[English](./build-by-yourself.md) | [简体中文](../../zh/user-guide/build-by-yourself.md)

## Prerequisites

1. Initialize Git submodules (BPF headers and Go forks):

   ```sh
   git submodule update --init --recursive
   ```

2. Toolchain requirements (automatically provided by `nix-shell` or `direnv allow`):
   - **Go 1.27.2+**
   - **Clang / LLVM 15+** (`clang` and `llvm-strip`) with BPF target support (Clang 23+ when compiling QuickJS CGO for MIPS64)
   - Target C compiler (`CC`, required when `SURGE_RUNTIME=quickjs`)
   - **Node.js 26.13+** and Corepack `pnpm` (`corepack enable pnpm`, required when `WEBUI=y`)
   - **Java (JRE)** only when regenerating the ANTLR parser after editing `pkg/config_parser/grammar/kaguya_config.g4` (`make config-parser`).

## Standard Builds

```sh
# Build ./kaguya (eBPF + embedded Web UI + QuickJS Surge runtime):
make

# Build standalone API CLI ./kaguya-client (CGO_ENABLED=0, no eBPF or Node needed):
make client

# Build without embedded Web UI (skips Node.js / pnpm):
make WEBUI=n

# Build with external Node.js Surge runtime (CGO_ENABLED=0; needs node 22.13+ on host):
make SURGE_RUNTIME=nodejs
```

## Key `Makefile` Variables

| Variable | Default | Description |
| --- | --- | --- |
| `OUTPUT` | `kaguya` | Daemon output binary path |
| `CLIENT_OUTPUT` | `kaguya-client` | Standalone client output binary path |
| `SURGE_RUNTIME` | `quickjs` | `quickjs` (embedded via CGO) or `nodejs` (`CGO_ENABLED=0`) |
| `WEBUI` | `y` | `y` embeds `web/` bundle; `n` builds with `-tags=no_webui` |
| `STATIC` | `n` | `y` links a fully static binary (`-static`, 2 MiB thread stack for musl QuickJS) |
| `PLUGINS_CONFIG` | `plugins.cfg` | Compiled plugin manifest (falls back to `plugins.cfg.example`) |
| `CLANG` / `STRIP` | `clang` / `llvm-strip` | Host eBPF compiler and strip binary |
| `TARGET` | `bpfel,bpfeb` | BPF endian targets |
| `MAX_MATCH_SET_LEN` | `1024` | Max routing match-set capacity (multiple of 32 in `[32, 65536]`) |
| `MAX_DST_MAPPING_NUM` | `262144` | TCP destination mapping BPF LRU size |
| `MAX_DST_MAPPING_NUM_UDP` | `131072` | UDP destination mapping BPF map size |
| `MAX_UDP_ROUTING_CACHE_NUM` | `65536` | UDP routing cache BPF map size |
| `MAX_DOMAIN_ROUTING_NUM` | `65536` | Kernel domain-IP routing BPF map size |

## Static Musl & Cross-Compilation

Use `musl.nix` (`nix-shell musl.nix --run make`) or the pinned `musl-cross` helper script:

```sh
cc=$(GOARCH=arm64 scripts/setup-musl.sh /tmp/kaguya-musl)
GOARCH=arm64 CC="$cc" STATIC=y make OUTPUT=kaguya-linux-arm64
scripts/check-static.sh kaguya-linux-arm64
```

See [`install/release-targets.json`](../../../install/release-targets.json) for all supported architecture/microarchitecture targets (`amd64` v1–v3, `arm64`, `armv5`–`v7`, `386`, `riscv64`, `loong64`, `mipsle`, `mips64le`, `ppc64le`).

CI runs foreign-architecture smoke tests under QEMU user mode. The [kernel test matrix](../development/testing-and-performance.md#kernel-test) covers native-architecture Firecracker and NixOS integration tests.

## External Plugins {#external-plugins}

First-party plugins (`surge`, `dns-router`, `dns-cache`) live under [`plugins/`](../../../plugins) in the root Go module. To compile optional first-party plugins or external Go plugins into `kaguya`:

1. Copy [`plugins.cfg.example`](../../../plugins.cfg.example) to `plugins.cfg` (gitignored):

   ```text
   surge:github.com/LostAttractor/kaguya/plugins/surge
   dns-cache:github.com/LostAttractor/kaguya/plugins/dns-cache
   dns-router:github.com/LostAttractor/kaguya/plugins/dns-router
   myplugin:example.com/kaguya-mitm-myplugin
   ```

2. For unpublished local modules, create a `go.work` workspace at the repository root:

   ```sh
   go work init . ../kaguya-mitm-myplugin
   go work edit -replace=github.com/LostAttractor/kaguya@v0.0.0=.
   ```

3. Run `make` (`make plugins` invokes `cmd/kaguya-plugin-gen` to register selected plugins before compiling).

On NixOS, pass `plugins` (text of `plugins.cfg`) and `pluginModules` (list of module source paths) via `package.override` in [`nix/package.nix`](../../../nix/package.nix). For plugin authoring APIs, see [`component/plugin/README.md`](../../../component/plugin/README.md).
