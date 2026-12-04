# 状态与缓存目录（`KAGUYA_LOCATION_CACHE`）

[English](../../en/configuration/cache-directory.md) | [简体中文](./cache-directory.md)

Kaguya 在运行期将 `/etc/kaguya` 配置目录视为完全只读，所有可变运行态数据、自动生成的根证书、持久化域名映射以及远程资源快照统一存放在状态目录下：

- **环境变量**：`KAGUYA_LOCATION_CACHE`
- **默认路径**：`/var/lib/kaguya`

## 目录结构

| `$KAGUYA_LOCATION_CACHE` 下相对路径 | 用途说明 |
| --- | --- |
| `pki/ca.pem`、`pki/ca.key` | 自动生成的持久化 ECDSA P-256 本地根 CA（私钥 `0600`），在启用 `api.listen` 或 `mitm` 且未显式指定 `certificate {}` 时原子创建 |
| `api-tls/` | HTTPS 管理端口使用的持久化终端证书 |
| `runtime-state.json` | 持久化的 `selector` 节点选择、局域网设备动态 `client` 集合成员关系与单设备 MITM 开关覆盖状态 |
| `domain-registry.base`、`domain-registry.journal`、`domain-registry.capacity` | 断电安全的 DNS 域名—IP 证据库（`KGYREGB` 基线快照 + CRC32C 追加日志 + 容量水位保护） |
| `resources/subscriptions/`、`resources/surge/` | 经校验通过的 HTTP/HTTPS 订阅、`.sgmodule`、脚本、规则集与 Map Local 资源快照（受 `global.resource_cache` 控制） |
| `modules/` | Surge 插件中相对路径 `file:modules/...` 的默认解析根目录 |
| `plugins/<id>/surge-store.json` | Surge `$persistentStore` 分桶键值存储文件 |
| `plugins/state/<namespace>/<key>` | 通用 Go 插件 `RuntimeServices.Storage` 键值文件（`0600`） |

> [!NOTE]
> `subscription {}` 中的相对文件链接（如 `'file:nodes.sub'`）相对于**主配置文件所在目录**（如 `/etc/kaguya`）解析；而 Surge `module {}` 中的相对文件链接（如 `'file:modules/demo.sgmodule'`）相对于 `$KAGUYA_LOCATION_CACHE` 解析。

## 持久化与容错语义

- 所有状态文件均通过“临时文件写入 → `fsync` → 原子 `rename` → 父目录 `fsync`”提交，防止半写损坏。
- 将 `global.resource_cache` 设为 `false` 仅停用远程订阅/模块快照的读写，不影响 `pki/`、`runtime-state.json` 或 `domain-registry.*`。
- 可随时通过 `sudo kaguya registry dump` 离线导出当前持久化的域名证据 JSON。
