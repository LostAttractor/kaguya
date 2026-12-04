# Surge 模块兼容性参考

[English](../../en/configuration/surge-module-support.md) | [简体中文](./surge-module-support.md)

本文列出 Kaguya 内置 `surge` 插件支持的 `.sgmodule` 指令、段落、JavaScript 运行时 API，以及与 Apple 平台原版 Surge 的行为差异与安全边界。

## 指令与配置段支持矩阵

| 特性 | 支持状态 | 行为与差异说明 |
| --- | --- | --- |
| `#!name`、`#!desc`、`#!arguments` | 支持 | 支持 `{{{key}}}` 字面量替换及配置块 `argument {}` 覆盖 |
| `#!system`、`#!requirement`、`//!REQUIREMENT` | 支持 | 运行环境固定求值为 `SYSTEM='linux'`，`CORE_VERSION` 视为满足；仅限 iOS/macOS 的模块自动安全跳过 |
| `[General]` | 部分支持 | 支持 `use-local-host-item-for-proxy`（`true`/`false`）；其余系统级开关忽略 |
| `[MITM]` | 支持 | 支持 `%APPEND%` / `%INSERT%`、`*` 与 `?` 通配符、`-` 排除项及自定义端口（如 `:8443`、`:0`） |
| `[Host]` | 支持 | 支持静态 IPv4/IPv6、域名别名、`server:IP[:port]`、加密 `server:https://...`（配合 `dns-router`）、`system`/`syslib`、`script:<name>` 及纯 IP 到 IP 映射 |
| `[URL Rewrite]` | 支持 | 支持 `header`（透明改写上游请求 URL）、`302`、`307`、`reject`、`reject-200`、`reject-img`、`reject-dict`、`reject-array` |
| `[Header Rewrite]` | 支持 | 支持 `http-request` / `http-response` 下的 `header-add`、`header-del`、`header-replace`、`header-replace-regex` |
| `[Body Rewrite]` | 支持 | 支持请求/响应正则文本替换及 `http-request-jq` / `http-response-jq`（基于独立 cgroup v2 内存隔离的内置 `gojq` 工作池） |
| `[Map Local]` | 支持 | 支持 `data-type=file`、`text`、`tiny-gif`、`base64` 及自定义 `status-code`、`headers` |
| `[Rule]` | 作用域内支持 | 支持 `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-KEYWORD`、`USER-AGENT`、`URL-REGEX`、`IP-CIDR`、`IP-CIDR6`、`RULE-SET`、`DOMAIN-SET`、`AND`/`OR`/`NOT` 指向 `DIRECT`、`REJECT*` 或 Kaguya 出站组 |
| `[Script]` | 支持 | 支持 `http-request`、`http-response`、`dns`、`cron`、`generic`（不支持 `rule`、`event`、`wireguard`、`subnet`） |

## JavaScript 运行时 API

- **上下文全局变量**：`$environment`（含 `system: "linux"`、`"kaguya-runtime": "quickjs" | "nodejs"`、`"kaguya-version"`、`"kaguya-build"`）、`$script`（`{ name, startTime, type }`）、`$argument`、`$request`（`{ id, url, method, headers, body }`）、`$response`（`{ status, headers, body, trailers, h2_trailers }`）、`$domain`。
- **结束回调（`$done`）**：
  - `http-request`：`$done({})` 原样放行；`$done({ url, method, headers, body })` 修改发往上游的请求；`$done({ response: { status, headers, body, trailers } })` 直接合成并返回本地响应；无参 `$done()` 中止连接。
  - `http-response`：`$done({ status, headers, body, trailers })` 修改响应（`trailers: {}` 清空尾部头）。
  - `dns`：`$done({ address, addresses, server, servers, ttl })`。
  - `cron` / `generic`：`$done(可选返回值)` 结束任务（`generic` 最多保留 4 KiB 输出供状态查询）。
- **网络请求（`$httpClient` 与 `fetch`）**：
  - `$httpClient.get|post|put|delete|head|options|patch`：支持 `url`、`headers`、`body`、`timeout`、`policy`、`auto-redirect`（禁止 HTTPS 降级至 HTTP）、`auto-cookie`、`binary-mode` 及 `insecure`（仅在实例显式开启 `allow_insecure: true` 时生效）。
  - 标准风格缓冲 `fetch(input, init)`：内置 `Headers`、`Request`、`Response`、`AbortController`、`AbortSignal.timeout()` 及扩展字段 `policy`。
- **存储与工具 API**：`$persistentStore.read(key)` / `write(val, key)`、`$notification.post(title, subtitle, body)`（保存在有界内存环中，可通过 `kaguya plugins surge status -v` 查看）、`console.log|info|debug|warn|error`、Web Crypto（`crypto.subtle`、`crypto.getRandomValues`、`crypto.randomUUID`）、`TextEncoder`/`TextDecoder`、`URL`/`URLSearchParams`、`atob`/`btoa` 与 `setTimeout`。

## 资源预算与有意差异

- **升级与分段响应保护**：`101` 协议升级连接与 `206 Partial Content` 范围响应不执行正文改写和 `requires-body` 注入，避免破坏断点续传数据流。
- **确定性资源边界**：正则回溯步数、并发槽位（`max_concurrent_scripts`）、单消息体上限（`max_body_size`）、引擎内存（`memory_limit`）以及宿主共享缓冲池（`mitm.buffer_memory_limit`）均受严格硬限保护。
