# Moon 可观测性与 TLS 密钥流导出

[English](../../en/configuration/observability.md) | [简体中文](./observability.md)

**Moon** 是 Kaguya 内置的实时 L4/L7/DNS 可观测性子系统，驱动 `kaguya observe`（别名 `kaguya moon`）、终端交互式控制台（`observe ui`）以及 Web 面板中的 **Observe** 工作台（代号 **Pancake**）。所有 Moon 接口均严格要求**管理员（admin）**权限。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/moon-observability-dark.svg">
  <img alt="Moon 与 Pancake 可观测性架构" src="../../assets/moon-observability.svg" width="100%">
</picture>

## `observability {}` 配置项

Moon **默认开启**。可在 `observability {}` 中调整历史环形缓冲容量、内核直连事件采集或 Wireshark TLS 密钥保留策略：

```text
observability {
  enabled: true
  flow_history_size: 4096
  kernel_flow_events: true

  geoip {
    auto_discover: true
    # mmdb: '/usr/share/kaguya/GeoLite2-City.mmdb'
    # asn_mmdb: '/usr/share/kaguya/GeoLite2-ASN.mmdb'
  }

  keylog {
    enabled: false
    legs: 'mitm_downstream,mitm_upstream,proxy_outbound'
    ring_capacity: 4096
    max_file_mb: 32
    max_backups: 2
    max_age_days: 1
  }
}
```

- `kernel_flow_events`：默认开启（`true`，也可在运行期执行 `kaguya observe capabilities --kernel-flow-events false` 动态调整），eBPF 会将纯内核态 `direct` 连接的建连/关闭摘要上报至 Moon，而无需把数据包送入用户态。
- 地理城市与自治系统（ASN）归属会自动扫描资源目录下的 `.mmdb` 数据库（如 `GeoLite2-City.mmdb`、`GeoLite2-ASN.mmdb`、`dbip-city-lite.mmdb`）。

## 终端 TUI、流式过滤与导出

[![Pancake Web 控制台运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web-preview.webp)](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web.webp)

![Moon 交互式终端运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-moon-tui.webp)

```sh
# 启动交互式终端流量面板（支持 L4 流、L7 报文、DNS 与多维排行切换）：
sudo kaguya observe ui

# 使用 Kaguya 规则表达式或维度参数实时追踪连接：
sudo kaguya observe flows -f -e 'domain(suffix: github.com) && l4proto(tcp)'
sudo kaguya observe dns -f --qname example.com
sudo kaguya observe l7 -f --host api.example.com --mutated

# 导出连接记录或七层抓包（支持 JSONL / CSV / HAR）：
sudo kaguya observe export flows --format csv -o flows.csv
sudo kaguya observe export l7 --format har --include-bodies -o capture.har
```

在 Web 面板中打开 **Observe**（`#observe/topology` 查看实时拓扑与流日志，`#observe/traffic` 查看多维统计与 2D/3D 全球流量地球仪）；搜索栏同时支持结构化标签（如 `outbound:proxy`、`-country:CN`）和完整 Kaguya 匹配表达式。

## 动态七层抓包（`observe inspect`）

无需改动配置文件，在运行期按域名按需开启 HTTPS/HTTP/2/HTTP/3 报文头与正文捕获（前提是已开启 `mitm.enabled: true` 且目标设备已信任根 CA）：

```sh
sudo kaguya observe inspect enable --host '*.example.com' --capture-body --max-body-bytes 65536
sudo kaguya observe inspect status
sudo kaguya observe inspect show <EXCHANGE-ID> --body
sudo kaguya observe inspect disable
```

默认自动脱敏 `Authorization`、`Cookie`、`Set-Cookie`、`Proxy-Authorization` 与 `X-Api-Key` 等敏感请求头（除非显式传入 `--no-redact-headers`）。

## Wireshark TLS 密钥实时流（`observe keylog`）

将内存中的 TLS 1.2/1.3 会话密钥以 `SSLKEYLOGFILE` 格式实时流式拉取至本地供 Wireshark / `tshark` 解密，路由器磁盘零密钥落盘：

```sh
kaguya-client observe keylog pull -o /tmp/kaguya-sslkeylog.log --auto-enable --purge-on-exit
wireshark -o tls.keylog_file:/tmp/kaguya-sslkeylog.log
```
