import { activeHistoryScope, PREFIX, SCOPE_KEY, storageKeys } from "./history-scope.ts";
import { readSamples, rememberCounters, type CounterSample } from "./flow-samples.ts";
import { normalizeDeviceIdentity } from "./filter.ts";
import { compareObserveTimes } from "./observe-time.ts";
import { isActiveFlow, lastSeenFlow } from "./types.ts";
import type { DNSQueryRecord, FlowDetailResponse, FlowRecord, L7Exchange, L7ExchangeDetail, ObserveStatsResponse, ObserveStreamEvent, StreamStatus, TopologyResponse } from "./types.ts";

const CLEAR_KEY = PREFIX + "cleared-through";
type RecordGroups = {
  flow: FlowRecord;
  dns: DNSQueryRecord;
  l7: L7Exchange;
  stats: ObserveStatsResponse;
  topology: TopologyResponse;
};
type Group = keyof RecordGroups;
// Each budget counts UTF-16 code units, including the storage keys. Leave room for other tab state.
const budgets = { flow: [2000, 650_000], dns: [2000, 350_000], l7: [1000, 350_000], stats: [4, 210_000], topology: [4, 230_000] } as const;
const SESSION_FLUSH_INTERVAL_MS = 5000;
const MAX_IN_MEMORY_L7_DETAILS = 256;

function dataTime(record: RecordGroups[Group]) {
  if ("updated_at" in record) return record.updated_at;
  if ("timestamp" in record) return record.timestamp;
  if ("started_at" in record) return record.started_at;
  return record.observed_at;
}

function urlWithoutQuery(value: string) {
  if (!value) return "";
  const schemeIdx = value.indexOf("://");
  if (!value.startsWith("//") && schemeIdx === -1) {
    const q = value.indexOf("?");
    const h = value.indexOf("#");
    const cut = q === -1 ? h : h === -1 ? q : Math.min(q, h);
    return cut === -1 ? value : value.slice(0, cut);
  }
  const authStart = value.startsWith("//") ? 2 : schemeIdx + 3;
  const pathStart = value.indexOf("/", authStart);
  const authEnd = pathStart === -1 ? value.length : pathStart;
  // Fast path: standard absolute URL without embedded credentials (avoids hot `new URL` allocations).
  if (schemeIdx !== -1 && value.indexOf("@", authStart) === -1 || (value.indexOf("@", authStart) >= authEnd && schemeIdx !== -1)) {
    const q = value.indexOf("?", authStart);
    const h = value.indexOf("#", authStart);
    const cut = q === -1 ? h : h === -1 ? q : Math.min(q, h);
    const base = cut === -1 ? value : value.slice(0, cut);
    if (pathStart === -1 || (cut !== -1 && cut < pathStart)) return `${base}/`;
    return base;
  }
  try {
    const url = new URL(value, "https://invalid.example");
    return url.origin + url.pathname;
  } catch { return ""; }
}

// This is the durable L7 summary. HTTP credentials, query strings, arbitrary errors, and
// any future detail/payload fields must never leak into sessionStorage via object spread.
function persistedExchange(row: L7Exchange): L7Exchange {
  const { id, flow_id, started_at, duration_ms, scheme, protocol, kind, method, host, status,
    outcome, content_type, request_bytes, response_bytes, plugin_mutated, local_response, sni,
    alpn, connection_id, connection_host, coalesced, has_request_body, has_response_body } = row;
  const client = row.client;
  const upstream = row.upstream;
  return {
    id, flow_id, started_at, duration_ms, scheme, protocol, kind, method, host, status,
    outcome, content_type, request_bytes, response_bytes, plugin_mutated, local_response, sni,
    alpn, connection_id, connection_host, coalesced, has_request_body, has_response_body,
    path: urlWithoutQuery(row.path), url: urlWithoutQuery(row.url),
    client: client && { hostname: client.hostname, ifindex: client.ifindex, mac: client.mac, pid: client.pid,
      process_name: client.process_name, source_ip: client.source_ip, source_port: client.source_port },
    upstream: upstream && { dialer: upstream.dialer, direct: upstream.direct, mark: upstream.mark,
      original_outbound: upstream.original_outbound, outbound: upstream.outbound, policy: upstream.policy,
      reused: upstream.reused, target: upstream.target && urlWithoutQuery(upstream.target) },
  };
}

