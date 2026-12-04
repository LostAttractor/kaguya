# Kaguya 文档中心

[English](../en/README.md) | [简体中文](./README.md)

Kaguya 是面向 Linux 6.13+ 的 eBPF 透明代理、策略路由与可编程 HTTP/DNS 流量网关。

## 最简上手

### 内核环境检查 {#kernel-configurations}

Kaguya 需要小端序架构下的 **Linux 6.13 及以上内核**，并启用 BTF、TCX、Netkit（或 veth）、cgroup v2、网络命名空间以及 `nf_conntrack` BPF kfunc。首次启动前请运行无副作用的实时环境自检：

```sh
sudo kaguya check-kernel
```

目标运行机器无需安装 Clang、LLVM 或 `bpftool`。完整的内核编译项与 sysctl 说明见 [内核要求与系统参数](./user-guide/kernel-parameters.md)。

### 最简配置文件

创建 `/etc/kaguya/config.kaguya` 并收紧文件权限（`chmod 0600`）：

```text
global {
  wan_interface: auto
  # lan_interface: br-lan
  auto_config_kernel_parameter: true
  log_level: info
}

node {
  hk: 'vless://uuid@example.com:443?security=tls&sni=example.com#HK'
}

group {
  proxy {
    policy: min_moving_avg
  }
}

routing {
  pname(NetworkManager, systemd-resolved) -> direct
  dip(224.0.0.0/3, 'ff00::/8') -> direct
  dip(geoip:private) -> direct
  dip(geoip:cn) -> direct
  domain(geosite:cn) -> direct
  fallback: proxy
}
```

校验配置并启动：

```sh
sudo kaguya validate -c /etc/kaguya/config.kaguya
sudo kaguya run -c /etc/kaguya/config.kaguya
```

当路由规则引用了 `geoip:` 或 `geosite:` 时，请将 `geoip.dat` 与 `geosite.dat`（或 MaxMind `.mmdb` 数据库）置于 `/usr/local/share/kaguya`、`/usr/share/kaguya` 或 `KAGUYA_LOCATION_ASSET` 指定的目录中。可写状态目录（根 CA、运行时节点选择、持久化域名映射与远程资源快照）默认为 `/var/lib/kaguya`（可通过 `KAGUYA_LOCATION_CACHE` 覆盖）。

## 文档目录

### 原理与日常运维

- [工作原理](./how-it-works.md) — TCX 挂载点、`kaguyans` Netkit 通道、`DomainRegistry`、协议嗅探与 MITM 调度。
- [代理协议参考](./proxy-protocols.md) — 支持的出站协议、传输层封装、多路复用与多跳代理链。
- [故障排查](./troubleshooting.md) — 常见部署陷阱与内置诊断工具使用方法。
- [内核要求与系统参数](./user-guide/kernel-parameters.md) — Linux 6.13+ 必需 Kconfig、cgroup v2 内存委托与 sysctl 项。
- [作为守护进程运行](./user-guide/run-as-daemon.md)
- [NixOS 与 Flake 部署指南](./user-guide/nixos.md) — 官方 Flake、`services.kaguya` 模块与树外插件声明式编译。 — systemd、NixOS `services.kaguya`、Docker 与 OpenRC 部署方案。
- [热重载与挂起](./user-guide/reload-and-suspend.md) — 在线配置热重载、挂起排障与同 PID 二进制热替换。
- [从源码构建](./user-guide/build-by-yourself.md) — 工具链准备、`Makefile` 参数、musl 静态交叉编译与外部 Go 插件。

### 配置参考手册

- [路由策略与出站组](./configuration/routing.md) — `routing`、`policy`、`interface`、`rule_set`、匹配器、`group` 与动态 `client` 集合。
- [流控与目标重写规则](./configuration/destination-rules.md) — 策略内 `rules {}`：`must`、`bump` 与 `dnat(...)`。
- [模块化多文件配置](./configuration/separate-config.md) — 使用 `include {}` 拆分与合并配置。
- [状态与缓存目录](./configuration/cache-directory.md) — `/var/lib/kaguya` 目录结构与持久化语义。
- [DNS 中继与插件](./configuration/dns.md) — 核心 53 端口透明中继、`DomainRegistry`、`dns-router` 与 `dns-cache`。
- [根证书与 TLS 信任](./configuration/certificate.md) — 共享本地根 CA、`kaguya ca` 与浏览器信任验证。
- [MITM 与 Go 插件](./configuration/mitm-plugins.md) — `mitm {}`、`plugins {}`、捕获作用域与中间件顺序。
- [Surge 模块使用指南](./configuration/surge-module.md) — `.sgmodule` 加载、定时/手动脚本、存储隔离与 MAC 迁移。
- [Surge 兼容性参考](./configuration/surge-module-support.md) — 支持的指令、段落、JavaScript API 与资源限制。
- [管理 API](./configuration/api.md) — Unix Socket 与 HTTPS 接口配置、鉴权模型与操作接口。
- [API 客户端与 Web 部署](./configuration/api-client.md) — `kaguya-client`、内嵌 Network Panel 与同源 HTTPS 反向代理。
- [Moon 可观测性](./configuration/observability.md) — L4/L7/DNS 实时观测、终端 TUI、Web Observe、动态抓包与 TLS 密钥导出。
- [Explain 静态诊断](./configuration/explain.md) — 不发真实流量的路由、DNS 策略与 HTTP 插件干跑推演。
- [Prometheus 监控指标](./configuration/metrics.md) — 核心 `kaguya_*` 与插件 `kaguya_plugin_*` 指标说明。

### 架构设计与开发指南

- [项目结构与包边界](./design/project-structure.md) · [API 访问控制模型](./design/api-access-control.md) · [Moon 可观测性架构](./design/observability.md) · [HTTP MITM 管线设计](./design/mitm-http.md) · [出站连通性与恢复](./design/outbound-connectivity.md) · [同 PID 进程热替换](./design/process-replacement.md)
- [参与贡献](./development/contribute.md) · [提交信息规范](./development/commit-msg-guide.md) · [测试与基准评估](./development/testing-and-performance.md) · [Surge 兼容性架构边界](./development/surge-compatibility.md)
