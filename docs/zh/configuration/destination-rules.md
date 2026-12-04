# 流控与目标地址重写规则（`rules {}`）

[English](../../en/configuration/destination-rules.md) | [简体中文](./destination-rules.md)

在每个命名路由策略（或单策略模式的根 `routing {}` 块）中，可通过 `rules {}` 声明**路由前目标地址重写（`dnat`）**与**正交流量控制标记（`must`、`bump`）**。这些动作只改变捕获或目标端点，不会替代后续的 `direct` / `proxy` / `block` 出站裁决。

## 执行管线顺序

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/routing-pipeline-dark.svg">
  <img alt="策略求值管线" src="../../assets/routing-pipeline.svg" width="100%">
</picture>

Kaguya 对所有连接按固定阶段依次求值：

1. **目标地址重写（`dnat`）**：按顺序取第一条命中的 `dnat(...)` 规则改写目标 IP（及可选端口），同时完整保留原始 HTTP `Host` / TLS SNI、源地址、入站接口与进程身份。
2. **流控标记（`must`、`bump`）与 MITM 捕获**：所有命中的流控标记按位累加，`bump` 不会遮蔽后续的 `must` 或插件捕获规则。
3. **出站路由选择**：常规路由规则基于**重写后的目标 IP 与端口**选择 `direct`、`block` 或代理出站组。

## `rules {}` 支持的动作

```text
routing {
  rules {
    # 1. 跳过 53 端口自动 DNS 拦截（出站仍由下方路由规则决定直连/代理/阻断）：
    pname(mosdns, unbound) -> must
    l4proto(udp) && sport(53) -> must

    # 2. 强制将匹配流量送入用户态控制平面（例如确保触发嗅探重判）：
    domain(full: api.example.com) && l4proto(tcp) -> bump

    # 3. 仅重写目标 IP（保持原目标端口不变）：
    domain(full: cdn.example.com) && dport(443) -> dnat(198.51.100.20)
    ipversion(6) && domain(suffix: example.net) -> dnat('2001:db8::20')

    # 4. 同时重写目标 IP 与端口（因 ':' 是键值分隔符需整体加引号，IPv6 需加方括号）：
    dip(192.0.2.53) && dport(53) -> dnat('198.51.100.53:1053')
    dip('2001:db8::53') && dport(53) -> dnat('[2001:db8::54]:1053')
  }

  # 后续路由看到的是重写后的目标地址（如 198.51.100.20:443）：
  dip(198.51.100.20) -> direct
  fallback: proxy
}
```

## 行为约束说明

- **不篡改 DNS 报文**：`dnat(...)` 在连接层完成定向，无需伪造 DNS 响应，兼容客户端本地缓存与 DNSSEC。
- **`dnat` 中的域名条件**：内核侧候选捕获仅依赖已有的 `DomainRegistry` 映射（绝不退化为捕获全量流量）；进入用户态后，含 `domain(...)`（含取反）的 `dnat` 会基于嗅探到的 SNI / `Host` 精确匹配并保留原主机名发起 TLS 握手。
- **与 Surge `[Host]` 的优先级**：原生 `dnat` 先于 Surge `[Host]` 执行，保持 UDP 回包源地址透明一致，且重写后的目标依然受路由层 `block` 规则约束。
- **策略隔离**：`rules {}` 仅作用于所属的 `routing.policy`（可在 `rules {}` 内通过 `use` 复用只含流控/DNAT 的 `rule_set`）。
