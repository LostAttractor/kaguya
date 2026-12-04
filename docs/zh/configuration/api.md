# 管理 API 配置

[English](../../en/configuration/api.md) | [简体中文](./api.md)

Kaguya 通过统一的 HTTP/REST 与 Server-Sent Events（SSE）接口提供运行状态、节点切换、局域网设备自助分流、插件管理、静态诊断、Prometheus 指标与 Moon 实时可观测性能力。

- **OpenAPI 3.1 完整规范**：[`docs/api/openapi.json`](../../../docs/api/openapi.json)、[`docs/api/observe.json`](../../../docs/api/observe.json) 与 [`docs/api/diagnostics.json`](../../../docs/api/diagnostics.json)。
- **本地 Unix 套接字**：`/var/run/kaguya.sock`（权限 `0600`）**始终开启**并通过内核 `SO_PEERCRED` 授予管理员权限，即使配置文件完全省略 `api {}` 也可使用本地 CLI。

## `api {}` 配置项

```text
api {
  # 可选 TCP 监听地址（使用共享本地根 CA 自动签发 HTTPS 服务证书）：
  listen: '192.168.1.1:9080'
  user_key: 'replace-with-strong-user-key'
  admin_key: 'replace-with-strong-admin-key'
  allow_lan_anonymous: false
  web_origins: 'https://kaguya-ui.example.com'
  web: true
  pprof: false
  # 供浏览器与 CLI 进行一键 MITM 拦截验证的虚拟测试地址：
  mitm_test_ipv4: '203.0.113.254'
  mitm_test_ipv6: '2001:db8:ffff::254'
}
```

## 权限角色与鉴权方式

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/api-security-dark.svg">
  <img alt="API 访问控制与浏览器安全模型" src="../../assets/api-security.svg" width="100%">
</picture>

| 访问途径 | 授予角色 | 允许的操作范围 |
| --- | --- | --- |
| 本地 Unix Socket（`/var/run/kaguya.sock`） | `admin` | 全部管理能力（含本地专用的 `reload --replace` / `--binary`） |
| `Authorization: Bearer <admin_key>` 或管理员会话 Cookie | `admin` | 全局状态、节点选择、管理任意局域网设备、插件脚本执行与存储迁移、Moon 观测与密钥流、热重载/挂起/刷新、可选 `/debug/pprof/*` |
| `Authorization: Bearer <user_key>` 或普通用户会话 Cookie | `user` | 全局状态、`/metrics`、`selector` 选路切换、根证书下载，以及直连局域网下的本机自助设置（`client` 集合开关与 MITM 开关） |
| `allow_lan_anonymous: true`（仅限直连 LAN） | `lan`（无会话用户态） | 对经内核核实身份的直连局域网设备免密开放与 `user` 相同的读取和本设备自助配置权限 |

## 请求头与浏览器会话安全规则

- **强制 HTTPS 传输凭据**：向 `api.listen` 发起明文 HTTP 请求仅返回证书安装引导页，绝不接收密钥或会话 Cookie。
- **写操作保护头**：所有非 `GET` 的 `/api/*` 请求必须携带 `X-Kaguya-API: 1`；修改设备 MITM 状态还须携带 `X-Kaguya-MITM: <当前根CA的SHA-256指纹>`。
- **浏览器 Cookie 会话**：`PUT /api/session` 使用原始密钥换取 7 天有效期的签名 Cookie `__Host-kaguya-session`（`Secure; HttpOnly; SameSite=Strict; Path=/`）；`DELETE /api/session` 注销清理。
- **性能剖析（`api.pprof: true`）**：`/debug/pprof/*` 支持管理员 Bearer 令牌或用户名为 `kaguya`、密码为 `<admin_key>` 的 Basic Auth，也可直接运行 `kaguya pprof heap -o heap.pprof`。
