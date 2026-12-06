# Moon Observability Architecture

[English](./observability.md) | [简体中文](../../zh/design/observability.md)

## Collection & Bounded State Model

Moon aggregates four correlated telemetry streams inside fixed-capacity in-memory rings without unbounded heap growth or disk writes:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/moon-observability-dark.svg">
  <img alt="Moon & Pancake Observability Architecture" src="../../assets/moon-observability.svg" width="100%">
</picture>

- **Active & historical flow table**: Tracks active userspace flows (and optional eBPF direct-flow lifecycle events when `kernel_flow_events` is enabled) plus a ring of `observability.flow_history_size` completed flows.
- **DNS & L7 rings**: Correlates DNS exchanges (`qname`, answers, upstream, cache status, per-plugin `DNSPluginStep` traces) and opt-in MITM HTTP/1.1, HTTP/2, HTTP/3 exchanges (`flow_id`, request/response headers, optional bounded body snapshots, and structured `L7PluginStep` traces recorded via `TraceRecorder`).
- **In-memory TLS keylog ring**: Retains NSS `SSLKEYLOGFILE` secrets indexed by `flow_id`, `conn_id`, and `client_random` within `keylog.max_entries` and `keylog.retention`, supporting backfill + live tailing (`observe keylog pull`).

## Reload Survival & Privacy Boundaries

- **Admin-only access**: Every `/api/moon/*` endpoint requires `admin` authorization; browser tab caches (`sessionStorage` under `kaguya.observe.v1/*`) are scoped to the authenticated session HMAC and cleared on logout or access loss.
- **Default redaction**: Sensitive HTTP authentication and cookie headers are redacted at capture time unless explicitly overridden by an administrator.
- **Across reloads & replacement**: Moon capture settings and active keylog streams are preserved across configuration reloads and prepared cleanly across same-PID replacement.
