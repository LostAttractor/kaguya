# HTTP/1.1、HTTP/2 与 HTTP/3 MITM 管线设计

[English](../../en/design/mitm-http.md) | [简体中文](./mitm-http.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/mitm-plugin-chain-dark.svg">
  <img alt="MITM 准入与插件中间件链" src="../../assets/mitm-plugin-chain.svg" width="100%">
</picture>

## 单主机叶证书签发与上下游 TLS 边界

- **按需单域名短效叶证书**：对获准拦截的 TLS 与 QUIC（`h3`）连接，`component/ca` 在内存中即时签发仅包含当前单一 SNI/IP 的短效叶证书（最长 24 小时，256 条 LRU 缓存），绝不探测上游证书复制多域名 SAN，且下游禁用 TLS Session Ticket 与 0-RTT，防止跨站复用越权。
- **上游标准证书校验**：向目标发起的 TLS/QUIC 握手独立执行完整服务端证书校验，绝不将客户端声明的 `Host` 当作上游可信身份证明。

## 三协议统一语义与多域名解复用

- **HTTP/1.1、HTTP/2 与 HTTP/3 同构契约**：三套协议共享同一套 `component/plugin` `HTTPExchange` 模型。HTTP/3 借助定制 `quic-go` 的非阻塞 `TryReadEOF` 接口，既能为确认无正文的请求准确保留 `Content-Length: 0`，又能让流式大上传无需等待 FIN 即刻向后端转发。
- **多 Authority 精确分流**：单条复用的 H2/H3 连接最多缓存 32 条按 `:authority` 构建的插件链；不在插件作用域内的域名零开销绕过全部插件钩子。命中插件作用域的异域 `:authority` 仅在原始 SNI 已通过 CA 校验的上游叶证书 SAN 覆盖目标域名时复用原上游连接（首批并发流会等待该次上游 TLS 握手完成）；若首流时尚未观测到原证书（`authority_cert_unobserved`）或原证书 SAN 未覆盖目标域名（`authority_not_authoritative`），则不返回 `421`，而是按目标 `:authority` 独立路由并校验其自身上游 TLS 证书（缓存在连接池中并记录 `mitm_authority_isolated`），在防止跨源凭据泄露的同时避免破坏不会重试 `421` 的客户端。跨主机名 HTTP/1、跨端口或协议降级请求仍直接返回 `421 Misdirected Request`。
- **安全连接重试**：上游连接池按客户端与完整拨号计划隔离，通过完整快照或最多 64 KiB 的受预算前缀录制，仅在幂等安全前提下自动重试失效的空闲上游连接。

## 先预留后分配的正文内存预算（`pkg/membuffer`）

消息体快照、替换、`HTTPExchange.Respond` 构造的合成响应体以及 HTTP/gRPC 解压缩工作区（`component/plugin/codec`）均从全局 `mitm.buffer_memory_limit`（默认 `256MiB`）中先预留额度再分配内存。无法预留响应体所需额度时，`Respond` 返回错误。`membuffer.View` 通过显式引用计数即时回收。
