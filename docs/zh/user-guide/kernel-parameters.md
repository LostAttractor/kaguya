# 内核要求与系统参数

[English](../../en/user-guide/kernel-parameters.md) | [简体中文](./kernel-parameters.md)

## 内核版本与架构

- 小端序架构下的 **Linux 6.13 及以上内核**（支持 `amd64`、`386`、`arm64`、`armv5`–`armv7`、`riscv64`、`loong64`、`mipsle`、`mips64le`、`ppc64le`）。
- 内核需同时保持 IPv4 与 IPv6 协议栈开启（即使在纯 IPv4 网络中也不可传入 `ipv6.disable=1`）。

## 必需的内核编译项（Kconfig）

| 子系统 | 内核配置项 |
| --- | --- |
| eBPF 核心与 BTF | `CONFIG_BPF=y`、`CONFIG_BPF_SYSCALL=y`、`CONFIG_BPF_JIT=y`、`CONFIG_DEBUG_INFO_BTF=y` |
| Cgroup 与命名空间 | `CONFIG_CGROUPS=y`、`CONFIG_CGROUP_BPF=y`、`CONFIG_NAMESPACES=y`、`CONFIG_NET_NS=y` |
| 网络栈与 TCX | `CONFIG_NET=y`、`CONFIG_INET=y`、`CONFIG_IPV6=y`、`CONFIG_IP_MULTIPLE_TABLES=y`、`CONFIG_NET_XGRESS=y`、`CONFIG_NET_INGRESS=y`、`CONFIG_NET_EGRESS=y` |
| 虚拟二层链路 | `CONFIG_NETKIT=y`（优先）或 `CONFIG_VETH=y`/`m` |
| Conntrack kfunc | `CONFIG_NETFILTER=y`、`CONFIG_NF_CONNTRACK=y`（若编译为 `=m` 模块，需已加载且开启 `CONFIG_DEBUG_INFO_BTF_MODULES=y`） |
| 跟踪事件 | `CONFIG_PERF_EVENTS=y`、`CONFIG_KPROBES=y`、`CONFIG_KPROBE_EVENTS=y`、`CONFIG_BPF_EVENTS=y` |

可选推荐配置项：

- `CONFIG_IPV6_MULTIPLE_TABLES=y`：用于双栈策略路由共存。
- `kprobes` 与 `/proc/kallsyms`：供 `kaguya trace` 丢包/路径追踪命令使用（支持 `amd64`、`arm64`、`riscv64`、`loong64`、`ppc64le`）。

Kaguya 完全通过 TCX 挂载，**不需要**传统的 `CONFIG_NET_CLS_BPF`、`CONFIG_NET_SCH_INGRESS` 或 `CONFIG_NET_CLS_ACT`。

## 必需的文件系统挂载与 Cgroup 委托

- **可写 `bpffs`**：挂载于 `/sys/fs/bpf`（用于在 `/sys/fs/bpf/kaguya` 下固定运行态映射与异常退出保护链路）。
- **`/sys/kernel/btf/vmlinux`** 与 `tracefs`（`/sys/kernel/tracing` 或 `/sys/kernel/debug/tracing`）。
- **统一层级 cgroup v2**（挂载于 `/sys/fs/cgroup`）：
  - 套接字归属钩子挂载在根统一层级上。
  - 当 Surge 模块使用 `[Body Rewrite]` 的 `jq` 规则时，服务必须拥有可写的 `memory` 控制器委托（systemd 下配置 `Delegate=memory` 与 `DelegateSubgroup=daemon`）；Node.js 运行时同样建议开启以获得内核级内存上限隔离。

部署前可执行 `sudo kaguya check-kernel` 完成完整的无干扰实时探测。

## Sysctl 内核参数

### 内部链路与命名空间（`kaguya0` / `kaguyans`）

Kaguya 始终自动管理其私有的 `kaguya0` 接口与 `kaguyans` 命名空间参数（`accept_local=1`、`src_valid_mark=1`、`rp_filter`、IPv6 链路本地地址 `fe80::ecee:eeff:feee:eeee/128` 及策略路由表 `2023`）。

### 宿主机转发参数（`auto_config_kernel_parameter`）

当配置了 `global.lan_interface` 且启用 `global.auto_config_kernel_parameter: true` 时，Kaguya 会自动在宿主机设置：

- `net.ipv4.ip_forward = 1`
- `net.ipv6.conf.all.forwarding = 1`
- `net.ipv4.conf.<lan>.rp_filter = 2`（当原值为严格模式 `1` 时放宽为宽松模式 `2`，避免非对称路由丢包）
- 在绑定的局域网接口上按需关闭 ICMP 重定向（`send_redirects = 0`）。

若将 `auto_config_kernel_parameter` 设为 `false`，作为旁路由/主路由网关时请在 `/etc/sysctl.d/99-kaguya.conf` 中手动持久化上述参数。
