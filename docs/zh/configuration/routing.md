# 路由策略、出站组与动态客户端集合

[English](../../en/configuration/routing.md) | [简体中文](./routing.md)

## `routing {}` 结构

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/routing-pipeline-dark.svg">
  <img alt="策略求值管线" src="../../assets/routing-pipeline.svg" width="100%">
</picture>

Kaguya 同时支持**单默认策略简写**（直接在 `routing {}` 内编写规则与 `fallback`）以及**按网卡绑定的多命名策略**（`routing.policy`、`routing.default`、`routing.interface`），并可通过 `rule_set` 复用规则片段：

```text
routing {
  rule_set {
    local_bypass {
      pname(NetworkManager, systemd-resolved) -> direct
      dip(224.0.0.0/3, 'ff00::/8') -> direct
      dip(geoip:private) -> direct
    }
    cn_direct {
      dip(geoip:cn) -> direct
      domain(geosite:cn) -> direct
    }
  }

  policy {
    main {
      rules {
        # 可选：仅作用于当前策略的流控与 DNAT 规则（详见 destination-rules.md）
      }
      use: local_bypass
      client(gaming) -> low_latency
      sip(192.168.10.0/24) -> use(cn_direct)
      use: cn_direct
      fallback: proxy
    }

    guest {
      use: local_bypass, cn_direct
      fallback: direct
    }
  }

  default: main
  interface {
    br-guest: guest
  }
}
```

- 每个策略必须有且仅有一个兜底出站 `fallback: <outbound>`。
- `use: set_a, set_b` 按声明顺序展开规则集；`cond -> use(set_a)` 会将前置条件与规则集内所有规则（含嵌套 `use`）取逻辑与（AND）。
- `interface {}` 将精确网卡名绑定到指定策略（仍需在 `global.lan_interface` / `global.wan_interface` 中挂载相应接口）。

## 匹配条件（Matchers）

单条规则中可用 `&&` 连接多个条件，用 `!` 取反；同一匹配函数内的逗号分隔参数表示逻辑或（OR）：

| 匹配函数 | 示例 | 说明 |
| --- | --- | --- |
| `domain` | `domain(example.com, full: api.example.com, keyword: cdn, regex: '^ad\.', geosite: cn, ext: 'geosite.dat:cn')` | 匹配 DNS 证据或嗅探域名（省略前缀默认等价于 `suffix:`） |
| `dip` / `sip` | `dip(1.1.1.1, 10.0.0.0/8, '2001:db8::/32', geoip: cn, ext: 'geoip.dat:private')` | 目标或源 IP / CIDR / GeoIP / MMDB |
| `dport` / `sport` | `dport(80, 443, 1000-2000)` | 目标或源 TCP/UDP 端口及端口段 |
| `l4proto` | `l4proto(tcp)`、`l4proto(udp)` | 传输层协议 |
| `ipversion` | `ipversion(4)`、`ipversion(6)` | IP 协议版本 |
| `pname` | `pname(curl, firefox)` | 本机发起连接的进程名 |
| `mac` | `mac('02:00:00:00:00:10')` | 直连局域网客户端源 MAC 地址 |
| `client` | `client(work_devices)` | 匹配通过 API / Web 面板动态加入 `client {}` 集合的设备 |
| `interface` | `interface(br-lan, wg0)` | 入站网络接口名 |
| `dscp` | `dscp(0x2e)` | IPv4/IPv6 DSCP 差分服务字段 |

## 出站动作与修饰参数

- `direct`：直连转发（无额外用户态需求时完全在 eBPF 内核态完成）。支持 `direct(mark: 0x200)` 为数据包或套接字打上指定防火墙标记。
- `block`：在 eBPF 中直接丢弃连接（若已被捕获至用户态重判，则在用户态阻断）。
- `<group_name>` 或 `<唯一节点名>`：经指定出站组或具名节点转发；可附加 `(skip_while_noalive)` 或 `(skip_while_noalive: false)` 覆盖该组在单条规则上的无可用节点跳过策略。

## `group {}` 选路策略

```text
group {
  proxy {
    filter: subtag(primary) && !name(keyword: 'Expire')
    policy: min_moving_avg
    check_interval: 3m
    check_interval_max: 1h
    check_tolerance: 50ms
    # reselect_behavior: keep # keep | close
    # skip_while_noalive: false
  }

  manual {
    filter: subtag(primary)
    policy: selector(0) # 选择结果持久化至 runtime-state.json；(0) 指定默认项并启用重置按钮
    # track_all: true
  }

  ha_exit {
    filter: name(hk_1, hk_2, sg_1)
    policy: failover
    failure_recovery: 30s
    probe_timeout: 3s
    selection_timeout: 15s
  }
}
```

支持的 `policy` 包括：`min_moving_avg`、`min`、`min_avg10`、`failover`、`selector` / `selector(n)`、`fixed(n)` 与 `random`。不写 `policy` 的组表示纯路径模板，可在代理链中通过 `group(entry) -> filter: ...` 引用。

## 动态 `client {}` 设备集合

声明命名的局域网客户端集合，供设备通过 Web **Routing Rules** 或 `kaguya client join|leave` 自助开关，并可选同步导出至内核 `ipset` 或 `nftables` set：

```text
client {
  gaming {
    description: '低延迟游戏加速分流'
    ipset: kaguya_gaming
    nftset: 'inet/filter/kaguya_gaming'
  }
}
```
