# Kaguya Documentation

[English](./README.md) | [简体中文](../zh/README.md)

Kaguya is an eBPF-accelerated transparent proxy, policy router, and HTTP/DNS processing gateway for Linux 6.13+.

## Minimal Setup

### Kernel Configurations {#kernel-configurations}

Kaguya requires **Linux 6.13 or newer** on a little-endian architecture with BTF, TCX, Netkit (or veth), cgroup v2, network namespaces, and `nf_conntrack` BPF kfuncs enabled. Run the built-in non-disruptive preflight check before starting the service:

```sh
sudo kaguya check-kernel
```

No Clang, LLVM, or `bpftool` installation is required on target hosts. For the complete Kconfig list and sysctl behavior, see [Kernel Parameters & Requirements](./user-guide/kernel-parameters.md).

### Minimal Configuration

Create `/etc/kaguya/config.kaguya` with owner-only permissions (`chmod 0600`):

```text
global {
  wan_interface: auto
  # lan_interface: br-lan
  auto_config_kernel_parameter: true
  log_level: info
}

node {
  hk: 'vless://uuid@example.com:443?security=tls&sni=example.com#HK'
}

group {
  proxy {
    policy: min_moving_avg
  }
}

routing {
  pname(NetworkManager, systemd-resolved) -> direct
  dip(224.0.0.0/3, 'ff00::/8') -> direct
  dip(geoip:private) -> direct
  dip(geoip:cn) -> direct
  domain(geosite:cn) -> direct
  fallback: proxy
}
```

Validate and start:

```sh
sudo kaguya validate -c /etc/kaguya/config.kaguya
sudo kaguya run -c /etc/kaguya/config.kaguya
```

If rules reference `geoip:` or `geosite:`, place `geoip.dat` and `geosite.dat` (or MaxMind `.mmdb` databases) under `/usr/local/share/kaguya`, `/usr/share/kaguya`, or the directory set in `KAGUYA_LOCATION_ASSET`. Writable daemon state (CA keys, runtime selections, persistent DNS mappings, resource caches) defaults to `/var/lib/kaguya` (`KAGUYA_LOCATION_CACHE`).

## Documentation Map

### Fundamentals & Operations

- [How It Works](./how-it-works.md) — TCX hooks, `kaguyans` Netkit transport, `DomainRegistry`, sniffing, and MITM dispatch.
- [Proxy Protocols](./proxy-protocols.md) — Outbound protocols, transports, multiplexing, and multi-hop chains.
- [Troubleshooting](./troubleshooting.md) — Common deployment pitfalls and built-in diagnostic commands.
- [Kernel Parameters](./user-guide/kernel-parameters.md) — Required Linux 6.13+ Kconfig options, cgroup v2 delegation, and sysctls.
- [Run as a Daemon](./user-guide/run-as-daemon.md) — systemd, Docker, and OpenRC deployments.
- [NixOS & Flake Deployment](./user-guide/nixos.md) — First-class `flake.nix`, `services.kaguya`, and declarative out-of-tree plugin builds.
- [Reload & Suspend](./user-guide/reload-and-suspend.md) — Live configuration reloads, suspension, and same-PID binary replacement.
- [Build from Source](./user-guide/build-by-yourself.md) — Toolchain setup, `Makefile` variables, static musl builds, and external Go plugins.

### Configuration Reference

- [Routing & Outbound Groups](./configuration/routing.md) — `routing`, `policy`, `interface`, `rule_set`, matchers, `group`, and `client` sets.
- [Flow Controls & Destination Rules](./configuration/destination-rules.md) — Policy `rules {}`: `must`, `bump`, and `dnat(...)`.
- [Modular Configuration](./configuration/separate-config.md) — Splitting configs with `include {}`.
- [State & Cache Directory](./configuration/cache-directory.md) — `/var/lib/kaguya` layout and persistence guarantees.
- [DNS Relay & Plugins](./configuration/dns.md) — Core port-53 relay, `DomainRegistry`, `dns-router`, and `dns-cache`.
- [Root CA & Certificates](./configuration/certificate.md) — Shared CA lifecycle, `kaguya ca`, and browser trust checks.
- [MITM & Go Plugins](./configuration/mitm-plugins.md) — `mitm {}`, `plugins {}`, scopes, and plugin ordering.
- [Surge Module Guide](./configuration/surge-module.md) — Loading `.sgmodule` files, tasks, storage isolation, and MAC migration.
- [Surge Compatibility Matrix](./configuration/surge-module-support.md) — Supported directives, sections, JS APIs, and runtime limits.
- [Management API](./configuration/api.md) — Unix socket and HTTPS API configuration, authentication, and endpoints.
- [API Clients & Web UI](./configuration/api-client.md) — `kaguya-client`, embedded Network Panel, and HTTPS reverse proxies.
- [Moon Observability](./configuration/observability.md) — Flow/L7/DNS telemetry, TUI, Web Observe, live inspect, and TLS keylogs.
- [Static Diagnostics (`explain`)](./configuration/explain.md) — Dry-running routes, DNS policies, and HTTP plugins without sending traffic.
- [Prometheus Metrics](./configuration/metrics.md) — Core `kaguya_*` and plugin `kaguya_plugin_*` series.

### Design & Development

- [Project Structure](./design/project-structure.md) · [API Access Control](./design/api-access-control.md) · [Observability Design](./design/observability.md) · [HTTP MITM Design](./design/mitm-http.md) · [Outbound Connectivity](./design/outbound-connectivity.md) · [Process Replacement](./design/process-replacement.md)
- [Contributing](./development/contribute.md) · [Commit Conventions](./development/commit-msg-guide.md) · [Testing & Benchmarks](./development/testing-and-performance.md) · [Surge Architecture Boundaries](./development/surge-compatibility.md)
