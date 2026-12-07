# Troubleshooting

[English](./troubleshooting.md) | [简体中文](../zh/troubleshooting.md)

## Built-In Diagnostic Workflow

1. **Kernel & runtime environment**:

   ```sh
   sudo kaguya check-kernel
   ```

   Verifies Linux 6.13+, BTF, TCX, Netkit/veth, `SK_LOOKUP`, cgroup v2, `bpffs`, and `nf_conntrack` BPF kfuncs.
2. **Configuration & static policy dry-run**:

   ```sh
   sudo kaguya validate -c /etc/kaguya/config.kaguya
   sudo kaguya explain route https://example.com --resolve
   sudo kaguya explain dns example.com
   ```

3. **Live daemon health & recent traffic**:

   ```sh
   sudo kaguya status --verbose
   sudo kaguya ui --view flows
   ```

4. **Collect a redacted support bundle**:

   ```sh
   sudo kaguya sysdump
   ```

   Produces `kaguya-sysdump.<timestamp>.tar.gz` containing kernel/sysctl/link/BPF/status diagnostics without private keys or credentials.

## Common Issues

### LAN Clients Have No Connectivity

- Ensure `global.lan_interface` lists the exact bridge or NIC facing LAN clients (for example `br-lan`), and set `global.auto_config_kernel_parameter: true` so IPv4/IPv6 forwarding and loose `rp_filter` are enabled.
- Check host `nftables` / `iptables` `forward` chains or distro firewalls (firewalld/ufw): open `global.tproxy_port` (default `12345` TCP/UDP) on loopback/`kaguyans` if strict input policies drop non-established local traffic, and verify `forward` does not drop LAN-to-WAN packets.

### `domain(...)` Rules Do Not Match Direct or Browser-Cached Connections

- Kernel `domain(...)` matching relies on DNS answers observed by Kaguya in `DomainRegistry`. If a browser uses encrypted DNS (DoH) directly to an external IP without passing port 53 or a configured `dns-router` through Kaguya, initial kernel classification sees only the destination IP; proxied/bumped connections can still be re-evaluated in userspace via TLS/QUIC SNI when `reroute_mode` is `while_needed` or `while_possible`.
- Inspect retained domain-IP pairs with `sudo kaguya explain domain example.com` or offline with `sudo kaguya registry dump`.

### Coexisting With a Local UDP Server (e.g., WireGuard / Shadowsocks Server)

When running Kaguya on a public VPS alongside a local UDP server, prevent outbound server replies from being mistaken for DNS or proxied:

```text
routing {
  rules {
    l4proto(udp) && sport(51820) -> must
  }
  l4proto(udp) && sport(51820) -> direct
  # ... remaining rules ...
  fallback: proxy
}
```

`must` skips automatic port-53 interception and `direct` keeps those reply packets in the kernel.

### Slow First Handshake on Domestic Sites

Broad geosite lists such as `geosite:geolocation-!cn` include CA OCSP/CRL responders (for example `ocsp.digicert.cn`). Resolving or routing those responders inconsistently can stall TLS verification. Test suspect hostnames with `kaguya explain dns <host>` and `kaguya explain route <host>`.

### Surge `[Body Rewrite]` `jq` Rules Fail Preflight

`http-request-jq` and `http-response-jq` run in isolated worker cgroups and require delegated cgroup v2 `memory` controller access (`Delegate=memory` and `DelegateSubgroup=daemon` in `kaguya.service`). Verify your service unit matches [`install/kaguya.service`](../../install/kaguya.service).

### Virtual NIC Checksum Offload Drops (`tx-checksum-ip-generic`)

On certain paravirtualized NICs (`virtio_net` on older hypervisors), generic TX checksum offload can corrupt redirected packets. Disable it on the WAN interface (`ethtool -K eth0 tx-checksum-ip-generic off`, or set `services.kaguya.disableTxChecksumIpGeneric = true;` on NixOS) and inspect packet drops with `sudo kaguya trace --drop-only`.
