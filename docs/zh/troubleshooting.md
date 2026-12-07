# 故障排查

[English](../en/troubleshooting.md) | [简体中文](./troubleshooting.md)

## 标准诊断流程

1. **检查宿主机内核与运行环境**：

   ```sh
   sudo kaguya check-kernel
   ```

   逐项验证 Linux 6.13+、BTF、TCX、Netkit/veth、`SK_LOOKUP`、cgroup v2、`bpffs` 以及 `nf_conntrack` BPF kfunc。
2. **静态校验配置与推演策略**：

   ```sh
   sudo kaguya validate -c /etc/kaguya/config.kaguya
   sudo kaguya explain route https://example.com --resolve
   sudo kaguya explain dns example.com
   ```

3. **查看实时运行状态与流量**：

   ```sh
   sudo kaguya status --verbose
   sudo kaguya ui --view flows
   ```

4. **导出脱敏诊断归档**：

   ```sh
   sudo kaguya sysdump
   ```

   生成 `kaguya-sysdump.<timestamp>.tar.gz`（包含内核参数、网卡、命名空间、BPF 与运行状态快照，自动剥离私钥与凭据）。

## 常见问题

### 局域网（LAN）客户端无法上网

- 确认 `global.lan_interface` 填写了面向客户端的实际网桥或物理接口（如 `br-lan`），并开启 `global.auto_config_kernel_parameter: true` 以自动配置 IPv4/IPv6 转发和宽松 `rp_filter`。
- 检查宿主机 `nftables` / `iptables` 的 `forward` 链或发行版防火墙（如 firewalld、ufw）：确保未丢弃 LAN 到 WAN 的转发包，并在启用严格入站防火墙时放行 `global.tproxy_port`（默认 `12345` TCP/UDP）。

### `domain(...)` 规则未命中部分连接

- 内核态 `domain(...)` 分流依赖 `DomainRegistry` 记录的 DNS 域名—IP 证据。若客户端绕过 53 端口直接向外部发起加密 DoH 查询，内核首包匹配只能看到目标 IP；进入用户态的流量仍可在 `reroute_mode` 为 `while_needed` 或 `while_possible` 时依据嗅探到的 TLS/QUIC SNI 二次分流。
- 可使用 `sudo kaguya explain domain example.com`（在线）或 `sudo kaguya registry dump`（离线）检查当前缓存的域名映射。

### 与本机 UDP 服务端共存（如 VPS 上同时运行 WireGuard / Shadowsocks 服务端）

在公网服务器上同时运行 UDP 服务端与 Kaguya 时，需豁免服务端源端口回包，防止回包被代理或误判为 DNS 请求：

```text
routing {
  rules {
    l4proto(udp) && sport(51820) -> must
  }
  l4proto(udp) && sport(51820) -> direct
  # ... 其余路由规则 ...
  fallback: proxy
}
```

`must` 跳过自动 53 端口 DNS 拦截，`direct` 让回包保持在内核直连转发。

### 国内站点首次连接缓慢

诸如 `geosite:geolocation-!cn` 等宽泛集合有时会包含国内证书颁发机构的 OCSP/CRL 域名（如 `ocsp.digicert.cn`），导致握手期间证书状态查询被发往境外或超时。可用 `kaguya explain dns <域名>` 与 `kaguya explain route <域名>` 定位具体命中规则。

### Surge `[Body Rewrite]` 的 `jq` 规则预检失败

`http-request-jq` 与 `http-response-jq` 运行在受内存硬限保护的独立子 cgroup 中，要求服务具备 cgroup v2 `memory` 控制器委托权限（systemd 单元中的 `Delegate=memory` 与 `DelegateSubgroup=daemon`）。请核对服务配置是否与 [`install/kaguya.service`](../../install/kaguya.service) 一致。

### 虚拟网卡校验和卸载导致丢包（`tx-checksum-ip-generic`）

部分虚拟化环境（旧版宿主机上的 `virtio_net`）开启通用发送校验和卸载会导致重定向报文校验异常。可在出站接口执行 `ethtool -K eth0 tx-checksum-ip-generic off`（NixOS 下可设置 `services.kaguya.disableTxChecksumIpGeneric = true;`），并用 `sudo kaguya trace --drop-only` 定位内核丢包位置。