/** One authorized tab. Only typed stream summaries and aggregate snapshots enter this cache. */
export class ObserveHistory {
  private groups = {
    flow: new Map<string, FlowRecord>(), dns: new Map<string, DNSQueryRecord>(), l7: new Map<string, L7Exchange>(),
    stats: new Map<string, ObserveStatsResponse>(), topology: new Map<string, TopologyResponse>(),
  };
  // L7/DNS rows have an observation start time, but no last-modified time.
  // Remember stream arrivals so a pending query cannot replace a newer live row.
  // In-memory-only bounded cache for streamed L7ExchangeDetail (headers, timings,
  // plugin steps, WS/gRPC). Deliberately excluded from sessionStorage so sensitive
  // header/preview detail never persists beyond the live tab.
  private l7Details = new Map<string, L7ExchangeDetail>();
  private samples = new WeakMap<FlowRecord, CounterSample[]>();
  private arrivals = new WeakMap<L7Exchange | DNSQueryRecord, number>();
  streamRevision = 0;
  private unread = new Map<Group, string[]>();
  private sizes = new Map<string, number>();
  private totals = { flow: 0, dns: 0, l7: 0, stats: 0, topology: 0 };
  private pending = new Map<string, Group>();
  private persisted = new Set<string>();
  private timer?: ReturnType<typeof setTimeout>;
  private closed = false;
  private clearedThrough?: number;
  private serverTime?: { timestamp: number; receivedAt: number };
  private activeFlowDevices?: Map<string, string>;
  streamStatus: StreamStatus = "idle";
  streamError: string | null = null;
  private subscribers = new Set<{
    event: (event: ObserveStreamEvent) => void;
    status: (status: StreamStatus, error: string | null) => void;
    onClear?: () => void;
  }>();

  subscribe(event: (event: ObserveStreamEvent) => void, status: (status: StreamStatus, error: string | null) => void, onClear?: () => void) {
    const subscriber = { event, status, onClear };
    this.subscribers.add(subscriber);
    status(this.streamStatus, this.streamError);
    return () => { this.subscribers.delete(subscriber); };
  }
  setStatus(status: StreamStatus, error: string | null = null) {
    if (this.closed) return;
    if (status !== "live") this.activeFlowDevices = undefined;
    this.streamStatus = status;
    this.streamError = error;
    for (const sub of this.subscribers) sub.status(status, error);
  }
  receive(incoming: ObserveStreamEvent) {
    if (this.closed || incoming.type === "topology" || incoming.type === "stats") return;
    this.observeServerTime(incoming.timestamp);
    const event = this.record(incoming, true);
    this.updateActiveFlowDevices(event);
    for (const sub of this.subscribers) sub.event(event);
  }

  activeFlowCount(mac?: string): number | undefined {
    if (!this.activeFlowDevices) return;
    if (!mac) return this.activeFlowDevices.size;
    let count = 0;
    for (const device of this.activeFlowDevices.values()) if (device === mac) count++;
    return count;
  }

  private updateActiveFlowDevices(event: ObserveStreamEvent) {
    if (event.type === "flow_snapshot") {
      this.activeFlowDevices = event.flow_snapshot_active_complete ? new Map() : undefined;
    } else if (event.type === "dropped") {
      this.activeFlowDevices = undefined;
    }
    const devices = this.activeFlowDevices;
    if (!devices) return;
    const update = (flow: FlowRecord) => {
      if (isActiveFlow(flow)) devices.set(flow.id, normalizeDeviceIdentity(flow.mac ?? ""));
      else devices.delete(flow.id);
    };
    if (event.type === "flow_snapshot") {
      for (const flow of event.flows ?? []) update(this.get("flow", flow.id) ?? flow);
      for (const flow of this.rows("flow")) {
        if (compareObserveTimes(flow.updated_at, event.timestamp) > 0) update(flow);
      }
    } else if (event.type === "flow_batch") {
      for (const flow of event.flows ?? []) if (this.get("flow", flow.id) === flow) update(flow);
      for (const id of event.removed_flow_ids ?? []) devices.delete(id);
    } else if (event.type === "flow_remove" && event.flow_id) {
      devices.delete(event.flow_id);
    } else if (event.flow && this.get("flow", event.flow.id) === event.flow) {
      update(event.flow);
    }
    if (devices.size > 5000) this.activeFlowDevices = undefined;
  }

