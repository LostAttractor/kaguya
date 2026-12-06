# MITM & Go Plugins

[English](./mitm-plugins.md) | [简体中文](../../zh/configuration/mitm-plugins.md)

Kaguya intercepts and processes HTTP/1.1, HTTP/2, and HTTP/3 (QUIC `h3`) traffic only when **all three gates** match:

1. `mitm.enabled: true` is active with a valid Root CA.
2. The client device is admitted by `mitm.client_source_address` (or explicitly enabled via per-device override in the Web UI / `kaguya client mitm enable`).
3. The destination host and port match an active plugin's declared `HTTPScope` (or live Moon `observe inspect` hostnames).

Unmatched hosts, ports, and clients stay on the fast kernel/stream path without TLS termination.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/mitm-plugin-chain-dark.svg">
  <img alt="MITM Admission and Plugin Chain" src="../../assets/mitm-plugin-chain.svg" width="100%">
</picture>

![Programmable L7 MITM live pipeline demo](https://kaguya-assets.lostattractor.net/demos/v2/demo-mitm-l7.webp)

## Configuring `mitm {}` and `plugins {}`

```text
mitm {
  enabled: true
  # Shared memory cap across buffered/streaming HTTP & gRPC bodies (default 256 MiB):
  buffer_memory_limit: 268435456
  # Explicit MAC, IP, CIDR, or 'all' (use '-...' prefixes in Surge/API overrides or explicit MACs):
  client_source_address: '02:00:00:00:00:50, 192.168.1.0/24'
}

plugins {
  dns-cache {
    size: 32768
  }

  surge {
    enabled: true
    module {
      demo: 'file:modules/demo.sgmodule'
    }
  }

  # Multiple instances of the same compiled plugin type:
  work_surge {
    type: surge
    enabled: true
    module {
      corp: 'file:modules/corp.sgmodule'
    }
  }

  dns-router {
    upstream {
      doh: 'https://1.1.1.1/dns-query'
    }
    routing {
      request { fallback: doh }
    }
  }
}
```

## Middleware Ordering & Multi-Authority Connections

- **Declaration order is execution order**: For requests, plugins execute top-to-bottom (`A → B → upstream`); for responses, bottom-to-top (`B → A`). Recommended order when combining first-party plugins is `dns-cache`, `surge` (and any custom HTTP/gRPC Go plugins), then `dns-router`.
- **Coalesced HTTP/2 & HTTP/3 authorities**: If a single TLS/QUIC connection carries requests for multiple `:authority` hosts, Kaguya selects the plugin chain per request authority—in-scope authorities run their matching plugins while out-of-scope authorities on the same connection bypass plugin middleware cleanly.
- **Route preservation**: Transformative HTTP plugins run before final outbound routing (so URL rewrites redirect to the new target and local synthetic responses make zero upstream connections), whereas pure-inspection scopes (`PreserveRoute: true`, such as Moon `observe inspect`) retain the original route.

## Inspecting Plugins & Authoring Custom Go Plugins

- Check compiled and active plugin instances via `kaguya plugins status -v` (or `kaguya-client plugins status -v`), which reports declared capabilities, health and worker state, automatic invocation/operation stats, declared scopes, and plugin-specific details.
- Verify static request matching with `kaguya explain plugins https://example.com/path --resolve`, or capture live traffic for a plugin's declared HTTP hosts with `kaguya observe inspect enable --plugin <id>` (see [Moon Observability](./observability.md)).
- To write, test (`component/plugin/plugintest`), and compile custom Go HTTP/gRPC/DNS plugins, see [`component/plugin/README.md`](../../../component/plugin/README.md) and [External Plugins](../user-guide/build-by-yourself.md#external-plugins).
