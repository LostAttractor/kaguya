// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { execFileSync } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createServer as createTLSServer } from "node:https";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createObserveMockState, handleObserveRequest, type ObserveMockState } from "../../../../web/tests/observe-fixtures.ts";

const DEFAULT_DEMO_NOW_MS = Date.parse("2026-11-21T06:00:01Z");

export function createDemoObserveState(): ObserveMockState {
  const observeMock = createObserveMockState();

  // Enrich flows with additional global destinations & MITM H2/H3 traffic for topology & globe scenes.
  observeMock.flows.push(
    {
      id: "flow-109",
      flow_id: "109",
      state: "active",
      datapath: "mitm",
      verdict: "mitm",
      protocol: "udp",
      ip_version: 4,
      started_at: "2026-11-21T05:59:48Z",
      updated_at: "2026-11-21T06:00:01Z",
      duration_ms: 13_400,
      source_ip: "192.168.1.32",
      source_port: 61204,
      dest_ip: "142.250.196.170",
      dest_port: 443,
      domain: "youtubei.googleapis.com",
      sni: "youtubei.googleapis.com",
      mac: "02:00:00:00:00:32",
      hostname: "apple-tv",
      client_sets: ["media-devices"],
      outbound: "proxy_jp",
      node_id: "node-tokyo",
      node_name: "Tokyo Edge 01",
      rule: { generation: 7, policy: "main", rule_id: "routing/08", expression: "domain(geosite:youtube) -> proxy_jp" },
      dest_geo: { country_code: "JP", country_name: "Japan", city: "Tokyo", latitude: 35.6762, longitude: 139.6503, asn: 15169, as_org: "Google LLC" },
      node_geo: { country_code: "JP", country_name: "Japan", city: "Tokyo", latitude: 35.6762, longitude: 139.6503, asn: 2497, as_org: "IIJ" },
      upload_bytes: 128_400,
      download_bytes: 18_450_000,
      upload_rate_bps: 42_000,
      download_rate_bps: 3_420_000,
      mitm: true,
      l7_protocol: "h3",
      l7_count: 4,
      has_keylog: true,
      dns_count: 1,
      dns_upstream: "cloudflare-doh",
      dns_rcode: "NOERROR",
    },
    {
      id: "flow-110",
      flow_id: "110",
      state: "active",
      datapath: "mitm",
      verdict: "mitm",
      protocol: "tcp",
      ip_version: 4,
      started_at: "2026-11-21T05:59:51Z",
      updated_at: "2026-11-21T06:00:01Z",
      duration_ms: 9_800,
      source_ip: "192.168.1.45",
      source_port: 51908,
      dest_ip: "119.29.29.98",
      dest_port: 443,
      domain: "api.bilibili.com",
      sni: "api.bilibili.com",
      mac: "02:00:00:00:00:45",
      hostname: "pixel-9",
      client_sets: ["mobile"],
      outbound: "direct",
      rule: { generation: 7, policy: "main", rule_id: "routing/04", expression: "domain(geosite:bilibili) -> direct" },
      dest_geo: { country_code: "CN", country_name: "China", city: "Shanghai", latitude: 31.2304, longitude: 121.4737, asn: 45090, as_org: "Tencent Cloud" },
      upload_bytes: 64_200,
      download_bytes: 2_310_000,
      upload_rate_bps: 16_000,
      download_rate_bps: 640_000,
      mitm: true,
      l7_protocol: "h2",
      l7_count: 3,
      has_keylog: true,
      dns_count: 1,
      dns_upstream: "alidns-doq",
      dns_rcode: "NOERROR",
    },
    {
      id: "flow-111",
      flow_id: "111",
      state: "active",
      datapath: "userspace",
      verdict: "proxy",
      protocol: "tcp",
      ip_version: 4,
      started_at: "2026-11-21T05:59:40Z",
      updated_at: "2026-11-21T06:00:00Z",
      duration_ms: 20_400,
      source_ip: "192.168.1.24",
      source_port: 44120,
      dest_ip: "151.101.114.132",
      dest_port: 443,
      domain: "deb.debian.org",
      sni: "deb.debian.org",
      mac: "02:00:00:00:00:24",
      hostname: "workstation-linux",
      client_sets: ["dev-workstation"],
      process_name: "apt",
      outbound: "proxy_eu",
      node_id: "node-fra",
      node_name: "Frankfurt Core",
      rule: { generation: 7, policy: "main", rule_id: "routing/21", expression: "domain(suffix: debian.org) -> proxy_eu" },
      dest_geo: { country_code: "DE", country_name: "Germany", city: "Frankfurt", latitude: 50.1109, longitude: 8.6821, asn: 54113, as_org: "Fastly, Inc." },
      node_geo: { country_code: "DE", country_name: "Germany", city: "Frankfurt", latitude: 50.1109, longitude: 8.6821, asn: 24940, as_org: "Hetzner Online" },
      upload_bytes: 52_000,
      download_bytes: 9_640_000,
      upload_rate_bps: 14_000,
      download_rate_bps: 1_850_000,
    },
    {
      id: "flow-112",
      flow_id: "112",
      state: "active",
      datapath: "userspace",
      verdict: "proxy",
      protocol: "udp",
      ip_version: 4,
      started_at: "2026-11-21T05:59:30Z",
      updated_at: "2026-11-21T06:00:01Z",
      duration_ms: 31_200,
      source_ip: "192.168.1.10",
      source_port: 55890,
      dest_ip: "162.159.135.232",
      dest_port: 443,
      domain: "gateway.discord.gg",
      sni: "gateway.discord.gg",
      mac: "02:00:00:00:00:10",
      hostname: "macbook-pro",
      client_sets: ["dev-workstation"],
      outbound: "proxy_sg",
      node_id: "node-sin",
      node_name: "Singapore 02",
      rule: { generation: 7, policy: "main", rule_id: "routing/19", expression: "domain(geosite:discord) -> proxy_sg" },
      dest_geo: { country_code: "SG", country_name: "Singapore", city: "Singapore", latitude: 1.3521, longitude: 103.8198, asn: 13335, as_org: "Cloudflare, Inc." },
      node_geo: { country_code: "SG", country_name: "Singapore", city: "Singapore", latitude: 1.3521, longitude: 103.8198, asn: 16509, as_org: "AWS Singapore" },
      upload_bytes: 218_000,
      download_bytes: 1_420_000,
      upload_rate_bps: 64_000,
      download_rate_bps: 310_000,
    },
  );

  observeMock.inspect = {
    ...observeMock.inspect,
    active: true,
    config: {
      ...observeMock.inspect.config,
      enabled: true,
      capture_body: true,
      max_body_bytes: 262_144,
      hosts: ["api.github.com", "youtubei.googleapis.com", "api.bilibili.com"],
    },
  };

  return observeMock;
}

