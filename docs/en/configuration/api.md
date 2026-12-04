# Management API

[English](./api.md) | [简体中文](../../zh/configuration/api.md)

Kaguya exposes a single unified HTTP/REST + Server-Sent Events (SSE) API for status, node selection, LAN device self-service, plugin actions, diagnostics, Prometheus metrics, and Moon observability.

- **OpenAPI 3.1 specifications**: [`docs/api/openapi.json`](../../../docs/api/openapi.json), [`docs/api/observe.json`](../../../docs/api/observe.json), and [`docs/api/diagnostics.json`](../../../docs/api/diagnostics.json).
- **Local Unix socket**: `/var/run/kaguya.sock` (`0600`) is **always active** with administrator privileges (verified via kernel `SO_PEERCRED`), even if `api {}` is omitted.

## `api {}` Configuration

```text
api {
  # Optional TCP listener (serves HTTPS with Kaguya's shared Root CA):
  listen: '192.168.1.1:9080'
  user_key: 'replace-with-strong-user-key'
  admin_key: 'replace-with-strong-admin-key'
  allow_lan_anonymous: false
  web_origins: 'https://kaguya-ui.example.com'
  web: true
  pprof: false
  # Virtual IPs used by browser/CLI MITM verification challenges:
  mitm_test_ipv4: '203.0.113.254'
  mitm_test_ipv6: '2001:db8:ffff::254'
}
```

## Roles & Authentication

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/api-security-dark.svg">
  <img alt="API Access Control & Browser Security Model" src="../../assets/api-security.svg" width="100%">
</picture>

| Access Mode | Role Granted | Capabilities |
| --- | --- | --- |
| Local Unix socket (`/var/run/kaguya.sock`) | `admin` | Full control, including `reload --replace` / `--binary` |
| `Authorization: Bearer <admin_key>` or admin session cookie | `admin` | Global status, selectors, all LAN devices, plugin tasks/migrations, Moon observability, keylogs, reload/suspend/refresh, optional `/debug/pprof/*` |
| `Authorization: Bearer <user_key>` or user session cookie | `user` | Global status, `/metrics`, selector switching, CA downloads, and self-device (`client` sets / MITM toggle) when directly connected on LAN |
| `allow_lan_anonymous: true` (direct LAN only) | `lan` (user-level, sessionless) | Same read/self-service scope as `user` for kernel-verified direct LAN clients |

## Request & Session Security Rules

- **HTTPS required for keys & sessions**: Plain HTTP requests on `api.listen` only serve the anonymous certificate bootstrap page; keys and cookies are never accepted over plain HTTP.
- **CSRF & mutation header**: Non-`GET` requests to `/api/*` (and cookie-authenticated writes) must include `X-Kaguya-API: 1`; MITM toggle mutations additionally require `X-Kaguya-MITM: <ca_sha256_fingerprint>`.
- **Browser sessions**: `PUT /api/session` exchanges a raw `user_key` or `admin_key` for a 7-day signed `__Host-kaguya-session` (`Secure; HttpOnly; SameSite=Strict; Path=/`) cookie; `DELETE /api/session` logs out.
- **Profiling (`api.pprof: true`)**: `/debug/pprof/*` accepts administrator Bearer auth or HTTP Basic Auth with username `kaguya` and password `<admin_key>`, or use `kaguya pprof heap -o heap.pprof`.
