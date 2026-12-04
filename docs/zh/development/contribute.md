# 参与贡献指南

[English](../../en/development/contribute.md) | [简体中文](./contribute.md)

## 开发环境搭建

1. 克隆仓库并拉取全部子模块（每个新建 Git worktree 均需执行）：

   ```sh
   git submodule update --init --recursive
   ```

2. 进入开发环境（执行 `direnv allow` 或 `nix-shell`），安装前端工作区依赖与 Husky 钩子：

   ```sh
   pnpm install
   ```

   若不使用 Nix，请准备 Go 1.27.2+、Clang/LLVM 15+（含 `clang` 与 `llvm-strip`）、Node.js 26.13+ 以及 Corepack `pnpm`。

## 代码与架构准则

- **坚持 eBPF 优先**：直连无关流量必须留在内核态，仅显式命中代理、DNS、`dnat`、`bump` 或 MITM 的流量可进入用户态。
- **不做冗余兼容垫片**：直接修改调用方与测试；跨视图（`status`、`--recent`、Web 面板）复用已有 Prometheus 指标与统计源，不新增重复计数器。
- **依赖与 Nix 哈希同步**：一等 Go 代码统一留在根 `go.mod` 中；修改 `go.mod`、`go.sum` 或 `pnpm-lock.yaml` 后执行 `./nix/update-hashes.sh` 并一并提交 `nix/package.nix`（`.husky/pre-commit` 会自动检查）。
- **语法文件变更**：修改 `pkg/config_parser/grammar/kaguya_config.g4` 后需执行 `make config-parser` 重新生成解析器，并通过 `make config-parser-check` 校验。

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
pnpm run check-broken-link
pnpm run markdown-lint
pnpm run test-doc-tools
```

提交前请同时遵循 [提交信息规范](./commit-msg-guide.md)。
