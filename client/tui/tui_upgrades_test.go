// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

func TestTUISGRMouseDecodingAndClickWheel(t *testing.T) {
	// Wheel up, wheel down, left press at (12, 2), left release (ignored), drag (ignored).
	raw := []byte("\x1b[<64;10;5M\x1b[<65;10;5M\x1b[<0;12;2M\x1b[<0;12;2m\x1b[<32;15;5M")
	evs := ParseKeyBytes(raw)
	if len(evs) != 3 {
		t.Fatalf("got %d mouse events (%+v), want 3", len(evs), evs)
	}
	if evs[0].Key != KeyMouseWheelUp || evs[1].Key != KeyMouseWheelDown {
		t.Fatalf("unexpected wheel events: %+v", evs[:2])
	}
	if evs[2].Key != KeyMouseClick || evs[2].MouseX != 11 || evs[2].MouseY != 1 {
		t.Fatalf("unexpected click event: %+v", evs[2])
	}

	app := NewApp(Config{Color: true})
	s := NewScreen(140, 30, true)
	app.Render(s)
	if len(app.tabHitRegions) != 6 {
		t.Fatalf("expected 6 tab hit regions, got %d", len(app.tabHitRegions))
	}
	// Click Topology tab [5]
	topoRegion := app.tabHitRegions[4]
	app.HandleKey(KeyEvent{Key: KeyMouseClick, MouseX: topoRegion.x0 + 1, MouseY: 1})
	if app.view != ViewTopology {
		t.Fatalf("view after clicking Topology tab = %v, want ViewTopology", app.view)
	}
	// Click Control tab [6]
	ctrlRegion := app.tabHitRegions[5]
	act := app.HandleKey(KeyEvent{Key: KeyMouseClick, MouseX: ctrlRegion.x0 + 1, MouseY: 1})
	if app.view != ViewControl || act.Kind != ActionRefreshControl {
		t.Fatalf("view=%v act=%v, want ViewControl + ActionRefreshControl", app.view, act.Kind)
	}
}

func TestTUIZeroRetentionFallbacksAndInlineL7Detail(t *testing.T) {
	app := NewApp(Config{Color: true})
	app.ApplyCapabilities(&api.ObserveCapabilities{FlowHistorySize: 0})
	now := time.Now()

	// Stream a flow close with DialTarget, a correlated DNS query, and an L7 event with inline L7Detail.
	app.ApplyStreamEvent(api.ObserveStreamEvent{
		Type:      "dns",
		Timestamp: now.Add(-1 * time.Second),
		DNS: &api.DNSQueryRecord{
			ID:         "dns-1",
			Timestamp:  now.Add(-1 * time.Second),
			DurationMS: 14.5,
			Protocol:   "doh",
			QName:      "api.example.com",
			QType:      "A",
			RCode:      "NOERROR",
			AnswerIPs:  []string{"198.51.100.10"},
			ClientIP:   "192.0.2.10",
			Upstream:   "cloudflare",
			CacheHit:   true,
		},
	})
	app.ApplyStreamEvent(api.ObserveStreamEvent{
		Type:      "l7",
		Timestamp: now,
		L7: &api.L7Exchange{
			ID:         "ex-1",
			FlowID:     42,
			StartedAt:  now,
			DurationMS: 22,
			Protocol:   "HTTP/2.0",
			Kind:       "http",
			Method:     "GET",
			URL:        "https://api.example.com/health",
			Host:       "api.example.com",
			Path:       "/health",
			Status:     200,
			Outcome:    "ok",
		},
		L7Detail: &api.L7ExchangeDetail{
			Schema: api.ObserveSchemaVersion,
			Exchange: api.L7Exchange{
				ID:       "ex-1",
				FlowID:   42,
				Method:   "GET",
				URL:      "https://api.example.com/health",
				Host:     "api.example.com",
				Path:     "/health",
				Protocol: "HTTP/2.0",
				Status:   200,
				Outcome:  "ok",
			},
			RequestHeaders: []api.L7Header{{Name: "X-Trace", Value: "abc123"}},
		},
	})
	app.ApplyStreamEvent(api.ObserveStreamEvent{
		Type:      "flow_close",
		Timestamp: now,
		Flow: &api.FlowRecord{
			ID:            "flow-42",
			FlowID:        42,
			State:         "closed",
			Verdict:       "proxy",
			Outbound:      "proxy",
			DialTarget:    "edge.proxy.internal:8443",
			Protocol:      "tcp",
			SourceIP:      "192.0.2.10",
			DestIP:        "198.51.100.10",
			DestPort:      443,
			Domain:        "api.example.com",
			StartedAt:     now.Add(-500 * time.Millisecond),
			UpdatedAt:     now,
			CompletionSeq: 10,
			UploadBytes:   120,
			DownloadBytes: 2400,
		},
	})

	// Flow detail 404 synthesizes local stream detail with correlated L7, DNS, and DialTarget.
	app.openInspector()
	if !app.inspLocal || app.inspFlow == nil {
		t.Fatalf("expected immediate local flow detail in zero-retention mode: inspLocal=%v inspFlow=%v", app.inspLocal, app.inspFlow)
	}
	if app.inspFlow.Network == nil || app.inspFlow.Network.DialTarget != "edge.proxy.internal:8443" {
		t.Fatalf("missing DialTarget in synthesized detail: %+v", app.inspFlow.Network)
	}
	if len(app.inspFlow.L7Exchanges) != 1 || len(app.inspFlow.DNSQueries) != 1 {
		t.Fatalf("expected 1 correlated L7 and 1 DNS, got l7=%d dns=%d", len(app.inspFlow.L7Exchanges), len(app.inspFlow.DNSQueries))
	}

	// Switch to L7 view and verify inline streamed L7Detail renders headers even on 404.
	app.switchView(ViewL7)
	app.openInspector()
	app.ApplyL7Detail("ex-1", nil, errors.New("404 not found"))
	if app.inspErr != "" || app.inspL7 == nil || len(app.inspL7.RequestHeaders) != 1 {
		t.Fatalf("expected inline L7 detail fallback, err=%q detail=%+v", app.inspErr, app.inspL7)
	}

	// Verify effectiveStats merges local closed flows + local DNS when CompletedThrough is set.
	app.ApplyStats(&api.ObserveStatsResponse{
		Window:           "15m",
		ObservedAt:       now,
		CompletedThrough: new(uint64(5)),
		Summary:          api.ObserveStatsSummary{ActiveConnections: 0},
	})
	eff := app.effectiveStats()
	if eff == nil || eff.Summary.TotalFlows != 1 || eff.Summary.DownloadBytes != 2400 {
		t.Fatalf("expected merged closed flow in effectiveStats, got %+v", eff)
	}
	if eff.DNS == nil || eff.DNS.Queries != 1 || eff.DNS.CacheHits != 1 {
		t.Fatalf("expected merged local DNS stats, got %+v", eff.DNS)
	}
}

