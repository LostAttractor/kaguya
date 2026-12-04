# Flow Controls & Destination Overrides (`rules {}`)

[English](./destination-rules.md) | [简体中文](../../zh/configuration/destination-rules.md)

Each routing policy (or the anonymous root `routing {}` block) can declare a `rules {}` block for **pre-routing destination rewrites (`dnat`)** and **orthogonal flow controls (`must`, `bump`)**. None of these actions replaces ordinary `direct` / `proxy` / `block` outbound selection.

## Pipeline Order

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/routing-pipeline-dark.svg">
  <img alt="Policy Evaluation Pipeline" src="../../assets/routing-pipeline.svg" width="100%">
</picture>

For every packet/connection, Kaguya evaluates stages in a fixed order:

1. **Destination overrides (`dnat`)**: First matching `dnat(...)` rule wins, rewriting the target IP (and optional port) while preserving original `Host` / TLS SNI, source identity, ingress interface, and process name.
2. **Flow controls (`must`, `bump`) & MITM capture**: Flow-control flags accumulate across matching rules.
3. **Outbound routing**: Standard `routing` rules match against the **rewritten** destination IP and port to pick `direct`, `block`, or an outbound `group`/`node`.

## Actions in `rules {}`

```text
routing {
  rules {
    # 1. Skip automatic port-53 DNS interception (routing still chooses direct/proxy/block):
    pname(mosdns, unbound) -> must
    l4proto(udp) && sport(53) -> must

    # 2. Force matching flows through the userspace control plane (e.g., for SNI inspection):
    domain(full: api.example.com) && l4proto(tcp) -> bump

    # 3. Rewrite destination IP (keep original port):
    domain(full: cdn.example.com) && dport(443) -> dnat(198.51.100.20)
    ipversion(6) && domain(suffix: example.net) -> dnat('2001:db8::20')

    # 4. Rewrite both destination IP and port (quote IP:port; bracket IPv6):
    dip(192.0.2.53) && dport(53) -> dnat('198.51.100.53:1053')
    dip('2001:db8::53') && dport(53) -> dnat('[2001:db8::54]:1053')
  }

  # Outbound routing sees the rewritten destination (198.51.100.20:443, etc.):
  dip(198.51.100.20) -> direct
  fallback: proxy
}
```

## Key Semantics & Constraints

- **No DNS response tampering**: `dnat(...)` redirects connections at L3/L4 without forging DNS A/AAAA answers or breaking DNSSEC.
- **Domain filters in `dnat`**: Kernel candidate capture uses existing `DomainRegistry` mappings (no all-traffic fallback); in userspace, domain-conditioned `dnat` (including `!domain(...)`) verifies the sniffed TLS SNI / HTTP `Host` before applying the rewrite.
- **Precedence over Surge `[Host]`**: Native `dnat` rules run before Surge `[Host]` IP mappings, preserve UDP reply source addresses transparently, and still respect downstream `block` rules on the rewritten destination.
- **Policy locality**: Handwritten `rules {}` belong to their enclosing `routing.policy` (you can share flow/DNAT fragments via `rule_set` + `use` inside `rules {}`).
