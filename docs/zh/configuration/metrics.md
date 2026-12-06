# Prometheus 监控指标

[English](../../en/configuration/metrics.md) | [简体中文](./metrics.md)

Kaguya 在本地 Unix Socket（`/var/run/kaguya.sock`）与 `api.listen` HTTPS 端口上统一暴露 `GET /metrics`（需要 `user_key`、`admin_key` 或已验证的 `allow_lan_anonymous` 权限），无需单独开放指标端口。为保护隐私并控制基数，指标标签绝不包含客户端 MAC、IP 或查询域名。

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

## 核心指标（`kaguya_*`）

| 指标名称 | 类型 | 说明 |
| --- | --- | --- |
| `kaguya_active_connections` | Gauge | 当前用户态活跃代理/转发连接数（按 `network` 区分） |
| `kaguya_connections_total` / `kaguya_process_connections_total` | Counter | 累计经过用户态处理的连接总数 |
| `kaguya_traffic_bytes_total` / `kaguya_process_traffic_bytes_total` | Counter | 上下位字节流量累计（`direction=tx\|rx`） |
| `kaguya_fallback_connections_total` | Counter | 触发无可用节点降级处理的连接数 |
| `kaguya_group_connections_total` / `kaguya_group_traffic_bytes_total` | Counter | 各 `outbound` 出站组的连接数与流量累计 |
| `kaguya_group_available` / `kaguya_group_available_seconds_total` | Gauge / Counter | 出站组当前可用状态与累计在线秒数 |
| `kaguya_group_unavailable_total` / `kaguya_group_selection_switches_total` | Counter | 出站组完全断连次数与节点切换次数（含 `reason`） |
| `kaguya_node_alive` / `kaguya_node_alive_seconds_total` | Gauge / Counter | 单节点存活状态与累计存活时长 |
| `kaguya_node_checks_total` / `kaguya_check_latency_seconds` / `kaguya_selection_score_seconds` | Counter / Gauge | 探测总次数、最近一次探测 RTT 与选路综合评分 |
| `kaguya_dial_duration_seconds` / `kaguya_path_errors_total` / `kaguya_relay_failures_total` | Histogram / Counter | 出站拨号耗时分布与传输错误计数 |
| `kaguya_udp_packet_drops_total` / `kaguya_udp_queue_delay_seconds` / `kaguya_mux_lane_placements_total` | Counter / Histogram | UDP 队列预算丢包、排队延迟与 `smux` 通道分配 |
| `kaguya_domain_registry_pairs` / `kaguya_domain_registry_estimated_bytes` / `kaguya_domain_registry_memory_limit_bytes` / `kaguya_domain_registry_pair_omissions_total` | Gauge / Counter | `DomainRegistry` 条目数、估算字节数、上限及超预算丢弃计数 |
| `kaguya_geo_traffic_bytes_total` | Counter | 按目标国家代码 `country` 与方向统计的流量字节 |
| `kaguya_inbound_probes_total` | Counter | WAN 侧异常入站探测拦截计数 |
| `kaguya_mitm_http_stage_duration_seconds` | Histogram | MITM HTTP 各处理阶段耗时分布 |

## 插件指标（`kaguya_plugin_*`）

所有插件指标统一携带 `plugin_type` 与 `plugin_instance` 标签。宿主会自动为每个运行中的插件实例导出以下统一指标（与 `kaguya plugins status` 共享同一套底层计数器）：

| 指标名称 | 类型 | 说明 |
| --- | --- | --- |
| `kaguya_plugin_instance_start_time_seconds` | Gauge | 插件实例构建时的 Unix 时间戳 |
| `kaguya_plugin_invocations_total` | Counter | 按 `stage`（`http`、`dns`、`dns_cache`、`dns_observer`、`dns_resolver`、`action`）与 `outcome` 统计的调用总数 |
| `kaguya_plugin_duration_seconds` | Histogram | 按 `stage` 统计的插件执行耗时分布 |
| `kaguya_plugin_worker_up` | Gauge | 实例后台工作协程运行状态（`1` 运行中，`0` 未运行或异常退出） |
| `kaguya_plugin_operations_total` | Counter | 插件通过 `OutcomeRecorder` 上报的业务操作结果计数（`operation`、`outcome`） |

官方插件额外导出的业务指标：

- **`dns-cache`**：`kaguya_plugin_dns_cache_lookups_total{result}`、`..._entries`、`..._capacity_entries`、`..._memory_bytes`、`..._memory_limit_bytes`、`..._evictions_total{reason}`——详见 [`plugins/dns-cache/README.md`](../../../plugins/dns-cache/README.md#prometheus-metrics)。
- **`dns-router`**：`kaguya_plugin_dns_router_requests_total`、`..._request_duration_seconds`、`..._upstream_attempts_total`、`..._upstream_attempt_duration_seconds`、`..._policy_decisions_total`、`..._family_suppressions_total`——详见 [`plugins/dns-router/README.md`](../../../plugins/dns-router/README.md#prometheus-metrics)。

### Surge {#surge}

`surge` 插件在 `kaguya_plugin_surge_*` 前缀下导出规则、脚本执行、并发槽位与 Node.js 工作池指标：

- 规则与跳过统计：`loaded_rules{section}`、`rule_matches_total{section,action}`、`skips_total{stage,reason}`。
- 脚本执行与并发槽位：`script_runs_total{kind,outcome}`、`script_duration_seconds{kind}`（`kind` 区分 `http-request`、`http-response`、`dns`、`cron`、`generic`）、`slot_in_use`、`slot_capacity`、`slot_wait_duration_seconds`。
- Node.js 进程池与 cgroup 内存（`SURGE_RUNTIME=nodejs`）：工作进程数、RSS/PSS 采样、cgroup 内存当前值/峰值/上限以及内核 OOM 计数。
