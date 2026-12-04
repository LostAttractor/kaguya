# Proxy Protocols

[English](./proxy-protocols.md) | [简体中文](../zh/proxy-protocols.md)

Kaguya's outbound engine ([`pkg/outbound`](../../pkg/outbound/README.md)) implements client proxy protocols, transport wrappers, multiplexing, and multi-hop chains in-tree without external core binaries.

## Supported Protocols

| Protocol | Scheme(s) | TCP | UDP | Notes |
| --- | --- | --- | --- | --- |
| VLESS | `vless://` | Yes | Yes | Plain, `xtls-rprx-vision`, and native VLESS encryption |
| VMess | `vmess://` | Yes | Yes | AEAD (`alterId=0`), AES-128-GCM / ChaCha20-Poly1305 / zero |
| Trojan | `trojan://`, `trojan-go://` | Yes | Yes | TLS, uTLS, WebSocket, gRPC |
| Shadowsocks | `ss://` | Yes | Yes | AEAD (`aes-128-gcm`, `aes-256-gcm`, `chacha20-ietf-poly1305`), stream ciphers, `simple-obfs`, `v2ray-plugin` |
| Shadowsocks 2022 | `ss://` | Yes | Yes | `2022-blake3-aes-128-gcm`, `2022-blake3-aes-256-gcm`, `2022-blake3-chacha20-poly1305` |
| ShadowsocksR | `ssr://` | Yes | Yes | Legacy SSR obfuscation and protocol plugins |
| AnyTLS | `anytls://` | Yes | Yes | Pooled TLS tunnel transport |
| Hysteria2 | `hysteria2://`, `hy2://` | Yes | Yes | QUIC, Brutal congestion control (`bandwidth_max_tx`/`rx`), UDP port hopping (`udphop_interval`) |
| TUIC v5 | `tuic://` | Yes | Yes | QUIC native datagram and QUIC stream UDP modes, BBR / Brutal |
| Juicity | `juicity://` | Yes | Yes | QUIC proxy transport |
| SOCKS5 | `socks5://`, `socks://` | Yes | Yes | Optional username/password authentication |
| HTTP / HTTPS | `http://`, `https://` | Yes | No | HTTP/1.1 `CONNECT` and HTTP/2 `CONNECT` |

## Transport Wrappers & TLS

- **TLS & REALITY**: Standard Go `crypto/tls` (`tls_implementation: tls`), `refraction-networking/utls` browser ClientHello imitation (`tls_implementation: utls`, `utls_imitate: chrome_auto`), X25519 REALITY, and optional ClientHello record fragmentation (`tls_fragment: true`).
- **Stream transports**: Plain TCP, WebSocket (`ws`, including early data), gRPC (`gun`), HTTPUpgrade (`httpupgrade`), Meek, and `simple-obfs`.

## Stream Multiplexing

Nodes and subscription `option {}` blocks accept per-node multiplexing annotations over stream-capable protocols:

```text
node {
  mux_ss: 'ss://...' [multiplex: smux, multiplex_max_connections: 8]
  yamux_vless: 'vless://...' [multiplex: yamux]
  hybrid_ss: 'ss://...' [multiplex: smux-udp-passthrough]
}
```

- `smux`: Multiplexes TCP and UDP over `sing-mux` with separate interactive/bulk lane scheduling.
- `smux-udp-passthrough`: Multiplexes TCP over `smux` while keeping UDP on the native protocol datagram path.
- `yamux`: Per-stream flow-controlled multiplexing where stalled uploads do not block sibling streams.

## Multi-Hop Proxy Chains

Each `node {}` entry holds a single share link. Build multi-hop proxy chains inside `group {}` using `->` path expressions (dialed left-to-right from local entry hop to remote exit hop):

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

Entry-socket annotations (`mark`, `interface`, `ipversion`) are valid on the first stage of a chain.

## Subscriptions

`subscription {}` accepts base64 share-link lists, SIP008 JSON, Clash YAML, and v2ray/sing-box subscription payloads over `https://`, `http://`, `file:relative/path` (resolved from the directory of `config.kaguya`), or `file:///absolute/path`:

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
