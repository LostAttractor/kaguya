# API 访问控制与浏览器安全模型

[English](../../en/design/api-access-control.md) | [简体中文](./api-access-control.md)

## 信任边界与身份裁决顺序

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/api-security-dark.svg">
  <img alt="API 访问控制与浏览器安全模型" src="../../assets/api-security.svg" width="100%">
</picture>

所有管理接口请求在进入业务 Handler 之前，先按严格不降级的顺序完成唯一身份裁决：

1. **本地 Unix 套接字（`/var/run/kaguya.sock`）**：连接建立时校验内核 `SO_PEERCRED` 对端凭据，授予本地 `admin` 权限，且拒绝携带反向代理头的请求。
2. **HTTPS 显式 `Authorization: Bearer <key>`**：以常量时间比对 `api.admin_key`（`admin`）或 `api.user_key`（`user`）。若提供了错误的 Bearer 密钥，直接返回 `401`，**绝不回退**尝试 Cookie 或局域网免密权限。
3. **HTTPS 签名会话 Cookie（`__Host-kaguya-session`）**：仅能通过 `PUT /api/session` 提交原始密钥换取；载荷 `kaguya1.<role>.<exp>.<nonce>` 使用对应角色密钥对 `"kaguya-session\x00" + Host + "\x00" + payload` 计算 HMAC-SHA256，因此轮换密钥即可令该角色的所有旧会话立即失效（返回 `X-Kaguya-Session-Invalid: 1`）。
4. **局域网直连免密（`allow_lan_anonymous: true`）**：仅在无 `X-Kaguya-Proxy` / `Forwarded` / `X-Forwarded-*` 头且经内核邻居/桥接表核实为直连 LAN 设备时授予无会话 `user` 权限。

## 浏览器同源校验、CSRF 防护与反代收权

- **Origin 白名单与 Fetch Metadata**：携带 `Origin` 或 `Sec-Fetch-*` 的浏览器请求必须命中同源或 `api.web_origins` 中的精确 HTTPS 源；`Sec-Fetch-Site: cross-site` 跨站管理请求一律拒绝。
- **自定义请求头门禁**：所有非 `GET` 的 `/api/*` 修改操作强制要求 `X-Kaguya-API: 1`；设备 MITM 开关变更额外要求 `X-Kaguya-MITM` 携带当前根 CA 的 SHA-256 指纹。
- **反向代理单向收权**：检测到 `X-Kaguya-Proxy: 1` 或任何转发头时仅作减权处理——禁用隐式本设备识别与浏览器 CA/MITM 挑战验证，同时保留显式登录与指定 MAC 的管理能力。
- **严格 CSP 策略**：内嵌 Web 面板强制执行 `style-src 'self'`、`script-src 'self'`，并依据 `/kaguya-web.json` 收敛 `connect-src`。
