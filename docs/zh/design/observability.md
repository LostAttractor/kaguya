# Moon 可观测性架构设计

[English](../../en/design/observability.md) | [简体中文](./observability.md)

## 数据采集与有界环形存储模型

Moon 在固定容量的内存环形缓冲区中融合四路遥测信号，不产生无界堆增长或隐式磁盘写入：

```mermaid
flowchart LR
  BPF["eBPF RingBuf（可选内核直连流与 SNI 事件）"] --> Hub["Moon 核心汇聚器"]
  CP["用户态 TCP / UDP 转发层"] --> Hub
  DNS["DNS 插件链与 DomainRegistry"] --> Hub
  MITM["MITM 七层抓包器 + TLS Keylog"] --> Hub
  Hub --> SSE["POST /api/moon/stream（支持游标续传的 SSE 流）"]
  Hub --> Query["多维聚合查询与 HAR/JSONL/CSV 导出"]
```

- **活跃连接表与历史流环**：实时维护活跃连接状态（开启 `kernel_flow_events` 时同步消费 eBPF 直连建连/关闭事件），并在关闭后归档至容量为 `observability.flow_history_size` 的完成流环形队列。
- **DNS 与七层报文关联**：通过流 ID、源设备与时间窗口关联 DNS 解析记录和按需捕获的 HTTP/1.1、HTTP/2、HTTP/3 事务（含请求/响应头、受预算限制的正文快照及插件改写摘要）。
- **内存级 TLS 密钥环**：按 `flow_id`、`conn_id` 与 `client_random` 索引保留 `keylog.max_entries` 与 `keylog.retention` 窗口内的 TLS 1.2/1.3 密钥，支持历史回填加实时流式拉取（`observe keylog pull`）。

## 权限隔离与热重载保持

- **严格管理员边界**：所有 `/api/moon/*` 路由均强制校验 `admin` 角色；前端标签页级缓存（`sessionStorage` 下的 `kaguya.observe.v1/*`）绑定当前管理员会话作用域并在登出或失权时自动清空。
- **采集期默认脱敏**：捕获 HTTP 头部时默认抹除认证令牌与 Cookie 值（除非管理员显式关闭脱敏）。
- **跨热重载延续**：动态开启的抓包域名和 TLS 密钥捕获配置在常规热重载与进程替换期间保持连续有效。
