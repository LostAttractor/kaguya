# 工作原理

[English](../en/how-it-works.md) | [简体中文](./how-it-works.md)

Kaguya 的核心设计准则是：**尽可能将工作留在 eBPF 内核态，仅将显式命中代理、DNS、目标重写或 MITM 的流量送入用户态**。

## 数据平面总览

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../assets/data-plane-dark.svg">
  <img alt="Kaguya 数据平面架构" src="../assets/data-plane.svg" width="100%">
</picture>

```mermaid
flowchart LR
  Client["本机进程 / 局域网设备"] --> TCX["TCX Ingress / Egress (eBPF)"]
  TCX -- "direct / block" --> Native["Linux 原生内核转发 / 丢弃"]
  TCX -- "proxy / 53 端口 / dnat / bump / MITM" --> Link["kaguya0 <-> kaguya0peer (kaguyans)"]
  Link --> SkLookup["SK_LOOKUP -> 用户态监听套接字"]
  SkLookup --> CP["用户态控制平面"]
  CP --> DNS["DNS 中继 + 插件链 + DomainRegistry"]
  CP --> MITM["HTTP/1.1、H2、H3 MITM + 插件"]
  CP --> Outbound["出站拨号器 / Direct / Block"]
  DNS -. "回填 domain_routing_map" .-> TCX
```

## 数据包处理生命周期

1. **套接字归属与入站接口识别**：
   - 对于本机发出的流量（绑定 `wan_interface`），cgroup v2 套接字钩子记录发起进程的 PID 与进程名（`pname`），并通过 `daemon_identity_map`（配合 `global.so_mark_from_kaguya`）豁免 Kaguya 自身发出的连接，防止回环捕获。
   - 对于局域网网关流量（绑定 `lan_interface`），TCX ingress 保留客户端二层源 MAC（挂载在 Linux 网桥上时同步追踪底层桥接端口与 FDB 表项）及入站网卡索引。
2. **内核态策略求值**：
   - 编译进 eBPF 的指令按配置顺序依次评估目标重写（`dnat`）、流控标记（`must`、`bump`）、MITM 捕获范围及策略路由规则。
   - 内核中的 `domain(...)` 规则查询 `domain_routing_map`；该映射由 Kaguya 观测到的 DNS 响应实时填充，并通过 `/var/lib/kaguya/domain-registry.{base,journal}` 在冷启动时直接恢复。
   - 若内核即可给出无需用户态介入的 `direct` 或 `block` 裁决，数据包直接走 Linux 原生协议栈转发或当场丢弃。
3. **私有网络命名空间移交（`kaguyans`）**：
   - 需要用户态处理的流量通过 `kaguya0` ↔ `kaguya0peer` Netkit 二层设备对（仅在内核不支持 `CONFIG_NETKIT` 时回退到 `veth`）进入独立的 `kaguyans` 网络命名空间（`/run/netns/kaguyans`）。
   - 在 `kaguyans` 内部，策略路由（`fwmark 0x08000000` 查路由表 `2023`）配合 `SK_LOOKUP` BPF 程序将 TCP 连接与 UDP 流直接导向 `global.tproxy_port` 监听套接字，无需改写宿主机 `iptables` 或 `nftables` TPROXY 规则。
4. **用户态嗅探、DNS、MITM 与出站转发**：
   - **53 端口 DNS**：自动进入 DNS 中间件链（`dns-cache` → `surge` → `dns-router` → 核心透明中继），将校验通过的 `A`/`AAAA` 关联写入 `DomainRegistry` 并投影回内核映射表。
   - **TLS / HTTP / QUIC 嗅探**：在启用 `dial_target_override` 或 `reroute_mode` 时，在 `sniffing_timeout` 窗口内提取 TLS ClientHello SNI、HTTP `Host` 或 QUIC Initial 域名，按 `sniff_verify_mode` 校验后覆盖拨号目标或二次路由。
   - **MITM 与插件管线**：获准拦截的 HTTP/1.1、HTTP/2 与 HTTP/3 流量按域名（Authority）组装插件中间件链（`component/mitm`）处理后再向目标发起连接。
   - **出站连接**：代理 TCP 流与 UDP 会话回到宿主机网络命名空间，经选定的 `group` 或 `node` 完成转发。
