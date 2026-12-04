# Routing, Groups & Client Sets

[English](./routing.md) | [简体中文](../../zh/configuration/routing.md)

## `routing {}` Structure

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/routing-pipeline-dark.svg">
  <img alt="Policy Evaluation Pipeline" src="../../assets/routing-pipeline.svg" width="100%">
</picture>

Kaguya supports both a **single anonymous policy** (rules + `fallback` written directly inside `routing {}`) and **multiple named policies** bound per ingress interface (`routing.policy`, `routing.default`, `routing.interface`) with reusable `rule_set` fragments:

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
        # Optional policy-local flow controls / DNAT (see destination-rules.md)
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

- Every policy must define exactly one `fallback: <outbound>`.
- `use: set_a, set_b` splices fragments in order; `cond -> use(set_a)` ANDs `cond` onto every rule inside `set_a` (including nested `use`s).
- `interface {}` binds exact Linux device names to a named policy (still list captured LAN/WAN devices in `global.lan_interface` / `global.wan_interface`).

## Matchers

Combine predicates with `&&` (logical AND) and `!` (negation); comma-separated arguments inside one predicate act as logical OR:

| Matcher | Example | Description |
| --- | --- | --- |
| `domain` | `domain(example.com, full: api.example.com, keyword: cdn, regex: '^ad\.', geosite: cn, ext: 'geosite.dat:cn')` | Matches DNS-mapped or sniffed domain (unprefixed defaults to `suffix:`) |
| `dip` / `sip` | `dip(1.1.1.1, 10.0.0.0/8, '2001:db8::/32', geoip: cn, ext: 'geoip.dat:private')` | Destination or source IP / CIDR / GeoIP / MMDB |
| `dport` / `sport` | `dport(80, 443, 1000-2000)` | Destination or source TCP/UDP port or range |
| `l4proto` | `l4proto(tcp)`, `l4proto(udp)` | Transport protocol |
| `ipversion` | `ipversion(4)`, `ipversion(6)` | Network-layer IP family |
| `pname` | `pname(curl, firefox)` | Local process name (`TASK_COMM` / full task name on host traffic) |
| `mac` | `mac('02:00:00:00:00:10')` | Direct LAN client MAC address |
| `client` | `client(work_devices)` | Dynamic MAC membership set declared in `client {}` and managed via API/Web UI |
| `interface` | `interface(br-lan, wg0)` | Ingress network interface name |
| `dscp` | `dscp(0x2e)` | IPv4/IPv6 DSCP value |

## Outbound Actions & Modifiers

- `direct`: Forward directly (stays in eBPF unless a flow control or MITM scope requires userspace). Supports `direct(mark: 0x200)` to stamp an outbound packet/socket mark.
- `block`: Drop TCP/UDP traffic immediately in eBPF (or after userspace re-evaluation if captured).
- `<group_name>` or `<unique_node_name>`: Forward through a configured outbound group or uniquely named node. Append `(skip_while_noalive)` or `(skip_while_noalive: false)` to override the group's `skip_while_noalive` setting for that rule.

## `group {}` Selection Policies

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
    policy: selector(0) # Persisted in runtime-state.json; (0) enables Reset to Default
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

Supported `policy` values: `min_moving_avg`, `min`, `min_avg10`, `failover`, `selector` / `selector(n)`, `fixed(n)`, and `random`. Omit `policy` to define a reusable path fragment for multi-hop chains (`group(entry) -> filter: ...`).

## Dynamic `client {}` Sets

Declare named LAN client sets for runtime self-service (`kaguya client join|leave` and Web **Routing Rules**) and optional kernel `ipset`/`nftables` set synchronization:

```text
client {
  gaming {
    description: 'Low-latency gaming routing'
    ipset: kaguya_gaming
    nftset: 'inet/filter/kaguya_gaming'
  }
}
```