func TestTUIBrailleChartsTopologyControlAndBugfixes(t *testing.T) {
	app := NewApp(Config{Color: true})
	now := time.Now()
	app.ApplyStats(&api.ObserveStatsResponse{
		Window:     "15m",
		ObservedAt: now,
		Summary: api.ObserveStatsSummary{
			ActiveConnections: 4,
			TotalFlows:        10,
			DirectFlows:       4,
			ProxyFlows:        5,
			BlockedFlows:      1,
			DownloadRateBPS:   65536,
			UploadRateBPS:     8192,
		},
		Series: []api.ObserveSeriesPoint{
			{Timestamp: now.Add(-15 * time.Second), DownloadBPS: 1024, UploadBPS: 256, ProxyDownloadBPS: 1024, ActiveConnections: 2, NewFlows: 1},
			{Timestamp: now.Add(-10 * time.Second), DownloadBPS: 32768, UploadBPS: 4096, DirectDownloadBPS: 16384, ActiveConnections: 3, NewFlows: 2},
			{Timestamp: now.Add(-5 * time.Second), DownloadBPS: 65536, UploadBPS: 8192, ProxyDownloadBPS: 65536, ActiveConnections: 4, BlockedFlows: 1},
		},
		TopProcesses: []api.ObserveTopEntry{{Key: "curl", Label: "curl", Flows: 3, DownloadBytes: 4096}},
		TopRules:     []api.ObserveTopEntry{{Key: "r1", Label: "domain(example.com) -> proxy", Flows: 5, DownloadBytes: 8192}},
		DNS:          &api.ObserveDNSSummary{Queries: 12, CacheHits: 9, Errors: 1, AvgMS: 4.2, P95MS: 18.0, ByRCode: map[string]uint64{"NOERROR": 11, "NXDOMAIN": 1}},
	})

	s := NewScreen(120, 30, true)
	app.switchView(ViewStats)
	app.Render(s)
	out := strings.Join(s.PlainLines(), "\n")
	if !strings.Contains(out, "Throughput") || !strings.Contains(out, "Verdict Mix") {
		t.Fatalf("Stats overview missing Braille chart or Verdict Mix:\n%s", out)
	}
	// Verify Unicode Braille rune present.
	hasBraille := false
	for _, r := range out {
		if r >= 0x2800 && r <= 0x28ff {
			hasBraille = true
			break
		}
	}
	if !hasBraille {
		t.Fatalf("expected Unicode Braille plot glyphs in Stats view:\n%s", out)
	}

	// Cycle chart mode with 'd' and sub-tabs on wide screen with ']'.
	app.HandleKey(KeyEvent{Key: KeyRune, Rune: 'd'})
	app.Render(s)
	if !strings.Contains(strings.Join(s.PlainLines(), "\n"), "Proxy vs Direct") {
		t.Fatal("expected 'd' to switch chart to Proxy vs Direct")
	}
	// Advance to tab 3 (Geo & Processes) on wide terminal (120 cols) — previously unreachable!
	app.statsTab = 3
	app.Render(s)
	if !strings.Contains(strings.Join(s.PlainLines(), "\n"), "curl") {
		t.Fatal("expected wide-screen Stats sub-tab 3 to show Top Processes")
	}

	// Topology view renders and Enter filters Flows.
	app.ApplyTopology(&api.TopologyResponse{
		Window: "15m",
		Nodes: []api.TopologyNode{
			{ID: "out:proxy", Column: "outbound", Kind: "outbound", Label: "proxy", ActiveFlows: 2, TotalFlows: 5},
		},
	})
	app.switchView(ViewTopology)
	app.Render(s)
	if !strings.Contains(strings.Join(s.PlainLines(), "\n"), "OUTBOUND") {
		t.Fatal("expected Topology view to render OUTBOUND node")
	}
	act := app.HandleKey(KeyEvent{Key: KeyEnter})
	if app.view != ViewFlows || act.Kind != ActionResubscribe || app.flowQuickFilter != "out:proxy" {
		t.Fatalf("Enter in Topology gave view=%v act=%v filter=%q", app.view, act.Kind, app.flowQuickFilter)
	}

	// Control view & freeform explain parser.
	req, err := parseFreeExplainQuery("udp 8.8.8.8:53")
	if err != nil || req.Flow.Protocol != "udp" || req.Flow.Destination.IP != "8.8.8.8" || req.Flow.Destination.Port != 53 {
		t.Fatalf("unexpected parseFreeExplainQuery result: %+v, err=%v", req, err)
	}

	// Toast expiry bugfix & DNS tab count bugfix.
	app.SetToast("transient", false)
	if !app.ExpireToast(time.Now().Add(5*time.Second)) || app.toast != "" {
		t.Fatal("expected ExpireToast to clear expired toast")
	}
	app.switchView(ViewDNS)
	if app.inspectorTabCount() != 1 {
		t.Fatalf("ViewDNS inspectorTabCount = %d, want 1", app.inspectorTabCount())
	}
}

