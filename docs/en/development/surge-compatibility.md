# Surge Compatibility Architecture Boundaries

[English](./surge-compatibility.md) | [简体中文](../../zh/development/surge-compatibility.md)

Kaguya implements Surge `.sgmodule` compatibility as an **isolated `component/plugin` guest** rather than letting module semantics dictate core kernel routing.

## Core Architectural Invariants

1. **Kernel fast-path preservation**:
   - Module `[MITM]` hostnames and `[Rule]` / `[Host]` declarations compile strictly into scoped domain/IP capture predicates.
   - Missing DNS evidence never degrades into capturing all port-80/443 traffic; unrelated `direct` connections remain 100% inside eBPF.
2. **Explicit routing ownership**:
   - Pre-matching `REJECT` rules in `[Rule]` can block admitted module requests early, while ordinary `[Rule]` outbound directives (`DIRECT` or named Kaguya groups) have **lower priority** than explicit Kaguya `routing {}` rules and never hijack `$httpClient` / `fetch` subrequests (which follow their own `policy` or daemon routing).
3. **Host-owned connection & body lifetimes**:
   - TLS termination, HTTP/1.1, HTTP/2, and HTTP/3 framing, connection pooling, and `pkg/membuffer` memory accounting belong to `component/mitm`, not the JS VM.
   - QuickJS-NG VMs and Node.js workers receive copied/snapshot inputs under `max_body_size` and `memory_limit` and return structured mutations; neither runtime holds raw sockets or unbounded Go pointers.
4. **Intentional non-goals**:
   - Packet-level `type=rule` JS evaluation on every L3/L4 flow (would defeat eBPF kernel splitting), OS-specific `event` / `subnet` / `wireguard` sections, and Apple UI extensions are intentionally out of scope.
