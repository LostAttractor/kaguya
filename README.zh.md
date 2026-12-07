# Kaguya

[![Build](https://github.com/LostAttractor/kaguya/actions/workflows/build.yml/badge.svg)](https://github.com/LostAttractor/kaguya/actions/workflows/build.yml)
[![Test](https://github.com/LostAttractor/kaguya/actions/workflows/test-status.yml/badge.svg)](https://github.com/LostAttractor/kaguya/actions/workflows/test-status.yml)
[![License: AGPL-3.0-only](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](./LICENSE)
[![Linux 6.13+](https://img.shields.io/badge/Linux-6.13%2B-2563eb.svg)](./docs/zh/how-it-works.md)
[![NixOS Flake](https://img.shields.io/badge/NixOS-Flake-5277C3.svg)](./docs/zh/user-guide/nixos.md)

[English](./README.md) | **简体中文**

基于 **Linux 6.13+ eBPF** 的透明网络代理引擎与可编程七层网关。

Kaguya 将普通直连流量保留在 Linux 内核态转发，仅把需要代理、分流 DNS 或七层处理的连接引入用户态——同时提供 CLI 与 Web 同级的可观测性、不使用 Fake-IP 的真实域名分流、可编程 HTTP/1.1–H3 MITM，以及零断流热重载能力。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/data-plane-dark.svg">
  <img alt="Kaguya 数据平面架构图" src="./docs/assets/data-plane.svg" width="100%">
</picture>

---

## 核心特性

### 可编程七层 MITM：原生 Go 插件 + Surge `.sgmodule`

Kaguya 在网关侧支持覆盖 **HTTP/1.1、HTTP/2 与 HTTP/3 (QUIC)** 的透明 MITM，且仅对显式准入的局域网设备与目标域名生效，其余流量直接绕行、不终止 TLS。

- **Surge `.sgmodule` 支持**：可直接加载 Surge 模块，支持 URL/Header 重写、Map Local、HTTP/DNS 脚本、定时任务，以及按局域网设备隔离的 `$persistentStore`（支持内嵌 **QuickJS** 或受 cgroup 限制的 **Node.js** 运行时）。
- **原生 Go 插件 SDK**：面向二进制协议或流式媒体改写（如 Protobuf/gRPC），[`component/plugin`](./component/plugin/README.md) 提供强类型请求/响应中间件接口与统一的内存预算管理。
- **内置与作者维护的树外插件**：
  - **仓库内置（`plugins/`）**：`surge`（Surge 模块运行时）、`dns-router`（DoH/DoT/DoQ/DoH3 加密分流 DNS）、`dns-cache`（感知出站路径的上游 DNS 缓存）。
  - **[`kaguya-mitm-youtube`](https://github.com/LostAttractor/kaguya-mitm-youtube)** —— 原生 Go 编写的 YouTube H2/H3 与 UMP 流式去广告插件。
  - **[`kaguya-mitm-bilijump`](https://github.com/LostAttractor/kaguya-mitm-bilijump)** —— 原生 Go 编写的哔哩哔哩恰饭片段识别与跳过插件。

![可编程七层 MITM 运行演示](https://kaguya-assets.lostattractor.net/demos/v2/demo-mitm-l7.webp)

### Moon ...And Pancake! —— CLI 与 Web 同级的可观测性

由 **Moon** ...And **Pancake**! 驱动，终端 CLI/TUI 与内嵌 Web 界面提供同级别的可观测能力与交互体验：

- **Web 控制台（`Pancake`）与交互式终端界面（`kaguya ui`）**：内置基于 Cloudflare Kumo 的 Web 控制台提供局域网设备到目标站点的实时拓扑、2D/3D 全球流量地图与多维排行；交互式终端 TUI（`kaguya ui`，默认打开轻量 Control/Overview 工作区，按需通过 `--view` 或快捷键切换至 Flows、L7、DNS、Stats 与 Topology）提供同级工作区——两者共享同一套过滤语法（快捷标签 `outbound:proxy -country:CN` 与完整路由表达式）。
- **按需 HTTPS / H2 / H3 七层抓包（`observe inspect`）**：运行中随时为指定域名开启请求/响应头与正文捕获，无需修改配置或重启服务；`Authorization`、`Cookie` 等敏感头默认脱敏，支持直接导出为 **HAR、CSV 或 JSONL**。
- **零落盘 Wireshark 实时解密（`observe keylog`）**：直接从内存流式拉取 TLS 1.2/1.3 会话密钥供本地 Wireshark 解密，不在路由器存储中留下密钥文件。
- **路由静态诊断（`kaguya explain`）**：在不发送目标流量、不改动缓存状态的前提下，针对运行中的配置模拟任意 URL、域名、IP 或设备 MAC 的匹配过程，直接给出命中的策略、DNAT、DNS 与 MITM 插件链路。

**Pancake Web 控制台**（实时拓扑、3D/2D 全球流量地图、L7 MITM 抓包与改写记录、路由静态诊断）：

[![Pancake Web 控制台运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web-preview.webp)](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web.webp)

**Moon 交互式终端界面（`kaguya ui --view flows`）**（实时连接流、交互过滤、HTTP/3 MITM 解密与插件耗时瀑布图、DNS 与多维统计）：

![Moon 交互式终端运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-moon-tui.webp)

### 高可用、故障转移与持续健康观测

出站节点组结合持续探测与实时会话状态，在链路抖动或节点失联时快速感知并平稳切换：

- **分协议族健康跟踪与实时会话观测**：按 `tcp4`、`tcp6`、`udp4`、`udp6` 四个维度独立维护可用性与延迟；自适应探测（`check_interval` 配合退避上限 `check_interval_max`）与传输层会话观测（`pkg/outbound/netproxy`）协同工作，能区分单条流的应用层错误与底层链路断连，在真实故障时立即触发重选与能力重探，而不误伤同会话下正常的兄弟流。
- **防抖滞回与规则级故障转移**：延迟策略（`min_moving_avg`、`min`、`min_avg10`）通过 `check_tolerance` 避免频繁抖动切换；`failover` 仅在更高优先级节点连续健康达到 `failure_recovery` 后才切回；为节点组或路由规则启用 `skip_while_noalive` 后，当组内无可用节点时会自动顺延命中下一条路由规则。
- **内核连通性表与精准降级回收**：出站可用状态直接同步至 eBPF `outbound_connectivity` 映射表。配置 `no_connectivity_behavior: direct` 时，内核会为临时直连降级流打上代际租约标记；节点组恢复后（配合 `route_change_behavior: close`），仅精准回收这批临时降级流，不干扰原本正常的直连连接。

**CLI 路由诊断与高可用健康观测（`kaguya explain route` 与 `kaguya status --recent`）**：

![CLI 路由诊断与高可用状态运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-cli-explain.webp)

### 尽量保持标准网络与协议行为

透明网关卡在整张局域网的必经之路上。如果为了省事采用 Fake-IP、盲目镜像上游证书 SAN，或者把所有连接都拉进用户态嗅探，实际使用中很容易踩到隐蔽坑（比如 `dig`/`ping` 失真、证书固定或自研 QUIC/WebRTC 异常、游戏机不兼容、CDN 共享 IP 串流等）。

Kaguya 通过以下设计尽量维持标准的网络、DNS 与 HTTP/TLS 语义：

- **基于真实 DNS 的域名路由（拒绝 Fake-IP）**：终端设备始终拿到真实的上游 `A`/`AAAA` 解析结果。DNS 响应经过 Kaguya 时，带 WAL 持久化的 **`DomainRegistry`** 会记录真实的 `IP ↔ 域名` 关系并同步至内核 eBPF 映射表，服务重启后依然生效；进入用户态的代理或检查流量会结合 TLS SNI 与 HTTP `Host` 二次核验（`sniff_verify_mode`），避免共享 CDN IP 误判。
- **严格的 TLS 与 HTTP/1.1–H3 协议保真**：MITM 按需签发短生命周期的单域名 ECDSA 叶子证书，不主动探测上游以镜像多域名 SAN，并禁用下游 TLS Session Ticket 与 0-RTT；上游握手独立校验证书，不信任客户端传入的 `Flow.Host`；跨 Host 的 HTTP/1 请求返回 `421 Misdirected Request`，HTTP/3 完整保留空包体 `Content-Length: 0` 与流式上传语义。
- **受控内存与防环路保护**：所有七层缓存包体与解压工作区在分配前均向共享预算 `membuffer.Budget`（默认 256 MiB）预留额度；默认内置 `SO_MARK` 与 `daemon_identity_map` 防环路机制，避免代理出站连接再次进入拦截路径。

### 热重载、同 PID 热替换与异常崩溃兜底

- **配置热重载（`kaguya reload`）**：在切换前先对新配置、订阅、Geo 数据与 Surge 模块完成校验和预构建；未变更的连接、`dns-cache` 与 `DomainRegistry` 状态均得以保留，预检失败不会影响现网流量。
- **同 PID 零断流二进制热替换（`kaguya reload --replace`）**：磁盘上的 `kaguya` 二进制更新后（或显式指定 `--binary`），守护进程会先启动候选二进制完成预检并将外部输入封装为只读 `memfd`，随后在 `/sys/fs/bpf/kaguya/guards/` 下固定现有 eBPF 链路并通过 `execve` 原地替换映像——PID、systemd 托管状态与活跃连接全程不断流。
- **暂停拦截与干净切流**：可通过 `kaguya suspend` 临时卸载流量拦截同时保留进程与管理 API（`kaguya reload` 随时恢复），也可在 `reload` / `suspend` 时附加 `--abort` 立即断开存量连接以完成干净切换。
- **异常崩溃时的无缝降级或屏蔽（`unexpected_exit_behavior`）**：即使守护进程在挂载 eBPF 期间意外崩溃或被 `SIGKILL` 强制终止，内核退出跟踪点也会立即感知并按 `global.unexpected_exit_behavior` 接管受管流量——可无缝降级为内核原生直连转发（`bypass`，fail-open），或立即屏蔽受管出站流量（`block`，fail-closed）以防流量泄漏或静默黑洞。

---

## 快速上手

> **环境要求**：Linux **6.13+**（`x86_64` 或 `aarch64`）。可随时运行 `sudo kaguya check-kernel` 无损检测内核特性是否满足要求。

### 常规 Linux

```sh
# 1. 复制精简起步配置（模块化配置片段见 examples/ 目录）
sudo install -d -m 0755 /etc/kaguya /var/lib/kaguya
sudo cp example.kaguya /etc/kaguya/config.kaguya
sudo chmod 0600 /etc/kaguya/config.kaguya

# 2. 校验配置并启动服务
sudo kaguya validate -c /etc/kaguya/config.kaguya
sudo kaguya run -c /etc/kaguya/config.kaguya

# 3. 在另一个终端模拟路由匹配并打开交互式终端控制台
sudo kaguya explain route https://example.com --resolve
sudo kaguya ui
```

### NixOS (Flake)

Kaguya 维护了专用的 [`flake.nix`](./flake.nix)，提供 `nixosModules.default`（`services.kaguya`）、GeoIP/GeoSite 自动集成，以及通过 `package.override` 声明式编译树外 Go 插件的能力：

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # 请使用 git+https 并附带 ?submodules=1，确保拉取固定的 eBPF 与 QUIC 子模块；
    # 建议保留 kaguya 自身锁定的 nixpkgs，以确保 Go 1.27 与 pnpm 依赖哈希一致：
    kaguya.url = "git+https://github.com/LostAttractor/kaguya?submodules=1";
  };

  outputs = { nixpkgs, kaguya, ... }: {
    nixosConfigurations.router = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        kaguya.nixosModules.default
        ({ pkgs, ... }: {
          boot.kernelPackages = pkgs.linuxPackages_latest;
          services.kaguya = {
            enable = true;
            configFile = "/run/secrets/kaguya.kaguya";
            openFirewall = { enable = true; port = 12345; };
          };
        })
      ];
    };
  };
}
```

声明式集成 `kaguya-mitm-youtube`、`kaguya-mitm-bilijump` 等树外插件与完整模块选项见 **[NixOS 与 Flake 部署指南](./docs/zh/user-guide/nixos.md)**。

### 从源码构建

```sh
git clone --recurse-submodules https://github.com/LostAttractor/kaguya.git
cd kaguya
nix-shell --run make
```

不使用 Nix 的构建方式见[从源码构建](./docs/zh/user-guide/build-by-yourself.md)，模块化配置模板见 [examples/](./examples/README.md)。

---

## TODO

- [ ] **OpenWRT 支持**：提供 OpenWRT 打包、init/UCI 集成与路由器架构构建支持。
- [ ] **流量与安全审计能力**：在 Moon 基础上完善结构化审计日志、策略合规检查与长期可检索审计记录。
- [ ] **可观测性持续完善**：补充更细粒度的 L4/L7 延迟与错误遥测，以及 CLI/TUI 与 Pancake Web UI 的排查视图。
- [ ] **插件工具链与生态**：优化树外插件的打包分发体验，补充更多常用七层插件。

---

## 文档导航

完整的中英双语文档位于 **[简体中文 (`docs/zh/`)](./docs/zh/README.md)** 与 **[English (`docs/en/`)](./docs/en/README.md)**：

- **部署与运维**：[工作原理](./docs/zh/how-it-works.md) · [NixOS 与 Flake](./docs/zh/user-guide/nixos.md) · [systemd / Docker / OpenRC](./docs/zh/user-guide/run-as-daemon.md) · [热重载与热替换](./docs/zh/user-guide/reload-and-suspend.md) · [故障排查](./docs/zh/troubleshooting.md)
- **配置手册**：[路由与节点组](./docs/zh/configuration/routing.md) · [模块化 `include`](./docs/zh/configuration/separate-config.md) · [DNS 与 `DomainRegistry`](./docs/zh/configuration/dns.md) · [根 CA 与透明 MITM](./docs/zh/configuration/certificate.md) · [Surge 模块](./docs/zh/configuration/surge-module.md) · [管理 API 与 Web 面板](./docs/zh/configuration/api.md) · [Moon 可观测性与抓包](./docs/zh/configuration/observability.md) · [`explain` 诊断](./docs/zh/configuration/explain.md)
- **架构与插件开发**：[Go 插件 SDK](./component/plugin/README.md) · [七层 MITM 架构](./docs/zh/design/mitm-http.md) · [可观测性架构](./docs/zh/design/observability.md) · [出站连通性与故障转移](./docs/zh/design/outbound-connectivity.md) · [同 PID 进程热替换](./docs/zh/design/process-replacement.md) · [出站协议矩阵](./docs/zh/proxy-protocols.md)

## Star 趋势

<a href="https://star-history.com/#LostAttractor/kaguya&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date&theme=dark">
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date">
    <img alt="Star 趋势图" src="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date" width="100%">
  </picture>
</a>

## 开源协议与致谢

Kaguya 基于 **GNU Affero General Public License v3.0 only**（`AGPL-3.0-only`）开源发布，详见 [LICENSE](./LICENSE) 与 [NOTICE](./NOTICE)。

- Copyright (c) 2025-2026, ChaosAttractor (`<root@lostattractor.net>`)
- 早期内核与代理基础部分保留 Copyright (c) 2022-2025, daeuniverse Organization (`<dae@v2raya.org>`)。

Kaguya 最初 fork 自 [daeuniverse/dae](https://github.com/daeuniverse/dae)，随后经过大幅重写与架构演进，逐步发展为独立项目。由衷感谢 `dae` 的作者与社区贡献者在 Linux eBPF 透明代理方向上的开创性工作，以及为本项目提供的早期代码基础。

同时感谢 [cilium/ebpf](https://github.com/cilium/ebpf)、[quic-go](https://github.com/quic-go/quic-go)、[buke/quickjs-go](https://github.com/buke/quickjs-go) 与 [cloudflare/kumo](https://github.com/cloudflare/kumo) 等开源项目。