const MIME_TYPES: Record<string, string> = {
  html: "text/html; charset=utf-8",
  js: "text/javascript; charset=utf-8",
  css: "text/css; charset=utf-8",
  json: "application/json",
  svg: "image/svg+xml",
  txt: "text/plain",
};

export interface DemoServer {
  origin: string;
  close(): Promise<void>;
}

export async function startDemoServer(bundleDir: string, nowMs = DEFAULT_DEMO_NOW_MS): Promise<DemoServer> {
  const observeMock = createDemoObserveState();
  const upSeries = [120_000, 185_000, 240_000, 310_000, 280_000, 420_000, 390_000, 510_000, 470_000, 620_000, 540_000, 680_000, 610_000, 590_000, 740_000, 690_000, 630_000, 710_000];
  const downSeries = [1_400_000, 2_100_000, 3_250_000, 4_800_000, 4_120_000, 6_450_000, 5_900_000, 7_820_000, 7_150_000, 9_200_000, 8_400_000, 10_600_000, 9_100_000, 8_750_000, 11_400_000, 10_200_000, 9_450_000, 10_800_000];

  const groups = [
    {
      name: "proxy_jp",
      policy: "min_moving_avg",
      health: "healthy",
      connectivity: "available",
      availability: { switches: { total: 4, failovers_total: 1, reselects_total: 3, manual_switches_total: 0, recent_24h: 2, failovers_24h: 1, reselects_24h: 1, manual_switches_24h: 0, last_switch_at: new Date(nowMs - 600_000).toISOString() } },
      stats: { active_connections: 18, total_connections: 1842, upload_bytes: 184_200_000, download_bytes: 4_820_000_000, history: { upload_bytes_per_second: upSeries, download_bytes_per_second: downSeries } },
      nodes: [
        { name: "Tokyo Edge 01 (Hysteria2)", checks_connectivity: true, healthy: true, health: "healthy", latency_ms: 24.3, stats: { active_connections: 18, total_connections: 1620, upload_bytes: 160_000_000, download_bytes: 4_310_000_000 } },
        { name: "Osaka Failover 02 (VLESS)", checks_connectivity: true, healthy: true, health: "healthy", latency_ms: 33.8, stats: { active_connections: 0, total_connections: 222, upload_bytes: 24_200_000, download_bytes: 510_000_000 } },
      ],
    },
    {
      name: "proxy_us",
      policy: "failover",
      health: "healthy",
      connectivity: "available",
      stats: { active_connections: 9, total_connections: 642, upload_bytes: 62_400_000, download_bytes: 1_240_000_000, history: { upload_bytes_per_second: upSeries, download_bytes_per_second: downSeries } },
      nodes: [
        { name: "San Jose Core (TUIC v5)", checks_connectivity: true, healthy: true, health: "healthy", latency_ms: 118.4, stats: { active_connections: 9, total_connections: 580, upload_bytes: 58_000_000, download_bytes: 1_120_000_000 } },
        { name: "Seattle Backup (AnyTLS)", checks_connectivity: true, healthy: false, health: "unhealthy", stats: { active_connections: 0, total_connections: 62 } },
      ],
    },
    {
      name: "proxy_sg",
      policy: "min_moving_avg",
      health: "healthy",
      connectivity: "available",
      stats: { active_connections: 6, total_connections: 410, upload_bytes: 41_000_000, download_bytes: 890_000_000, history: { upload_bytes_per_second: upSeries, download_bytes_per_second: downSeries } },
      nodes: [
        { name: "Singapore 02 (VLESS Reality)", checks_connectivity: true, healthy: true, health: "healthy", latency_ms: 52.1, stats: { active_connections: 6, total_connections: 410 } },
      ],
    },
    {
      name: "direct",
      target_kind: "builtin",
      health: "healthy",
      stats: { active_connections: 31, total_connections: 4920, upload_bytes: 312_000_000, download_bytes: 2_980_000_000, history: { upload_bytes_per_second: upSeries, download_bytes_per_second: downSeries } },
      nodes: [{ name: "direct", checks_connectivity: false, health: "unknown", stats: { active_connections: 31 } }],
    },
  ];

  const selectors = [
    {
      name: "proxy_jp",
      node_id: "node-tokyo",
      default_node_id: "node-tokyo",
      track_all: true,
      overridden: false,
      nodes: [
        { id: "node-tokyo", name: "Tokyo Edge 01 (Hysteria2)", health: "healthy", healthy: true, tested: true, tracking: true, checking: false, latency_ms: 24.3, checked_at: new Date(nowMs - 15_000).toISOString() },
        { id: "node-osaka", name: "Osaka Failover 02 (VLESS)", health: "healthy", healthy: true, tested: true, tracking: true, checking: false, latency_ms: 33.8, checked_at: new Date(nowMs - 15_000).toISOString() },
        { id: "node-sin", name: "Singapore 02 (Reality)", health: "healthy", healthy: true, tested: true, tracking: true, checking: false, latency_ms: 52.1, checked_at: new Date(nowMs - 15_000).toISOString() },
      ],
    },
  ];

  const device = {
    source_ip: "192.168.1.10",
    mac: "02:00:00:00:00:10",
    sets: [
      { name: "dev-workstation", description: "Developer routing & MITM", joined: true },
      { name: "media-devices", description: "Streaming & YouTube H3 MITM", joined: false },
      { name: "gaming", description: "Low-latency UDP direct/JP", joined: false },
    ],
    mitm: {
      enabled: true,
      default: true,
      override: null,
      ca_fingerprint: "SHA256:9F:3B:21:8C:4D:7E:12:A4:E6:B0:51:99",
      active_plugins: ["surge", "youtube-adblock", "bilijump"],
    },
  };

  const explainPayload = {
    schema: 1,
    generation: 7,
    observed_at: new Date(nowMs).toISOString(),
    context: [
      { name: "mac", value: "02:00:00:00:00:10", source: "request" },
      { name: "client", value: "dev-workstation", source: "membership" },
      { name: "policy", value: "main", source: "default" },
    ],
    current: {
      decision: {
        complete: true,
        verdict: "userspace",
        outbound: "proxy_jp",
        rule_id: "routing/08",
        policy: "main",
        targets: ["142.250.196.170:443"],
        mark: 0,
        must: false,
      },
      steps: [
        { id: "routing/01", stage: "kernel", expression: "dip(geoip:private) -> direct", status: "skipped", match: "no_match", reason: "predicate_false" },
        { id: "routing/04", stage: "kernel", expression: "domain(geosite:cn) -> direct", status: "skipped", match: "no_match", reason: "predicate_false" },
        { id: "routing/08", stage: "userspace", expression: "domain(geosite:youtube) -> proxy_jp", status: "selected", match: "match", reason: "terminal_decision" },
        { id: "mitm/02", stage: "mitm", expression: "client(dev-workstation) && domain(youtubei.googleapis.com) -> plugin(youtube-adblock)", status: "selected", match: "match", reason: "mitm_enabled" },
      ],
      domains: [
        { domain: "youtubei.googleapis.com", ip: "142.250.196.170", resident: true, source: "domain_registry" },
      ],
      outbounds: [
        {
          name: "proxy_jp",
          policy: "min_moving_avg",
          network: "tcp4",
          available: true,
          random: false,
          selected: "Tokyo Edge 01 (Hysteria2)",
          observed_at: new Date(nowMs - 12_000).toISOString(),
          nodes: [
            { name: "Tokyo Edge 01 (Hysteria2)", usable: true, selected: true, reason: "24.3ms moving avg" },
            { name: "Osaka Failover 02 (VLESS)", usable: true, selected: false, reason: "33.8ms moving avg" },
          ],
        },
      ],
      notes: ["Matched authentic DomainRegistry IPv4 record (no Fake-IP).", "MITM plugin chain: youtube-adblock (HTTP/3 QUIC)."],
    },
  };

  const certDir = await mkdtemp(join(tmpdir(), "kaguya-demo-tls-"));
  let server: ReturnType<typeof createTLSServer> | undefined;
  try {
    const keyPath = join(certDir, "key.pem");
    const certPath = join(certDir, "cert.pem");
    execFileSync("openssl", [
      "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
      "-nodes", "-keyout", keyPath, "-out", certPath, "-days", "1",
      "-subj", "/CN=127.0.0.1", "-addext", "subjectAltName=IP:127.0.0.1",
    ]);
    const [tlsKey, tlsCert] = await Promise.all([readFile(keyPath), readFile(certPath)]);

    server = createTLSServer({ key: tlsKey, cert: tlsCert }, async (req, res) => {
      const url = req.url || "/";
      const json = (data: unknown, status = 200) => {
        res.writeHead(status, { "Content-Type": "application/json", "Cache-Control": "no-store" });
        res.end(JSON.stringify(data));
      };
      try {
        if (!url.startsWith("/api/")) {
          const clean = url.split("?")[0]!;
          if (clean === "/favicon.ico") { res.writeHead(204).end(); return; }
          const rel = clean === "/" ? "index.html" : clean.slice(1);
          const ext = rel.split(".").at(-1) || "html";
          const data = await readFile(join(bundleDir, rel));
          res.writeHead(200, { "Content-Type": MIME_TYPES[ext] || "application/octet-stream", "Cache-Control": "no-store" });
          res.end(data);
          return;
        }

        if (url.startsWith("/api/moon")) {
          const chunks: Buffer[] = [];
          for await (const chunk of req) chunks.push(chunk as Buffer);
          const rawBody = Buffer.concat(chunks).toString();
          await handleObserveRequest(req, res, observeMock, { admin: true, loginRequired: false, denied: false, enabled: true }, rawBody);
          return;
        }

        if (url === "/api/session") return json({ auth_mode: "admin_key", admin_enabled: true, observe_cache_scope: "demo-1", features: { moon: true } });
        if (url === "/api/selectors") return json({ auth_mode: "admin_key", admin_enabled: true, selectors });
        if (url === "/api/status") {
          return json({
            schema: 19,
            version: "kaguya-2026.12",
            started_at: new Date(nowMs - 86_400_000 * 14).toISOString(),
            uptime: 86_400e9 * 14,
            buffer_memory: { limit: 268435456, used: 18_874_368, peak: 44_040_192, denied: 0 },
            stats: { active_connections: 64, total_connections: 7814, upload_bytes: 599_600_000, download_bytes: 9_930_000_000, history: { upload_bytes_per_second: upSeries, download_bytes_per_second: downSeries } },
            direct_fallback_connections: 0,
            groups,
            tables: [],
            compiled_plugins: ["surge", "dns-router", "dns-cache", "youtube-adblock", "bilijump"],
            plugins: [
              { name: "surge", kind: "mitm", status: "running" },
              { name: "youtube-adblock", kind: "mitm", status: "running" },
              { name: "bilijump", kind: "mitm", status: "running" },
              { name: "dns-router", kind: "dns", status: "running" },
              { name: "dns-cache", kind: "dns", status: "running" },
            ],
          });
        }
        if (url === "/api/traffic/series" || url === "/api/device/traffic/series") {
          const series = upSeries.map((u, i) => {
            const d = downSeries[i]!;
            const pu = Math.round(u * 0.72);
            const pd = Math.round(d * 0.76);
            return {
              timestamp: new Date(nowMs - (upSeries.length - 1 - i) * 5000).toISOString(),
              upload_bps: u, download_bps: d,
              proxy_upload_bps: pu, proxy_download_bps: pd,
              direct_upload_bps: u - pu, direct_download_bps: d - pd,
              active_connections: 52 + (i % 15),
            };
          });
          return json({
            schema: 1, observed_at: new Date(nowMs).toISOString(), window: "1m", step_seconds: 5,
            active_connections: 64, total_connections: 7814,
            upload_bytes: 599_600_000, download_bytes: 9_930_000_000,
            upload_rate_bps: upSeries.at(-1)!, download_rate_bps: downSeries.at(-1)!,
            peak_upload_bps: Math.max(...upSeries), peak_download_bps: Math.max(...downSeries),
            series,
          });
        }
        if (url === "/api/device") return json(device);
        if (url === "/api/device/status") {
          return json({ device, scope: "userspace_upstream", started_at: new Date(nowMs - 86_400_000 * 14).toISOString(), stats: groups[0]!.stats, outbounds: [{ name: "proxy_jp", stats: groups[0]!.stats }] });
        }
        if (url === "/api/device/context") {
          return json({ generation: 7, context: { source_ip: device.source_ip, mac: device.mac, link_type: "ethernet" }, device, fields: [{ name: "mac", value: device.mac, source: "request" }] });
        }
        if (url === "/api/devices") {
          return json({
            devices: [
              { mac: "02:00:00:00:00:10", hostname: "macbook-pro", ips: ["192.168.1.10"], active: true, active_flows: 8, upload_rate_bps: 420_000, download_rate_bps: 4_200_000, client_sets: ["lan"], mitm_override: "inherit" },
              { mac: "02:00:00:00:00:24", hostname: "workstation-linux", ips: ["192.168.1.24"], active: true, active_flows: 6, upload_rate_bps: 180_000, download_rate_bps: 2_100_000, client_sets: ["dev-workstation"], mitm_override: "enabled" },
              { mac: "02:00:00:00:00:32", hostname: "apple-tv", ips: ["192.168.1.32"], active: true, active_flows: 4, upload_rate_bps: 90_000, download_rate_bps: 3_600_000, client_sets: ["media"], mitm_override: "enabled" },
              { mac: "02:00:00:00:00:45", hostname: "pixel-9", ips: ["192.168.1.45"], active: true, active_flows: 3, upload_rate_bps: 55_000, download_rate_bps: 900_000, client_sets: ["lan"], mitm_override: "inherit" },
            ],
          });
        }
        if (url.endsWith("/diagnostics/explain")) return json(explainPayload);
        if (url === "/api/certificate") return json({ subject: "CN=Kaguya Gateway Root CA", fingerprint: device.mitm.ca_fingerprint, not_after: "2036-01-01T00:00:00Z" });
        json({ error: "Not found" }, 404);
      } catch (err) {
        console.error("Demo server error:", err);
        res.writeHead(500).end();
      }
    });

    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    const addr = server.address();
    if (!addr || typeof addr === "string") throw new Error("Failed to bind demo TLS server");
    const activeServer = server;

    return {
      origin: `https://127.0.0.1:${addr.port}`,
      async close() {
        for (const s of observeMock.activeStreams) s.end();
        activeServer.closeAllConnections();
        await new Promise<void>(resolve => activeServer.close(() => resolve()));
        await rm(certDir, { recursive: true, force: true });
      },
    };
  } catch (err) {
    server?.close();
    await rm(certDir, { recursive: true, force: true });
    throw err;
  }
}
