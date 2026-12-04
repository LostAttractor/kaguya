# Surge Module Compatibility Reference

[English](./surge-module-support.md) | [简体中文](../../zh/configuration/surge-module-support.md)

This page documents the exact `.sgmodule` syntax, script types, and JavaScript APIs supported by Kaguya's `surge` plugin, along with intentional differences from Surge on Apple platforms.

## Directives & Sections

| Feature | Status | Behavior & Differences |
| --- | --- | --- |
| `#!name`, `#!desc`, `#!arguments` | Supported | Literal `{{{key}}}` substitution with config `argument {}` overrides |
| `#!system`, `#!requirement`, `//!REQUIREMENT` | Supported | Evaluates `SYSTEM='linux'`; `CORE_VERSION` checks pass; Apple-only modules disable cleanly |
| `[General]` | Partial | `use-local-host-item-for-proxy` (`true`/`false`); other `[General]` settings are ignored |
| `[MITM]` | Supported | `%APPEND%` / `%INSERT%`, `*` and `?` wildcards, `-` exclusions, custom ports (`:8443`, `:0`) |
| `[Host]` | Supported | Static IPv4/IPv6, CNAME-like alias, `server:IP[:port]`, encrypted `server:https://...` (with `dns-router`), `system`/`syslib`, `script:<name>`, and literal IP-to-IP rewrites |
| `[URL Rewrite]` | Supported | `header` (transparent upstream rewrite), `302`, `307`, `reject`, `reject-200`, `reject-img`, `reject-dict`, `reject-array` |
| `[Header Rewrite]` | Supported | `http-request` / `http-response` with `header-add`, `header-del`, `header-replace`, `header-replace-regex` |
| `[Body Rewrite]` | Supported | `http-request` / `http-response` regex replacements and `http-request-jq` / `http-response-jq` (via isolated cgroup v2 `gojq` worker pool) |
| `[Map Local]` | Supported | `data-type=file`, `text`, `tiny-gif`, `base64`, custom `status-code` and `headers` |
| `[Rule]` | Scoped | `DOMAIN`, `DOMAIN-SUFFIX`, `DOMAIN-KEYWORD`, `USER-AGENT`, `URL-REGEX`, `IP-CIDR`, `IP-CIDR6`, `RULE-SET`, `DOMAIN-SET`, `AND`/`OR`/`NOT` → `DIRECT`, `REJECT*`, or Kaguya outbound group (applies within matched module scope) |
| `[Script]` | Supported | `http-request`, `http-response`, `dns`, `cron`, `generic` (`rule`, `event`, `wireguard`, `subnet` are unsupported) |

## JavaScript Runtime APIs

- **Context globals**: `$environment` (`system: "linux"`, `"kaguya-runtime": "quickjs" | "nodejs"`, `"kaguya-version"`, `"kaguya-build"`), `$script` (`{ name, startTime, type }`), `$argument`, `$request` (`{ id, url, method, headers, body }`), `$response` (`{ status, headers, body, trailers, h2_trailers }`), `$domain`.
- **Completion (`$done`)**:
  - `http-request`: `$done({})` continues unchanged; `$done({ url, method, headers, body })` modifies upstream request; `$done({ response: { status, headers, body, trailers } })` returns a synthetic local response; `$done()` with no arguments aborts the request.
  - `http-response`: `$done({ status, headers, body, trailers })` updates response (`trailers: {}` strips trailers).
  - `dns`: `$done({ address, addresses, server, servers, ttl })`.
  - `cron` / `generic`: `$done(optionalResult)` finishes execution (`generic` retains up to 4 KiB in `last_output`).
- **Outbound HTTP (`$httpClient` & `fetch`)**:
  - `$httpClient.get|post|put|delete|head|options|patch` with `url`, `headers`, `body`, `timeout`, `policy`, `auto-redirect` (blocks HTTPS→HTTP downgrades), `auto-cookie`, `binary-mode`, and `insecure` (honored only when `surge.allow_insecure: true`).
  - Buffered `fetch(input, init)` with `Headers`, `Request`, `Response`, `AbortController`, `AbortSignal.timeout()`, and `policy`.
- **Storage & utilities**: `$persistentStore.read(key)` / `write(val, key)`, `$notification.post(title, subtitle, body)` (retained in bounded memory ring and visible via `kaguya plugins surge status -v`), `console.log|info|debug|warn|error`, Web Crypto (`crypto.subtle`, `crypto.getRandomValues`, `crypto.randomUUID`), `TextEncoder`/`TextDecoder`, `URL`/`URLSearchParams`, `atob`/`btoa`, and timers (`setTimeout`/`clearTimeout`).

## Limits & Intentional Differences

- **Range & upgrade safety**: `101` upgrades and `206 Partial Content` responses bypass body rewrites and `requires-body` injection so partial ranges are never corrupted.
- **Bounded budgets**: Regex work, script concurrency (`max_concurrent_scripts`), body size (`max_body_size`), memory (`memory_limit`), and shared host `mitm.buffer_memory_limit` are strictly bounded; `script_timeout` separates local JS execution from network waits where configured.
