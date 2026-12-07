// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/config"
)

func TestObserveZeroRetentionInlineL7DetailAndDialTarget(t *testing.T) {
	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 0})
	defer hub.Close()

	ctx := t.Context()
	withDetailCh, err := hub.Subscribe(ctx, api.ObserveStreamRequest{
		Channels:        []string{"flows", "l7"},
		IncludeL7Detail: true,
		ThrottleMS:      50,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	summaryOnlyCh, err := hub.Subscribe(ctx, api.ObserveStreamRequest{
		Channels:   []string{"l7"},
		ThrottleMS: 50,
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	flowID := hub.OpenUserspaceFlow(api.FlowRecord{
		Protocol:  "tcp",
		Verdict:   "proxy",
		Outbound:  "proxy",
		Domain:    "api.example.com",
		SourceIP:  "192.0.2.10",
		DestIP:    "198.51.100.10",
		DestPort:  443,
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
	})
	hub.SetFlowDialTarget(flowID, "edge.proxy.internal:8443")

	hub.RecordL7Exchange(ObserveL7RecordInput{
		Detail: api.L7ExchangeDetail{
			Exchange: api.L7Exchange{
				FlowID:        flowID,
				StartedAt:     time.Now(),
				DurationMS:    42.5,
				Scheme:        "https",
				Protocol:      "HTTP/2.0",
				Kind:          "http",
				Method:        "POST",
				URL:           "https://api.example.com/v1/items",
				Host:          "api.example.com",
				Path:          "/v1/items",
				Status:        201,
				Outcome:       "ok",
				ResponseBytes: 512,
			},
			Timings: api.L7Timings{TLSMS: 12, DialMS: 8, TTFBMS: 20, TransferMS: 2.5},
			RequestHeaders: []api.L7Header{
				{Name: "Host", Value: "api.example.com"},
				{Name: "Authorization", Value: "[REDACTED]", Redacted: true, Length: 32},
			},
			ResponseHeaders: []api.L7Header{
				{Name: "Content-Type", Value: "application/json"},
			},
			PluginSteps: []api.L7PluginStep{
				{InstanceID: "surge-1", Type: "surge", Action: "rewrite", DurationMS: 1.2},
			},
		},
	})

	hub.CloseUserspaceFlow(flowID, 128, 512, "fin")

	var gotDetail *api.L7ExchangeDetail
	var gotClosedFlow *api.FlowRecord
	deadline := time.After(3 * time.Second)
	for gotDetail == nil || gotClosedFlow == nil {
		select {
		case ev := <-withDetailCh:
			if ev.Type == "l7" && ev.L7Detail != nil {
				gotDetail = ev.L7Detail
			}
			if ev.Type == "flow_close" && ev.Flow != nil {
				gotClosedFlow = ev.Flow
			}
		case <-deadline:
			t.Fatalf("timed out waiting for inline L7Detail (%v) and flow_close (%v)", gotDetail != nil, gotClosedFlow != nil)
		}
	}

	if gotClosedFlow.DialTarget != "edge.proxy.internal:8443" {
		t.Fatalf("flow_close DialTarget = %q, want edge.proxy.internal:8443", gotClosedFlow.DialTarget)
	}
	if len(gotDetail.RequestHeaders) != 2 || gotDetail.RequestHeaders[1].Length != 32 {
		t.Fatalf("unexpected inline RequestHeaders: %+v", gotDetail.RequestHeaders)
	}
	if len(gotDetail.PluginSteps) != 1 || gotDetail.PluginSteps[0].InstanceID != "surge-1" {
		t.Fatalf("unexpected inline PluginSteps: %+v", gotDetail.PluginSteps)
	}

	// Verify zero-retention router did not keep the exchange on disk/memory store.
	if _, err := hub.L7Exchange(ctx, gotDetail.Exchange.ID); !errors.Is(err, ErrObserveNotFound) {
		t.Fatalf("expected ErrObserveNotFound in zero-retention mode, got %v", err)
	}

	// Verify subscribers without IncludeL7Detail do not receive L7Detail overhead.
	select {
	case ev := <-summaryOnlyCh:
		if ev.Type != "l7" || ev.L7 == nil {
			t.Fatalf("unexpected summary-only event: %+v", ev)
		}
		if ev.L7Detail != nil {
			t.Fatalf("expected nil L7Detail when IncludeL7Detail is false, got %+v", ev.L7Detail)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for summary-only L7 event")
	}

	// Verify metadata-only exchanges streamed in zero-retention mode propagate RequestHeadIncomplete.
	hub.RecordL7Exchange(ObserveL7RecordInput{
		metadataOnly: true,
		Detail: api.L7ExchangeDetail{
			Exchange: api.L7Exchange{
				FlowID:    flowID,
				StartedAt: time.Now(),
				Scheme:    "https",
				Protocol:  "HTTP/2.0",
				Kind:      "http",
				Method:    "GET",
				Host:      "meta.example.com",
				Path:      "/ping",
				Status:    200,
				Outcome:   "ok",
			},
		},
	})
	select {
	case ev := <-withDetailCh:
		if ev.Type != "l7" || ev.L7Detail == nil {
			t.Fatalf("expected inline l7_detail for metadata-only exchange, got %+v", ev)
		}
		if !ev.L7Detail.RequestHeadIncomplete {
			t.Fatalf("expected RequestHeadIncomplete=true for streamed metadata-only exchange, got %+v", ev.L7Detail)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for streamed metadata-only L7 event")
	}
}

func TestObserveZeroRetentionRollingDNSStats(t *testing.T) {
	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 0})
	defer hub.Close()

	ctx := t.Context()
	// Open a subscriber so DNS collection session is active in pure streaming mode.
	ch, err := hub.Subscribe(ctx, api.ObserveStreamRequest{
		Channels:   []string{"dns", "stats"},
		Window:     "1m",
		ThrottleMS: 50,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for range ch {
			return
		}
	}()

	now := time.Now()
	hub.RecordDNSQuery(api.DNSQueryRecord{
		Timestamp:  now,
		DurationMS: 5.0,
		Protocol:   "doh",
		QName:      "ok.example.com",
		QType:      "A",
		RCode:      "NOERROR",
		Upstream:   "cloudflare",
		CacheHit:   true,
	}, nil)
	hub.RecordDNSQuery(api.DNSQueryRecord{
		Timestamp:  now,
		DurationMS: 45.0,
		Protocol:   "udp",
		QName:      "missing.example.com",
		QType:      "A",
		RCode:      "NXDOMAIN",
		Upstream:   "local",
	}, nil)
	hub.RecordDNSQuery(api.DNSQueryRecord{
		Timestamp:  now,
		DurationMS: 60.0,
		Protocol:   "udp",
		QName:      "broken.example.com",
		QType:      "A",
		RCode:      "SERVFAIL",
		Upstream:   "local",
	}, nil)

	st, err := hub.Stats(ctx, api.ObserveStatsRequest{Window: "1m"})
	if err != nil {
		t.Fatal(err)
	}
	if st.DNS == nil {
		t.Fatal("expected rolling DNS stats even when FlowHistorySize == 0")
	}
	if st.DNS.Queries != 3 || st.DNS.CacheHits != 1 || st.DNS.Errors != 1 {
		t.Fatalf("unexpected rolling DNS summary: %+v", st.DNS)
	}
	if st.DNS.ByRCode["NOERROR"] != 1 || st.DNS.ByRCode["NXDOMAIN"] != 1 || st.DNS.ByRCode["SERVFAIL"] != 1 {
		t.Fatalf("unexpected ByRCode: %+v", st.DNS.ByRCode)
	}
	if st.DNS.ByUpstream["cloudflare"] != 1 || st.DNS.ByUpstream["local"] != 2 {
		t.Fatalf("unexpected ByUpstream: %+v", st.DNS.ByUpstream)
	}
}

func TestObserveUpdateSettingsFlowHistorySize(t *testing.T) {
	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 0})
	defer hub.Close()

	ctx := t.Context()
	caps, err := hub.UpdateSettings(ctx, api.ObserveSettingsRequest{FlowHistorySize: new(2048)})
	if err != nil {
		t.Fatal(err)
	}
	if caps.FlowHistorySize != 2048 {
		t.Fatalf("FlowHistorySize = %d, want 2048", caps.FlowHistorySize)
	}

	caps, err = hub.UpdateSettings(ctx, api.ObserveSettingsRequest{FlowHistorySize: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	if caps.FlowHistorySize != 0 {
		t.Fatalf("FlowHistorySize = %d, want 0", caps.FlowHistorySize)
	}

	if _, err := hub.UpdateSettings(ctx, api.ObserveSettingsRequest{FlowHistorySize: new(-1)}); !errors.Is(err, ErrObserveInvalid) {
		t.Fatalf("expected ErrObserveInvalid for negative size, got %v", err)
	}
	if _, err := hub.UpdateSettings(ctx, api.ObserveSettingsRequest{FlowHistorySize: new(config.MaxFlowHistorySize + 1)}); !errors.Is(err, ErrObserveInvalid) {
		t.Fatalf("expected ErrObserveInvalid for oversize, got %v", err)
	}
}

func TestObserveStatsStreamCoalescesSharedSubscribers(t *testing.T) {
	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 64})
	defer hub.Close()

	ctx := t.Context()
	req := api.ObserveStreamRequest{
		Channels:   []string{"stats"},
		Window:     "15m",
		TopK:       10,
		ThrottleMS: 50,
	}
	ch1, err := hub.Subscribe(ctx, req, "")
	if err != nil {
		t.Fatal(err)
	}
	ch2, err := hub.Subscribe(ctx, req, "")
	if err != nil {
		t.Fatal(err)
	}

	hub.subsMu.Lock()
	streamCount := len(hub.statsStreams)
	hub.subsMu.Unlock()
	if streamCount != 1 {
		t.Fatalf("expected 1 shared observeStatsStream, got %d", streamCount)
	}

	ev1 := <-ch1
	ev2 := <-ch2
	if ev1.Type != "stats" || ev2.Type != "stats" || ev1.Stats == nil || ev2.Stats == nil {
		t.Fatalf("expected stats events, got %+v and %+v", ev1, ev2)
	}
	if ev1.Stats != ev2.Stats {
		t.Fatal("expected shared observeStatsStream to reuse the exact same ObserveStatsResponse snapshot")
	}
}

func TestObserveWindowBytesBinarySearchWrapAround(t *testing.T) {
	agg := NewObserveStatsAggregator(nil)
	base := time.Now().Add(-2 * time.Hour)
	// Exceed 65,536 capacity so the ring wraps around and forms 2 sorted segments.
	const total = 70000
	flows := make([]*api.FlowRecord, 4)
	for i := range flows {
		flows[i] = &api.FlowRecord{
			FlowID:    uint64(i + 1),
			Verdict:   "proxy",
			StartedAt: base,
		}
	}
	for i := range total {
		f := *flows[i%4]
		f.UpdatedAt = base.Add(time.Duration(i) * time.Millisecond)
		agg.RecordFlowDelta(&f, 10, 20)
	}
	// Query a slice that spans across the wrap boundary (around index 65536).
	from := base.Add(60000 * time.Millisecond)
	to := base.Add(69999 * time.Millisecond)
	got, _ := agg.windowBytes(flows, from, to, nil, 10)
	// 10,000 deltas split evenly across 4 IDs -> 2,500 deltas each -> up=25,000, down=50,000.
	for id := uint64(1); id <= 4; id++ {
		pair := got[id]
		if pair.UploadBytes != 25000 || pair.DownloadBytes != 50000 {
			t.Fatalf("flow %d windowBytes = %+v, want {25000 50000}", id, pair)
		}
	}
}

func TestObserveFlowSnapCacheCoherencyAndNoMutation(t *testing.T) {
	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 64})
	defer hub.Close()

	id := hub.OpenUserspaceFlow(api.FlowRecord{
		Protocol:  "tcp",
		Verdict:   "direct",
		Outbound:  "direct",
		Domain:    "cache.example.com",
		StartedAt: time.Now().Add(-5 * time.Second),
		UpdatedAt: time.Now().Add(-5 * time.Second),
	})

	snap1 := hub.snapshotFlowsWithCoverage()
	snap2 := hub.snapshotFlowsWithCoverage()
	if len(snap1.active) != 1 || len(snap2.active) != 1 || snap1.active[0] != snap2.active[0] {
		t.Fatal("expected snapshotFlowsWithCoverage to serve cached snapshot on unchanged revision")
	}

	// Run concurrent duration queries against the shared cached snapshot under -race.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				resp, err := hub.QueryFlows(t.Context(), api.FlowQueryRequest{
					SortBy: "duration_ms",
					Order:  "desc",
				})
				if err != nil {
					t.Errorf("QueryFlows failed: %v", err)
					return
				}
				if len(resp.Flows) != 1 || resp.Flows[0].DurationMS < 4000 {
					t.Errorf("unexpected duration result: %+v", resp.Flows)
					return
				}
			}
		})
	}
	wg.Wait()

	// Update flow and verify cache invalidates immediately.
	hub.UpdateUserspaceFlow(id, 1024, 2048, nil)
	snap3 := hub.snapshotFlowsWithCoverage()
	if len(snap3.active) != 1 || snap3.active[0].DownloadBytes != 2048 {
		t.Fatalf("expected cache invalidation after update, got %+v", snap3.active)
	}
}
