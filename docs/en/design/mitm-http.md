# HTTP/1.1, HTTP/2 & HTTP/3 MITM Pipeline

[English](./mitm-http.md) | [简体中文](../../zh/design/mitm-http.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/mitm-plugin-chain-dark.svg">
  <img alt="MITM Admission and Plugin Chain" src="../../assets/mitm-plugin-chain.svg" width="100%">
</picture>

## Single-Host Leaf Certificates & TLS Security

- **On-demand single-host leaves**: For admitted TLS and QUIC (`h3`) connections, `component/ca` signs short-lived ECDSA leaves (max 24 hours, 256-entry LRU cache) scoped strictly to the single incoming SNI/IP—never probing upstream servers to mirror multi-domain SANs, and disabling downstream TLS session tickets and 0-RTT to prevent cross-authority state bleed.
- **Independent upstream verification**: Upstream TLS/QUIC handshakes validate normal server certificates against the actual target (or explicit rewritten URL authority); `Flow.Host` from the client is never treated as proof of upstream identity.

## Protocol Fidelity & Multi-Authority Demux

- **HTTP/1.1, HTTP/2 & HTTP/3 parity**: All three protocols share one `component/plugin` `HTTPExchange` contract. HTTP/3 runs over the forked `quic-go` (`TryReadEOF` nonblocking completion check) so empty-body requests preserve `Content-Length: 0` while streaming uploads forward immediately without waiting for FIN.
- **Per-authority isolation**: Coalesced H2/H3 connections cache up to 32 per-authority middleware chains; out-of-scope authorities bypass all plugin hooks. Plugin-scoped coalesced authorities reuse the original upstream connection only when covered by the CA-verified upstream leaf certificate's SANs for the connection's original SNI (concurrent initial streams wait for that upstream TLS handshake). When the original certificate is unobserved on a first-stream coalesced request (`authority_cert_unobserved`) or its SANs do not cover the target (`authority_not_authoritative`), Kaguya routes and TLS-verifies the target `:authority` on its own pooled upstream connection instead of returning `421` (logged as `mitm_authority_isolated`), preventing cross-origin credential leaks without breaking non-retrying clients. Mismatched schemes, port changes, and cross-host HTTP/1 requests still return `421 Misdirected Request`.
- **Safe transport retries**: Unrewritten upstream pools are isolated per client connection and keyed by full dial plan, supporting safe retry on stale upstream sockets via snapshots or up to 64 KiB of budget-accounted prefix recording.

## Reservation-First Body Memory Budgets (`pkg/membuffer`)

Buffered snapshots, replacements, synthetic bodies created by `HTTPExchange.Respond`, and HTTP/gRPC decompression workspaces (`component/plugin/codec`) reserve bytes upfront from `mitm.buffer_memory_limit` (default `256MiB`). `Respond` returns an error if it cannot reserve the body. Every `membuffer.View` is explicitly reference-counted and closed deterministically without waiting for Go garbage collection.
