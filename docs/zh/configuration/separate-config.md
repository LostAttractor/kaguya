# 模块化多文件配置（`include {}`）

[English](../../en/configuration/separate-config.md) | [简体中文](./separate-config.md)

可通过顶层 `include {}` 块将复杂的 `.kaguya` 配置拆分为多个子文件维护：

```text
# /etc/kaguya/config.kaguya
include {
  config.d/*.kaguya
  nodes/subscriptions.kaguya
}

global {
  wan_interface: auto
  log_level: info
}
```

## 路径解析与权限检查

- 所有被包含文件必须以 `.kaguya` 结尾，且同样受安全权限校验约束（建议 `0600`，拒绝其他用户可写的文件）。
- 相对路径与通配符相对于**入口配置文件所在目录**（如 `/etc/kaguya`）解析；通配符按字典序稳定展开，循环引用会在校验阶段直接报错。

## 各顶层段落合并规则

每个子文件内部同样需要包裹顶层段落块（如 `routing { ... }`、`group { ... }`，不可裸写规则）：

| 顶层段落 | 跨文件合并语义 |
| --- | --- |
| `global`、`api`、`observability`、`certificate`、`mitm` | 单例配置段；跨文件重复声明同一字段会报错拒绝 |
| `subscription`、`node`、`group`、`client`、`plugins` | 按引入顺序合并条目；同名条目或同名插件实例会报错拒绝 |
| `routing` | `rule_set`、`policy` 与 `interface` 跨文件合并（名称不可重复）；单默认策略模式下的规则按包含顺序拼接，整个策略仅允许声明一次 `fallback` |

修改任一分片后，可通过以下命令统一校验合并结果：

```sh
sudo kaguya validate -c /etc/kaguya/config.kaguya
```

仓库在 [`examples/config.d/`](../../../examples/README.md) 下提供了开箱即用的模块化分片模板（`10-api-and-moon.kaguya`、`20-dns-plugins.kaguya`、`30-mitm-and-surge.kaguya`、`40-advanced-groups.kaguya`）。
