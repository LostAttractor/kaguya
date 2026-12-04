# Surge Module Configuration

[English](./surge-module.md) | [简体中文](../../zh/configuration/surge-module.md)

The built-in `surge` plugin executes Surge `.sgmodule` modules across HTTP/1.1, HTTP/2, HTTP/3 MITM flows, DNS hooks, and scheduled (`cron`) or manual (`generic`) tasks.

## Instance Configuration

```text
mitm {
  enabled: true
  client_source_address: '02:00:00:00:00:50'
}

plugins {
  surge {
    enabled: true
    store: true
    isolate_lan: true
    allow_insecure: false
    script_timeout: 5s
    memory_limit: 134217728
    max_body_size: 33554432
    max_concurrent_scripts: 16
    http_policies: 'hk_group, us_group'

    module {
      demo: 'file:modules/demo.sgmodule'
      remote_mod {
        link: 'https://example.com/module.sgmodule'
        argument {
          api_key: 'example-token'
          enable_feature: 'true'
        }
        isolate_lan: true
        script {
          name: 'shared_token_refresh'
          isolate_lan: false
        }
      }
    }
  }
}
```

- **Interactive config generator**: Run `kaguya plugins surge configure <url_or_file>` to inspect `#!arguments` in a module and generate a ready-to-paste `module {}` snippet.
- **JavaScript runtime selection**: Selected at build time via `make SURGE_RUNTIME=quickjs` (default, embedded QuickJS-NG via CGO) or `make SURGE_RUNTIME=nodejs` (external Node.js 22.13+ worker pool with cgroup v2 + V8 memory limits). Scripts can inspect `$environment['kaguya-runtime']` (`"quickjs"` or `"nodejs"`).
- **Preloaded policies (`http_policies`)**: List any Kaguya outbound groups that scripts select dynamically via `$httpClient` / `fetch` `policy` when those groups are not already referenced by `routing {}`.

## Background Tasks (`cron` & `generic`)

List and trigger module tasks with `kaguya` or `kaguya-client`:

```sh
kaguya plugins surge status -v
kaguya plugins surge list --instance surge
kaguya plugins surge run daily_checkin --instance surge
kaguya plugins surge run device_sync --mac 02:00:00:00:00:50 --instance surge
```

- When `isolate_lan: true` (default), `cron` tasks run once for the local scope plus once per currently MITM-enabled LAN device MAC; when `isolate_lan: false`, the script shares the local scope and runs once locally.
- `generic` tasks run only when triggered explicitly (`--mac` selects an isolated device bucket; omitting `--mac` runs in the local bucket).

## Storage Isolation & Persistence

When `store: true` (default), `$persistentStore` writes to `$KAGUYA_LOCATION_CACHE/plugins/<instance>/surge-store.json` (up to 64 MiB per store, 4 MiB per key). Isolation precedence is `script > module > instance`:

- `isolate_lan: true` partitions keys per verified direct LAN client MAC (`unknown` non-direct MACs read `null` and cannot write).
- `isolate_lan: false` shares the `local` bucket across local and LAN requests (useful for shared non-user-specific tokens).

### Migrating Data After a MAC Change {#migrating-data-after-a-mac-change}

When a client device's NIC or randomized Wi-Fi MAC changes, move its `$persistentStore` bucket atomically via the admin API without editing JSON on disk:

```sh
sudo kaguya plugins surge store migrate 02:00:00:00:00:10 02:00:00:00:00:20 --instance surge
```

- Fails safely (`409`) if the target MAC bucket already exists or if either MAC has an in-flight script execution.
- Automatically invalidates device-scoped DNS script caches while leaving local data, routing `client` sets, and MITM overrides untouched.
