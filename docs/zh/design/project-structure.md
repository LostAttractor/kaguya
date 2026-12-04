# 项目结构与包依赖边界

[English](../../en/design/project-structure.md) | [简体中文](./project-structure.md)

## 仓库目录划分

| 目录 | 职责范围 |
| --- | --- |
| `cmd/` | 守护进程入口（`kaguya`）、独立客户端（`cmd/kaguya-client`）及编译期生成/审计工具（`kaguya-plugin-gen`、`kaguya-bpf-pack`、`kaguya-routing-abi`、`kaguya-ebpf-audit`） |
| `control/` 与 `control/kern/` | eBPF C 数据平面（`tproxy.c`、`bridge_rx.c`、`routing_*.h`）、`kaguyans` Netkit/TCX 管理、`DomainRegistry`、DNS 中继、TCP/UDP 转发与 Moon 采集器 |
| `trace/` 与 `trace/kern/` | 可选 kprobe 内核丢包与路径追踪程序（`kaguya trace`） |
| `component/` | 领域核心组件：`ca`、`clientset`、`mitm`、`network`、`outbound`、`plugin`、`pluginhost`、`routing`、`settings`、`sniffing` |
| `plugins/` | 官方一等 Go 插件实现（`surge`、`dns-router`、`dns-cache`） |
| `api/` 与 `client/` | 无守护进程依赖的 API 契约、HTTP 客户端（`api/client`）、共享 CLI 命令（`client/cli`）与终端 TUI（`client/tui`） |
| `internal/` | 守护进程内部装配层（`daemon`、`apiserver`、`webui`、`handoff`、`routingabi`、`kernel`、`compiledplugins`、`http2`） |
| `pkg/` | 独立基础库（`config_parser`、`outbound`、`proxylink`、`dnscache`、`dnswire`、`geodata`、`geoip`、`membuffer`、`trie`、`clitable`） |
| `web/` | TypeScript / React / Kumo 前端工程及 Chromium 端到端测试套件 |
| `nix/` 与 `examples/` | Nix 构建/NixOS 模块/内核虚拟机测试及模块化 `.kaguya` 配置示例 |

## 静态强约束依赖边界

`make check-boundaries` 与 `make client-test` 在构建与测试时强制校验单向分层：

```mermaid
flowchart TD
  CLI["cmd/kaguya-client 与 client/*"] --> API["api 与 api/client"]
  Daemon["internal/daemon"] --> Control["control/*"]
  Daemon --> APIServer["internal/apiserver"]
  Daemon --> Plugins["plugins/*（经 internal/compiledplugins 注册）"]
  Control --> Component["component/{mitm,outbound,routing,pluginhost}"]
  Plugins --> Contract["component/plugin 与 pkg/*"]
  Component --> OutboundLib["pkg/outbound、pkg/membuffer、pkg/config_parser"]
```

- **`control` 层隔离**：严禁反向导入 `internal/daemon`、`internal/apiserver`、`internal/webui`、`api/client` 或任何具体 `plugins/*` 实现。
- **`internal/apiserver` 隔离**：仅面向 `api` 契约接口编程，不耦合 `control`、`plugins/*` 或守护进程生命周期。
- **插件契约轻量化**：`component/plugin` 仅依赖轻量叶子包（`api`、`client/plugincli`、`pkg/config_parser`、`pkg/dnswire`、`pkg/membuffer`、`common/fileio`），确保第三方插件与内核控制面解耦。
- **独立客户端零耦合**：`api/*` 与 `client/*` 在 `CGO_ENABLED=0` 下独立编译，严禁引入 `control`、`config` 或 `component/*`。
