// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/network"
	"github.com/LostAttractor/kaguya/config"
)

func TestObserveGeoManagerIdleReleaseAndReopen(t *testing.T) {
	t.Parallel()
	mgr, err := NewObserveGeoManager(config.ObservabilityGeoIP{AutoDiscover: false}, nil)
	if err != nil {
		t.Fatalf("NewObserveGeoManager: %v", err)
	}
	defer mgr.Close()

	if !mgr.EngineLoaded() {
		t.Fatal("expected GeoIP engine loaded immediately after open")
	}
	capBefore := mgr.Capability()

	mgr.SetActive(false, true)
	if mgr.EngineLoaded() {
		t.Fatal("expected GeoIP engine released when set inactive with immediateRelease")
	}
	if capAfter := mgr.Capability(); capAfter != capBefore {
		t.Fatalf("Capability changed after idle release: got %+v, want %+v", capAfter, capBefore)
	}

	// Ad-hoc lookup should transparently reopen the engine and schedule idle release.
	mgr.engineMu.Lock()
	mgr.idleReleaseDelay = 20 * time.Millisecond
	mgr.engineMu.Unlock()

	_ = mgr.LookupIP(netip.MustParseAddr("1.1.1.1"))
	if !mgr.EngineLoaded() {
		t.Fatal("expected LookupIP to lazily reopen GeoIP engine")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if !mgr.EngineLoaded() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mgr.EngineLoaded() {
		t.Fatal("expected ad-hoc GeoIP engine to release after idle delay")
	}

	// Reload while inactive must not leave the engine pinned or flip SyncFallback permanently.
	if err := mgr.Reload(config.ObservabilityGeoIP{AutoDiscover: false}, nil); err != nil {
		t.Fatalf("Reload while inactive: %v", err)
	}
	if mgr.EngineLoaded() {
		t.Fatal("expected Reload while inactive to keep engine unloaded")
	}
	mgr.engineMu.RLock()
	syncFallback := mgr.geoCfg.SyncFallback
	mgr.engineMu.RUnlock()
	if syncFallback {
		t.Fatal("Reload must not permanently set stored geoCfg.SyncFallback=true")
	}

	// Empty public candidates in netmon snapshots must hit origin cache without reopening engine.
	snap := network.HostNetworkSnapshot{
		LocalAddresses: []netip.Addr{netip.MustParseAddr("192.168.1.1")},
	}
	if got := mgr.ResolveRouterOriginFromSnapshot(snap); got != nil {
		t.Fatalf("private-only snapshot resolved to %+v, want nil", got)
	}
	if mgr.EngineLoaded() {
		t.Fatal("private-only netmon snapshot must not reopen idle GeoIP engine")
	}
}

func TestObserveGeoManagerConcurrentLifecycle(t *testing.T) {
	t.Parallel()
	mgr, err := NewObserveGeoManager(config.ObservabilityGeoIP{AutoDiscover: false}, nil)
	if err != nil {
		t.Fatalf("NewObserveGeoManager: %v", err)
	}
	defer mgr.Close()
	mgr.engineMu.Lock()
	mgr.idleReleaseDelay = 5 * time.Millisecond
	mgr.engineMu.Unlock()
	mgr.SyncNodes([]ObserveNodeEndpoint{{NodeID: "n1", NodeName: "Node 1", Address: "1.1.1.1:443"}})

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = mgr.LookupIP(netip.MustParseAddr("1.1.1.1"))
				_ = mgr.NodeLocations()
				_ = mgr.Capability()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 20 {
			mgr.SetActive(i%2 == 0, i%4 == 1)
			_ = mgr.Reload(config.ObservabilityGeoIP{AutoDiscover: false}, nil)
		}
	}()
	wg.Wait()
}

func TestBuildObserveTopologyEmptyRuleAttributionUsesReason(t *testing.T) {
	t.Parallel()
	now := time.Now()
	flows := []*api.FlowRecord{
		{
			FlowID: 1, State: "active", Direction: "outbound", Origin: "lan",
			Protocol: "tcp", Verdict: "direct", Outbound: "direct",
			SourceIP: "192.168.1.10", DestIP: "1.1.1.1", DestPort: 443,
			Reason: "dns", Rule: &api.FlowRuleAttribution{Generation: 1},
			StartedAt: now, UpdatedAt: now,
		},
		{
			FlowID: 2, State: "active", Direction: "outbound", Origin: "lan",
			Protocol: "tcp", Verdict: "proxy", Outbound: "proxy",
			SourceIP: "192.168.1.10", DestIP: "8.8.8.8", DestPort: 443,
			Reason: "fallback", Rule: &api.FlowRuleAttribution{Generation: 1},
			StartedAt: now, UpdatedAt: now,
		},
	}
	topo, err := BuildObserveTopology(api.TopologyRequest{Window: "15m"}, flows, nil, 1, now)
	if err != nil {
		t.Fatalf("BuildObserveTopology: %v", err)
	}
	var seenDNS, seenFallback bool
	for _, n := range topo.Nodes {
		if n.ID == "pol:reason:dns" {
			seenDNS = true
		}
		if n.ID == "pol:reason:fallback" {
			seenFallback = true
		}
	}
	if !seenDNS || !seenFallback {
		t.Fatalf("expected distinct policy reason nodes (dns=%v, fallback=%v), got nodes=%+v", seenDNS, seenFallback, topo.Nodes)
	}
}

