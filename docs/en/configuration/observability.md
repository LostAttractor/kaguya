# Moon Observability & TLS Keylog

[English](./observability.md) | [简体中文](../../zh/configuration/observability.md)

**Moon** is Kaguya's real-time L4/L7/DNS observability subsystem, powering `kaguya observe` (alias `kaguya moon`), the interactive terminal console (`kaguya ui`), and the **Observe** workspace (codename **Pancake**) in the Network Panel Web UI. All Moon endpoints require **administrator** access.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/moon-observability-dark.svg">
  <img alt="Moon & Pancake Observability Architecture" src="../../assets/moon-observability.svg" width="100%">
</picture>

## `observability {}` Configuration

Moon is **enabled by default**. Customize ring capacities, kernel direct-flow sampling, or Wireshark TLS keylog retention in `observability {}`:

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

- `kernel_flow_events`: Enabled by default (`true`, or toggled live via `kaguya observe capabilities --kernel-flow-events false`), so eBPF emits open/close telemetry for pure kernel-direct flows without moving their packets into userspace.
- City/ASN map attribution automatically discovers MaxMind / DB-IP `.mmdb` databases (`GeoLite2-City.mmdb`, `GeoLite2-ASN.mmdb`, `dbip-city-lite.mmdb`) in asset directories alongside `geoip.dat`.

## CLI, TUI & Web Workflows

[![Pancake Web Console live demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web-preview.webp)](https://kaguya-assets.lostattractor.net/demos/v1/demo-pancake-web.webp)

![Moon Interactive TUI demo](https://kaguya-assets.lostattractor.net/demos/v1/demo-moon-tui.webp)

```sh
# Interactive terminal UI (defaults to lightweight Control/Overview; loads Observe on demand):
sudo kaguya ui
sudo kaguya ui --view flows

# Runtime Observe settings / capabilities (alias: settings, caps):
sudo kaguya observe settings

# Stream live flows, DNS queries, or L7 exchanges with plugin attribution filters:
sudo kaguya observe flows -f -e 'domain(suffix: github.com) && l4proto(tcp)'
sudo kaguya observe dns -f --qname example.com --plugin dns-router --mutated
sudo kaguya observe l7 -f --host api.example.com --plugin surge --mutated

# Export captured flows or HTTP exchanges (JSONL / CSV / HAR):
sudo kaguya observe export flows --format csv -o flows.csv
sudo kaguya observe export l7 --format har --include-bodies -o capture.har
```

In the Web UI, open **Observe** (`#observe/topology` for Live Topology & Traffic Log, `#observe/traffic` for Traffic Rankings & 2D/3D World Globe). Flow filter inputs accept structured tokens (`outbound:proxy`, `-country:CN`) and Kaguya rule predicates (`domain(suffix:example.com) && dport(443)`), while the L7 and DNS sub-filter strips provide dedicated Plugin inputs and Mutated toggles (in the interactive TUI `kaguya ui`, quick-filter search also accepts `plugin:surge` and `mutated` tokens).

Both L7 exchanges (`L7PluginStep`) and DNS records (`DNSPluginStep`, `plugin_mutated`) carry structured per-plugin trace steps recorded through `TraceRecorder` (`rule`, `reason`, `outcome`, bounded auto-redacted `attributes`, and timed `events`), preserved even when body capture is off.

## Dynamic L7 Inspection (`observe inspect`)

Inspect encrypted HTTPS/HTTP/2/HTTP/3 headers and bodies for specific hosts — or directly for a plugin's declared HTTP scope patterns — on demand without editing `config.kaguya` (requires `mitm.enabled: true` and client CA trust):

```sh
sudo kaguya observe inspect enable --host '*.example.com' --capture-body --max-body-bytes 65536
sudo kaguya observe inspect enable --plugin surge --capture-body
sudo kaguya observe inspect status
sudo kaguya observe inspect show <EXCHANGE-ID> --body
sudo kaguya observe inspect disable
```

Select a plugin by instance ID. Each selected instance keeps its own HTTP host, port and exclusion rules. Using `--plugin` or `--host` alone replaces the previous targets. Give both flags to capture traffic matching either selection. Use `--add-host` to extend the current host list. The Web capture panel lists selected plugins and clears both selections on Reset.

Sensitive headers (`Authorization`, `Cookie`, `Set-Cookie`, `Proxy-Authorization`, `X-Api-Key`) are redacted by default unless `--no-redact-headers` is set explicitly.

## Live Wireshark TLS Decryption (`observe keylog`)

Stream NSS `SSLKEYLOGFILE` secrets directly from memory into Wireshark or `tshark` without writing persistent keys on the router:

```sh
kaguya-client observe keylog pull -o /tmp/kaguya-sslkeylog.log --auto-enable --purge-on-exit
wireshark -o tls.keylog_file:/tmp/kaguya-sslkeylog.log
```