  constructor(private storage?: Storage) {
    if (!storage) return;
    const cleared = storage.getItem(CLEAR_KEY);
    if (cleared && Number.isFinite(Number(cleared))) this.clearedThrough = Number(cleared);
    for (const key of storageKeys(storage)) {
      if (key === SCOPE_KEY || key === CLEAR_KEY) continue;
      const split = key.indexOf("/", PREFIX.length);
      const group = key.slice(PREFIX.length, split) as Group;
      const id = key.slice(split + 1);
      if (!Object.hasOwn(budgets, group) || !id || split < 0) {
        storage.removeItem(key);
        continue;
      }
      const keys = this.unread.get(group);
      if (keys) keys.push(key);
      else this.unread.set(group, [key]);
    }
  }

  hasUnread(group: Group) { return this.unread.has(group); }

  restoreGroup(group: Group) {
    const keys = this.unread.get(group);
    if (!keys) return;
    this.unread.delete(group);
    const map = this.groups[group] as Map<string, RecordGroups[Group]>;
    const storage = this.storage!;
    for (const key of keys) {
      const id = key.slice(PREFIX.length + group.length + 1);
      try {
        const raw = storage.getItem(key);
        if (!raw) throw new Error();
        const record = JSON.parse(raw) as RecordGroups[Group];
        if (!Number.isFinite(Date.parse(dataTime(record))) || (group === "flow" || group === "dns" || group === "l7") && (!("id" in record) || record.id !== id)) throw new Error();
        if (group === "flow" && "state" in record) {
          const { tab_counter_samples, ...flow } = record as FlowRecord & { tab_counter_samples?: unknown };
          const restored = isActiveFlow(flow) ? lastSeenFlow(flow) : flow;
          const samples = readSamples(tab_counter_samples, restored);
          if (samples) this.samples.set(restored, samples);
          this.groups.flow.set(id, restored);
        } else map.set(id, record);
        this.sizes.set(key, raw.length + key.length);
        this.persisted.add(key);
        this.totals[group] += raw.length + key.length;
      } catch { storage.removeItem(key); }
    }
    const rows = [...map.entries()].sort((a, b) => compareObserveTimes(dataTime(a[1]), dataTime(b[1])));
    map.clear();
    for (const [id, row] of rows) map.set(id, row);
    this.trim(group);
  }

  private map<G extends Group>(group: G): Map<string, RecordGroups[G]> {
    this.restoreGroup(group);
    return this.groups[group] as Map<string, RecordGroups[G]>;
  }
  rows<G extends Group>(group: G): IterableIterator<RecordGroups[G]> { return this.map(group).values(); }
  get<G extends Group>(group: G, id: string) { return this.map(group).get(id); }

  counterSamples(flow: FlowRecord) { return this.samples.get(flow); }

  getL7Detail(id: string): L7ExchangeDetail | undefined {
    const detail = this.l7Details.get(id);
    if (!detail) return undefined;
    // Refresh LRU order on read.
    this.l7Details.delete(id);
    this.l7Details.set(id, detail);
    return detail;
  }

  putL7Detail(detail: L7ExchangeDetail) {
    const id = detail.exchange?.id;
    if (this.closed || !id) return;
    if (this.l7Details.has(id)) this.l7Details.delete(id);
    this.l7Details.set(id, detail);
    while (this.l7Details.size > MAX_IN_MEMORY_L7_DETAILS) {
      this.l7Details.delete(this.l7Details.keys().next().value!);
    }
  }

