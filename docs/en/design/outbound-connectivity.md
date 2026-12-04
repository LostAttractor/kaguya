# Outbound Connectivity, Probing & Fallback

[English](./outbound-connectivity.md) | [简体中文](../../zh/design/outbound-connectivity.md)

## Per-Mode Health & Happy Eyeballs

Each outbound `group` tracks availability and latency independently across four traffic modes (`tcp4`, `tcp6`, `udp4`, `udp6`):

```mermaid
stateDiagram-v2
  [*] --> Probing: Startup / Reload
  Probing --> Healthy: Probe RTT recorded
  Probing --> Unavailable: All candidates fail
  Healthy --> Healthy: Periodic check (check_interval)
  Healthy --> Unavailable: Path error / Probe failure
  Unavailable --> Healthy: Backoff retry (1s .. check_interval_max)
```

- **Hysteresis & failover**: Latency policies (`min_moving_avg`, `min`, `min_avg10`) switch away from the active node only when a challenger beats it by more than `check_tolerance`. `failover` promotes higher-priority nodes only after `failure_recovery` continuous health.
- **Session-level failure isolation**: Shared HTTP/2, QUIC, and multiplex pools (`pkg/outbound/netproxy`) distinguish single-stream application errors from transport session loss, triggering immediate capability rediscovery on real path failures without tearing down healthy sibling streams.

## Kernel Connectivity Map & Fallback Leases

Group mode states are published directly into eBPF's `outbound_connectivity` map:

- When all nodes in a group lose connectivity and `no_connectivity_behavior: direct` is configured (and `reroute_mode` does not require control-plane sniffing), eBPF stamps a generation-scoped **fallback token** on direct fallback flows.
- When the group recovers and `route_change_behavior: close` is set, incrementing the fallback generation in eBPF retires only those temporary fallback flows without disturbing normal direct connections.
