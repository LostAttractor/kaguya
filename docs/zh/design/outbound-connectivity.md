# 出站连通性探测、选路与降级恢复

[English](../../en/design/outbound-connectivity.md) | [简体中文](./outbound-connectivity.md)

## 四象限协议族健康模型与 Happy Eyeballs

每个出站组（`group`）按 `tcp4`、`tcp6`、`udp4`、`udp6` 四个传输维度独立维护节点健康状态与延迟评分：

```mermaid
stateDiagram-v2
  [*] --> Probing: 启动 / 热重载
  Probing --> Healthy: 探测成功并记录 RTT
  Probing --> Unavailable: 组内候选全部不可达
  Healthy --> Healthy: 周期巡检 (check_interval)
  Healthy --> Unavailable: 实际转发故障 / 巡检失败
  Unavailable --> Healthy: 指数退避重试 (1s .. check_interval_max)
```

- **防抖迟滞与主备切换**：延迟策略（`min_moving_avg`、`min`、`min_avg10`）仅在新候选节点优势超过 `check_tolerance` 时才切换，避免临界抖动；`failover` 策略仅在更高优先级节点持续健康满 `failure_recovery` 后才执行回切。
- **会话级故障隔离**：HTTP/2、QUIC 与多路复用连接池（`pkg/outbound/netproxy`）严格区分单流业务错误与底层物理通道断连，仅在真实路径失效时触发快速重探测。

## 内核连通性同步与降级租约令牌

各出站组的四维健康状态实时同步至 eBPF 的 `outbound_connectivity` 映射表：

- 当组内无可用节点且配置了 `no_connectivity_behavior: direct` 时，eBPF 为临时降级直连的新连接打上带代次号的 **fallback 令牌**。
- 当节点恢复可用且配置了 `route_change_behavior: close` 时，推进令牌代次即可精确终止降级期间建立的临时直连流，不影响原本命中 `direct` 规则的正常连接。
