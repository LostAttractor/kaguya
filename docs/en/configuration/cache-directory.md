# State & Cache Directory (`KAGUYA_LOCATION_CACHE`)

[English](./cache-directory.md) | [简体中文](../../zh/configuration/cache-directory.md)

Kaguya keeps `/etc/kaguya` strictly read-only at runtime and stores all mutable daemon state, generated PKI material, domain-IP history, and remote resource snapshots under a single writable root:

- **Environment variable**: `KAGUYA_LOCATION_CACHE`
- **Default path**: `/var/lib/kaguya`

## Directory Layout

| Path under `$KAGUYA_LOCATION_CACHE` | Owner / Purpose |
| --- | --- |
| `pki/ca.pem`, `pki/ca.key` | Persistent ECDSA P-256 Root CA (`0600` private key), initialized atomically when `api.listen` or `mitm` needs a CA and `certificate {}` is omitted |
| `api-tls/` | Persistent leaf certificate for the HTTPS management API |
| `runtime-state.json` | Saved `selector` choices, dynamic LAN `client` set memberships, and per-device MITM overrides |
| `domain-registry.base`, `domain-registry.journal`, `domain-registry.capacity` | Crash-safe DNS domain-IP evidence (`KGYREGB` baseline + CRC32C journal + capacity guard) |
| `resources/subscriptions/`, `resources/surge/` | Validated snapshots of remote HTTP/HTTPS subscriptions, `.sgmodule` files, scripts, rule-sets, and Map Local assets (governed by `global.resource_cache`) |
| `modules/` | Base directory for relative `file:modules/...` Surge module paths |
| `plugins/<id>/surge-store.json` | Surge `$persistentStore` bucketed key-value store |
| `plugins/state/<namespace>/<key>` | Generic `plugin.RuntimeServices.Storage` key-value files (`0600`) |

> [!NOTE]
> Relative `file:` subscription links (`subscription { 'file:nodes.sub' }`) resolve from the **main configuration directory** (`/etc/kaguya`), whereas relative `file:` Surge module links (`module { demo: 'file:modules/demo.sgmodule' }`) resolve from `$KAGUYA_LOCATION_CACHE`.

## Durability & Failure Behavior

- All state files use write-temp → `fsync` → atomic `rename` → parent-directory `fsync`.
- Setting `global.resource_cache: false` disables remote snapshot reads, writes, and cleanup without deleting existing files or affecting `pki/`, `runtime-state.json`, or `domain-registry.*`.
- Inspect the persisted domain registry offline at any time with `sudo kaguya registry dump`.