func TestSmallTopologyCounters(t *testing.T) {
	t.Parallel()
	var sc smallStringCounter
	if sc.top() != "" || sc.topN(3) != nil {
		t.Fatal("empty smallStringCounter should return zero values")
	}
	sc.add("br-lan", 1)
	sc.add("br-lan", 2)
	if sc.more != nil {
		t.Fatal("single-key smallStringCounter must not allocate map")
	}
	if got := sc.top(); got != "br-lan" {
		t.Fatalf("top() = %q, want br-lan", got)
	}
	sc.add("eth0", 3) // tie with br-lan -> lexicographically smaller "br-lan" wins
	if got := sc.top(); got != "br-lan" {
		t.Fatalf("tie-break top() = %q, want br-lan", got)
	}
	sc.add("eth0", 1)
	if got := sc.topN(2); !slices.Equal(got, []string{"eth0", "br-lan"}) {
		t.Fatalf("topN(2) = %v, want [eth0 br-lan]", got)
	}

	var pref smallStringCounter
	pref.addPrefixed("rule:", "domain(example.com)")
	pref.addPrefixed("rule:", "domain(example.com)")
	if pref.more != nil || pref.firstCount != 2 || pref.firstKey != "rule:domain(example.com)" {
		t.Fatalf("addPrefixed unexpected state: %+v", pref)
	}

	var pc smallPortCounter
	pc.add(443, "tcp", 2, 1, "https", 40)
	pc.add(443, "tcp", 1, 0, "h2", 60)
	pc.add(443, "udp", 5, 2, "quic", 40)
	if pc.n != 2 || pc.extra != nil {
		t.Fatalf("2-port counter should stay inline: n=%d extra=%v", pc.n, pc.extra)
	}
	// Spill past inline and past map-index threshold (>16)
	for p := 1000; p < 1020; p++ {
		pc.add(p, "tcp", 1, 0, "", 0)
	}
	if pc.index == nil {
		t.Fatal("expected smallPortCounter to build lookup index above 16 ports")
	}
	top := pc.topN(2)
	if len(top) != 2 || top[0].Port != 443 || top[0].Protocol != "udp" || top[1].Port != 443 || top[1].L7 != "h2" {
		t.Fatalf("unexpected top ports: %+v", top)
	}
}

func TestReleaseBPFCaches(t *testing.T) {
	spec1, err := parsedBPFSpec()
	if err != nil {
		t.Fatalf("parsedBPFSpec: %v", err)
	}
	if spec1 == nil {
		t.Fatal("expected non-nil BPF spec")
	}
	c1 := acquireBTFCache()
	if c1 == nil {
		t.Fatal("expected non-nil BTF cache")
	}
	ReleaseBPFCaches()
	c2 := acquireBTFCache()
	if c2 == nil || c2 == c1 {
		t.Fatal("expected ReleaseBPFCaches to drop previous BTF cache")
	}
	ReleaseBPFCaches()
}

func BenchmarkBuildObserveTopology(b *testing.B) {
	now := time.Now()
	flows := make([]*api.FlowRecord, 500)
	for i := range flows {
		flows[i] = &api.FlowRecord{
			FlowID:           uint64(i + 1),
			State:            "active",
			Direction:        "outbound",
			Origin:           "lan",
			Protocol:         "tcp",
			Datapath:         "userspace",
			Verdict:          "proxy",
			Outbound:         "proxy",
			NodeID:           fmt.Sprintf("node-%d", i%4),
			NodeName:         fmt.Sprintf("Node %d", i%4),
			SourceIP:         fmt.Sprintf("192.168.1.%d", 10+(i%12)),
			MAC:              fmt.Sprintf("02:00:00:00:00:%02x", i%12),
			Hostname:         fmt.Sprintf("dev-%d", i%12),
			DestIP:           fmt.Sprintf("198.51.100.%d", 1+(i%80)),
			DestPort:         443,
			Domain:           fmt.Sprintf("svc-%d.example.com", i%80),
			IngressInterface: "br-lan",
			BridgePort:       fmt.Sprintf("eth%d", i%3),
			EgressInterface:  "wan0",
			UploadBytes:      1024 * uint64(i+1),
			DownloadBytes:    4096 * uint64(i+1),
			StartedAt:        now.Add(-time.Minute),
			UpdatedAt:        now,
			Rule: &api.FlowRuleAttribution{
				Generation: 1,
				Policy:     "default",
				RuleID:     fmt.Sprintf("r%d", i%5),
				Expression: fmt.Sprintf("domain(suffix:example%d.com)", i%5),
			},
		}
	}
	req := api.TopologyRequest{Window: "15m"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := BuildObserveTopology(req, flows, nil, 1, now); err != nil {
			b.Fatal(err)
		}
	}
}

