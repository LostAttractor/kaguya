# Static Policy Diagnostics (`explain`)

[English](./explain.md) | [简体中文](../../zh/configuration/explain.md)

`kaguya explain` (also available in `kaguya-client` and the Web **Explain** tab) evaluates how the active daemon configuration handles a hypothetical connection, DNS query, domain record, outbound group, or HTTP plugin chain **without sending target traffic, mutating caches, or executing scripts**.

![CLI route explain and HA status demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-cli-explain.webp)

## Subcommands & Examples

```sh
# 1. Explain L3/L4/SNI routing (distinguishes kernel direct vs userspace direct):
sudo kaguya explain route https://api.github.com --resolve
sudo kaguya explain route 1.1.1.1:443 --protocol udp --mac 02:00:00:00:00:10 --interface br-lan

# 2. Compare what-if client-set membership changes before saving:
sudo kaguya explain route https://store.steampowered.com --resolve --mac 02:00:00:00:00:10 --join gaming

# 3. Explain DNS middleware, cache eligibility, and dns-router rules:
sudo kaguya explain dns www.example.com --qtype AAAA

# 4. Inspect retained DomainRegistry mappings and rule bitmaps for a domain:
sudo kaguya explain domain www.example.com

# 5. Inspect per-network node latency scores and selection inside an outbound group:
sudo kaguya explain outbound proxy --network tcp4

# 6. Explain declarative MITM / Surge / Go HTTP plugin scopes and rewrites:
sudo kaguya explain plugins https://example.com/api/v1 --resolve --mac 02:00:00:00:00:50
```

## Context & What-If Flags

All `explain` commands accept simulated client context flags:

- `--self` (use caller's LAN identity when connected over HTTPS), `--mac <MAC>`, `--source-ip <IP>`, `--source-port <PORT>`, `--interface <IFNAME>`, `--policy <POLICY>`, `--origin lan|local|daemon`, `--dscp <N>`.
- `--join <client_set>` / `--leave <client_set>`: Computes a side-by-side comparison between current and proposed `client {}` memberships.
- `--resolve`: Performs an isolated lookup when no destination IP is supplied, simulating the chosen IP without inserting a live kernel domain mapping.
- `kaguya observe explain <FLOW-ID>` re-evaluates an already captured Moon flow record against current rules.
