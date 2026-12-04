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

### 月亮……与松饼！（`Moon` ...And `Pancake`!）—— CLI 与 Web 同级的可观测性

可观测性是 Kaguya 的核心组成部分。由 **Moon**——以及 **Pancake**（月亮……与松饼！）驱动，终端 CLI/TUI 与内嵌 Web 界面提供同级别的能力与交互体验：

- **Web 控制台（`Pancake`）与交互式终端界面（`kaguya observe ui`）**：内置基于 Cloudflare Kumo 的 Web 面板与完整 TUI，均支持局域网设备到目标站点的实时拓扑、2D/3D 全球流量视图、多维流量排行，以及兼容快捷标签（`outbound:proxy -country:CN`）和完整路由表达式的统一过滤栏。
- **按需 HTTPS / H2 / H3 七层抓包（`observe inspect`）**：运行中随时为指定域名开启请求/响应头与正文捕获，无需修改配置或重启服务；`Authorization`、`Cookie` 等敏感头默认脱敏，支持直接导出为 **HAR、CSV 或 JSONL**。
- **零落盘 Wireshark 实时解密（`observe keylog`）**：直接从内存流式拉取 TLS 1.2/1.3 会话密钥供本地 Wireshark 解密，不在路由器存储中留下密钥文件。
- **离线/在线路由诊断（`kaguya explain`）**：不发送真实流量即可模拟任意 URL、域名、IP 或设备 MAC 的匹配过程，直接给出命中的策略、DNAT、DNS 与 MITM 插件链路。

### 正确性：设计初衷与当前实践

透明网关位于整张局域网的基础路径上。常见的工程捷径——例如用 Fake-IP 伪造解析结果、盲目镜像上游证书 SAN，或将全部连接拉入用户态嗅探——往往会在真实网络环境中引发隐蔽问题（如 `dig`/`ping` 失真、证书固定或自研 QUIC/WebRTC 异常、游戏机兼容性问题、CDN 共享 IP 串流等）。

Kaguya 的目标是在默认配置下尽量保持标准网络与 HTTP/TLS 语义的正确性：

- **基于真实 DNS 的域名路由（拒绝 Fake-IP）**：终端设备始终拿到真实的上游 `A`/`AAAA` 解析结果。DNS 响应经过 Kaguya 时，带 WAL 持久化的 **`DomainRegistry`** 会记录真实的 `IP ↔ 域名` 关系并同步至内核 eBPF 映射表，服务重启后依然生效；进入用户态的代理或检查流量会结合 TLS SNI 与 HTTP `Host` 二次核验（`sniff_verify_mode`），避免共享 CDN IP 误判。
- **严格的 TLS 与 HTTP/1.1–H3 协议保真**：MITM 按需签发短生命周期的单域名 ECDSA 叶子证书，不主动探测上游以镜像多域名 SAN，并禁用下游 TLS Session Ticket 与 0-RTT；上游握手独立校验证书，不信任客户端传入的 `Flow.Host`；跨 Host 的 HTTP/1 请求返回 `421 Misdirected Request`，HTTP/3 完整保留空包体 `Content-Length: 0` 与流式上传语义。
- **受控内存与安全兜底**：所有七层缓存包体与解压工作区在分配前均向共享预算 `membuffer.Budget`（默认 256 MiB）预留额度；默认内置防环路机制（`SO_MARK` + `daemon_identity_map`）、断网策略（`no_connectivity_behavior`）与基于 eBPF 退出跟踪点的异常崩溃保护（`unexpected_exit_behavior`）。

### 可编程七层 MITM：原生 Go 插件 + Surge `.sgmodule`

Kaguya 在网关侧支持覆盖 **HTTP/1.1、HTTP/2 与 HTTP/3 (QUIC)** 的透明 MITM，且仅对显式准入的局域网设备与目标域名生效，其余流量直接绕行、不终止 TLS。

