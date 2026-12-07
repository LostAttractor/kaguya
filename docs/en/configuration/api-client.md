# Standalone `kaguya-client`, Web UI & Reverse Proxy

[English](./api-client.md) | [简体中文](../../zh/configuration/api-client.md)

## Standalone CLI (`kaguya-client`)

`kaguya-client` builds with `CGO_ENABLED=0` (`make client`) and zero eBPF or daemon dependencies, so you can compile and run it on Linux, macOS, or Windows workstations to manage a remote Kaguya router:

```sh
export KAGUYA_API_ENDPOINT="https://192.168.1.1:9080"
export KAGUYA_API_CA="$HOME/.config/kaguya/kaguya-ca.pem"
export KAGUYA_API_KEY_FILE="$HOME/.config/kaguya/admin.key"

kaguya-client status -v
kaguya-client status --watch                  # Live dashboard refresh (or --watch --json for NDJSON)
kaguya-client selector -i                     # Interactive group/node picker on TTY
kaguya-client selector set proxy "HK 01"      # Scriptable non-interactive switch
kaguya-client ui                              # Unified TUI (defaults to Control; --view flows|l7|dns|stats|topology)
kaguya-client explain route https://example.com --resolve
```

Connection flags (`--api`, `--api-ca`, `--api-key-file`, `--timeout`) override the corresponding `KAGUYA_API_*` environment variables. Pass `--non-interactive` (or set `KAGUYA_NON_INTERACTIVE=1` / `CI=1`) in scripts to disable prompts, TUI launches, and terminal spinners.

## Embedded & External Web UI

By default (`WEBUI=y` and `api.web: true`), `kaguya` serves the **Network Panel** directly at `https://<router-ip>:<port>/`.

To host or update the frontend bundle on disk without rebuilding the daemon:

1. Build `web/` (`make -C web DIST=/srv/kaguya-web`).
2. Set `KAGUYA_WEB_ROOT=/srv/kaguya-web` in the daemon environment (for separated static hosting, set `"api_origin": "https://192.168.1.1:9080"` inside `/srv/kaguya-web/kaguya-web.json` and list the exact frontend origin in `api.web_origins`).

## Same-Origin HTTPS Reverse Proxy {#same-origin-https-reverse-proxy}

Native `api.listen` binds literal IP addresses (`IP:port`). To serve the Web UI and API on a domain name with ACME/public TLS certificates, place an HTTPS reverse proxy in front of `api.listen`, list the public HTTPS origin in `api.web_origins`, verify Kaguya's Root CA upstream, rewrite `Host` to the literal upstream `IP:port`, and **unconditionally set `X-Kaguya-Proxy: 1`**:

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name kaguya-ui.example.com;

    ssl_certificate     /etc/ssl/kaguya-ui/fullchain.pem;
    ssl_certificate_key /etc/ssl/kaguya-ui/privkey.pem;

    location / {
        proxy_pass https://192.168.1.1:9080;
        proxy_http_version 1.1;
        proxy_ssl_trusted_certificate /etc/kaguya/kaguya-ca.pem;
        proxy_ssl_verify on;
        proxy_ssl_name 192.168.1.1;

        proxy_set_header Host 192.168.1.1:9080;
        proxy_set_header Origin $http_origin;
        proxy_set_header X-Kaguya-Proxy 1;
        proxy_buffering off; # Required for Moon SSE streams (/api/moon/stream)
    }
}
```

> [!IMPORTANT]
> Never forward to Unix sockets or plain HTTP, never inject a static `Authorization` key in the proxy, and always overwrite `X-Kaguya-Proxy: 1`. Proxied requests intentionally disable anonymous LAN identity and browser CA/MITM challenge proofs while preserving key/cookie login, explicit-MAC administration, Moon SSE streaming, and CA downloads.
