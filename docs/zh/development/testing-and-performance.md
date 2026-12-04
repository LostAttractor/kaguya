# 测试体系与性能基准评估

[English](../../en/development/testing-and-performance.md) | [简体中文](./testing-and-performance.md)

## 分层测试套件

### 1. Go 单元、全插件与 Cgroup v2 委托测试

日常开发可从[无特权测试](./contribute.md#无特权测试)开始。纯 Go 包直接在普通沙箱内测试，socket、网络命名空间或 eBPF 测试可放在本地 Firecracker 虚拟机内运行。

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

CI 在 Ubuntu 24.04 上分别用 Clang 15–23 构建 BPF 测试。每个版本构建成功后即可在 Ubuntu 26.04 上运行对应的特权内核测试。参考匹配器审计在宿主机编译对象与加载器，再在 Linux 6.18 Firecracker 虚拟机内加载。`ebpf-audit-reference` 产物包含客机诊断信息。

Clang 矩阵编译大小端 BPF 对象。Go 矩阵中，使用示例插件的 QuickJS 任务检查两种字节序的栈深和映射布局。其他 Go 任务及发布、musl、容器构建只生成各自目标用到的小端对象。

### 3. Web 前端单元与无头 Chromium 端到端测试

```sh
# 快速运行前端状态、URL 编解码与开发服务器单测：
pnpm --dir web run test:dev

# 按名称过滤运行单条 Chromium 浏览器用例：
TEST_FILTER='traffic chart' pnpm --dir web test

# 运行完整多进程 Chromium 端到端测试与真实 NSS 证书信任测试：
make -C web test
```

### Kernel Test

在可访问 KVM 的 x86-64 Linux Nix 构建环境中，可按名称单独选择检查，也可一次运行四项。

```sh
nix build -L --no-link --keep-going .#checks.x86_64-linux.{kernel-control-lts,kernel-control-latest,kernel-proxy,nixos}
```

| 检查 | 设施与覆盖范围 |
| --- | --- |
| `kernel-control-lts`、`kernel-control-latest` | Firecracker 分别运行 Linux 6.18 LTS 与 flake 锁定的最新内核。每项检查并行启动两台客机，分别运行控制面和守护进程测试组。 |
| `nixos` | 单台 NixOS QEMU/KVM 客机验证模块启动、systemd 重载、Surge Node.js 运行时及未加载 `br_netfilter` 时的网桥端口路由。 |
| `kernel-proxy` | 三台 NixOS QEMU/KVM 客机作为客户端、网关和 sing-box 对端，覆盖 IPv4/IPv6 的 TCP/UDP、DNS 和重载。 |

PR 的 Kernel Test 逐个判断变更路径，运行各路径所需检查的并集。

- `control`、`internal/daemon`、`component/clientset`、`internal/apiserver` 四个包的 Go 测试文件选择两项 control 检查，其他包的 Go 测试文件无需内核检查。
- NixOS 模块或 systemd 单元的变更选择两项 NixOS 检查。单机集成测试覆盖的网桥元数据代码选择单机检查和两项 control 检查。仅改某项检查专属的测试设施时，运行使用该设施的检查。
- Web 源码与测试、双语文档、文档素材、Markdown 和测试状态汇总工作流均不增加内核检查。共享打包输入或未单独归类的运行时变更选择全部四项。触发该工作流的 `main` 推送及手动运行也执行四项。

只改 `.github/workflows/test-status.yml` 时跳过 Kernel Test 和 Musl Static Test。PR 仅改 `web/tests/**/*.ts` 时运行 Web 检查，跳过预览二进制、musl 构建和 Docker 镜像。跨架构二进制冒烟测试在 runner 无法原生执行目标架构时使用 QEMU 用户态模拟。

MIPS64 软浮点 musl 任务按 runner 架构、工具版本和构建输入缓存交叉编译器与 sysroot。缓存命中后，仍会运行静态二进制、QuickJS 和浮点 ABI 检查。

## 离线协议吞吐基准与排队实验

无需 root 权限即可运行内置的 17 项内存回环性能基准（涵盖 `relay`、`socks5`、`ss`、`ss2022`、`vmess`、`vless`、`vless-vision`、`trojan`、`anytls`、`hysteria2`、`tuic`、`juicity`、`mitm` 等）：

```sh
./kaguya benchmark --duration 2s --parallel 4
./kaguya benchmark hysteria2 --duration 5s
```

如需评估多路复用（`smux`）在高负载大流量下的交互式 UDP 排队时延，可执行 `scripts/tests/queueing/run.sh`（及矩阵脚本 `scripts/tests/queueing/matrix.sh`）。