- **Surge `.sgmodule` 支持**：可直接加载 Surge 模块，支持 URL/Header 重写、Map Local、HTTP/DNS 脚本、定时任务，以及按局域网设备隔离的 `$persistentStore`（支持内嵌 **QuickJS** 或受 cgroup 限制的 **Node.js** 运行时）。
- **原生 Go 插件 SDK**：面向二进制协议或流式媒体改写（如 Protobuf/gRPC），[`component/plugin`](./component/plugin/README.md) 提供强类型请求/响应中间件接口与统一的内存预算管理。
- **内置与作者维护的树外插件**：
  - **仓库内置（`plugins/`）**：`surge`（Surge 模块运行时）、`dns-router`（DoH/DoT/DoQ/DoH3 加密分流 DNS）、`dns-cache`（感知出站路径的上游 DNS 缓存）。
  - **[`kaguya-mitm-youtube`](https://github.com/LostAttractor/kaguya-mitm-youtube)** —— 原生 Go 编写的 YouTube H2/H3 与 UMP 流式去广告插件。
  - **[`kaguya-mitm-bilijump`](https://github.com/LostAttractor/kaguya-mitm-bilijump)** —— 原生 Go 编写的哔哩哔哩恰饭片段识别与跳过插件。

### 热重载、同 PID 热替换与冷启动控制

- **配置热重载（`kaguya reload`）**：在切换前先对新配置、订阅、Geo 数据与 Surge 模块完成校验和预构建；未变更的连接、`dns-cache` 与 `DomainRegistry` 状态均得以保留，预检失败不会影响现网流量。
- **同 PID 零断流二进制热替换（`kaguya reload --replace`）**：磁盘上的 `kaguya` 二进制更新后（或显式指定 `--binary`），守护进程会先启动候选二进制完成预检并将外部输入封装为只读 `memfd`，随后在 `/sys/fs/bpf/kaguya/guards/` 下固定现有 eBPF 链路并通过 `execve` 原地替换映像——PID、systemd 托管状态与活跃连接全程不断流。
- **暂停与冷启动重载**：可通过 `kaguya suspend` 临时卸载流量拦截同时保留进程与管理 API，或通过 `kaguya reload --abort` 中止进行中的重载 / 主动断开存量连接以完成干净切换。

---

## 快速上手

> **环境要求**：Linux **6.13+**（`x86_64` 或 `aarch64`）。可随时运行 `sudo kaguya check-kernel` 无损检测内核特性是否满足要求。

### 常规 Linux

```sh
# 1. 复制精简起步配置（模块化配置片段见 examples/ 目录）
sudo install -d -m 0755 /etc/kaguya /var/lib/kaguya
sudo cp example.kaguya /etc/kaguya/config.kaguya
sudo chmod 0600 /etc/kaguya/config.kaguya

# 2. 校验配置，并离线模拟一条请求的路由结果
sudo kaguya validate -c /etc/kaguya/config.kaguya
sudo kaguya explain -c /etc/kaguya/config.kaguya --offline https://example.com:443

# 3. 启动服务并打开 Moon 交互式终端界面
sudo kaguya run -c /etc/kaguya/config.kaguya
sudo kaguya observe ui
```

### NixOS (Flake)

Kaguya 维护了专用的 [`flake.nix`](./flake.nix)，提供 `nixosModules.default`（`services.kaguya`）、GeoIP/GeoSite 自动集成，以及通过 `package.override` 声明式编译树外 Go 插件的能力：

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # 请使用 git+https 并附带 ?submodules=1，确保拉取固定的 eBPF 与 QUIC 子模块：
    kaguya = {
      url = "git+https://github.com/LostAttractor/kaguya?submodules=1";
      inputs.nixpkgs.follows = "nixpkgs";
    };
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
nix develop -c make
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
- **架构与插件开发**：[Go 插件 SDK](./component/plugin/README.md) · [七层 MITM 架构](./docs/zh/design/mitm-http.md) · [可观测性架构](./docs/zh/design/observability.md) · [同 PID 进程热替换](./docs/zh/design/process-replacement.md) · [出站协议矩阵](./docs/zh/proxy-protocols.md)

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

感谢 [daeuniverse/dae](https://github.com/daeuniverse/dae) 提供的早期 eBPF 透明代理基础，以及 [cilium/ebpf](https://github.com/cilium/ebpf)、[quic-go](https://github.com/quic-go/quic-go)、[buke/quickjs-go](https://github.com/buke/quickjs-go) 与 [cloudflare/kumo](https://github.com/cloudflare/kumo) 等开源项目。