  /** Synthesize a local FlowDetailResponse from streamed tab history when the router has zero retention or evicted the flow. */
  synthesizeFlowDetail(flow: FlowRecord): FlowDetailResponse {
    const l7All: L7Exchange[] = [];
    for (const ex of this.rows("l7")) {
      if (ex.flow_id === flow.flow_id) l7All.push(ex);
    }
    const l7Exchanges = l7All.slice(-64).reverse();

    const targetDomain = (flow.domain || flow.sni || "").replace(/\.$/, "").toLowerCase();
    const flowStartMs = Date.parse(flow.started_at);
    const dnsAll: DNSQueryRecord[] = [];
    for (const q of this.rows("dns")) {
      const qTs = Date.parse(q.timestamp);
      if (Number.isFinite(flowStartMs) && Number.isFinite(qTs) && qTs > flowStartMs + 5000) continue;
      if (flow.mac && q.client_mac && flow.mac.toLowerCase() !== q.client_mac.toLowerCase()) continue;
      if (flow.source_ip && q.client_ip && flow.source_ip !== q.client_ip) continue;
      const matchesIP = Boolean(flow.dest_ip && q.answer_ips?.includes(flow.dest_ip));
      const matchesDomain = Boolean(targetDomain && q.qname.replace(/\.$/, "").toLowerCase() === targetDomain);
      if (!matchesIP && !matchesDomain) continue;
      dnsAll.push(q);
    }
    const dnsQueries = dnsAll.slice(-8).reverse();

    const relatedAll: FlowRecord[] = [];
    for (const cand of this.rows("flow")) {
      if (cand.id === flow.id) continue;
      const sameClient = Boolean(
        (flow.mac && cand.mac && flow.mac.toLowerCase() === cand.mac.toLowerCase()) ||
        (flow.source_ip && cand.source_ip === flow.source_ip),
      );
      if (!sameClient) continue;
      const candDomain = (cand.domain || cand.sni || "").replace(/\.$/, "").toLowerCase();
      const sameDest = Boolean((targetDomain && candDomain === targetDomain) || (flow.dest_ip && cand.dest_ip === flow.dest_ip));
      if (!sameDest) continue;
      relatedAll.push(cand);
    }
    const relatedFlows = relatedAll.slice(-8).reverse();
    const dialTarget = flow.dial_target || l7Exchanges[0]?.upstream?.target;
    return {
      schema: 1,
      generation: flow.rule?.generation ?? 0,
      observed_at: new Date().toISOString(),
      flow,
      l7_exchanges: l7Exchanges,
      dns_queries: dnsQueries,
      related_flows: relatedFlows,
      network: {
        direction: flow.direction ?? "outbound",
        in_interface: flow.ingress_interface || flow.interface,
        ifindex: flow.ingress_ifindex || flow.ifindex,
        physinif: flow.physical_ifindex,
        bridge_port: flow.bridge_port,
        bridge_port_ifindex: flow.bridge_port_ifindex || flow.physical_ifindex,
        bridge_vlan: flow.bridge_vlan,
        egress_interface: flow.egress_interface,
        egress_ifindex: flow.egress_ifindex,
        nat_dest_ip: flow.nat_dest_ip,
        nat_dest_port: flow.nat_dest_port,
        mark: flow.mark,
        dscp: flow.dscp,
        ip_version: flow.ip_version,
        origin: flow.origin,
        original_outbound: flow.original_outbound,
        dial_target: dialTarget,
        failover: Boolean(flow.original_outbound && flow.outbound && flow.original_outbound.toLowerCase() !== flow.outbound.toLowerCase()),
      },
    };
  }

  mergeQueryRow<G extends "dns" | "l7">(group: G, row: RecordGroups[G], revision: number): RecordGroups[G] {
    const current = this.get(group, row.id);
    if (current && (this.arrivals.get(current) ?? 0) > revision) return current;
    this.put(group, row.id, row);
    return this.get(group, row.id) ?? row;
  }

