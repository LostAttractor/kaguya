# Moon 可观测性与 TLS 密钥流导出

[English](../../en/configuration/observability.md) | [简体中文](./observability.md)

**Moon** 是 Kaguya 内置的实时 L4/L7/DNS 可观测性子系统，驱动 `kaguya observe`（别名 `kaguya moon`）、终端交互式控制台（`kaguya ui`）以及 Web 面板中的 **Observe** 工作台（代号 **Pancake**）。所有 Moon 接口均严格要求**管理员（admin）**权限。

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
# 启动交互式终端控制台（默认进入轻量 Control/Overview，按需切换 Observe 视图）：
sudo kaguya ui
sudo kaguya ui --view flows

# 查看或动态调整 Observe 运行时开关（别名 settings / caps）：
sudo kaguya observe settings

# 使用 Kaguya 规则表达式、插件筛选或维度参数实时追踪连接、DNS 与七层报文：
sudo kaguya observe flows -f -e 'domain(suffix: github.com) && l4proto(tcp)'
sudo kaguya observe dns -f --qname example.com --plugin dns-router --mutated
sudo kaguya observe l7 -f --host api.example.com --plugin surge --mutated

# 导出连接记录或七层抓包（支持 JSONL / CSV / HAR）：
sudo kaguya observe export flows --format csv -o flows.csv
sudo kaguya observe export l7 --format har --include-bodies -o capture.har
```

在 Web 面板中打开 **Observe**（`#observe/topology` 查看实时拓扑与流日志，`#observe/traffic` 查看多维统计与 2D/3D 全球流量地球仪）；流搜索栏支持结构化标签（如 `outbound:proxy`、`-country:CN`）和完整 Kaguya 匹配表达式，L7 与 DNS 子筛选栏则提供独立的 Plugin 输入框与 Mutated 开关（在交互式终端 `kaguya ui` 中，快捷搜索同样支持 `plugin:surge` 与 `mutated` 标签）。

七层报文（`L7PluginStep`）与 DNS 记录（`DNSPluginStep`、`plugin_mutated`）均会携带插件通过 `TraceRecorder` 记录的结构化执行步骤（命中规则 `rule`、原因 `reason`、结果 `outcome`、自动脱敏的有界属性 `attributes` 及带相对耗时的事件 `events`），即使未开启正文抓包也会保留。

## 动态七层抓包（`observe inspect`）

无需改动配置文件，在运行期按域名或直接按指定插件声明的 HTTP 作用域按需开启 HTTPS/HTTP/2/HTTP/3 报文头与正文捕获（前提是已开启 `mitm.enabled: true` 且目标设备已信任根 CA）：

```sh
sudo kaguya observe inspect enable --host '*.example.com' --capture-body --max-body-bytes 65536
sudo kaguya observe inspect enable --plugin surge --capture-body
sudo kaguya observe inspect status
sudo kaguya observe inspect show <EXCHANGE-ID> --body
sudo kaguya observe inspect disable
```

用实例 ID 选择插件，每个实例按自身声明的 HTTP 域名、端口和排除规则匹配。单独使用 `--plugin` 或 `--host` 会替换原抓包目标，同时指定两者则捕获命中任一范围的流量。用 `--add-host` 可追加域名。Web 抓包面板会显示所选插件，重置会同时清除手动规则和插件选择。

默认自动脱敏 `Authorization`、`Cookie`、`Set-Cookie`、`Proxy-Authorization` 与 `X-Api-Key` 等敏感请求头（除非显式传入 `--no-redact-headers`）。

## Wireshark TLS 密钥实时流（`observe keylog`）

将内存中的 TLS 1.2/1.3 会话密钥以 `SSLKEYLOGFILE` 格式实时流式拉取至本地供 Wireshark / `tshark` 解密，路由器磁盘零密钥落盘：

```sh
kaguya-client observe keylog pull -o /tmp/kaguya-sslkeylog.log --auto-enable --purge-on-exit
wireshark -o tls.keylog_file:/tmp/kaguya-sslkeylog.log
```
