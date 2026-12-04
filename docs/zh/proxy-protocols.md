# 代理协议参考

[English](../en/proxy-protocols.md) | [简体中文](./proxy-protocols.md)

Kaguya 的出站引擎（[`pkg/outbound`](../../pkg/outbound/README.md)）在仓库内原生实现了完整的代理协议、传输层封装、多路复用与多跳代理链，无需依赖外部核心二进制。

## 支持的出站协议

| 协议 | 链接前缀 | TCP | UDP | 说明 |
| --- | --- | --- | --- | --- |
| VLESS | `vless://` | 支持 | 支持 | 支持裸传输、`xtls-rprx-vision` 与原生 VLESS 加密 |
| VMess | `vmess://` | 支持 | 支持 | AEAD（要求 `alterId=0`），支持 AES-128-GCM / ChaCha20-Poly1305 / zero |
| Trojan | `trojan://`、`trojan-go://` | 支持 | 支持 | 支持 TLS、uTLS、WebSocket、gRPC |
| Shadowsocks | `ss://` | 支持 | 支持 | AEAD（`aes-128-gcm`、`aes-256-gcm`、`chacha20-ietf-poly1305`）、流密码、`simple-obfs`、`v2ray-plugin` |
| Shadowsocks 2022 | `ss://` | 支持 | 支持 | `2022-blake3-aes-128-gcm`、`2022-blake3-aes-256-gcm`、`2022-blake3-chacha20-poly1305` |
| ShadowsocksR | `ssr://` | 支持 | 支持 | 传统 SSR 协议与混淆插件 |
| AnyTLS | `anytls://` | 支持 | 支持 | 连接池化 TLS 隧道传输 |
| Hysteria2 | `hysteria2://`、`hy2://` | 支持 | 支持 | QUIC、Brutal 拥塞控制（配合 `bandwidth_max_tx`/`rx`）、UDP 端口跳跃（`udphop_interval`） |
| TUIC v5 | `tuic://` | 支持 | 支持 | 原生 QUIC Datagram 与 QUIC Stream 双 UDP 模式，支持 BBR / Brutal |
| Juicity | `juicity://` | 支持 | 支持 | QUIC 代理传输 |
| SOCKS5 | `socks5://`、`socks://` | 支持 | 支持 | 支持可选用户名/密码鉴权 |
| HTTP / HTTPS | `http://`、`https://` | 支持 | 不支持 | HTTP/1.1 `CONNECT` 与 HTTP/2 `CONNECT` |

## 传输层封装与 TLS

- **TLS 与 REALITY**：支持标准库 `crypto/tls`（`tls_implementation: tls`）、基于 `utls` 的浏览器指纹模拟（`tls_implementation: utls`、`utls_imitate: chrome_auto`）、X25519 REALITY，以及可选的 ClientHello 分片发送（`tls_fragment: true`）。
- **流式传输封装**：支持裸 TCP、WebSocket（`ws`，含 Early Data）、gRPC（`gun`）、HTTPUpgrade（`httpupgrade`）、Meek 与 `simple-obfs`。

## 连接多路复用（Multiplex）

可在 `node {}` 条目或 `subscription {}` 的 `option {}` 块中为节点附加多路复用注解：

```text
node {
  mux_ss: 'ss://...' [multiplex: smux, multiplex_max_connections: 8]
  yamux_vless: 'vless://...' [multiplex: yamux]
  hybrid_ss: 'ss://...' [multiplex: smux-udp-passthrough]
}
```

- `smux`：基于 `sing-mux` 复用 TCP 与 UDP，内部按交互型与吞吐型分通道调度。
- `smux-udp-passthrough`：TCP 走 `smux` 多路复用，UDP 保留底层协议原生数据报路径。
- `yamux`：具备单流级窗口流控，单条上传流阻塞不会拖慢同连接上的其他并发流。

## 多跳代理链

`node {}` 中每条记录仅声明单跳分享链接；多跳链式代理在 `group {}` 内通过 `->` 路径表达式组合（按从左到右顺序依次拨号：客户端 → 入口节点 → 落地节点）：

```text
node {
  entry_relay: 'socks5://192.0.2.10:1080'
  hk_exit: 'vless://uuid@hk.example.com:443?security=tls#HK'
  us_exit: 'trojan://pass@us.example.com:443#US'
}

group {
  relay_hop {
    filter: name(entry_relay)
  }
  chained_proxy {
    group(relay_hop) -> filter: name(hk_exit, us_exit)
    policy: min_moving_avg
  }
}
```

本地出口控制注解（`mark`、`interface`、`ipversion`）仅允许标在链路的第一跳。

## 订阅源

`subscription {}` 支持通过 `https://`、`http://`、`file:relative/path`（相对于主配置文件所在目录解析）或 `file:///absolute/path` 加载 Base64 节点列表、SIP008 JSON、Clash YAML 等常见订阅格式：

```text
subscription {
  primary {
    link: 'https://sub.example.com/api/v1/client/subscribe?token=secret'
    option {
      filter: protocol(shadowsocks) && name(regex: '^HK') [multiplex: smux]
    }
  }
}
```