func TestTUIRegressionFixes(t *testing.T) {
	t.Run("ApplyL7Detail fallback uses physical slot not display position", func(t *testing.T) {
		app := NewApp(Config{InitialView: ViewL7})
		now := time.Now()
		for _, id := range []string{"ex-1", "ex-2", "ex-3"} {
			app.ApplyStreamEvent(api.ObserveStreamEvent{
				Type:      "l7",
				Timestamp: now,
				L7:        &api.L7Exchange{ID: id, Method: "GET", Host: id + ".example", StartedAt: now},
			})
		}
		app.inspL7ID = "ex-3"
		app.ApplyL7Detail("ex-3", nil, errors.New("404 not found"))
		if app.inspL7 == nil || app.inspL7.Exchange.ID != "ex-3" || app.inspL7.Exchange.Host != "ex-3.example" {
			t.Fatalf("fallback returned wrong exchange: %+v", app.inspL7)
		}
	})

	t.Run("inspector guard on non-list views and ApplyFreeExplain", func(t *testing.T) {
		app := NewApp(Config{InitialView: ViewFlows})
		app.ApplyStreamEvent(api.ObserveStreamEvent{
			Type: "flow_open",
			Flow: &api.FlowRecord{ID: "f1", FlowID: 1, State: "active"},
		})
		app.ApplyTopology(&api.TopologyResponse{
			Nodes: []api.TopologyNode{{ID: "out:p", Column: "outbound", Kind: "outbound", Label: "p"}},
		})
		app.switchView(ViewTopology)
		app.HandleKey(KeyEvent{Key: KeyRune, Rune: 'v'})
		if app.split != SplitNone {
			t.Fatalf("v in Topology opened split=%v, want SplitNone", app.split)
		}
		app.switchView(ViewFlows)
		app.HandleKey(KeyEvent{Key: KeyRune, Rune: 'v'})
		if app.split == SplitNone {
			t.Fatal("expected split open in Flows")
		}
		app.ApplyFreeExplain("example.com", &api.ExplainResponse{}, nil)
		if app.view != ViewControl || app.split != SplitNone {
			t.Fatalf("ApplyFreeExplain left view=%v split=%v, want ViewControl/SplitNone", app.view, app.split)
		}
	})

	t.Run("export rejects unsupported views without overwriting existing file", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "keep.json")
		if err := os.WriteFile(target, []byte("precious"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := ExecuteExport(t.Context(), &ExportSnapshot{Path: target, View: ViewControl}, nil); err == nil {
			t.Fatal("expected error exporting ViewControl")
		}
		got, err := os.ReadFile(target)
		if err != nil || string(got) != "precious" {
			t.Fatalf("existing file was modified: %q err=%v", got, err)
		}
	})

	t.Run("SGR mouse modifiers and extra buttons", func(t *testing.T) {
		// Shift+wheel up (68), Ctrl+wheel down (81), extra side button (128)
		evs := ParseKeyBytes([]byte("\x1b[<68;10;5M\x1b[<81;10;5M\x1b[<128;10;5M"))
		if len(evs) != 2 || evs[0].Key != KeyMouseWheelUp || evs[1].Key != KeyMouseWheelDown {
			t.Fatalf("unexpected SGR mouse events: %+v", evs)
		}
	})

	t.Run("SplitRight click in inspector pane focuses inspector", func(t *testing.T) {
		app := NewApp(Config{InitialView: ViewFlows})
		app.ApplyStreamEvent(api.ObserveStreamEvent{Type: "flow_open", Flow: &api.FlowRecord{ID: "f1", FlowID: 1, State: "active"}})
		app.ApplyStreamEvent(api.ObserveStreamEvent{Type: "flow_open", Flow: &api.FlowRecord{ID: "f2", FlowID: 2, State: "active"}})
		app.split = SplitRight
		app.focus = FocusList
		app.Render(NewScreen(120, 30, false))
		app.HandleKey(KeyEvent{Key: KeyMouseClick, MouseX: 90, MouseY: 4})
		if app.focus != FocusInspector || app.flowSel != 0 {
			t.Fatalf("click in inspector gave focus=%v sel=%d, want FocusInspector/0", app.focus, app.flowSel)
		}
	})

	t.Run("parseFreeExplainQuery preserves bare and bracketed IPv6", func(t *testing.T) {
		req, err := parseFreeExplainQuery("udp 2001:4860:4860::8888")
		if err != nil || req.Flow.Destination.IP != "2001:4860:4860::8888" || req.Flow.Destination.Port != 443 || req.Flow.Destination.Domain != "" {
			t.Fatalf("bare IPv6 parsed wrongly: %+v err=%v", req, err)
		}
		req2, err := parseFreeExplainQuery("[2001:db8::1]:8443")
		if err != nil || req2.Flow.Destination.IP != "2001:db8::1" || req2.Flow.Destination.Port != 8443 {
			t.Fatalf("bracketed IPv6:port parsed wrongly: %+v err=%v", req2, err)
		}
	})

	t.Run("effectiveStats preserves higher server ActiveDevices count", func(t *testing.T) {
		app := NewApp(Config{InitialView: ViewStats})
		app.ApplyStats(&api.ObserveStatsResponse{
			CompletedThrough: new(uint64(1)),
			Summary:          api.ObserveStatsSummary{ActiveDevices: 25, Countries: 12},
			TopDevices:       []api.ObserveTopEntry{{Key: "dev-1", Label: "dev-1", Flows: 1}},
		})
		app.ApplyStreamEvent(api.ObserveStreamEvent{
			Type: "flow_close",
			Flow: &api.FlowRecord{ID: "f-closed", FlowID: 9, State: "closed", CompletionSeq: 2, MAC: "aa:bb:cc:dd:ee:ff"},
		})
		st := app.effectiveStats()
		if st.Summary.ActiveDevices != 25 || st.Summary.Countries != 12 {
			t.Fatalf("ActiveDevices=%d Countries=%d, want 25/12", st.Summary.ActiveDevices, st.Summary.Countries)
		}
	})
}
