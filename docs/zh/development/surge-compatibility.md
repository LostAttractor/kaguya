# Surge 兼容性架构边界

[English](../../en/development/surge-compatibility.md) | [简体中文](./surge-compatibility.md)

Kaguya 将 Surge `.sgmodule` 实现为遵循 `component/plugin` 契约的**受控插件实例**，绝不允许脚本兼容层破坏内核 eBPF 直连快路径。

## 四项核心架构不变式

1. **内核直连快路径优先**：
   - 模块中的 `[MITM]` 主机列表、`[Rule]` 与 `[Host]` 仅编译为精确限定域名/IP 与端口的捕获条件。
   - 缺少 DNS 证据时绝不退化为拦截全量 80/443 端口流量，无关 `direct` 连接始终 100% 留在 eBPF 内核态。
2. **明确的路由裁决归属**：
   - `[Rule]` 中的前置 `REJECT` 可在模块作用域内提前拦截请求；但常规 `[Rule]` 出站指向（如 `DIRECT` 或具名出站组）优先级**低于** Kaguya 显式 `routing {}` 规则，且不会劫持脚本自身发出的 `$httpClient` / `fetch` 子请求（子请求遵循自身显式 `policy` 或守护进程路由）。
3. **宿主独占连接与内存生命周期**：
   - TLS 加解密、HTTP/1.1、HTTP/2、HTTP/3 帧编解码、连接池复用以及 `pkg/membuffer` 正文内存预留完全由宿主 `component/mitm` 掌控。
   - QuickJS-NG 虚拟机与 Node.js 工作进程仅在 `max_body_size` 与 `memory_limit` 硬限内接收受控快照并返回结构化修改结果，不持有底层原始套接字。
4. **明确不纳入的范围**：
   - 逐连接/逐包的 `type=rule` JS 选路脚本（会迫使全量流量进用户态，违背 eBPF 分流目标）、依赖特定操作系统的 `event` / `subnet` / `wireguard` 段落以及 Apple 平台专属 UI 扩展不在支持范围内。
