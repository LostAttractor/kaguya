# Kaguya

[![Build](https://github.com/LostAttractor/kaguya/actions/workflows/build.yml/badge.svg)](https://github.com/LostAttractor/kaguya/actions/workflows/build.yml)
[![Test](https://github.com/LostAttractor/kaguya/actions/workflows/test-status.yml/badge.svg)](https://github.com/LostAttractor/kaguya/actions/workflows/test-status.yml)
[![License: AGPL-3.0-only](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](./LICENSE)
[![Linux 6.13+](https://img.shields.io/badge/Linux-6.13%2B-2563eb.svg)](./docs/en/how-it-works.md)
[![NixOS Flake](https://img.shields.io/badge/NixOS-Flake-5277C3.svg)](./docs/en/user-guide/nixos.md)

**English** | [简体中文](./README.zh.md)

A transparent network proxy and programmable L7 gateway built on **Linux 6.13+ eBPF**.

Kaguya keeps direct traffic inside the Linux kernel while selectively handing proxied flows, DNS, and opted-in HTTP/1.1–H3 MITM traffic to userspace — with full-stack observability across CLI and Web, authentic non-Fake-IP domain routing, and zero-drop hot reload.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/data-plane-dark.svg">
  <img alt="Kaguya Data Plane Architecture" src="./docs/assets/data-plane.svg" width="100%">
</picture>

---

## Features

### Programmable L7 MITM: Native Go Plugins & Surge `.sgmodule`

Kaguya supports transparent gateway-side MITM across **HTTP/1.1, HTTP/2, and HTTP/3 (QUIC)**. Interception applies only when a client device and target host are explicitly opted in; everything else bypasses without touching TLS.

- **Surge `.sgmodule` support**: Load Surge modules directly for URL/Header rewrites, Map Local, HTTP/DNS scripts, cron jobs, and per-LAN-device isolated `$persistentStore`, backed by an embedded **QuickJS** VM or a cgroup-bounded **Node.js** worker.
- **Native Go Plugin SDK**: For binary or streaming workloads (Protobuf/gRPC, media streams), [`component/plugin`](./component/plugin/README.md) provides a typed Go middleware interface with upfront memory-budget accounting.
- **Built-in & out-of-tree plugins**:
  - **Built-in (`plugins/`)**: `surge` (`.sgmodule` runtime), `dns-router` (DoH/DoT/DoQ/DoH3 split-DNS), and `dns-cache` (egress-aware upstream cache).
  - **[`kaguya-mitm-youtube`](https://github.com/LostAttractor/kaguya-mitm-youtube)** — Native Go YouTube H2/H3 & UMP streaming ad-filtering plugin.
  - **[`kaguya-mitm-bilijump`](https://github.com/LostAttractor/kaguya-mitm-bilijump)** — Native Go Bilibili sponsor-segment detection and skipping plugin.

![Programmable L7 MITM live pipeline demo](https://kaguya-assets.lostattractor.net/demos/v2/demo-mitm-l7.webp)

### Moon ...And Pancake! — Unified CLI & Web Observability

Powered by **Moon** — *...and **Pancake**!* — both the terminal interface and the embedded Web UI expose the same core observability workflows:

- **Web Console (`Pancake`) & Terminal UI (`kaguya ui`)**: The embedded Cloudflare Kumo Web console provides live device-to-destination topology, an interactive 2D/3D global traffic map, and multi-dimensional rankings; the interactive terminal UI (`kaguya ui`, defaulting to lightweight Control/Overview and loading Flows, L7, DNS, Stats, and Topology on demand via `--view` or hotkeys) delivers the same core workspaces — both sharing unified filtering (`outbound:proxy -country:CN` or full Kaguya routing expressions).
- **On-Demand HTTPS / H2 / H3 Inspection (`observe inspect`)**: Capture L7 request/response headers and bodies for specific hosts at runtime without editing config or restarting. Sensitive headers (`Authorization`, `Cookie`, API keys) are redacted by default, and captures export to **HAR, CSV, or JSONL**.
- **Zero-Disk Wireshark Decryption (`observe keylog`)**: Stream live TLS 1.2/1.3 session secrets directly from memory into Wireshark without writing key files to router storage.
- **Route Dry-Run (`kaguya explain`)**: Query the running daemon against any URL, domain, IP, or client MAC to inspect the exact policy, DNAT, DNS, and MITM plugin match without sending target traffic or mutating state.

**Pancake Web Console** (live topology, 3D/2D global traffic map, L7 MITM inspection & mutations, and route dry-run):

[![Pancake Web Console live demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web-preview.webp)](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web.webp)

**Moon Interactive TUI (`kaguya ui --view flows`)** (live flows, quick filtering, decrypted HTTP/3 MITM timings & plugins, DNS, and stats):

![Moon Interactive TUI demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-moon-tui.webp)

### High Availability, Failover & Continuous Health Observation

Outbound groups pair continuous probing with live transport-session health signals for fast failover and clean recovery:

- **Per-mode health & live session observation**: Tracks availability and latency independently across `tcp4`, `tcp6`, `udp4`, and `udp6`. Adaptive probing (`check_interval` with backoff up to `check_interval_max`) works alongside live transport session observation (`pkg/outbound/netproxy`), which separates single-stream application errors from real transport loss and triggers immediate failover/rediscovery without tearing down healthy sibling streams.
- **Anti-flapping hysteresis & rule-level failover**: Latency policies (`min_moving_avg`, `min`, `min_avg10`) switch only when a challenger beats the active node beyond `check_tolerance`; `failover` promotes higher-priority nodes back only after `failure_recovery` continuous health. Groups or rules with `skip_while_noalive` automatically fall through to subsequent routing rules when no alive node remains.
- **Kernel connectivity map & scoped fallback recovery**: Group availability is synced directly to eBPF (`outbound_connectivity`). With `no_connectivity_behavior: direct`, eBPF stamps a generation-scoped fallback lease onto temporary direct flows so recovery (`route_change_behavior: close`) cleanly retires only those fallback connections without disturbing normal direct traffic.

**CLI Diagnostics & HA Health (`kaguya explain route` & `kaguya status --recent`)**:

![CLI route explain and HA status demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-cli-explain.webp)

### Preserving Standard Network & Protocol Semantics

Transparent gateways sit on the data path of every device on a network. Shortcuts like synthetic Fake-IPs, blind TLS certificate mirroring, or pulling every connection into userspace often break real apps in subtle ways (`dig`/`ping` results, certificate pinning, custom QUIC/WebRTC stacks, game consoles, or shared CDN IPs).

Kaguya preserves standard network, DNS, and HTTP/TLS semantics through the following design choices:

- **Authentic DNS domain routing (no Fake-IP)**: Devices always receive real upstream `A`/`AAAA` answers. As DNS responses pass through Kaguya, a WAL-persisted **`DomainRegistry`** records real `IP ↔ domain` bindings and syncs them into kernel eBPF maps across restarts. Proxied and inspected flows cross-check TLS SNI / HTTP `Host` (`sniff_verify_mode`) so shared CDN IPs do not misroute.
- **Strict TLS & HTTP/1.1–H3 fidelity**: MITM signs short-lived single-host ECDSA leaf certificates on demand without probing upstream servers for multi-domain SANs, disables downstream TLS session tickets and 0-RTT, verifies upstream certificates independently of client `Flow.Host`, rejects cross-host HTTP/1 requests with `421 Misdirected Request`, and preserves `Content-Length: 0` and streaming uploads on HTTP/3.
- **Bounded memory & loop prevention**: Buffered HTTP/gRPC bodies and decompression codecs reserve bytes upfront against a shared `membuffer.Budget` (default 256 MiB), and built-in loop protection (`SO_MARK` + `daemon_identity_map`) prevents outbound proxy dials from re-entering interception.

### Live Hot Reload, Same-PID Replacement & Crash Safety

- **Config hot reload (`kaguya reload`)**: Validates and prepares updated configs, subscriptions, Geo data, and Surge modules before switching live state. Unchanged connections, `dns-cache`, and `DomainRegistry` entries survive intact; if preflight fails, running traffic is unaffected.
- **Same-PID binary replacement (`kaguya reload --replace`)**: When the `kaguya` binary on disk is upgraded (or specified via `--binary`), Kaguya preflight-checks the new ELF, seals config/resource inputs into a read-only `memfd`, pins active BPF links under `/sys/fs/bpf/kaguya/guards/`, and replaces itself in place via `execve` under the same PID — preserving systemd supervision and active connections with zero packet drop.
- **Suspend & clean session cutover**: Run `kaguya suspend` to temporarily detach eBPF interception while keeping the daemon and management API up (recover with `kaguya reload`), or pass `--abort` to `reload` / `suspend` when you want established connections dropped immediately for a clean cutover.
- **Seamless crash fallback or isolation (`unexpected_exit_behavior`)**: If the daemon terminates unexpectedly (`SIGKILL` or a fatal crash) while eBPF programs are attached, a kernel exit tracepoint detects the exit immediately and transitions managed traffic to `global.unexpected_exit_behavior` — either seamlessly degrading to kernel-native direct forwarding (`bypass`, fail-open) or blocking managed outbound traffic (`block`, fail-closed) to avoid traffic leaks or silent black holes.

---

## Quick Start

> **Requirement**: Linux **6.13+** (`x86_64` or `aarch64`). Run `sudo kaguya check-kernel` anytime to verify kernel capabilities without modifying system state.

### Standard Linux

```sh
# 1. Copy the starter config (modular add-ons live in examples/)
sudo install -d -m 0755 /etc/kaguya /var/lib/kaguya
sudo cp example.kaguya /etc/kaguya/config.kaguya
sudo chmod 0600 /etc/kaguya/config.kaguya

# 2. Validate config and start Kaguya
sudo kaguya validate -c /etc/kaguya/config.kaguya
sudo kaguya run -c /etc/kaguya/config.kaguya

# 3. In another terminal, dry-run a routing decision and open the interactive console
sudo kaguya explain route https://example.com --resolve
sudo kaguya ui
```

### NixOS (Flake)

Kaguya maintains a [`flake.nix`](./flake.nix) providing `nixosModules.default` (`services.kaguya`), GeoIP/GeoSite wiring, and declarative `package.override` support for out-of-tree Go plugins:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # Use git+https with ?submodules=1 so Nix fetches pinned eBPF & QUIC submodules.
    # Keep kaguya's own locked nixpkgs so its Go 1.27 / pnpm dependency hashes match.
    kaguya.url = "git+https://github.com/LostAttractor/kaguya?submodules=1";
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

See the **[NixOS & Flake Guide](./docs/en/user-guide/nixos.md)** for declarative out-of-tree plugin builds and module options.

### Build from Source

```sh
git clone --recurse-submodules https://github.com/LostAttractor/kaguya.git
cd kaguya
nix-shell --run make
```

Without Nix, see [Build from Source](./docs/en/user-guide/build-by-yourself.md) and the modular examples in [examples/](./examples/README.md).

---

## TODO

- [ ] **OpenWRT support**: Packaging, init/UCI integration, and router target builds for OpenWRT.
- [ ] **Traffic & security auditing**: Structured audit logs, policy-compliance checks, and long-term queryable audit trails built on top of Moon.
- [ ] **Observability enhancements**: Richer L4/L7 latency/error telemetry and diagnostic views across CLI/TUI and Pancake Web UI.
- [ ] **Plugin tooling & ecosystem**: Smoother out-of-tree plugin packaging and additional L7 middleware plugins.

---

## Documentation

Complete bilingual documentation lives in **[English (`docs/en/`)](./docs/en/README.md)** and **[简体中文 (`docs/zh/`)](./docs/zh/README.md)**:

- **Deployment & Operations**: [How It Works](./docs/en/how-it-works.md) · [NixOS & Flake](./docs/en/user-guide/nixos.md) · [systemd / Docker / OpenRC](./docs/en/user-guide/run-as-daemon.md) · [Reload & Process Replacement](./docs/en/user-guide/reload-and-suspend.md) · [Troubleshooting](./docs/en/troubleshooting.md)
- **Configuration**: [Routing & Groups](./docs/en/configuration/routing.md) · [Modular `include`](./docs/en/configuration/separate-config.md) · [DNS & `DomainRegistry`](./docs/en/configuration/dns.md) · [Root CA & MITM](./docs/en/configuration/certificate.md) · [Surge Modules](./docs/en/configuration/surge-module.md) · [API & Web Panel](./docs/en/configuration/api.md) · [Moon Observability](./docs/en/configuration/observability.md) · [`explain` Diagnostics](./docs/en/configuration/explain.md)
- **Architecture & SDK**: [Go Plugin SDK](./component/plugin/README.md) · [HTTP MITM Design](./docs/en/design/mitm-http.md) · [Observability Design](./docs/en/design/observability.md) · [Outbound Connectivity](./docs/en/design/outbound-connectivity.md) · [Process Replacement](./docs/en/design/process-replacement.md) · [Proxy Protocols](./docs/en/proxy-protocols.md)

## Star History

<a href="https://star-history.com/#LostAttractor/kaguya&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date&theme=dark">
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date">
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=LostAttractor/kaguya&type=Date" width="100%">
  </picture>
</a>

## License & Acknowledgments

Kaguya is licensed under the **GNU Affero General Public License v3.0 only** (`AGPL-3.0-only`); see [LICENSE](./LICENSE) and [NOTICE](./NOTICE).

- Copyright (c) 2025-2026, ChaosAttractor (`<root@lostattractor.net>`)
- Early kernel/proxy foundation portions carry Copyright (c) 2022-2025, daeuniverse Organization (`<dae@v2raya.org>`).

Kaguya originally started as a fork of [daeuniverse/dae](https://github.com/daeuniverse/dae), and has since been substantially rewritten and expanded into an independent project. Sincere thanks to the `dae` authors and contributors for pioneering eBPF-based transparent proxying on Linux and laying the early foundation that made this work possible.

Thanks as well to the open-source projects Kaguya builds on, including [cilium/ebpf](https://github.com/cilium/ebpf), [quic-go](https://github.com/quic-go/quic-go), [buke/quickjs-go](https://github.com/buke/quickjs-go), and [cloudflare/kumo](https://github.com/cloudflare/kumo).