  put<G extends Group>(group: G, id: string, row: RecordGroups[G]) {
    if (this.closed || !id) return;
    const map = this.map(group);
    const prev = map.get(id);
    if (prev) {
      if (prev === row) return;
      const delta = compareObserveTimes(dataTime(row), dataTime(prev));
      if (delta < 0 || delta === 0 && "state" in prev && prev.state !== "active" && "state" in row && row.state === "active") return;
      if (group === "flow" && "state" in prev && "state" in row) {
        const samples = rememberCounters(this.samples.get(prev) ?? [], prev, row);
        if (samples.length) this.samples.set(row, samples);
        this.samples.delete(prev);
      }
      map.delete(id);
    }
    map.set(id, row);
    this.mark(group, id);
    this.trim(group);
  }

  drop(group: Group, id: string) {
    if (this.closed || !this.map(group).delete(id)) return;
    const key = PREFIX + group + "/" + id;
    const previousSize = this.sizes.get(key);
    this.totals[group] -= previousSize ?? 0;
    this.sizes.delete(key);
    if (this.persisted.has(key)) this.mark(group, id);
    else this.pending.delete(key);
  }

  private mark(group: Group, id: string) {
    if (!this.storage) return;
    this.pending.set(PREFIX + group + "/" + id, group);
    this.timer ??= setTimeout(this.flush, SESSION_FLUSH_INTERVAL_MS);
  }

  private trim(group: Group) {
    const [n, chars] = budgets[group];
    const map = this.map(group);
    while (map.size > n || this.totals[group] > chars) this.drop(group, map.keys().next().value!);
  }

  flush = () => {
    clearTimeout(this.timer);
    this.timer = undefined;
    if (this.closed || !this.storage) return;
    // Coalesce repeated counter updates and serialize only changed rows. Remove evictions first to free quota.
    const writes = new Map<string, string>();
    for (const [key, group] of this.pending) {
      const row = this.map(group).get(key.slice(PREFIX.length + group.length + 1));
      if (!row) continue;
      const samples = group === "flow" && "state" in row ? this.samples.get(row) : undefined;
      const raw = JSON.stringify(samples ? { ...row, tab_counter_samples: samples }
        : group === "l7" ? persistedExchange(row as L7Exchange) : row);
      const size = raw.length + key.length;
      this.totals[group] += size - (this.sizes.get(key) ?? 0);
      this.sizes.set(key, size);
      writes.set(key, raw);
    }
    for (const group of new Set(this.pending.values())) this.trim(group);
    for (const key of this.pending.keys()) {
      if (!this.sizes.has(key)) {
        this.storage.removeItem(key);
        this.persisted.delete(key);
      }
    }
    this.pending.clear();
    for (const [key, raw] of writes) {
      if (!this.sizes.has(key)) continue;
      try { this.storage.setItem(key, raw); this.persisted.add(key); }
      catch {
        // Quota can also be consumed by another app on the same origin: roll back byte accounting so totals never leak.
        this.storage.removeItem(key);
        this.persisted.delete(key);
        const split = key.indexOf("/", PREFIX.length);
        const group = key.slice(PREFIX.length, split) as Group;
        const failedSize = this.sizes.get(key) ?? 0;
        if (Object.hasOwn(this.totals, group)) {
          this.totals[group] = Math.max(0, this.totals[group] - failedSize);
        }
        this.sizes.delete(key);
      }
    }
  };

  observeServerTime(observedAt: string) {
    const timestamp = Date.parse(observedAt);
    if (Number.isFinite(timestamp) && timestamp > (this.serverTime?.timestamp ?? -Infinity)) {
      this.serverTime = { timestamp, receivedAt: performance.now() };
    }
  }

  serverNow() {
    const time = this.serverTime;
    return time && time.timestamp + (performance.now() - time.receivedAt);
  }

  get hasClearedFlowHistory(): boolean { return this.clearedThrough !== undefined; }

  acceptsAutomaticTime(timestamp: string, durationMS = 0): boolean {
    return this.clearedThrough === undefined || Date.parse(timestamp) + durationMS > this.clearedThrough;
  }

  acceptsAutomaticFlow(flow: FlowRecord): boolean {
    return isActiveFlow(flow) || this.acceptsAutomaticTime(flow.closed_at || flow.updated_at);
  }

