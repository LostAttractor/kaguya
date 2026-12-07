// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

func TestViewScopedStreamRequests(t *testing.T) {
	t.Parallel()
	cases := []struct {
		view        ViewMode
		wantChans   []string
		wantIdle    bool
		wantL7Det   bool
		wantObserve bool
	}{
		{ViewControl, nil, true, false, false},
		{ViewFlows, []string{"flows", "keylog_status"}, false, false, true},
		{ViewL7, []string{"l7"}, false, true, true},
		{ViewDNS, []string{"dns"}, false, false, true},
		{ViewStats, []string{"stats"}, false, false, true},
		{ViewTopology, []string{"topology"}, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.view.Name(), func(t *testing.T) {
			app := NewApp(Config{InitialView: tc.view})
			if got := tc.view.RequiresObserve(); got != tc.wantObserve {
				t.Fatalf("RequiresObserve() = %v, want %v", got, tc.wantObserve)
			}
			if tc.wantIdle && app.streamState != StreamIdle {
				t.Fatalf("InitialView=%v streamState=%v, want StreamIdle", tc.view, app.streamState)
			}
			req := app.StreamRequest()
			if !slices.Equal(req.Channels, tc.wantChans) {
				t.Fatalf("StreamRequest().Channels = %v, want %v", req.Channels, tc.wantChans)
			}
			if req.IncludeL7Detail != tc.wantL7Det {
				t.Fatalf("IncludeL7Detail = %v, want %v", req.IncludeL7Detail, tc.wantL7Det)
			}
			if req.ThrottleMS < 1000 {
				t.Fatalf("ThrottleMS = %d, want >= 1000", req.ThrottleMS)
			}
		})
	}
}

func TestControlViewHeaderRendersWithoutObserveStats(t *testing.T) {
	t.Parallel()
	app := NewApp(Config{InitialView: ViewControl, Endpoint: "unix:///var/run/kaguya.sock"})
	app.ApplyStatus(&api.StatusSnapshot{
		Version: "dev",
		Uptime:  2*time.Hour + 5*time.Minute,
		Stats: api.PathStats{
			ActiveConnections: 42,
			UploadBytes:       1024 * 1024,
			DownloadBytes:     8 * 1024 * 1024,
		},
	})
	screen := NewScreen(120, 24, false)
	app.Render(screen)
	row0 := renderScreenRow(screen, 0)
	if !strings.Contains(row0, "CONTROL") {
		t.Fatalf("expected CONTROL status pill on row 0, got %q", row0)
	}
	if !strings.Contains(row0, "conns:42") {
		t.Fatalf("expected daemon connection count in header without observe stats, got %q", row0)
	}
}

func renderScreenRow(s *Screen, y int) string {
	var b strings.Builder
	for x := range s.Width() {
		ch := s.back[y*s.width+x].Rune
		if ch == 0 {
			ch = ' '
		}
		b.WriteRune(ch)
	}
	return b.String()
}
