# Project Structure & Package Boundaries

[English](./project-structure.md) | [简体中文](../../zh/design/project-structure.md)

## Repository Layout

| Directory | Responsibility |
| --- | --- |
| `cmd/` | Daemon CLI (`kaguya`), standalone client (`cmd/kaguya-client`), and build/audit code generators (`kaguya-plugin-gen`, `kaguya-bpf-pack`, `kaguya-routing-abi`, `kaguya-ebpf-audit`) |
| `control/` & `control/kern/` | eBPF C programs (`tproxy.c`, `bridge_rx.c`, `routing_*.h`), `kaguyans` Netkit/TCX management, `DomainRegistry`, DNS relay, TCP/UDP relay, and Moon data collection |
| `trace/` & `trace/kern/` | Optional kprobe packet lifecycle tracer (`kaguya trace`) |
| `component/` | Reusable domain subsystems: `ca`, `clientset`, `mitm`, `network`, `outbound`, `plugin`, `pluginhost`, `routing`, `settings`, `sniffing` |
| `plugins/` | First-party compiled Go plugins (`surge`, `dns-router`, `dns-cache`) |
| `api/` & `client/` | Daemon-free REST/SSE types, HTTP client (`api/client`), shared CLI commands (`client/cli`), and terminal UI (`client/tui`) |
| `internal/` | Private daemon wiring (`daemon`, `apiserver`, `webui`, `handoff`, `routingabi`, `kernel`, `compiledplugins`, `http2`) |
| `pkg/` | Standalone libraries (`config_parser`, `outbound`, `proxylink`, `dnscache`, `dnswire`, `geodata`, `geoip`, `membuffer`, `trie`, `clitable`) |
| `web/` | TypeScript / React / Kumo frontend application and Chromium browser test suite |
| `nix/` & `examples/` | Nix package/module/VM tests and modular `.kaguya` / Surge examples |

## Enforced Dependency Boundaries

`make check-boundaries` and `make client-test` enforce strict one-way layering:

```mermaid
flowchart TD
  CLI["cmd/kaguya-client & client/*"] --> API["api & api/client"]
  Daemon["internal/daemon"] --> Control["control/*"]
  Daemon --> APIServer["internal/apiserver"]
  Daemon --> Plugins["plugins/* (via internal/compiledplugins)"]
  Control --> Component["component/{mitm,outbound,routing,pluginhost}"]
  Plugins --> Contract["component/plugin & pkg/*"]
  Component --> OutboundLib["pkg/outbound, pkg/membuffer, pkg/config_parser"]
```

- **`control` isolation**: `control` never imports `internal/daemon`, `internal/apiserver`, `internal/webui`, `api/client`, or concrete `plugins/*`.
- **`internal/apiserver` isolation**: Depends on typed `api` interfaces rather than `control`, `plugins/*`, or `internal/daemon`.
- **Plugin contract isolation**: `component/plugin` imports only leaf packages (`api`, `client/plugincli`, `pkg/config_parser`, `pkg/dnswire`, `pkg/membuffer`, `common/fileio`), keeping external plugins decoupled from daemon internals.
- **Standalone client isolation**: `api/*` and `client/*` build with `CGO_ENABLED=0` and cannot import `control`, `config`, or `component/*`.