  record(event: ObserveStreamEvent, fullFlowScope: boolean) {
    if (event.type === "flow_snapshot") {
      const incoming = event.flows ?? [];
      // Automatic snapshots must not restore cleared completed history.
      const rows = this.hasClearedFlowHistory ? incoming.filter(row => this.acceptsAutomaticFlow(row)) : incoming;
      if (rows.length !== incoming.length) event = { ...event, flows: rows };
      for (const row of rows) this.put("flow", row.id, row);
      if (fullFlowScope && event.flow_snapshot_active_complete) {
        const seen = new Set(rows.map(row => row.id));
        for (const row of this.rows("flow")) {
          if (isActiveFlow(row) && compareObserveTimes(dataTime(row), event.timestamp) <= 0 && !seen.has(row.id)) this.put("flow", row.id, lastSeenFlow(row));
        }
      }
    } else if (event.type === "flow_batch") {
      for (const row of event.flows ?? []) this.put("flow", row.id, row);
      if (fullFlowScope) {
        for (const id of event.removed_flow_ids ?? []) this.drop("flow", id);
      }
    } else if (event.type === "flow_remove" && fullFlowScope && event.flow_id) this.drop("flow", event.flow_id);
    else if ((event.type === "flow_open" || event.type === "flow_update" || event.type === "flow_close") && event.flow) this.put("flow", event.flow.id, event.flow);
    else if (event.type === "dns" && event.dns) {
      this.arrivals.set(event.dns, ++this.streamRevision);
      this.put("dns", event.dns.id, event.dns);
    } else if (event.type === "l7" && event.l7) {
      this.arrivals.set(event.l7, ++this.streamRevision);
      this.put("l7", event.l7.id, event.l7);
      if (event.l7_detail) this.putL7Detail(event.l7_detail);
    }
    return event;
  }

  private clearGroups(keepOverview: boolean) {
    this.l7Details.clear();
    for (const [group, keys] of this.unread) {
      const keep = [];
      for (const key of keys) {
        if (keepOverview && key.startsWith(PREFIX + "stats/overview/")) keep.push(key);
        else this.storage?.removeItem(key);
      }
      if (keep.length) this.unread.set(group, keep);
      else this.unread.delete(group);
    }
    for (const group of Object.keys(budgets) as Group[]) {
      for (const id of this.groups[group].keys()) {
        if (keepOverview && group === "stats" && id.startsWith("overview/")) continue;
        this.drop(group, id);
      }
    }
    this.flush();
  }

  clearGroup(group: Group) {
    if (group === "l7") this.l7Details.clear();
    const unreadKeys = this.unread.get(group);
    if (unreadKeys) {
      for (const key of unreadKeys) this.storage?.removeItem(key);
      this.unread.delete(group);
    }
    for (const id of this.groups[group].keys()) {
      this.drop(group, id);
    }
    this.flush();
  }

  clear() {
    this.clearedThrough = undefined;
    this.storage?.removeItem(CLEAR_KEY);
    this.clearGroups(false);
  }
  /** Clear Observe workspace history while preserving Overview's independent stats snapshots. */
  clearObserve() {
    // The browser's wall clock can disagree with the router's flow timestamps.
    this.clearedThrough = this.serverNow() ?? Date.now();
    this.clearGroups(true);
    try { this.storage?.setItem(CLEAR_KEY, String(this.clearedThrough)); }
    catch { /* Keep the cutoff in memory if storage is full. */ }
    for (const sub of this.subscribers) sub.onClear?.();
  }
  close() {
    clearTimeout(this.timer);
    this.closed = true;
    this.l7Details.clear();
    this.unread.clear();
    this.subscribers.clear();
    this.pending.clear();
    for (const map of Object.values(this.groups)) map.clear();
  }
}

export function currentObserveHistory() {
  const scope = activeHistoryScope();
  if (!scope) return;
  if (!scope.history) {
    try { scope.history = new ObserveHistory(scope.storage); }
    catch { scope.history = new ObserveHistory(); }
  }
  return scope.history;
}
