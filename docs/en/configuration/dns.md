# DNS Relay, `DomainRegistry` & DNS Plugins

[English](./dns.md) | [简体中文](../../zh/configuration/dns.md)

Kaguya has **no top-level `dns {}` block**. Core DNS handling is a transparent port-53 relay paired with a persistent domain-IP evidence store (`DomainRegistry`); policy routing over encrypted resolvers and response caching are provided by modular first-party plugins (`dns-router` and `dns-cache`).

## Core Transparent Relay & `DomainRegistry`

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/dns-domain-registry-dark.svg">
  <img alt="Transparent Port-53 DNS Chain & DomainRegistry" src="../../assets/dns-domain-registry.svg" width="100%">
</picture>

1. **Port-53 capture**: TCP and UDP packets to destination port 53 (unless exempted with `-> must` in `rules {}`) enter Kaguya's userspace DNS chain and forward to their routed destination (`direct` or proxy outbound).
2. **`DomainRegistry` persistence**:
   - Validated `A` and `AAAA` answers delivered to clients are recorded in memory (`global.dns_registry_memory_limit`, default `64MiB`) with a sliding retention floor of `max(TTL, global.dns_retention_window)` (default `168h`), projected into eBPF's `domain_routing_map`, and journaled to `/var/lib/kaguya/domain-registry.{base,journal}`.
   - Observed traffic to known pairs extends retention; after a daemon restart or host reboot, kernel `domain(...)` rules match warm client DNS caches immediately without waiting for new DNS queries.
3. **Internal lookups (`global.dns_resolver`)**: Kaguya's own hostname lookups (subscription hosts, proxy node domains, `dns-router` endpoint bootstrap) use its marked internal Go resolver (`global.dns_resolver`, defaulting to system `/etc/resolv.conf`), isolated from the client DNS plugin chain.

## Enabling `dns-cache` and `dns-router`

Ensure `dns-cache` and `dns-router` are enabled in `plugins.cfg` when building from source (see [Build from Source](../user-guide/build-by-yourself.md#external-plugins); official Docker/release builds include Surge by default—uncomment `dns-cache` and `dns-router` in `plugins.cfg` when needed), then declare them in `plugins {}` in recommended order (`dns-cache` → `surge` → `dns-router`):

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

## Plugin Capabilities Summary

- **[`dns-router`](../../../plugins/dns-router/README.md)**:
  - Upstreams: `udp://`, `tcp://`, `tcp+udp://`, `tls://` (DoT), `https://` (DoH), `quic://` (DoQ), `h3://` / `http3://` (DoH3).
  - Request predicates: `qname`, `qtype`, `dip`, `sip`, `interface` → actions `<upstream_tag>`, `asis`, `reject`.
  - Response predicates: `qname`, `qtype`, `ip`, `upstream` → actions `accept`, `reject`, `<upstream_tag>` (bounded reroute).
  - Upstream connections dial through Kaguya's routing rules using the upstream endpoint's own hostname/IP (so overseas DoH automatically traverses your proxy group when matched by `routing {}`).
- **[`dns-cache`](../../../plugins/dns-cache/README.md)**:
  - Caches raw upstream answers keyed by `(egress path, resolver identity, query flags)` so node failovers never serve stale-egress answers, while cache hits still run response policies and refresh `DomainRegistry`.
  - Inspect live cache usage with `kaguya plugins dns-cache status` and dry-run DNS decisions with `kaguya explain dns example.com`.
