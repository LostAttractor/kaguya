# Configuration & Module Examples

- [`../example.kaguya`](../example.kaguya) — Minimal starter configuration for `/etc/kaguya/config.kaguya`.
- [`config.d/`](./config.d) — Modular drop-in fragments composable via `include { config.d/*.kaguya }`:
  - [`10-api-and-moon.kaguya`](./config.d/10-api-and-moon.kaguya) — Management HTTPS API, Network Panel, and Moon observability.
  - [`20-dns-plugins.kaguya`](./config.d/20-dns-plugins.kaguya) — `dns-cache` and `dns-router` encrypted split DNS.
  - [`30-mitm-and-surge.kaguya`](./config.d/30-mitm-and-surge.kaguya) — Root CA, HTTP/1.1, H2 & H3 MITM, and Surge modules.
  - [`40-advanced-groups.kaguya`](./config.d/40-advanced-groups.kaguya) — `selector`, `failover`, multiplexing, and multi-hop proxy chains.
- [`multi-policy-gateway.kaguya`](./multi-policy-gateway.kaguya) — Multi-VLAN LAN gateway with `client {}` sets, `rule_set`, `rules { must, bump, dnat(...) }`, and `routing.interface`.
- [`surge/`](./surge) — Sample `.sgmodule` and request/response JavaScript scripts.
