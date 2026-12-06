# Prometheus Metrics

[English](./metrics.md) | [简体中文](../../zh/configuration/metrics.md)

Kaguya serves Prometheus metrics at `GET /metrics` on both the local Unix socket (`/var/run/kaguya.sock`) and `api.listen` (requiring `user_key`, `admin_key`, or verified `allow_lan_anonymous`). Client MACs, client IPs, and queried domain names are never exported as metric labels.

```yaml
scrape_configs:
  - job_name: kaguya
    scheme: https
    static_configs:
      - targets: ['192.168.1.1:9080']
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/kaguya-user.key
    tls_config:
      ca_file: /etc/prometheus/kaguya-ca.pem
```

## Core Daemon Metrics (`kaguya_*`)

| Metric | Type | Labels / Purpose |
| --- | --- | --- |
| `kaguya_active_connections` | Gauge | Active userspace-relayed connections by `network` |
| `kaguya_connections_total` / `kaguya_process_connections_total` | Counter | Total connections handled in userspace |
| `kaguya_traffic_bytes_total` / `kaguya_process_traffic_bytes_total` | Counter | Upstream bytes transferred (`direction=tx\|rx`) |
| `kaguya_fallback_connections_total` | Counter | Connections using no-connectivity fallback |
| `kaguya_group_connections_total` / `kaguya_group_traffic_bytes_total` | Counter | Per-`outbound` group connection and byte totals |
| `kaguya_group_available` / `kaguya_group_available_seconds_total` | Gauge / Counter | Group availability state and cumulative uptime |
| `kaguya_group_unavailable_total` / `kaguya_group_selection_switches_total` | Counter | Outbound group outages and node switch events (`reason`) |
| `kaguya_node_alive` / `kaguya_node_alive_seconds_total` | Gauge / Counter | Per-node health state and cumulative alive duration |
| `kaguya_node_checks_total` / `kaguya_check_latency_seconds` / `kaguya_selection_score_seconds` | Counter / Gauge | Probe counts, last measured RTT, and effective selection score |
| `kaguya_dial_duration_seconds` / `kaguya_path_errors_total` / `kaguya_relay_failures_total` | Histogram / Counter | Outbound dial latency and transport error counters |
| `kaguya_udp_packet_drops_total` / `kaguya_udp_queue_delay_seconds` / `kaguya_mux_lane_placements_total` | Counter / Histogram | Packet queue budget drops, queueing delay, and `smux` lane routing |
| `kaguya_domain_registry_pairs` / `kaguya_domain_registry_estimated_bytes` / `kaguya_domain_registry_memory_limit_bytes` / `kaguya_domain_registry_pair_omissions_total` | Gauge / Counter | `DomainRegistry` size, accounted bytes, limit, and budget omissions |
| `kaguya_geo_traffic_bytes_total` | Counter | Bytes by destination ISO `country` and `direction` |
| `kaguya_inbound_probes_total` | Counter | Rejected WAN inbound probe classification counts |
| `kaguya_mitm_http_stage_duration_seconds` | Histogram | MITM HTTP request/upstream/response stage latencies |

## Plugin Metrics (`kaguya_plugin_*`)

All plugin collectors carry `plugin_type` and `plugin_instance`. The host automatically exports these per-instance metrics (backed by the same counters surfaced in `kaguya plugins status`):

| Metric | Type | Labels / Purpose |
| --- | --- | --- |
| `kaguya_plugin_instance_start_time_seconds` | Gauge | Unix timestamp when the plugin instance was built |
| `kaguya_plugin_invocations_total` | Counter | Invocations by `stage` (`http`, `dns`, `dns_cache`, `dns_observer`, `dns_resolver`, `action`) and `outcome` |
| `kaguya_plugin_duration_seconds` | Histogram | Execution latency distribution by `stage` |
| `kaguya_plugin_worker_up` | Gauge | `1` when the instance's background worker is running, `0` otherwise |
| `kaguya_plugin_operations_total` | Counter | Plugin-recorded operation outcomes by `operation` and `outcome` |

First-party plugin custom series:

- **`dns-cache`**: `kaguya_plugin_dns_cache_lookups_total{result}`, `..._entries`, `..._capacity_entries`, `..._memory_bytes`, `..._memory_limit_bytes`, `..._evictions_total{reason}` — see [`plugins/dns-cache/README.md`](../../../plugins/dns-cache/README.md#prometheus-metrics).
- **`dns-router`**: `kaguya_plugin_dns_router_requests_total`, `..._request_duration_seconds`, `..._upstream_attempts_total`, `..._upstream_attempt_duration_seconds`, `..._policy_decisions_total`, `..._family_suppressions_total` — see [`plugins/dns-router/README.md`](../../../plugins/dns-router/README.md#prometheus-metrics).

### Surge {#surge}

The `surge` plugin exports rule, script execution, concurrency slot, and Node.js worker pool series under `kaguya_plugin_surge_*`:

- Loaded rules & matches: `loaded_rules{section}`, `rule_matches_total{section,action}`, `skips_total{stage,reason}`.
- Script execution: `script_runs_total{kind,outcome}`, `script_duration_seconds{kind}` (`kind` = `http-request`, `http-response`, `dns`, `cron`, `generic`), `slot_in_use`, `slot_capacity`, `slot_wait_duration_seconds`.
- Node.js worker & cgroup pool (when built with `SURGE_RUNTIME=nodejs`): worker counts, RSS/PSS samples, cgroup memory usage/peak/limit, and OOM kill counters.
