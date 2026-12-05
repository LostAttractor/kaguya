// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package main

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/cli"
	"github.com/LostAttractor/kaguya/client/status"
)

func captureCLI() ([]Frame, error) {
	now := time.Date(2026, 12, 5, 7, 0, 18, 0, time.UTC)

	explainResp := api.ExplainResponse{
		Schema:     1,
		Generation: 7,
		ObservedAt: now,
		Context: []api.DiagnosticField{
			{Name: "mac", Value: "02:00:00:00:00:32", Source: "request"},
			{Name: "client", Value: "media-devices", Source: "membership"},
			{Name: "policy", Value: "main", Source: "default"},
		},
		Current: api.ExplainResult{
			Decision: api.ExplainDecision{
				Complete: true,
				Verdict:  "userspace",
				Outbound: "proxy_jp",
				RuleID:   "routing/08",
				Policy:   "main",
				Targets:  []string{"142.250.196.170:443"},
			},
			Steps: []api.ExplainStep{
				{ID: "routing/01", Stage: "kernel", Expression: "dip(geoip:private) -> direct", Status: "skipped", Match: "no_match", Reason: "predicate_false"},
				{ID: "routing/04", Stage: "kernel", Expression: "domain(geosite:cn) -> direct", Status: "skipped", Match: "no_match", Reason: "predicate_false"},
				{ID: "routing/08", Stage: "userspace", Expression: "domain(geosite:youtube) -> proxy_jp", Status: "selected", Match: "match", Reason: "terminal_decision"},
				{ID: "mitm/02", Stage: "mitm", Expression: "client(media-devices) && domain(youtubei.googleapis.com) -> youtube-adblock", Status: "selected", Match: "match", Reason: "mitm_enabled"},
			},
			Domains: []api.DomainEvidence{
				{Domain: "youtubei.googleapis.com", IP: "142.250.196.170", Resident: true, Source: "domain_registry"},
			},
			Outbounds: []api.ExplainOutbound{
				{
					Name: "proxy_jp", Policy: "min_moving_avg", Network: "tcp4", Available: true, ObservedAt: now.Add(-12 * time.Second),
					Nodes: []api.ExplainNode{
						{ID: "node-tokyo", Name: "Tokyo Edge 01 (Hysteria2)", Selected: true, Usable: true, Reason: "selected · 24.3ms"},
						{ID: "node-osaka", Name: "Osaka Failover 02 (VLESS)", Selected: false, Usable: true, Reason: "standby · 33.8ms"},
					},
				},
			},
			Notes: []string{"Authentic DomainRegistry IPv4 record (no Fake-IP).", "HTTP/3 QUIC MITM chain: youtube-adblock."},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = jsonv1.NewEncoder(w).Encode(explainResp)
	}))
	defer srv.Close()

	var explainOut bytes.Buffer
	explainCmd := cli.NewExplainCommand()
	explainCmd.SetOut(&explainOut)
	explainCmd.SetErr(&explainOut)
	explainCmd.SetArgs([]string{
		"route", "https://youtubei.googleapis.com/youtubei/v1/player",
		"--mac", "02:00:00:00:00:32", "--resolve",
		"--api", srv.URL, "--color", "always",
	})
	if err := explainCmd.Execute(); err != nil {
		return nil, fmt.Errorf("explain execute: %w", err)
	}

	_ = status.SetColorMode("always")
	support4 := api.NetworkValues[api.NetworkSupportState]{
		api.NetworkSupportConfirmed, api.NetworkSupportConfirmed,
		api.NetworkSupportConfirmed, api.NetworkSupportConfirmed,
	}
	allUp := make([]api.GroupHistoryState, api.GroupStateBucketCount)
	for i := range allUp {
		allUp[i] = api.GroupHistoryAvailable
	}
	failoverHist := slices.Clone(allUp)
	failoverHist[3] = api.GroupHistoryUnavailable

	upHist := []uint64{180_000, 240_000, 310_000, 420_000, 510_000, 470_000, 620_000, 690_000}
	dnHist := []uint64{2_100_000, 3_400_000, 4_800_000, 6_200_000, 7_400_000, 6_900_000, 8_600_000, 9_200_000}

	snap := &api.StatusSnapshot{
		Schema:    19,
		Version:   "kaguya-2026.12",
		StartedAt: now.Add(-14 * 24 * time.Hour),
		Uptime:    14 * 24 * time.Hour,
		BufferMemory: api.BufferMemoryStatus{
			Limit: 268435456, Used: 18874368, Peak: 44040192, Denied: 0,
		},
		Stats: api.PathStats{
			ActiveConnections: 64, TotalConnections: 7814,
			UploadBytes: 599_600_000, DownloadBytes: 9_930_000_000,
			History: api.TrafficHistory{UploadBytesPerSecond: upHist, DownloadBytesPerSecond: dnHist},
		},
		Groups: []api.GroupStatus{
			{
				Name: "proxy_jp", Policy: "min_moving_avg", ChecksConnectivity: true,
				Connectivity: api.GroupStateAvailable, Health: api.GroupHealthHealthy,
				SelectedNodeIDs: api.NetworkValues[string]{"tokyo", "tokyo", "tokyo", "tokyo"},
				Nodes: []api.NodeStatus{
					{ID: "tokyo", Name: "Tokyo Edge 01", Support: support4, ChecksConnectivity: true, Health: api.NodeHealthHealthy},
					{ID: "osaka", Name: "Osaka Failover 02", Support: support4, ChecksConnectivity: true, Health: api.NodeHealthHealthy},
				},
				Availability: api.GroupAvailability{
					Seen:      true,
					Recent24h: api.AvailabilityWindow{UpRatio: 0.9994},
					Recent:    api.GroupStateWindow{States: allUp},
					Switches:  api.SelectionSwitches{Recent24h: 2, Reselects24h: 2},
				},
				Stats: api.PathStats{ActiveConnections: 24, TotalConnections: 3120, UploadBytes: 248_000_000, DownloadBytes: 5_840_000_000, History: api.TrafficHistory{UploadBytesPerSecond: upHist, DownloadBytesPerSecond: dnHist}},
			},
			{
				Name: "ha_exit", Policy: "failover", ChecksConnectivity: true,
				Connectivity: api.GroupStateAvailable, Health: api.GroupHealthHealthy,
				SelectedNodeIDs: api.NetworkValues[string]{"sjc", "sjc", "sjc", "sjc"},
				Nodes: []api.NodeStatus{
					{ID: "sjc", Name: "San Jose Core", Support: support4, ChecksConnectivity: true, Health: api.NodeHealthHealthy},
					{ID: "sea", Name: "Seattle Backup", Support: support4, ChecksConnectivity: true, Health: api.NodeHealthUnhealthy},
				},
				Availability: api.GroupAvailability{
					Seen:      true,
					Recent24h: api.AvailabilityWindow{UpRatio: 0.9942},
					Recent:    api.GroupStateWindow{States: failoverHist},
					Switches:  api.SelectionSwitches{Recent24h: 3, Failovers24h: 2, Reselects24h: 1},
				},
				Stats: api.PathStats{ActiveConnections: 9, TotalConnections: 840, UploadBytes: 69_600_000, DownloadBytes: 1_240_000_000},
			},
			{
				Name: "proxy_eu", Policy: "min_moving_avg", ChecksConnectivity: true,
				Connectivity: api.GroupStateAvailable, Health: api.GroupHealthHealthy,
				SelectedNodeIDs: api.NetworkValues[string]{"fra", "fra", "fra", "fra"},
				Nodes: []api.NodeStatus{
					{ID: "fra", Name: "Frankfurt Core", Support: support4, ChecksConnectivity: true, Health: api.NodeHealthHealthy},
				},
				Availability: api.GroupAvailability{
					Seen:      true,
					Recent24h: api.AvailabilityWindow{UpRatio: 1.0},
					Recent:    api.GroupStateWindow{States: allUp},
				},
				Stats: api.PathStats{ActiveConnections: 6, TotalConnections: 490, UploadBytes: 72_000_000, DownloadBytes: 1_120_000_000},
			},
			{
				Name: "direct", TargetKind: "builtin", Health: api.GroupHealthHealthy,
				Stats: api.PathStats{ActiveConnections: 25, TotalConnections: 3364, UploadBytes: 210_000_000, DownloadBytes: 1_730_000_000},
			},
		},
	}

	var statusOut bytes.Buffer
	status.PrintRecent(&statusOut, snap)

	prompt := "\x1b[1;32mrouter\x1b[0m \x1b[1;34m~\x1b[0m \x1b[36m$\x1b[0m "
	cursor := "\x1b[7m \x1b[0m"

	var frames []Frame
	addTypedCmd := func(cmd string, output string, holdAfter int) {
		step := max(1, len(cmd)/20)
		for i := 0; i < len(cmd); i += step {
			end := min(len(cmd), i+step)
			frames = append(frames, Frame{
				ANSI: prompt + "\x1b[97m" + cmd[:end] + "\x1b[0m" + cursor,
				Hold: 1,
			})
		}
		frames = append(frames, Frame{
			ANSI: prompt + "\x1b[97m" + cmd + "\x1b[0m",
			Hold: 4,
		})
		frames = append(frames, Frame{
			ANSI: prompt + "\x1b[97m" + cmd + "\x1b[0m\n" + strings.TrimRight(output, "\n") + "\n\n" + prompt + cursor,
			Hold: holdAfter,
		})
	}

	addTypedCmd("kaguya explain route https://youtubei.googleapis.com --mac 02:00:00:00:00:32 --resolve", explainOut.String(), 80)
	addTypedCmd("kaguya status --recent", statusOut.String(), 80)

	return frames, nil
}
