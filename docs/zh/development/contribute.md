# 参与贡献指南

[English](../../en/development/contribute.md) | [简体中文](./contribute.md)

## 开发环境搭建

1. 在新的 worktree 中可直接用 `make test-local` 运行独立的 Go 冒烟测试。构建项目或测试依赖第三方模块的 Go 包时，先在可联网且模块缓存可写的环境中准备依赖，依赖变更后再次执行。

   ```sh
   git submodule update --init --recursive
   GOWORK=off go mod download
   ```

2. 进入开发环境（执行 `direnv allow` 或 `nix-shell`），安装前端工作区依赖与 Husky 钩子：

   ```sh
   pnpm install --frozen-lockfile
   ```

   若不使用 Nix，请准备 Go 1.27.2+、Clang/LLVM 15+（含 `clang` 与 `llvm-strip`）、Node.js 26.13+ 以及 Corepack `pnpm`。

## 代码与架构准则

- **坚持 eBPF 优先**：直连无关流量必须留在内核态，仅显式命中代理、DNS、`dnat`、`bump` 或 MITM 的流量可进入用户态。
- **不做冗余兼容垫片**：直接修改调用方与测试；跨视图（`status`、`--recent`、Web 面板）复用已有 Prometheus 指标与统计源，不新增重复计数器。
- **依赖与 Nix 哈希同步**：一等 Go 代码统一留在根 `go.mod` 中；修改 `go.mod`、`go.sum` 或 `pnpm-lock.yaml` 后执行 `./nix/update-hashes.sh` 并一并提交 `nix/package.nix`（`.husky/pre-commit` 会自动检查）。
- **语法文件变更**：修改 `pkg/config_parser/grammar/kaguya_config.g4` 后需执行 `make config-parser` 重新生成解析器，并通过 `make config-parser-check` 校验。

## 无特权测试

纯 Go 测试直接在开发沙箱中运行。`make test-local` 离线读取已准备的模块缓存，把编译缓存写入 `build/.cache/go-build`。可以按需选择包并传入 Go 测试参数。

```sh
make test-local PKGS=./pkg/trie
make test-local PKGS=./pkg/trie CGO_ENABLED=1 TEST_ARGS=-race
```

工作区 JS 依赖安装完成后，在 `web/` 中运行 `node --run test:unit` 或 `node --run typecheck`。两者都可使用只读的 pnpm store。

需要建立 socket、创建网络命名空间或运行 eBPF 的独立 Go 测试，可以放在与宿主机同架构的 Firecracker 虚拟机中。Linux x86-64 或 ARM64 宿主用户需要能读写 `/dev/kvm`，并能为 Bubblewrap 创建非特权用户命名空间。每个 worktree 用 Nix 准备一次。生成镜像需要 Python 3.11+ 和 GNU cpio，内核测试另需支持 BPF 目标的 Clang。

```sh
make test-vm-prepare
make test-vm PKG=./api/client RUN='^TestSettingsRequests$'
make test-vm RUN='^TestBridgeObserverVLANUpper$'
```

虚拟机默认运行 `./control/kern/tests` 中的 `TestRouteConnectivitySnapshot`，构建会复用小端 BPF 对象。其他包会关闭 CGO 并使用 `no_webui,surge_nodejs` 标签编译。虚拟机内可用回环网络、bpffs、tracefs 和 cgroup v2，测试所需的运行时文件须嵌入测试程序。

### 在 Codex 中运行虚拟机

执行 `make test-vm-prepare` 后，检查为只读 Nix store 启动器生成的规则。如需启用，安装已检查的规则并重启 Codex。

```sh
runner=$(readlink -f build/test-microvm-runner)
cat "$runner/share/kaguya-test-microvm/kaguya-test-microvm.rules"
install -Dm644 "$runner/share/kaguya-test-microvm/kaguya-test-microvm.rules" .codex/rules/kaguya-microvm.rules
```

在普通沙箱中运行 `make test-vm-image PKG=./api/client RUN='^TestSettingsRequests$'`，它将镜像写入 `build/vm-images/<sha256>.cpio` 并输出摘要。然后**单独执行一条命令**，从规则中复制**完整的字面路径** `/nix/store/…/bin/kaguya-test-microvm`，传入 `run <sha256>`。启动器校验摘要后用 KVM 引导镜像。规则的范围仅为该 store 路径及子命令。移动 worktree 或修改启动器后，需重新准备并检查新规则。

## 提交前验证清单

按改动涉及的模块运行对应检查：

```sh
# 1. 构建守护进程与独立客户端：
make
make client

# 2. eBPF C 代码规范与内核测试编译（改动 control/kern 或 kern 时）：
make ebpf-lint
make ebpf-test-build

# 3. Go 单元测试、包依赖边界与客户端隔离检查：
make test
make client-test

# 4. 前端类型同步、严格 TypeScript 检查与 Chromium 端到端测试（改动 web/ 或 docs/api/ 时）：
make -C web test

# 5. 文档断链与 Markdown 规范检查（改动 *.md 文档时）：
node --run check-broken-link
node --run markdown-lint
node --run test-doc-tools
```

提交前请同时遵循 [提交信息规范](./commit-msg-guide.md)。
