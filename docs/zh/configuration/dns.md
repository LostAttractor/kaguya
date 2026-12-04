# DNS 透明中继、`DomainRegistry` 与 DNS 插件

[English](../../en/configuration/dns.md) | [简体中文](./dns.md)

Kaguya **没有顶层 `dns {}` 配置块**。核心内置了自动的 53 端口透明中继与持久化域名—IP 证据库（`DomainRegistry`）；加密上游分流（DoT/DoH/DoQ/DoH3）与响应缓存则由模块化的官方插件 `dns-router` 与 `dns-cache` 提供。

## 核心透明中继与 `DomainRegistry`

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/dns-domain-registry-dark.svg">
  <img alt="透明 53 端口 DNS 插件链与 DomainRegistry" src="../../assets/dns-domain-registry.svg" width="100%">
</picture>

1. **53 端口自动接管**：目标端口为 TCP/UDP 53 的流量（除非在 `rules {}` 中标记了 `-> must`）自动进入用户态 DNS 处理链，并按常规 `routing {}` 规则发往直连或代理出站。
2. **`DomainRegistry` 持久化域名证据**：
   - 返回给客户端的有效 `A` / `AAAA` 记录会写入内存证据库（受 `global.dns_registry_memory_limit` 限制，默认 `64MiB`），保留时长取 `max(原始 TTL, global.dns_retention_window)`（默认 `168h`），实时投影至内核 `domain_routing_map`，并持久化到 `/var/lib/kaguya/domain-registry.{base,journal}`。
   - 后续连接命中该映射会自动顺延活跃期；服务重启或宿主机重启后无需等待客户端重新发起 DNS 查询，内核态 `domain(...)` 分流即可立即生效。
3. **守护进程自身解析（`global.dns_resolver`）**：Kaguya 自身拉取订阅、解析代理节点域名及引导加密 DNS 上游时，使用带 `so_mark_from_kaguya` 标记的独立内部解析器（可通过 `global.dns_resolver` 指定如 `'223.5.5.5:53'`，默认读取系统 `/etc/resolv.conf`），不会进入客户端 DNS 插件链产生死循环。

## 配置 `dns-cache` 与 `dns-router`

自编译时在 `plugins.cfg` 中取消注释 `dns-cache` 与 `dns-router`（详见 [从源码构建](../user-guide/build-by-yourself.md#external-plugins)），然后在 `plugins {}` 中按推荐顺序（`dns-cache` → `surge` → `dns-router`）声明：

```text
plugins {
  dns-cache {
    size: 32768
    memory_limit: 67108864
    fixed_domain_ttl {
      ddns.example.org: 0
    }
  }

  # surge { ... }

  dns-router {
    upstream {
      domestic: 'udp://223.5.5.5:53'
      overseas: 'https://dns.google/dns-query'
      dot_cf: 'tls://1.1.1.1:853'
      doq_adguard: 'quic://dns.adguard-dns.com:853'
      doh3_cf: 'h3://1.1.1.1/dns-query'
    }
    ipversion_prefer: 4
    routing {
      request {
        qname(geosite:category-ads-all) -> reject
        qname(geosite:cn) -> domestic
        fallback: overseas
      }
      response {
        upstream(domestic) && ip(geoip:private) -> accept
        upstream(overseas) -> accept
        fallback: accept
      }
    }
  }
}
```

## 插件行为要点

- **[`dns-router`](../../../plugins/dns-router/README.md)**：
  - 支持协议：`udp://`、`tcp://`、`tcp+udp://`、`tls://`（DoT）、`https://`（DoH）、`quic://`（DoQ）、`h3://` / `http3://`（DoH3）。
  - 请求阶段条件：`qname`、`qtype`、`dip`、`sip`、`interface` → 动作 `<上游标签>`、`asis`（透传原目标 DNS）、`reject`。
  - 响应阶段条件：`qname`、`qtype`、`ip`、`upstream` → 动作 `accept`、`reject`、`<另一上游标签>`（受深度限制的二次重查）。
  - 上游连接复用 Kaguya 路由策略（以加密 DNS 服务器自身的域名/IP 匹配 `routing {}`，因此境外 DoH 可自然走代理节点出站）。
- **[`dns-cache`](../../../plugins/dns-cache/README.md)**：
  - 按 `(实际出站物理路径, 上游标识, 查询标志)` 隔离缓存键：节点故障切换后自动停止命中旧出口缓存；缓存命中时依然执行响应策略并刷新 `DomainRegistry`。
  - 可用 `kaguya plugins dns-cache status` 查看命中率与内存占用，用 `kaguya explain dns example.com` 静态推演解析链路。
