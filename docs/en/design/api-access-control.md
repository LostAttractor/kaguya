# API Access Control & Browser Security Model

[English](./api-access-control.md) | [简体中文](../../zh/design/api-access-control.md)

## Trust Boundaries & Principal Resolution

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/api-security-dark.svg">
  <img alt="API Access Control & Browser Security Model" src="../../assets/api-security.svg" width="100%">
</picture>

Every incoming API request resolves to a single non-escalating principal before handler execution:

1. **Unix domain socket (`/var/run/kaguya.sock`)**: Verified via Linux `SO_PEERCRED` before accepting client requests; grants `admin` role without network exposure and rejects browser proxy markers.
2. **Explicit `Authorization: Bearer <key>` over HTTPS**: Constant-time comparison against `api.admin_key` (`admin`) or `api.user_key` (`user`). An invalid Bearer header fails immediately (`401`) and **never** falls back to cookies or anonymous LAN access.
3. **Signed session cookie (`__Host-kaguya-session`) over HTTPS**: Issued only by `PUT /api/session` using a raw key. Payload `kaguya1.<role>.<exp>.<nonce>` is bound with HMAC-SHA256 over `"kaguya-session\x00" + Host + "\x00" + payload`, so rotating `user_key` or `admin_key` immediately invalidates all sessions of that role (`X-Kaguya-Session-Invalid: 1`).
4. **Anonymous direct LAN (`allow_lan_anonymous: true`)**: Grants sessionless `user` access only when the connection arrives directly from a kernel-verified LAN device (no `X-Kaguya-Proxy` or `Forwarded`/`X-Forwarded-*` headers).

## Browser Origin, CSRF & Reverse Proxy Defenses

- **Origin allowlist & Fetch Metadata**: Browser requests carrying `Origin` or `Sec-Fetch-*` must match same-origin or an exact HTTPS origin in `api.web_origins`; `Sec-Fetch-Site: cross-site` management calls are always rejected.
- **Custom header gate**: All mutating `/api/*` requests require `X-Kaguya-API: 1`, preventing simple cross-origin form/navigation CSRF; MITM toggles require the current CA SHA-256 fingerprint in `X-Kaguya-MITM`.
- **Privilege reduction on proxies**: `X-Kaguya-Proxy: 1` (or any forwarding header) strictly reduces privileges—disabling implicit LAN device identity and browser CA/MITM challenge endpoints while keeping explicit-MAC administration and authenticated monitoring intact.
- **Strict CSP**: Embedded Web responses enforce `style-src 'self'`, `script-src 'self'`, and exact `connect-src` origins derived from `/kaguya-web.json` and active challenge endpoints.
