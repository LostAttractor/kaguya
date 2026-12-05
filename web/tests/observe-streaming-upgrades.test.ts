import assert from "node:assert/strict";
import test from "node:test";
import { ObserveHistory } from "../src/observe/session-history.ts";
import { withTabClosedFlows } from "../src/observe/session-stats.ts";
import { buildTopProcessRows } from "../src/top-breakdown.tsx";
import { buildSeriesChartPoints, peakSeriesRate } from "../src/traffic-data.ts";
import { decodeObserveParams, encodeObserveParams } from "../src/url-state.ts";
import type { DNSQueryRecord, FlowRecord, L7ExchangeDetail, ObserveStatsResponse } from "../src/observe/types.ts";

class MemoryStorage implements Storage {
  private map = new Map<string, string>();
  get length() { return this.map.size; }
  clear() { this.map.clear(); }
  getItem(key: string) { return this.map.get(key) ?? null; }
  key(index: number) { return [...this.map.keys()][index] ?? null; }
  removeItem(key: string) { this.map.delete(key); }
  setItem(key: string, value: string) { this.map.set(key, value); }
}

test("ObserveHistory caches streamed l7_detail in memory only and never persists headers to sessionStorage", () => {
  const storage = new MemoryStorage();
  const history = new ObserveHistory(storage);
  const detail: L7ExchangeDetail = {
    schema: 1,
    exchange: {
      id: "ex-1",
      flow_id: "100",
      started_at: "2026-05-01T12:00:00Z",
      duration_ms: 18,
      scheme: "https",
      protocol: "HTTP/2.0",
      kind: "http",
      method: "GET",
      url: "https://secret.example/api?token=topsecret",
      host: "secret.example",
      path: "/api?token=topsecret",
      status: 200,
      outcome: "ok",
      request_bytes: 0,
      response_bytes: 512,
    },
    timings: { tls_ms: 5, dial_ms: 3, ttfb_ms: 8, transfer_ms: 2 },
    request_headers: [{ name: "X-Secret-Header", value: "live-only-value" }],
    response_headers: [{ name: "Content-Type", value: "application/json" }],
  };

  history.receive({
    seq: 1,
    type: "l7",
    timestamp: "2026-05-01T12:00:00Z",
    l7: detail.exchange,
    l7_detail: detail,
  });
  history.flush();

  assert.equal(history.getL7Detail("ex-1")?.request_headers[0]?.value, "live-only-value");
  // Verify sessionStorage contains NO header details or query strings.
  for (let i = 0; i < storage.length; i++) {
    const val = storage.getItem(storage.key(i)!) ?? "";
    assert.ok(!val.includes("live-only-value"), "sensitive l7_detail leaked into sessionStorage");
    assert.ok(!val.includes("topsecret"), "query string leaked into sessionStorage");
  }

  history.clearGroup("l7");
  assert.equal(history.getL7Detail("ex-1"), undefined);
  history.close();
});

test("ObserveHistory.synthesizeFlowDetail correlates local L7, DNS, related flows, and dial_target", () => {
  const history = new ObserveHistory();
  const flow: FlowRecord = {
    id: "flow-10",
    flow_id: "10",
    state: "closed",
    datapath: "userspace",
    verdict: "proxy",
    outbound: "proxy",
    dial_target: "exit.proxy:443",
    protocol: "tcp",
    ip_version: 4,
    started_at: "2026-05-01T12:00:01Z",
    updated_at: "2026-05-01T12:00:02Z",
    duration_ms: 1000,
    source_ip: "192.0.2.5",
    source_port: 50000,
    dest_ip: "198.51.100.7",
    dest_port: 443,
    domain: "app.example.com",
    upload_bytes: 100,
    download_bytes: 2000,
  };
  const dns: DNSQueryRecord = {
    id: "dns-1",
    timestamp: "2026-05-01T12:00:00Z",
    duration_ms: 12,
    protocol: "doh",
    qname: "app.example.com",
    qtype: "A",
    rcode: "NOERROR",
    answer_ips: ["198.51.100.7"],
    client_ip: "192.0.2.5",
    upstream: "cloudflare",
    cache_hit: true,
  };
  history.receive({ seq: 1, type: "dns", timestamp: dns.timestamp, dns });
  history.receive({ seq: 2, type: "flow_close", timestamp: flow.updated_at, flow });
  const detail = history.synthesizeFlowDetail(flow);
  assert.equal(detail.network?.dial_target, "exit.proxy:443");
  assert.equal(detail.dns_queries?.length, 1);
  assert.equal(detail.dns_queries?.[0]?.id, "dns-1");
  history.close();
});