func TestObserveHubApplyMemoryBudgetsEvictsAndCompacts(t *testing.T) {
	t.Parallel()
	h := NewObserveHub(ObserveHubOptions{FlowHistorySize: 16})
	defer h.Close()
	now := time.Now()

	// Seed 6 L7 exchanges and 6 DNS records, with wrap-around head > 0.
	h.ApplyMemoryBudgets(ObserveMemoryBudgets{
		L7MaxExchanges:  4,
		L7MaxBodyBudget: 1 << 20,
		DNSMaxRecords:   4,
	})
	for i := 1; i <= 6; i++ {
		h.L7Store.Record(ObserveL7RecordInput{
			Detail: api.L7ExchangeDetail{
				Exchange: api.L7Exchange{
					FlowID:    uint64(i),
					Host:      fmt.Sprintf("svc-%d.example.com", i),
					Method:    "GET",
					Path:      fmt.Sprintf("/%d", i),
					StartedAt: now.Add(time.Duration(i) * time.Millisecond),
				},
			},
		})
		h.DNSStore.Record(api.DNSQueryRecord{
			QName:     fmt.Sprintf("dns-%d.example.com", i),
			QType:     "A",
			ClientIP:  "192.168.1.10",
			AnswerIPs: []string{fmt.Sprintf("198.51.100.%d", i)},
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
		}, nil)
	}

	// Shrink both rings while head > 0 and verify oldest entries are evicted cleanly.
	h.ApplyMemoryBudgets(ObserveMemoryBudgets{
		L7MaxExchanges:  2,
		L7MaxBodyBudget: 64 << 10,
		DNSMaxRecords:   2,
	})
	l7Resp, err := h.L7Store.Query(api.L7QueryRequest{Limit: 10}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("L7 Query: %v", err)
	}
	if len(l7Resp.Exchanges) != 2 {
		t.Fatalf("L7 exchanges after shrink = %d, want 2", len(l7Resp.Exchanges))
	}
	if l7Resp.Exchanges[0].Host != "svc-6.example.com" || l7Resp.Exchanges[1].Host != "svc-5.example.com" {
		t.Fatalf("unexpected remaining L7 hosts: %q, %q", l7Resp.Exchanges[0].Host, l7Resp.Exchanges[1].Host)
	}
	dnsResp, err := h.DNSStore.Query(api.DNSQueryRequest{Limit: 10}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("DNS Query: %v", err)
	}
	if len(dnsResp.Queries) != 2 {
		t.Fatalf("DNS records after shrink = %d, want 2", len(dnsResp.Queries))
	}
	if dnsResp.Queries[0].QName != "dns-6.example.com" || dnsResp.Queries[1].QName != "dns-5.example.com" {
		t.Fatalf("unexpected remaining DNS qnames: %q, %q", dnsResp.Queries[0].QName, dnsResp.Queries[1].QName)
	}

	// Recording after compaction must continue working without panics or lost entries.
	h.L7Store.Record(ObserveL7RecordInput{
		Detail: api.L7ExchangeDetail{
			Exchange: api.L7Exchange{
				FlowID:    7,
				Host:      "svc-7.example.com",
				Method:    "GET",
				Path:      "/7",
				StartedAt: now.Add(7 * time.Millisecond),
			},
		},
	})
	h.DNSStore.Record(api.DNSQueryRecord{
		QName:     "dns-7.example.com",
		QType:     "A",
		ClientIP:  "192.168.1.10",
		Timestamp: now.Add(7 * time.Millisecond),
	}, nil)
	l7Resp, err = h.L7Store.Query(api.L7QueryRequest{Limit: 10}, now.Add(time.Second))
	if err != nil || len(l7Resp.Exchanges) != 2 || l7Resp.Exchanges[0].Host != "svc-7.example.com" {
		t.Fatalf("unexpected L7 records after post-shrink write: %+v, err=%v", l7Resp.Exchanges, err)
	}
	dnsResp, err = h.DNSStore.Query(api.DNSQueryRequest{Limit: 10}, now.Add(time.Second))
	if err != nil || len(dnsResp.Queries) != 2 || dnsResp.Queries[0].QName != "dns-7.example.com" {
		t.Fatalf("unexpected DNS records after post-shrink write: %+v, err=%v", dnsResp.Queries, err)
	}
}
