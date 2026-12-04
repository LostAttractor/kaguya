# How It Works

[English](./how-it-works.md) | [简体中文](../zh/how-it-works.md)

Kaguya's core design rule is **keep work in eBPF; send only explicitly matched proxy, DNS, destination-rewrite, or MITM traffic to userspace**.

## Data Plane Overview

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../assets/data-plane-dark.svg">
  <img alt="Kaguya Data Plane" src="../assets/data-plane.svg" width="100%">
</picture>

```mermaid
flowchart LR
  Client["Local Process / LAN Device"] --> TCX["TCX Ingress / Egress (eBPF)"]
  TCX -- "direct / block" --> Native["Linux Kernel Forwarding / Drop"]
  TCX -- "proxy / port 53 / dnat / bump / MITM" --> Link["kaguya0 <-> kaguya0peer (kaguyans)"]
  Link --> SkLookup["SK_LOOKUP -> Userspace Listener"]
  SkLookup --> CP["Userspace Control Plane"]
  CP --> DNS["DNS Relay + Plugins + DomainRegistry"]
  CP --> MITM["HTTP/1.1, H2, H3 MITM + Plugins"]
  CP --> Outbound["Outbound Dialer / Direct / Block"]
  DNS -. "Update domain_routing_map" .-> TCX
```

## Packet Lifecycle

1. **Socket & interface classification**:
   - For host-originated traffic (`wan_interface`), cgroup v2 socket hooks record the owning PID/process name (`pname`) and identify Kaguya's own control-plane sockets via `daemon_identity_map` (and `global.so_mark_from_kaguya`) so outbound proxy sockets never loop back into capture.
   - For LAN gateway traffic (`lan_interface`), TCX ingress preserves the client's L2 MAC address (including bridge port FDB origin when attached to a Linux bridge) and ingress interface index.
2. **In-kernel policy evaluation**:
   - Compiled eBPF routing programs evaluate destination overrides (`dnat`), flow controls (`must`, `bump`), MITM capture scopes, and policy routing rules in statement order.
   - Domain rules (`domain(...)`) in eBPF consult `domain_routing_map`, which is populated from DNS answers observed by Kaguya and restored across restarts from `/var/lib/kaguya/domain-registry.{base,journal}`.
   - If the kernel verdict is `direct` (with no userspace capture requirement) or `block`, the packet is forwarded natively by the Linux network stack or dropped immediately in eBPF.
3. **Private namespace handoff (`kaguyans`)**:
   - Packets requiring userspace handling are redirected over the `kaguya0` ↔ `kaguya0peer` Netkit L2 pair (falling back to `veth` only if the kernel lacks `CONFIG_NETKIT`) into the isolated `kaguyans` network namespace (`/run/netns/kaguyans`).
   - Inside `kaguyans`, policy routing (`fwmark 0x08000000` → table `2023`) and an `SK_LOOKUP` BPF program steer TCP streams and UDP flows into Kaguya's listener on `global.tproxy_port` without mutating host `iptables`/`nftables` TPROXY rules.
4. **Userspace sniffing, DNS, MITM, and outbound dialing**:
   - **Port-53 DNS**: Automatically enters the DNS middleware chain (`dns-cache` → `surge` → `dns-router` → core relay), records correlated `A`/`AAAA` mappings into `DomainRegistry`, and projects active rule bitmaps back into eBPF.
   - **TLS / HTTP / QUIC sniffing**: When `dial_target_override` or `reroute_mode` requires it, Kaguya inspects initial TLS ClientHello SNI, HTTP `Host`, or QUIC Initial frames within `sniffing_timeout`, cross-checks the hostname according to `sniff_verify_mode`, and optionally re-evaluates routing.
   - **MITM & plugins**: Admitted HTTP/1.1, HTTP/2, and HTTP/3 flows pass through per-authority plugin chains (`component/mitm`) before upstream dialing.
   - **Outbound relay**: Proxied TCP and full-cone/symmetric UDP associations dial through the selected `group` or `node` in the host network namespace.