test("withTabClosedFlows merges local DNS queries into zero-retention stats.dns", () => {
  const history = new ObserveHistory();
  history.receive({
    seq: 1,
    type: "dns",
    timestamp: "2026-05-01T12:00:01Z",
    dns: {
      id: "d1",
      timestamp: "2026-05-01T12:00:01Z",
      duration_ms: 5,
      protocol: "doh",
      qname: "a.example",
      qtype: "A",
      rcode: "NOERROR",
      upstream: "quad9",
      cache_hit: true,
    },
  });
  history.receive({
    seq: 2,
    type: "dns",
    timestamp: "2026-05-01T12:00:02Z",
    dns: {
      id: "d2",
      timestamp: "2026-05-01T12:00:02Z",
      duration_ms: 40,
      protocol: "udp",
      qname: "b.example",
      qtype: "A",
      rcode: "SERVFAIL",
      upstream: "local",
    },
  });

  const server: ObserveStatsResponse = {
    schema: 1,
    generation: 1,
    window: "15m",
    step_seconds: 10,
    observed_at: "2026-05-01T12:00:05Z",
    completed_through: 10,
    summary: {
      active_connections: 0,
      total_flows: 0,
      direct_flows: 0,
      proxy_flows: 0,
      blocked_flows: 0,
      mitm_flows: 0,
      upload_bytes: 0,
      download_bytes: 0,
      direct_upload_bytes: 0,
      direct_download_bytes: 0,
      proxy_upload_bytes: 0,
      proxy_download_bytes: 0,
      upload_rate_bps: 0,
      download_rate_bps: 0,
      active_devices: 0,
      countries: 0,
    },
    series: [],
    geo: [],
    arcs: [],
    node_locations: [],
    top_devices: [],
    top_domains: [],
    top_nodes: [],
    top_outbounds: [],
    top_processes: [],
    top_rules: [],
  };

  const merged = withTabClosedFlows(server, history, {}, 10);
  assert.equal(merged.dns?.queries, 2);
  assert.equal(merged.dns?.cache_hits, 1);
  assert.equal(merged.dns?.errors, 1);
  assert.equal(merged.dns?.by_rcode?.NOERROR, 1);
  assert.equal(merged.dns?.by_rcode?.SERVFAIL, 1);
  assert.equal(merged.dns?.by_upstream?.quad9, 1);
  assert.equal(merged.summary.dns_queries, 2);
  history.close();
});

test("activity chart mode, URL round-trip, and Top Processes breakdown", () => {
  const pts = buildSeriesChartPoints(
    [
      {
        timestamp: "2026-05-01T12:00:00Z",
        upload_bps: 100,
        download_bps: 200,
        direct_upload_bps: 0,
        direct_download_bps: 0,
        proxy_upload_bps: 100,
        proxy_download_bps: 200,
        active_connections: 12,
        new_flows: 5,
        blocked_flows: 2,
        error_flows: 1,
      },
    ],
    "15m",
    "clock",
    10,
  );
  assert.equal(pts[0]?.newFlows, 5);
  assert.equal(peakSeriesRate(pts, "activity"), 12);

  const params = encodeObserveParams({ window: "15m", filter: {}, traffic: { mapMode: "globe", arcBudget: "top24", seriesMode: "activity" } }, "traffic");
  assert.equal(params.get("chart"), "activity");
  const decoded = decodeObserveParams(params, "traffic");
  assert.equal(decoded.traffic.seriesMode, "activity");

  const procRows = buildTopProcessRows([
    { key: "curl", label: "curl", sublabel: "local", flows: 4, active_flows: 1, upload_bytes: 50, download_bytes: 950 },
  ]);
  assert.deepEqual(procRows[0]?.filterPatch, { processes: ["curl"] });
});
