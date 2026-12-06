# MITM 与 Go 插件配置

[English](../../en/configuration/mitm-plugins.md) | [简体中文](./mitm-plugins.md)

Kaguya 仅在**以下三个条件同时满足**时才对连接执行 HTTP/1.1、HTTP/2 或 HTTP/3（QUIC `h3`）解密与插件处理：

1. 全局开启了 `mitm.enabled: true` 且本地根 CA 就绪。
2. 发起连接的客户端命中 `mitm.client_source_address`（或在 Web 面板 / `kaguya client mitm enable` 中为该设备单独开启了覆盖开关）。
3. 目标主机名与端口命中某个已启用插件声明的 `HTTPScope`（或 Moon `observe inspect` 动态抓包列表）。

未命中的主机、端口与客户端完全不触发 TLS 解密，直连流量继续留在 eBPF 内核态。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/mitm-plugin-chain-dark.svg">
  <img alt="MITM 准入与插件中间件链" src="../../assets/mitm-plugin-chain.svg" width="100%">
</picture>

![可编程七层 MITM 运行演示](https://kaguya-assets.lostattractor.net/demos/v2/demo-mitm-l7.webp)

## 配置 `mitm {}` 与 `plugins {}`

```text
mitm {
  enabled: true
  # 全局共享的 HTTP/gRPC 消息体与编解码内存预算上限（默认 256 MiB）：
  buffer_memory_limit: 268435456
  # 允许拦截的客户端 MAC、IP、CIDR 或 'all'（留空则默认不拦截任何设备，除非单设备手动开启）：
  client_source_address: '02:00:00:00:00:50, 192.168.1.0/24'
}

plugins {
  dns-cache {
    size: 32768
  }

  surge {
    enabled: true
    module {
      demo: 'file:modules/demo.sgmodule'
    }
  }

  # 同一编译类型可声明多个相互隔离的具名实例：
  work_surge {
    type: surge
    enabled: true
    module {
      corp: 'file:modules/corp.sgmodule'
    }
  }

  dns-router {
    upstream {
      doh: 'https://1.1.1.1/dns-query'
    }
    routing {
      request { fallback: doh }
    }
  }
}
```

## 中间件执行顺序与多域名连接复用

- **声明顺序即执行顺序**：请求阶段按 `plugins {}` 从上到下依次执行（`A → B → 上游`），响应阶段逆序返回（`B → A`）。混用内置插件时推荐顺序为：`dns-cache`、`surge`（及其他 HTTP/gRPC 插件）、`dns-router`。
- **HTTP/2 与 HTTP/3 多 Authority 隔离**：同一条复用的 H2/H3 连接上若混杂不同 `:authority` 的请求，Kaguya 会按每个请求的实际域名独立组装中间件链——不在插件作用域内的域名直接透传转发，不触发任何插件钩子。
- **重路由协同**：改写类插件在最终出站路由之前运行（URL 重写后按新目标选路，本地合成响应不发起任何上游连接）；纯观测类作用域（如 Moon `observe inspect`）则保持原有路由不变。

## 状态查看与自定义 Go 插件开发

- 使用 `kaguya plugins status -v`（或 `kaguya-client plugins status -v`）查看所有实例的声明能力、健康状态、后台工作协程状态、自动调用与业务操作统计、作用域及插件详情。
- 使用 `kaguya explain plugins https://example.com/path --resolve` 静态验证请求命中的插件步骤，或用 `kaguya observe inspect enable --plugin <id>` 直接按插件声明的 HTTP 作用域开启实时抓包（详见 [Moon 可观测性](./observability.md)）。
- 编写、单元测试（`component/plugin/plugintest`）并编译自定义 Go HTTP/gRPC/DNS 插件的完整接口契约与示例见 [`component/plugin/README.md`](../../../component/plugin/README.md) 及 [编译外部插件](../user-guide/build-by-yourself.md#external-plugins)。
