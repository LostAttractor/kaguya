# Surge 模块配置指南

[English](../../en/configuration/surge-module.md) | [简体中文](./surge-module.md)

内置的 `surge` 插件可在 HTTP/1.1、HTTP/2、HTTP/3 MITM 流量、DNS 钩子以及后台定时（`cron`）/手动（`generic`）任务中加载并执行 Surge `.sgmodule` 模块。

## 实例配置示例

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

- **交互式配置生成**：可执行 `kaguya plugins surge configure <模块链接或文件路径>` 自动解析模块内的 `#!arguments` 并生成配置片段。
- **JavaScript 运行时后端**：在编译期通过 `make SURGE_RUNTIME=quickjs`（默认，CGO 内嵌 QuickJS-NG）或 `make SURGE_RUNTIME=nodejs`（外部 Node.js 22.13+ 进程池，带 cgroup v2 与 V8 内存限制）选定；脚本可通过 `$environment['kaguya-runtime']` 读取当前后端（`"quickjs"` 或 `"nodejs"`）。
- **预加载策略组（`http_policies`）**：若脚本通过 `$httpClient` / `fetch` 的 `policy` 参数动态指定了未被 `routing {}` 引用的 Kaguya 出站组，请在此列出以确保预加载。

## 后台脚本（`cron` 与 `generic`）

可通过 `kaguya` 或 `kaguya-client` 查看状态与手动触发脚本：

```sh
kaguya plugins surge status -v
kaguya plugins surge list --instance surge
kaguya plugins surge run daily_checkin --instance surge
kaguya plugins surge run device_sync --mac 02:00:00:00:00:50 --instance surge
```

- 当 `isolate_lan: true`（默认）时，`cron` 定时脚本会针对本机作用域运行一次，并对当前已开启 MITM 的每个局域网设备 MAC 各独立运行一次；设为 `false` 时仅在本机共享桶运行一次。
- `generic` 脚本仅在手动调用 `run` 时执行（指定 `--mac` 操作对应设备独立存储桶，省略则操作本机桶）。

## 持久化存储与局域网隔离

启用 `store: true`（默认）时，`$persistentStore` 数据持久化在 `$KAGUYA_LOCATION_CACHE/plugins/<instance>/surge-store.json`（单实例上限 64 MiB，单键上限 4 MiB）。隔离策略优先级为 `script > module > instance`：

- `isolate_lan: true` 按经宿主机核实的直连局域网客户端源 MAC 分桶隔离（无法核实 MAC 的来源读取返回 `null` 且禁止写入）。
- `isolate_lan: false` 让本机与局域网请求共享 `local` 存储桶。

### 更换网卡或随机 MAC 后的数据迁移 {#migrating-data-after-a-mac-change}

当终端更换网卡或更改 Wi-Fi MAC 地址后，可通过管理 API 原子迁移其 `$persistentStore` 设备桶，无需手工编辑磁盘文件：

```sh
sudo kaguya plugins surge store migrate 02:00:00:00:00:10 02:00:00:00:00:20 --instance surge
```

- 若目标 MAC 存储桶已存在数据，或源/目标 MAC 当前有脚本正在执行，命令会安全拒绝（返回 `409`）。
- 迁移完成后会自动清理旧设备的 DNS 脚本缓存，不影响本机数据、路由 `client` 集合或 MITM 开关配置。
