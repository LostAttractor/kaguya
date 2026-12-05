// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package main

import (
	"bytes"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/tui"
)

func captureTUI() ([]Frame, error) {
	now := time.Date(2026, 12, 5, 7, 0, 18, 0, time.UTC)

	flows := []api.FlowRecord{
		{
			ID: "flow-101", FlowID: 101, State: "active", Datapath: "mitm", Verdict: "mitm",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-1420 * time.Millisecond), UpdatedAt: now, DurationMS: 1420,
			SourceIP: "192.168.1.10", SourcePort: 54312, DestIP: "140.82.121.6", DestPort: 443,
			Domain: "api.github.com", SNI: "api.github.com", MAC: "02:00:00:00:00:10", Hostname: "macbook-pro",
			ClientSets: []string{"dev-workstation"}, ProcessName: "gh", PID: 4120,
			Outbound: "proxy_jp", NodeID: "node-tokyo", NodeName: "Tokyo Edge 01",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/12", Expression: "domain(geosite:github) -> proxy_jp"},
			DestGeo: &api.GeoLocation{CountryCode: "US", CountryName: "United States", City: "San Francisco", ASN: 36459, ASOrg: "GitHub, Inc."},
			UploadBytes: 48320, DownloadBytes: 612480, UploadRateBPS: 18400, DownloadRateBPS: 245000,
			MITM: true, L7Protocol: "h2", L7Count: 2, HasKeylog: true, DNSCount: 2, DNSUpstream: "cloudflare-doh", DNSRCode: "NOERROR",
			TLSVersion: "TLS 1.3", ALPN: "h2", DialMS: 24.3,
		},
		{
			ID: "flow-109", FlowID: 109, State: "active", Datapath: "mitm", Verdict: "mitm",
			Protocol: "udp", IPVersion: 4, StartedAt: now.Add(-13400 * time.Millisecond), UpdatedAt: now, DurationMS: 13400,
			SourceIP: "192.168.1.32", SourcePort: 61204, DestIP: "142.250.196.170", DestPort: 443,
			Domain: "youtubei.googleapis.com", SNI: "youtubei.googleapis.com", MAC: "02:00:00:00:00:32", Hostname: "apple-tv",
			ClientSets: []string{"media-devices"},
			Outbound: "proxy_jp", NodeID: "node-tokyo", NodeName: "Tokyo Edge 01",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/08", Expression: "domain(geosite:youtube) -> proxy_jp"},
			DestGeo: &api.GeoLocation{CountryCode: "JP", CountryName: "Japan", City: "Tokyo", ASN: 15169, ASOrg: "Google LLC"},
			UploadBytes: 128400, DownloadBytes: 18450000, UploadRateBPS: 42000, DownloadRateBPS: 3420000,
			MITM: true, L7Protocol: "h3", L7Count: 4, HasKeylog: true, DNSCount: 1, DNSUpstream: "cloudflare-doh", DNSRCode: "NOERROR",
			TLSVersion: "TLS 1.3", ALPN: "h3", DialMS: 22.8,
		},
		{
			ID: "flow-110", FlowID: 110, State: "active", Datapath: "mitm", Verdict: "mitm",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-9800 * time.Millisecond), UpdatedAt: now, DurationMS: 9800,
			SourceIP: "192.168.1.45", SourcePort: 51908, DestIP: "119.29.29.98", DestPort: 443,
			Domain: "api.bilibili.com", SNI: "api.bilibili.com", MAC: "02:00:00:00:00:45", Hostname: "pixel-9",
			ClientSets: []string{"mobile"}, Outbound: "direct",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/04", Expression: "domain(geosite:bilibili) -> direct"},
			DestGeo: &api.GeoLocation{CountryCode: "CN", CountryName: "China", City: "Shanghai", ASN: 45090, ASOrg: "Tencent Cloud"},
			UploadBytes: 64200, DownloadBytes: 2310000, UploadRateBPS: 16000, DownloadRateBPS: 640000,
			MITM: true, L7Protocol: "h2", L7Count: 3, HasKeylog: true, DNSCount: 1, DNSUpstream: "alidns-doq", DNSRCode: "NOERROR",
			TLSVersion: "TLS 1.3", ALPN: "h2", DialMS: 8.4,
		},
		{
			ID: "flow-103", FlowID: 103, State: "active", Datapath: "userspace", Verdict: "proxy",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-17400 * time.Millisecond), UpdatedAt: now.Add(-1 * time.Second), DurationMS: 17400,
			SourceIP: "192.168.1.24", SourcePort: 49210, DestIP: "104.16.25.34", DestPort: 443,
			Domain: "registry.npmjs.org", SNI: "registry.npmjs.org", MAC: "02:00:00:00:00:24", Hostname: "workstation-linux",
			ProcessName: "pnpm", PID: 9321, Outbound: "proxy_jp", NodeName: "Tokyo Edge 01",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/18", Expression: "domain(geosite:dev) -> proxy_jp"},
			DestGeo: &api.GeoLocation{CountryCode: "US", CountryName: "United States", City: "Los Angeles", ASN: 13335, ASOrg: "Cloudflare, Inc."},
			UploadBytes: 94200, DownloadBytes: 4820000, UploadRateBPS: 22000, DownloadRateBPS: 920000, HasKeylog: true,
		},
		{
			ID: "flow-102", FlowID: 102, State: "active", Datapath: "mitm", Verdict: "mitm",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-4860 * time.Millisecond), UpdatedAt: now.Add(-1 * time.Second), DurationMS: 4860,
			SourceIP: "192.168.1.10", SourcePort: 54328, DestIP: "104.18.26.120", DestPort: 443,
			Domain: "dash.cloudflare.com", SNI: "dash.cloudflare.com", MAC: "02:00:00:00:00:10", Hostname: "macbook-pro",
			ProcessName: "chromium", Outbound: "proxy_us", NodeName: "San Jose Core",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/15", Expression: "domain(suffix: cloudflare.com) -> proxy_us"},
			DestGeo: &api.GeoLocation{CountryCode: "US", CountryName: "United States", City: "San Jose", ASN: 13335, ASOrg: "Cloudflare, Inc."},
			UploadBytes: 18400, DownloadBytes: 284160, UploadRateBPS: 7200, DownloadRateBPS: 112000, MITM: true, L7Protocol: "ws", L7Count: 1, HasKeylog: true,
		},
		{
			ID: "flow-111", FlowID: 111, State: "active", Datapath: "userspace", Verdict: "proxy",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-20400 * time.Millisecond), UpdatedAt: now.Add(-2 * time.Second), DurationMS: 20400,
			SourceIP: "192.168.1.24", SourcePort: 44120, DestIP: "151.101.114.132", DestPort: 443,
			Domain: "deb.debian.org", SNI: "deb.debian.org", Hostname: "workstation-linux", ProcessName: "apt",
			Outbound: "proxy_eu", NodeName: "Frankfurt Core",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/21", Expression: "domain(suffix: debian.org) -> proxy_eu"},
			DestGeo: &api.GeoLocation{CountryCode: "DE", CountryName: "Germany", City: "Frankfurt", ASN: 54113, ASOrg: "Fastly, Inc."},
			UploadBytes: 52000, DownloadBytes: 9640000, UploadRateBPS: 14000, DownloadRateBPS: 1850000,
		},
		{
			ID: "flow-106", FlowID: 106, State: "closed", Datapath: "kernel", Verdict: "block",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-6000 * time.Millisecond), UpdatedAt: now.Add(-5999 * time.Millisecond), DurationMS: 1,
			SourceIP: "192.168.1.45", SourcePort: 61299, DestIP: "198.51.100.88", DestPort: 443,
			Domain: "ads.tracker.example", Hostname: "pixel-9", Outbound: "block",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/02", Expression: "domain(geosite:category-ads-all) -> block"},
			DestGeo: &api.GeoLocation{CountryCode: "GB", CountryName: "United Kingdom"},
			UploadBytes: 512, DownloadBytes: 0,
		},
		{
			ID: "flow-107", FlowID: 107, State: "active", Datapath: "kernel", Verdict: "direct",
			Protocol: "tcp", IPVersion: 4, StartedAt: now.Add(-11000 * time.Millisecond), UpdatedAt: now.Add(-3 * time.Second), DurationMS: 11000,
			SourceIP: "192.168.1.45", SourcePort: 61204, DestIP: "104.16.86.20", DestPort: 443,
			Domain: "cdn.jsdelivr.net", Hostname: "pixel-9", Outbound: "direct",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/05", Expression: "dip(geoip:sg) -> direct"},
			DestGeo: &api.GeoLocation{CountryCode: "SG", CountryName: "Singapore"},
			UploadBytes: 12400, DownloadBytes: 984000, UploadRateBPS: 3200, DownloadRateBPS: 94900,
		},
		{
			ID: "flow-108", FlowID: 108, State: "active", Datapath: "kernel", Verdict: "direct",
			Protocol: "tcp", IPVersion: 6, StartedAt: now.Add(-4000 * time.Millisecond), UpdatedAt: now.Add(-2 * time.Second), DurationMS: 4000,
			SourceIP: "fd00::10", SourcePort: 54499, DestIP: "fd00::2", DestPort: 443,
			Domain: "nas.internal.lan", Hostname: "macbook-pro", Outbound: "direct",
			Rule: &api.FlowRuleAttribution{Generation: 7, Policy: "main", RuleID: "routing/01", Expression: "dip(geoip:private) -> direct"},
			UploadBytes: 4200, DownloadBytes: 52800, UploadRateBPS: 1100, DownloadRateBPS: 13200,
		},
	}

	l7Exchanges := []api.L7Exchange{
		{
			ID: "l7-201", FlowID: 109, StartedAt: now.Add(-120 * time.Millisecond), DurationMS: 38.4,
			Scheme: "https", Protocol: "HTTP/3.0", Kind: "http", ALPN: "h3", SNI: "youtubei.googleapis.com",
			Method: "POST", URL: "https://youtubei.googleapis.com/youtubei/v1/player?prettyPrint=false",
			Host: "youtubei.googleapis.com", Path: "/youtubei/v1/player?prettyPrint=false",
			Status: 200, Outcome: "ok", ContentType: "application/json; charset=utf-8",
			RequestBytes: 1240, ResponseBytes: 48200, HasRequestBody: true, HasResponseBody: true, PluginMutated: true,
			Upstream: &api.L7Upstream{Outbound: "proxy_jp", Dialer: "Tokyo Edge 01", Target: "142.250.196.170:443", Reused: true},
			Client:   &api.L7ClientInfo{SourceIP: "192.168.1.32", SourcePort: 61204, Hostname: "apple-tv"},
		},
		{
			ID: "l7-202", FlowID: 101, StartedAt: now.Add(-450 * time.Millisecond), DurationMS: 48.6,
			Scheme: "https", Protocol: "HTTP/2.0", Kind: "http", ALPN: "h2", SNI: "api.github.com",
			Method: "POST", URL: "https://api.github.com/repos/LostAttractor/kaguya/releases?per_page=10",
			Host: "api.github.com", Path: "/repos/LostAttractor/kaguya/releases?per_page=10",
			Status: 200, Outcome: "ok", ContentType: "application/json",
			RequestBytes: 428, ResponseBytes: 3890, HasRequestBody: true, HasResponseBody: true, PluginMutated: true,
			Upstream: &api.L7Upstream{Outbound: "proxy_jp", Dialer: "Tokyo Edge 01", Target: "140.82.121.6:443", Reused: true},
			Client:   &api.L7ClientInfo{SourceIP: "192.168.1.10", SourcePort: 54312, Hostname: "macbook-pro", ProcessName: "gh"},
		},
		{
			ID: "l7-203", FlowID: 110, StartedAt: now.Add(-900 * time.Millisecond), DurationMS: 29.1,
			Scheme: "https", Protocol: "HTTP/2.0", Kind: "http", ALPN: "h2", SNI: "api.bilibili.com",
			Method: "GET", URL: "https://api.bilibili.com/x/player/wbi/playurl?bvid=BV1kaguya",
			Host: "api.bilibili.com", Path: "/x/player/wbi/playurl?bvid=BV1kaguya",
			Status: 200, Outcome: "ok", ContentType: "application/json",
			RequestBytes: 312, ResponseBytes: 12480, HasResponseBody: true, PluginMutated: true,
			Upstream: &api.L7Upstream{Outbound: "direct", Direct: true, Target: "119.29.29.98:443"},
			Client:   &api.L7ClientInfo{SourceIP: "192.168.1.45", SourcePort: 51908, Hostname: "pixel-9"},
		},
		{
			ID: "l7-204", FlowID: 102, StartedAt: now.Add(-1500 * time.Millisecond), DurationMS: 1200,
			Scheme: "wss", Protocol: "HTTP/1.1", Kind: "websocket", SNI: "dash.cloudflare.com",
			Method: "GET", URL: "wss://dash.cloudflare.com/ws/telemetry",
			Host: "dash.cloudflare.com", Path: "/ws/telemetry",
			Status: 101, Outcome: "upgraded", RequestBytes: 312, ResponseBytes: 2450,
			Upstream: &api.L7Upstream{Outbound: "proxy_us", Dialer: "San Jose Core", Target: "104.18.26.120:443"},
			Client:   &api.L7ClientInfo{SourceIP: "192.168.1.10", SourcePort: 54328, Hostname: "macbook-pro", ProcessName: "chromium"},
		},
	}

	l7Detail201 := &api.L7ExchangeDetail{
		Schema:   1,
		Exchange: l7Exchanges[0],
		Timings:  api.L7Timings{TLSMS: 4.1, PluginReqMS: 0.35, DialMS: 18.2, TTFBMS: 14.9, PluginRespMS: 0.82, TransferMS: 1.1},
		RequestHeaders: []api.L7Header{
			{Name: "Host", Value: "youtubei.googleapis.com"},
			{Name: "Authorization", Value: "[REDACTED]", Redacted: true, Length: 64},
			{Name: "Content-Type", Value: "application/json"},
			{Name: "X-YouTube-Client-Name", Value: "7"},
		},
		ResponseHeaders: []api.L7Header{
			{Name: "Content-Type", Value: "application/json; charset=utf-8"},
			{Name: "Alt-Svc", Value: `h3=":443"; ma=2592000`},
			{Name: "X-Kaguya-Plugin", Value: "youtube-adblock/stripped-2-placements"},
		},
		PluginSteps: []api.L7PluginStep{
			{
				InstanceID: "youtube-adblock#0", Type: "kaguya-mitm-youtube", MatchedScope: "youtubei.googleapis.com",
				DurationMS: 0.82, Action: "rewrite", BodyAction: "transformed",
				HeaderChanges: []api.L7HeaderDiff{{Side: "response", Action: "add", Name: "X-Kaguya-Plugin"}},
			},
		},
	}

	l7Body201 := &api.L7BodyResponse{
		Schema: 1,
		ID:     "l7-201",
		Request: &api.L7BodyPayload{
			ContentType: "application/json", Encoding: "utf8", RawBytes: 124, CapturedBytes: 124,
			Data: `{"videoId":"dQw4w9WgXcQ","context":{"client":{"clientName":"TVHTML5","hl":"en"}}}`,
		},
		Response: &api.L7BodyPayload{
			ContentType: "application/json", Encoding: "utf8", RawBytes: 218, CapturedBytes: 218,
			Data: `{"playabilityStatus":{"status":"OK"},"adPlacements":[],"playerAds":[],"streamingData":{"expiresInSeconds":"21540"}}`,
		},
	}

	dnsQueries := []api.DNSQueryRecord{
		{
			ID: "dns-1", Timestamp: now.Add(-150 * time.Millisecond), DurationMS: 11.4, Protocol: "doh",
			QName: "youtubei.googleapis.com", QType: "A", RCode: "NOERROR",
			AnswerIPs: []string{"142.250.196.170", "142.250.196.202"}, Upstream: "cloudflare-doh", Outbound: "proxy_jp",
			ClientIP: "192.168.1.32", Hostname: "apple-tv", RuleSummary: "domain(geosite:youtube) -> cloudflare-doh",
		},
		{
			ID: "dns-2", Timestamp: now.Add(-520 * time.Millisecond), DurationMS: 0.4, Protocol: "plugin",
			QName: "api.github.com", QType: "A", RCode: "NOERROR", CacheHit: true,
			AnswerIPs: []string{"140.82.121.6"}, Upstream: "cloudflare-doh", Outbound: "proxy_jp",
			ClientIP: "192.168.1.10", Hostname: "macbook-pro", RuleSummary: "dns-cache hit (TTL 54s)",
		},
		{
			ID: "dns-3", Timestamp: now.Add(-980 * time.Millisecond), DurationMS: 6.2, Protocol: "doq",
			QName: "api.bilibili.com", QType: "A", RCode: "NOERROR",
			AnswerIPs: []string{"119.29.29.98"}, Upstream: "alidns-doq", Outbound: "direct",
			ClientIP: "192.168.1.45", Hostname: "pixel-9", RuleSummary: "domain(geosite:bilibili) -> alidns-doq",
		},
		{
			ID: "dns-4", Timestamp: now.Add(-1400 * time.Millisecond), DurationMS: 0.1, Protocol: "plugin",
			QName: "ads.tracker.example", QType: "A", RCode: "NXDOMAIN",
			Upstream: "reject", ClientIP: "192.168.1.45", Hostname: "pixel-9", RuleSummary: "domain(geosite:category-ads-all) -> reject",
		},
		{
			ID: "dns-5", Timestamp: now.Add(-2100 * time.Millisecond), DurationMS: 14.8, Protocol: "doh",
			QName: "registry.npmjs.org", QType: "AAAA", RCode: "NOERROR",
			AnswerIPs: []string{"2606:4700::6810:1922"}, Upstream: "cloudflare-doh", Outbound: "proxy_jp",
			ClientIP: "192.168.1.24", Hostname: "workstation-linux", RuleSummary: "fallback -> cloudflare-doh",
		},
		{
			ID: "dns-6", Timestamp: now.Add(-2800 * time.Millisecond), DurationMS: 9.7, Protocol: "doq",
			QName: "deb.debian.org", QType: "A", RCode: "NOERROR",
			AnswerIPs: []string{"151.101.114.132"}, Upstream: "quad9-doh3", Outbound: "proxy_eu",
			ClientIP: "192.168.1.24", Hostname: "workstation-linux", RuleSummary: "fallback -> quad9-doh3",
		},
	}

	downs := []uint64{1_200_000, 1_850_000, 2_900_000, 4_100_000, 3_600_000, 5_400_000, 4_900_000, 6_800_000, 6_200_000, 7_900_000, 7_100_000, 8_600_000, 7_400_000, 6_900_000, 9_200_000, 8_100_000, 7_500_000, 8_400_000, 6_950_000, 7_280_000}
	ups := []uint64{140_000, 210_000, 310_000, 420_000, 380_000, 510_000, 460_000, 620_000, 580_000, 710_000, 640_000, 790_000, 690_000, 650_000, 840_000, 760_000, 710_000, 780_000, 660_000, 690_000}
	series := make([]api.ObserveSeriesPoint, 0, len(downs))
	for i := range downs {
		series = append(series, api.ObserveSeriesPoint{
			Timestamp: now.Add(-time.Duration(len(downs)-i) * 5 * time.Second),
			UploadBPS: ups[i], DownloadBPS: downs[i],
			ProxyUploadBPS: ups[i] * 3 / 4, ProxyDownloadBPS: downs[i] * 3 / 4,
			DirectUploadBPS: ups[i] / 4, DirectDownloadBPS: downs[i] / 4,
		})
	}

	statsResp := &api.ObserveStatsResponse{
		Schema: 1, Generation: 7, Window: "15m", StepSeconds: 30, ObservedAt: now,
		Summary: api.ObserveStatsSummary{
			ActiveConnections: 64, TotalFlows: 1842, ProxyFlows: 1120, DirectFlows: 584, BlockedFlows: 138, MITMFlows: 312,
			UploadBytes: 599_600_000, DownloadBytes: 9_930_000_000,
			UploadRateBPS: 690_000, DownloadRateBPS: 7_280_000, ActiveDevices: 4, Countries: 10,
		},
		Series: series,
		Geo: []api.ObserveGeoStat{
			{CountryCode: "JP", CountryName: "Japan", Flows: 512, UploadBytes: 184_000_000, DownloadBytes: 4_820_000_000},
			{CountryCode: "US", CountryName: "United States", Flows: 620, UploadBytes: 210_000_000, DownloadBytes: 2_640_000_000},
			{CountryCode: "DE", CountryName: "Germany", Flows: 196, UploadBytes: 72_000_000, DownloadBytes: 1_210_000_000},
			{CountryCode: "CN", CountryName: "China", Flows: 312, UploadBytes: 88_000_000, DownloadBytes: 890_000_000},
			{CountryCode: "SG", CountryName: "Singapore", Flows: 202, UploadBytes: 45_600_000, DownloadBytes: 370_000_000},
		},
		TopDomains: []api.ObserveTopEntry{
			{Key: "youtubei.googleapis.com", Label: "youtubei.googleapis.com", Flows: 184, UploadBytes: 24_000_000, DownloadBytes: 4_820_000_000},
			{Key: "registry.npmjs.org", Label: "registry.npmjs.org", Flows: 312, UploadBytes: 18_400_000, DownloadBytes: 1_940_000_000},
			{Key: "deb.debian.org", Label: "deb.debian.org", Flows: 96, UploadBytes: 8_200_000, DownloadBytes: 1_210_000_000},
			{Key: "api.bilibili.com", Label: "api.bilibili.com", Flows: 248, UploadBytes: 14_100_000, DownloadBytes: 890_000_000},
			{Key: "api.github.com", Label: "api.github.com", Flows: 410, UploadBytes: 32_500_000, DownloadBytes: 640_000_000},
		},
		TopDevices: []api.ObserveTopEntry{
			{Key: "02:00:00:00:00:32", Label: "apple-tv", Sublabel: "192.168.1.32", Flows: 310, UploadBytes: 84_000_000, DownloadBytes: 4_920_000_000},
			{Key: "02:00:00:00:00:24", Label: "workstation-linux", Sublabel: "192.168.1.24", Flows: 642, UploadBytes: 210_000_000, DownloadBytes: 2_840_000_000},
			{Key: "02:00:00:00:00:10", Label: "macbook-pro", Sublabel: "192.168.1.10", Flows: 520, UploadBytes: 194_000_000, DownloadBytes: 1_410_000_000},
			{Key: "02:00:00:00:00:45", Label: "pixel-9", Sublabel: "192.168.1.45", Flows: 370, UploadBytes: 111_600_000, DownloadBytes: 760_000_000},
		},
		TopOutbounds: []api.ObserveTopEntry{
			{Key: "proxy_jp", Label: "proxy_jp (Tokyo Edge 01)", Flows: 790, UploadBytes: 248_000_000, DownloadBytes: 5_840_000_000},
			{Key: "direct", Label: "direct (eBPF kernel)", Flows: 584, UploadBytes: 210_000_000, DownloadBytes: 2_310_000_000},
			{Key: "proxy_eu", Label: "proxy_eu (Frankfurt Core)", Flows: 192, UploadBytes: 72_000_000, DownloadBytes: 1_120_000_000},
			{Key: "proxy_us", Label: "proxy_us (San Jose Core)", Flows: 138, UploadBytes: 69_600_000, DownloadBytes: 660_000_000},
		},
	}

	for i := range flows {
		flows[i].Interface = "br-lan"
		flows[i].IngressInterface = "br-lan"
	}
	for i := range dnsQueries {
		dnsQueries[i].ClientMAC = "02:00:00:00:00:32"
	}

	app := tui.NewApp(tui.Config{Endpoint: "https://router.lan:9443", Color: true, Window: "15m"})
	app.SetStreamState(tui.StreamLive)
	app.ApplyInspectStatus(&api.InspectStatus{Active: true, Config: api.InspectConfig{Enabled: true, Hosts: []string{"api.github.com", "youtubei.googleapis.com", "api.bilibili.com"}}})
	app.ApplyKeylogStatus(&api.KeylogStatus{Enabled: true, Legs: []string{"mitm_downstream", "proxy_outbound"}})
	app.ApplyFlowQuery(&api.FlowQueryResponse{Generation: 7, Flows: flows, Total: len(flows)})
	app.ApplyL7Query(&api.L7QueryResponse{Exchanges: l7Exchanges, Total: len(l7Exchanges)})
	app.ApplyDNSQuery(&api.DNSQueryResponse{Queries: dnsQueries, Total: len(dnsQueries)})
	app.ApplyStats(statsResp)

	screen := tui.NewScreen(126, 34, true)
	var frames []Frame
	capture := func(hold int) {
		screen.Invalidate()
		app.Render(screen)
		var buf bytes.Buffer
		_ = screen.Flush(&buf)
		frames = append(frames, Frame{ANSI: buf.String(), Hold: hold})
	}

	// Scene 1: Live Flows list -> navigate & open inspector -> live flow streams in
	capture(20)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyDown})
	capture(6)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyEnter})
	app.ApplyFlowDetail("flow-109", &api.FlowDetailResponse{
		Flow:       flows[1],
		DNSQueries: []api.DNSQueryRecord{dnsQueries[0]},
		DomainEvidence: []api.DomainEvidenceRecord{
			{Domain: "youtubei.googleapis.com", IP: "142.250.196.170", LastSeen: now, TTLSeconds: 248, Sources: []string{"dns", "sni"}},
		},
		Keylog:      &api.FlowKeylogSummary{Available: true, HandshakeCount: 2, Legs: []string{"mitm_downstream", "proxy_outbound"}},
		L7Exchanges: []api.L7Exchange{l7Exchanges[0]},
	}, nil)
	capture(32)

	app.ApplyStreamEvent(api.ObserveStreamEvent{
		Type: "flow_open",
		Flow: &api.FlowRecord{
			ID: "flow-115", FlowID: 115, State: "active", Datapath: "userspace", Verdict: "proxy",
			Protocol: "udp", IPVersion: 4, StartedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second), DurationMS: 240,
			SourceIP: "192.168.1.10", SourcePort: 55912, DestIP: "162.159.135.232", DestPort: 443,
			Domain: "gateway.discord.gg", Hostname: "macbook-pro", Outbound: "proxy_sg", NodeName: "Singapore 02",
			DestGeo: &api.GeoLocation{CountryCode: "SG"}, UploadBytes: 18400, DownloadBytes: 94200,
			UploadRateBPS: 12000, DownloadRateBPS: 84000, Interface: "br-lan", IngressInterface: "br-lan",
		},
	})
	capture(22)

	// Scene 2: Quick filter typing (`/verdict:mitm` + Enter)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyEsc})
	capture(5)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: '/'})
	capture(3)
	for _, r := range "verdict:mitm" {
		app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: r})
		capture(1)
	}
	app.HandleKey(tui.KeyEvent{Key: tui.KeyEnter})
	var mitmFlows []api.FlowRecord
	for _, f := range flows {
		if f.MITM {
			mitmFlows = append(mitmFlows, f)
		}
	}
	app.ApplyFlowQuery(&api.FlowQueryResponse{Generation: 7, Flows: mitmFlows, Total: len(mitmFlows)})
	capture(26)

	// Scene 3: [2] L7 HTTP tab & decrypted H3 MITM exchange inspector
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: '2'})
	capture(12)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyEnter})
	app.ApplyL7Detail("l7-201", l7Detail201, nil)
	app.ApplyL7Body("l7-201", l7Body201, nil)
	capture(34)
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: ']'})
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: ']'})
	capture(34)

	// Scene 4: [3] DNS tab
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: '3'})
	capture(34)

	// Scene 5: [4] Stats dashboard
	app.HandleKey(tui.KeyEvent{Key: tui.KeyRune, Rune: '4'})
	capture(42)

	return frames, nil
}
