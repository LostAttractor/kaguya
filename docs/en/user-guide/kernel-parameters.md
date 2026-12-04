# Kernel Parameters & Requirements

[English](./kernel-parameters.md) | [简体中文](../../zh/user-guide/kernel-parameters.md)

## Kernel Version & Architecture

- **Linux 6.13 or newer** on a little-endian target (`amd64`, `386`, `arm64`, `armv5`–`armv7`, `riscv64`, `loong64`, `mipsle`, `mips64le`, `ppc64le`).
- Both IPv4 and IPv6 must remain enabled in the kernel (`ipv6.disable=1` is not supported, even on IPv4-only networks).

## Required Kconfig Options

| Subsystem | Options |
| --- | --- |
| Core eBPF & BTF | `CONFIG_BPF=y`, `CONFIG_BPF_SYSCALL=y`, `CONFIG_BPF_JIT=y`, `CONFIG_DEBUG_INFO_BTF=y` |
| Cgroups & Namespaces | `CONFIG_CGROUPS=y`, `CONFIG_CGROUP_BPF=y`, `CONFIG_NAMESPACES=y`, `CONFIG_NET_NS=y` |
| Networking & TCX | `CONFIG_NET=y`, `CONFIG_INET=y`, `CONFIG_IPV6=y`, `CONFIG_IP_MULTIPLE_TABLES=y`, `CONFIG_NET_XGRESS=y`, `CONFIG_NET_INGRESS=y`, `CONFIG_NET_EGRESS=y` |
| Virtual Link | `CONFIG_NETKIT=y` (preferred) or `CONFIG_VETH=y`/`m` |
| Conntrack kfuncs | `CONFIG_NETFILTER=y`, `CONFIG_NF_CONNTRACK=y` (or `=m` loaded with `CONFIG_DEBUG_INFO_BTF_MODULES=y`) |
| Tracing | `CONFIG_PERF_EVENTS=y`, `CONFIG_KPROBES=y`, `CONFIG_KPROBE_EVENTS=y`, `CONFIG_BPF_EVENTS=y` |

Optional recommended options:

- `CONFIG_IPV6_MULTIPLE_TABLES=y` for IPv6 policy-routing coexistence.
- `kprobes` + `/proc/kallsyms` for `kaguya trace` (available on `amd64`, `arm64`, `riscv64`, `loong64`, `ppc64le`).

Legacy TC qdisc options (`CONFIG_NET_CLS_BPF`, `CONFIG_NET_SCH_INGRESS`, `CONFIG_NET_CLS_ACT`) are **not** required because Kaguya attaches exclusively through TCX.

## Required Filesystems & Cgroup Delegation

- **`bpffs`** mounted writable at `/sys/fs/bpf` (used to pin runtime maps and crash-recovery link guards under `/sys/fs/bpf/kaguya`).
- **`/sys/kernel/btf/vmlinux`** and `tracefs` (`/sys/kernel/tracing` or `/sys/kernel/debug/tracing`).
- **Unified cgroup v2 hierarchy** at `/sys/fs/cgroup`:
  - Socket owner hooks attach to the root unified cgroup.
  - Delegated writable `memory` controller (`Delegate=memory` and `DelegateSubgroup=daemon` on systemd) is required when Surge modules use `[Body Rewrite]` `jq` filters and recommended for Node.js Surge worker memory isolation.

Run `sudo kaguya check-kernel` to verify all capabilities non-disruptively.

## Sysctl Parameters

### Private Link & Namespace (`kaguya0` / `kaguyans`)

Kaguya always configures its own internal `kaguya0` interface and `kaguyans` namespace (`accept_local=1`, `src_valid_mark=1`, `rp_filter`, IPv6 link-local `fe80::ecee:eeff:feee:eeee/128`, and policy table `2023`).

### Host Forwarding (`auto_config_kernel_parameter`)

When `global.lan_interface` is configured and `global.auto_config_kernel_parameter: true` is set, Kaguya automatically applies on the host:

- `net.ipv4.ip_forward = 1`
- `net.ipv6.conf.all.forwarding = 1`
- `net.ipv4.conf.<lan>.rp_filter = 2` (relaxed from `1` when strict reverse-path filtering would drop asymmetric routed traffic)
- Disables ICMP redirects (`send_redirects = 0`) on bound LAN interfaces where needed.

If `auto_config_kernel_parameter` is `false`, persist these settings in `/etc/sysctl.d/99-kaguya.conf` manually when acting as a LAN gateway.
