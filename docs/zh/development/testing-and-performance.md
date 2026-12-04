# 测试体系与性能基准评估

[English](../../en/development/testing-and-performance.md) | [简体中文](./testing-and-performance.md)

## 分层测试套件

### 1. Go 单元、全插件与 Cgroup v2 委托测试

```sh
# 默认测试与包依赖边界检查：
make test

# 启用全部官方内置插件（dns-cache、dns-router、surge）运行测试：
cp plugins.cfg.example plugins.cfg # 取消注释 dns-cache 与 dns-router
make test PLUGINS_CONFIG=plugins.cfg

# 在 cgroup v2 内存委托服务单元中完整运行 Surge jq 与进程池测试：
systemd-run --user --wait --pipe --collect   --property=Delegate=memory --property=DelegateSubgroup=daemon   --working-directory="$PWD" --   env PATH="$PATH" HOME="$HOME" GOWORK=off   go test -race ./plugins/surge/...

# 测试无 CGO 的 Node.js Surge 后端：
make test SURGE_RUNTIME=nodejs
```

### 2. eBPF 内核态测试与静态栈深审计

```sh
# 编译并运行基于 BPF_PROG_TEST_RUN 的内核态包处理测试（需 root）：
make ebpf-test-build
sudo make ebpf-test

# 执行 eBPF 严格对齐校验器审计、PARAM 结构体 ABI 校验与 512 字节最大调用栈深分析：
sudo make ebpf-audit
```

### 3. Web 前端单元与无头 Chromium 端到端测试

```sh
# 快速运行前端状态、URL 编解码与开发服务器单测：
pnpm --dir web run test:dev

# 按名称过滤运行单条 Chromium 浏览器用例：
TEST_FILTER='traffic chart' pnpm --dir web test

# 运行完整多进程 Chromium 端到端测试与真实 NSS 证书信任测试：
make -C web test
```

### 4. NixOS KVM 全系统集成测试

```sh
git add -N .
nix flake check
```

在隔离的 QEMU/KVM 虚拟机中验证 LTS 与最新主线内核下的 Netkit/TCX 转发、NixOS 模块配置、MITM/Surge 执行与进程热重载全流程。

## 离线协议吞吐基准与排队实验

无需 root 权限即可运行内置的 17 项内存回环性能基准（涵盖 `relay`、`socks5`、`ss`、`ss2022`、`vmess`、`vless`、`vless-vision`、`trojan`、`anytls`、`hysteria2`、`tuic`、`juicity`、`mitm` 等）：

```sh
./kaguya benchmark --duration 2s --parallel 4
./kaguya benchmark hysteria2 --duration 5s
```

如需评估多路复用（`smux`）在高负载大流量下的交互式 UDP 排队时延，可执行 `scripts/tests/queueing/run.sh`（及矩阵脚本 `scripts/tests/queueing/matrix.sh`）。
