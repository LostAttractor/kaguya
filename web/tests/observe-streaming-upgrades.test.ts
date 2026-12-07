import assert from "node:assert/strict";
import test from "node:test";
import { createFlowMatcher, filterToChips } from "../src/observe/filter.ts";
import { ObserveHistory } from "../src/observe/session-history.ts";
import { withTabClosedFlows } from "../src/observe/session-stats.ts";
import { createObserveStoreCore } from "../src/observe/store-core.ts";
import { buildTopProcessRows } from "../src/top-breakdown.tsx";
import { buildSeriesChartPoints, peakSeriesRate } from "../src/traffic-data.ts";
import { decodeObserveParams, encodeObserveParams } from "../src/url-state.ts";
import type { DNSQueryRecord, FlowRecord, L7ExchangeDetail, ObserveCapabilities, ObserveStatsResponse } from "../src/observe/types.ts";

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

test("ObserveHistory persists and restores L7Exchange.plugins across sessionStorage reloads", () => {
  const storage = new MemoryStorage();
  const writer = new ObserveHistory(storage);
  writer.receive({
    seq: 1,
    type: "l7",
    timestamp: "2026-05-01T12:00:00Z",
    l7: {
      id: "ex-plugins-1",
      flow_id: "101",
      started_at: "2026-05-01T12:00:00Z",
      duration_ms: 12,
      scheme: "https",
      protocol: "HTTP/2.0",
      kind: "http",
      method: "GET",
      url: "https://api.example/v1?secret=1",
      host: "api.example",
      path: "/v1?secret=1",
      status: 200,
      outcome: "ok",
      request_bytes: 0,
      response_bytes: 64,
      plugins: ["my-surge", "youtube"],
      plugin_mutated: true,
    },
  });
  writer.flush();
  writer.close();

  const reader = new ObserveHistory(storage);
  reader.restoreGroup("l7");
  const restored = [...reader.rows("l7")].find(row => row.id === "ex-plugins-1");
  assert.ok(restored, "expected L7 exchange to restore from sessionStorage");
  assert.deepEqual(restored.plugins, ["my-surge", "youtube"]);
  assert.equal(restored.plugin_mutated, true);
  assert.equal(restored.url, "https://api.example/v1");
  reader.close();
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
    correlation_ttls: { "198.51.100.7": 60 },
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
  history.receive({
    seq: 3,
    type: "dns",
    timestamp: "2026-05-01T12:00:03Z",
    dns: {
      id: "d3",
      timestamp: "2026-05-01T12:00:03Z",
      duration_ms: 20,
      protocol: "udp",
      qname: "missing.example",
      qtype: "A",
      rcode: "NXDOMAIN",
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
  assert.equal(merged.dns?.queries, 3);
  assert.equal(merged.dns?.cache_hits, 1);
  assert.equal(merged.dns?.errors, 1);
  assert.equal(merged.dns?.by_rcode?.NOERROR, 1);
  assert.equal(merged.dns?.by_rcode?.SERVFAIL, 1);
  assert.equal(merged.dns?.by_rcode?.NXDOMAIN, 1);
  assert.equal(merged.dns?.by_upstream?.quad9, 1);
  assert.equal(merged.summary.dns_queries, 3);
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

test("withTabClosedFlows scopes local DNS by flow filter, sets avg_dns_ms, and survives prototype keys", () => {
  const history = new ObserveHistory(new MemoryStorage());
  history.record({
    seq: 1,
    type: "dns",
    timestamp: "2026-05-01T12:00:01Z",
    generation: 1,
    dns: {
      id: "dns-a",
      timestamp: "2026-05-01T12:00:01Z",
      duration_ms: 10,
      client_ip: "192.168.1.10",
      client_mac: "aa:bb:cc:dd:ee:01",
      protocol: "udp",
      qname: "a.example",
      qtype: "A",
      rcode: "NOERROR",
      upstream: "constructor",
    },
  }, true);
  history.record({
    seq: 2,
    type: "dns",
    timestamp: "2026-05-01T12:00:02Z",
    generation: 1,
    dns: {
      id: "dns-b",
      timestamp: "2026-05-01T12:00:02Z",
      duration_ms: 50,
      client_ip: "192.168.1.20",
      client_mac: "aa:bb:cc:dd:ee:02",
      protocol: "udp",
      qname: "b.example",
      qtype: "A",
      rcode: "SERVFAIL",
      upstream: "quad9",
    },
  }, true);
  const server: ObserveStatsResponse = {
    schema: 1,
    generation: 1,
    window: "15m",
    step_seconds: 10,
    observed_at: "2026-05-01T12:00:05Z",
    completed_through: 10,
    summary: {
      active_connections: 0, total_flows: 0, direct_flows: 0, proxy_flows: 0, blocked_flows: 0, mitm_flows: 0,
      upload_bytes: 0, download_bytes: 0, direct_upload_bytes: 0, direct_download_bytes: 0,
      proxy_upload_bytes: 0, proxy_download_bytes: 0, upload_rate_bps: 0, download_rate_bps: 0,
      active_devices: 0, countries: 0,
    },
    series: [], geo: [], arcs: [], node_locations: [],
    top_devices: [], top_domains: [], top_nodes: [], top_outbounds: [], top_processes: [], top_rules: [],
  };
  const scoped = withTabClosedFlows(server, history, { device_ids: ["aa:bb:cc:dd:ee:01"] }, 10);
  assert.equal(scoped.dns?.queries, 1);
  assert.equal(scoped.dns?.errors, 0);
  assert.equal(scoped.dns?.by_upstream?.constructor, 1);
  assert.equal(scoped.summary.avg_dns_ms, 10);
  history.close();
});

test("createFlowMatcher min_duration_ms matches backend semantics for active and blocked flows", () => {
  const nowMs = Date.parse("2026-05-01T12:00:10Z");
  const match = createFlowMatcher({ min_duration_ms: 5000 }, () => nowMs);
  const activeFlow: FlowRecord = {
    id: "f-active", flow_id: "1", state: "active", verdict: "proxy", datapath: "userspace", protocol: "tcp", ip_version: 4,
    source_ip: "10.0.0.2", source_port: 1234, dest_ip: "1.1.1.1", dest_port: 443,
    started_at: "2026-05-01T12:00:00Z", updated_at: "2026-05-01T12:00:01Z",
    duration_ms: 50, upload_bytes: 0, download_bytes: 0,
  };
  const blockedFlow: FlowRecord = {
    ...activeFlow, id: "f-blocked", flow_id: "2", state: "blocked", verdict: "block", duration_ms: 0,
  };
  assert.equal(match(activeFlow), true);
  assert.equal(match(blockedFlow), false);
});

test("synthesizeFlowDetail uses strict DNS correlation, MAC-aware sibling matching, and local-origin interfaces", () => {
  const history = new ObserveHistory(new MemoryStorage());
  history.record({
    seq: 1, type: "dns", timestamp: "2026-05-01T12:00:00Z", generation: 1,
    dns: {
      id: "dns-bad", timestamp: "2026-05-01T12:00:00Z", duration_ms: 5,
      client_ip: "192.168.1.10", client_mac: "aa:bb:cc:dd:ee:01",
      protocol: "udp", qname: "api.example", qtype: "A", rcode: "SERVFAIL", answer_ips: ["198.51.100.1"],
    },
  }, true);
  history.record({
    seq: 2, type: "flow_close", timestamp: "2026-05-01T12:00:02Z", generation: 1,
    flow: {
      id: "f-other-dev", flow_id: "2", state: "closed", verdict: "direct", datapath: "kernel", protocol: "tcp", ip_version: 4, duration_ms: 1000,
      source_ip: "192.168.1.10", mac: "aa:bb:cc:dd:ee:99", source_port: 5000, dest_ip: "198.51.100.1", dest_port: 443,
      domain: "api.example", started_at: "2026-05-01T12:00:01Z", updated_at: "2026-05-01T12:00:02Z",
      upload_bytes: 1, download_bytes: 1,
    },
  }, true);
  const localFlow: FlowRecord = {
    id: "f-local", flow_id: "1", state: "closed", verdict: "direct", datapath: "kernel", protocol: "tcp", ip_version: 4, duration_ms: 1000,
    origin: "local", interface: "eth0", ifindex: 2,
    source_ip: "192.168.1.10", mac: "aa:bb:cc:dd:ee:01", source_port: 5001, dest_ip: "198.51.100.1", dest_port: 443,
    domain: "api.example", started_at: "2026-05-01T12:00:01Z", updated_at: "2026-05-01T12:00:02Z",
    upload_bytes: 1, download_bytes: 1,
  };
  const detail = history.synthesizeFlowDetail(localFlow);
  assert.equal(detail.dns_queries?.length ?? 0, 0);
  assert.equal(detail.related_flows?.length ?? 0, 0);
  assert.equal(detail.network?.in_interface, undefined);
  assert.equal(detail.network?.ifindex, undefined);
  assert.equal(detail.network?.egress_interface, "eth0");
  assert.equal(detail.network?.egress_ifindex, 2);
  history.close();
});

test("close_reasons, min_bytes, and min_duration_ms appear in chips and round-trip through URL params", () => {
  const filter = { close_reasons: ["rst"], min_bytes: 1024, min_duration_ms: 5000, exclude: { close_reasons: ["eof"] } };
  const chips = filterToChips(filter);
  assert.ok(chips.some(c => c.field === "close_reasons" && c.value === "rst" && !c.negated));
  assert.ok(chips.some(c => c.field === "close_reasons" && c.value === "eof" && c.negated));
  assert.ok(chips.some(c => c.field === "min_bytes" && c.value === 1024));
  assert.ok(chips.some(c => c.field === "min_duration_ms" && c.value === 5000));

  const params = encodeObserveParams({ window: "15m", filter }, "flows");
  const decoded = decodeObserveParams(params, "flows");
  assert.deepEqual(decoded.filter.close_reasons, ["rst"]);
  assert.deepEqual(decoded.filter.exclude?.close_reasons, ["eof"]);
  assert.equal(decoded.filter.min_bytes, 1024);
  assert.equal(decoded.filter.min_duration_ms, 5000);
});

test("concurrent setFlowHistorySize and setKernelFlowEvents serialize without dropping capabilities", async () => {
  const calls: unknown[] = [];
  const capBase: ObserveCapabilities = {
    schema: 1, generation: 1,
    geoip: { available: false, source: "none", has_city: false, has_coords: false, has_asn: false },
    kernel_flow_events_supported: true, kernel_flow_events_enabled: false, kernel_flow_events_configured: false,
    flow_history_size: 4096, mitm_enabled: false, inspect_enabled: false, keylog_enabled: false,
    windows: ["1m", "15m"],
  };
  let cur = { ...capBase };
  const store = createObserveStoreCore({
    requestFn: async <T>(_path: string, _method?: string, body?: unknown): Promise<T> => {
      calls.push(body);
      const req = body as { flow_history_size?: number; kernel_flow_events?: boolean };
      if (req.flow_history_size !== undefined) cur = { ...cur, flow_history_size: req.flow_history_size };
      if (req.kernel_flow_events !== undefined) cur = { ...cur, kernel_flow_events_enabled: req.kernel_flow_events };
      return { ...cur } as T;
    },
    createStream: () => ({ start() {}, stop() {}, setPaused() {} }),
    scheduleFrame: fn => { fn(); return () => {}; },
  });
  await Promise.all([store.setFlowHistorySize(0), store.setKernelFlowEvents(true)]);
  assert.equal(calls.length, 2);
  assert.equal(store.getState().capabilities?.flow_history_size, 0);
  assert.equal(store.getState().capabilities?.kernel_flow_events_enabled, true);
  store.destroy();
});
