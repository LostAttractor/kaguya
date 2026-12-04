# 从源码构建

[English](../../en/user-guide/build-by-yourself.md) | [简体中文](./build-by-yourself.md)

## 环境准备

1. 初始化全部 Git 子模块（BPF 头文件与定制 Go 依赖）：

   ```sh
   git submodule update --init --recursive
   ```

2. 编译工具链（可通过 `nix-shell` 或 `direnv allow` 一键获取）：
   - **Go 1.27.2+**
   - **Clang / LLVM 15+**（`clang` 与 `llvm-strip`，支持 BPF 后端；MIPS64 下启用 QuickJS CGO 需 Clang 23+）
   - 目标架构 C 编译器（`CC`，当 `SURGE_RUNTIME=quickjs` 时需要）
   - **Node.js 26.13+** 与 Corepack `pnpm`（运行 `corepack enable pnpm`，当 `WEBUI=y` 时需要）
   - **Java (JRE)**（仅在修改 `pkg/config_parser/grammar/kaguya_config.g4` 后运行 `make config-parser` 重新生成解析器时需要）。

## 常用构建命令

```sh
# 默认完整构建 ./kaguya（eBPF + 内嵌 Web 面板 + QuickJS Surge 运行时）：
make

# 构建纯 Go 独立客户端 ./kaguya-client（CGO_ENABLED=0，无需 eBPF 或 Node 环境）：
make client

# 不内嵌 Web 面板构建（跳过 Node.js / pnpm）：
make WEBUI=n

# 使用外部 Node.js 作为 Surge 运行时（CGO_ENABLED=0，运行机器需安装 Node.js 22.13+）：
make SURGE_RUNTIME=nodejs
```

## `Makefile` 变量说明

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `OUTPUT` | `kaguya` | 守护进程输出文件名 |
| `CLIENT_OUTPUT` | `kaguya-client` | 独立 API 客户端输出文件名 |
| `SURGE_RUNTIME` | `quickjs` | `quickjs`（CGO 内嵌）或 `nodejs`（`CGO_ENABLED=0`） |
| `WEBUI` | `y` | `y` 编译并嵌入 `web/` 产物；`n` 添加 `no_webui` 构建标签 |
| `STATIC` | `n` | `y` 生成完全静态链接二进制（为 musl 下 QuickJS 自动设置 2 MiB 线程栈） |
| `PLUGINS_CONFIG` | `plugins.cfg` | 编译期插件清单路径（不存在时回退至 `plugins.cfg.example`） |
| `CLANG` / `STRIP` | `clang` / `llvm-strip` | 宿主机 eBPF 编译器与 strip 工具 |
| `TARGET` | `bpfel,bpfeb` | BPF 字节序目标 |
| `MAX_MATCH_SET_LEN` | `1024` | 路由规则集位图容量（`[32, 65536]` 内 32 的倍数） |
| `MAX_DST_MAPPING_NUM` | `262144` | TCP 目标映射 BPF LRU 表大小 |
| `MAX_DST_MAPPING_NUM_UDP` | `131072` | UDP 目标映射 BPF 表大小 |
| `MAX_UDP_ROUTING_CACHE_NUM` | `65536` | UDP 路由缓存 BPF 表大小 |
| `MAX_DOMAIN_ROUTING_NUM` | `65536` | 内核域名—IP 路由 BPF 表大小 |

## Musl 静态链接与交叉编译

可使用仓库提供的 `musl.nix`（`nix-shell musl.nix --run make`），或调用固定校验和的 `musl-cross` 脚本交叉编译：

```sh
cc=$(GOARCH=arm64 scripts/setup-musl.sh /tmp/kaguya-musl)
GOARCH=arm64 CC="$cc" STATIC=y make OUTPUT=kaguya-linux-arm64
scripts/check-static.sh kaguya-linux-arm64
```

完整支持的架构矩阵（`amd64` v1–v3、`arm64`、`armv5`–`v7`、`386`、`riscv64`、`loong64`、`mipsle`、`mips64le`、`ppc64le`）见 [`install/release-targets.json`](../../../install/release-targets.json)。

CI 使用 QEMU 用户态模拟运行异架构二进制冒烟测试，同架构的 Firecracker 与 NixOS 集成覆盖见[内核测试矩阵](../development/testing-and-performance.md#kernel-test)。

## 编译可选与外部 Go 插件 {#external-plugins}

官方一等插件（`surge`、`dns-router`、`dns-cache`）位于根模块的 [`plugins/`](../../../plugins) 目录下。如需启用可选插件或编译第三方外部 Go 插件：

1. 将 [`plugins.cfg.example`](../../../plugins.cfg.example) 复制为本地 `plugins.cfg`（已被 Git 忽略）：

   ```text
   surge:github.com/LostAttractor/kaguya/plugins/surge
   dns-cache:github.com/LostAttractor/kaguya/plugins/dns-cache
   dns-router:github.com/LostAttractor/kaguya/plugins/dns-router
   myplugin:example.com/kaguya-mitm-myplugin
   ```

2. 若外部插件位于本地未发布目录，在仓库根目录建立 `go.work` 工作区：

   ```sh
   go work init . ../kaguya-mitm-myplugin
   go work edit -replace=github.com/LostAttractor/kaguya@v0.0.0=.
   ```

3. 执行 `make`（`make plugins` 会通过 `cmd/kaguya-plugin-gen` 自动生成编译期注册表）。

在 NixOS 下，可通过 [`nix/package.nix`](../../../nix/package.nix) 的 `package.override` 传入 `plugins` 与 `pluginModules`。插件开发接口详见 [`component/plugin/README.md`](../../../component/plugin/README.md)。
