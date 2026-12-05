// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/LostAttractor/kaguya/api"
)

var statsTabNames = []string{"Charts & Overview", "Domains & Devices", "Outbounds & Rules", "Geo & Processes", "DNS & Probes"}

func renderSubTabBar(s *Screen, x, row, w int, labels []string, active int, hint string) {
	cx := x + 1
	for i, name := range labels {
		st := DefaultStyle().WithFG(ColorGray)
		if i == active {
			st = DefaultStyle().WithBG(ColorCyan).WithFG(ColorBlack).WithBold()
		}
		label := " " + name + " "
		if cx+DisplayWidth(label)+1 > x+w {
			break
		}
		cx += s.PutString(cx, row, x+w-cx, label, st)
		cx++
	}
	if hint != "" && cx+14 < x+w {
		s.PutTruncated(cx+1, row, max(0, x+w-cx-2), hint, DefaultStyle().WithFG(ColorGray))
	}
}

func (a *App) renderStatsView(s *Screen, x, y, w, h int) {
	st := a.effectiveStats()
	if st == nil {
		s.PutTruncated(x+2, y+2, w-4, "Waiting for traffic statistics...", DefaultStyle().WithFG(ColorGray))
		return
	}
	sm := st.Summary
	row := y

	// KPI strip
	kpi := fmt.Sprintf("Window: %s · Active: %d · Flows: %d (direct %d · proxy %d · block %d · mitm %d · err %d) · Devices: %d · Countries: %d",
		st.Window, sm.ActiveConnections, sm.TotalFlows, sm.DirectFlows, sm.ProxyFlows, sm.BlockedFlows, sm.MITMFlows, sm.ErrorFlows, sm.ActiveDevices, sm.Countries)
	s.PutTruncated(x+1, row, w-2, kpi, DefaultStyle().WithFG(ColorHiWhite).WithBold())
	row++

	rate := fmt.Sprintf("Rate: ↑%s/s  ↓%s/s  ·  Observed: ↑%s  ↓%s",
		fmtBytes(sm.UploadRateBPS), fmtBytes(sm.DownloadRateBPS), fmtBytes(sm.UploadBytes), fmtBytes(sm.DownloadBytes))
	if sm.AvgDialMS > 0 || sm.AvgDNSMS > 0 {
		rate += fmt.Sprintf("  ·  Avg dns %.1fms · dial %.1fms", sm.AvgDNSMS, sm.AvgDialMS)
	}
	if st.DNS != nil && st.DNS.Queries > 0 {
		rate += fmt.Sprintf("  ·  DNS %d (%d err, %.0f%% cache, p95 %.1fms)",
			st.DNS.Queries, st.DNS.Errors, float64(st.DNS.CacheHits)*100/float64(st.DNS.Queries), st.DNS.P95MS)
	}
	s.PutTruncated(x+1, row, w-2, rate, DefaultStyle().WithFG(ColorHiCyan))
	row++
	if sm.InboundFlows > 0 || sm.InboundActiveFlows > 0 || (st.InboundProbes != nil && (st.InboundProbes.TCPSYNNoLocalListener > 0 || st.InboundProbes.UDPNoLocalListener > 0 || st.InboundProbes.BudgetDropped > 0)) {
		inLine := fmt.Sprintf("Inbound: %d flows (%d active) · ↑%s/s ↓%s/s",
			sm.InboundFlows, sm.InboundActiveFlows, fmtBytes(sm.InboundUploadRateBPS), fmtBytes(sm.InboundDownloadRateBPS))
		if p := st.InboundProbes; p != nil && (p.TCPSYNNoLocalListener > 0 || p.UDPNoLocalListener > 0 || p.BudgetDropped > 0) {
			inLine += fmt.Sprintf("  ·  No local socket: syn=%d udp=%d", p.TCPSYNNoLocalListener, p.UDPNoLocalListener)
			if p.BudgetDropped > 0 {
				inLine += fmt.Sprintf(" budget drop=%d", p.BudgetDropped)
			}
		}
		s.PutTruncated(x+1, row, w-2, inLine, DefaultStyle().WithFG(ColorMagenta))
		row++
	}

	// Sub-tab bar (works on both narrow and wide terminals so all breakdowns are reachable).
	activeTab := a.statsTab % len(statsTabNames)
	renderSubTabBar(s, x, row, w, statsTabNames, activeTab, "([ / ] tab · d chart)")
	row++

	if row >= y+h-1 {
		return
	}
	remH := y + h - row

	switch activeTab {
	case 0: // Charts & Overview
		if len(st.Series) > 0 && remH >= 4 {
			chartH := min(max(4, remH/2), 8)
			a.renderStatsBrailleChart(s, x+1, row, w-2, chartH, st.Series)
			row += chartH + 1
		}
		if row < y+h {
			renderStackedBar(s, x+1, row, w-2, "Verdict Mix:", []barSegment{
				{label: "direct", value: sm.DirectFlows, style: DefaultStyle().WithFG(ColorGreen)},
				{label: "proxy", value: sm.ProxyFlows, style: DefaultStyle().WithFG(ColorCyan)},
				{label: "mitm", value: sm.MITMFlows, style: DefaultStyle().WithFG(ColorYellow)},
				{label: "block", value: sm.BlockedFlows, style: DefaultStyle().WithFG(ColorHiRed)},
			})
			row++
		}
		if st.DNS != nil && st.DNS.Queries > 0 && row < y+h {
			okCount := st.DNS.Queries - min(st.DNS.Queries, st.DNS.Errors)
			renderStackedBar(s, x+1, row, w-2, "DNS Health: ", []barSegment{
				{label: "cache", value: st.DNS.CacheHits, style: DefaultStyle().WithFG(ColorHiCyan)},
				{label: "ok", value: okCount - min(okCount, st.DNS.CacheHits), style: DefaultStyle().WithFG(ColorGreen)},
				{label: "err", value: st.DNS.Errors, style: DefaultStyle().WithFG(ColorHiRed)},
			})
			row++
		}
		row++
		if row+2 < y+h {
			rem := y + h - row
			if w >= 96 {
				colW := (w - 4) / 2
				a.renderTopTable(s, x+1, row, colW, rem, "Top Domains", st.TopDomains)
				a.renderTopTable(s, x+2+colW, row, colW, rem, "Top Outbounds & Nodes", append(slices.Clone(st.TopOutbounds), st.TopNodes...))
			} else {
				a.renderTopTable(s, x+1, row, w-2, rem, "Top Domains", st.TopDomains)
			}
		}

	case 1: // Domains & Devices
		if w >= 96 {
			colW := (w - 4) / 2
			a.renderTopTable(s, x+1, row, colW, remH, "Top Domains", st.TopDomains)
			a.renderTopTable(s, x+2+colW, row, colW, remH, "Top Devices", st.TopDevices)
		} else {
			half := max(3, remH/2)
			a.renderTopTable(s, x+1, row, w-2, half, "Top Domains", st.TopDomains)
			if row+half+1 < y+h {
				a.renderTopTable(s, x+1, row+half+1, w-2, y+h-(row+half+1), "Top Devices", st.TopDevices)
			}
		}

	case 2: // Outbounds, Nodes & Rules
		if w >= 96 {
			colW := (w - 4) / 2
			half := max(3, remH/2)
			a.renderTopTable(s, x+1, row, colW, half, "Top Outbounds", st.TopOutbounds)
			a.renderTopTable(s, x+2+colW, row, colW, half, "Top Nodes", st.TopNodes)
			if row+half+1 < y+h {
				a.renderTopTable(s, x+1, row+half+1, w-2, y+h-(row+half+1), "Top Matched Rules", st.TopRules)
			}
		} else {
			third := max(3, remH/3)
			a.renderTopTable(s, x+1, row, w-2, third, "Top Outbounds", st.TopOutbounds)
			a.renderTopTable(s, x+1, row+third, w-2, third, "Top Nodes", st.TopNodes)
			if row+2*third < y+h {
				a.renderTopTable(s, x+1, row+2*third, w-2, y+h-(row+2*third), "Top Rules", st.TopRules)
			}
		}

	case 3: // Geo & Processes
		if w >= 96 {
			colW := (w - 4) / 2
			a.renderGeoTable(s, x+1, row, colW, remH, st.Geo)
			a.renderTopTable(s, x+2+colW, row, colW, remH, "Top Processes", st.TopProcesses)
		} else {
			half := max(3, remH/2)
			a.renderGeoTable(s, x+1, row, w-2, half, st.Geo)
			if row+half+1 < y+h {
				a.renderTopTable(s, x+1, row+half+1, w-2, y+h-(row+half+1), "Top Processes", st.TopProcesses)
			}
		}

	default: // DNS & Inbound Probes
		a.renderStatsDNSAndProbes(s, x+1, row, w-2, remH, st)
	}
}

func (a *App) renderStatsBrailleChart(s *Screen, x, y, w, h int, series []api.ObserveSeriesPoint) {
	n := len(series)
	aVals := make([]float64, n)
	bVals := make([]float64, n)
	switch a.chartMode % 3 {
	case 1:
		for i, p := range series {
			aVals[i] = float64(p.ProxyDownloadBPS + p.ProxyUploadBPS)
			bVals[i] = float64(p.DirectDownloadBPS + p.DirectUploadBPS)
		}
		renderBrailleChart(s, x, y, w, h, "Proxy vs Direct", aVals, bVals,
			"proxy", "direct",
			DefaultStyle().WithFG(ColorCyan), DefaultStyle().WithFG(ColorGreen),
			func(v float64) string { return fmtBytesCompact(uint64(max(0, v))) + "/s" })
	case 2:
		for i, p := range series {
			aVals[i] = float64(p.ActiveConnections)
			bVals[i] = float64(p.NewFlows + p.BlockedFlows + p.ErrorFlows)
		}
		renderBrailleChart(s, x, y, w, h, "Flows & Activity", aVals, bVals,
			"active", "new+err",
			DefaultStyle().WithFG(ColorHiCyan), DefaultStyle().WithFG(ColorYellow),
			func(v float64) string { return strconv.FormatInt(int64(v+0.5), 10) })
	default:
		for i, p := range series {
			aVals[i] = float64(p.DownloadBPS)
			bVals[i] = float64(p.UploadBPS)
		}
		renderBrailleChart(s, x, y, w, h, "Throughput", aVals, bVals,
			"↓down", "↑up",
			DefaultStyle().WithFG(ColorGreen), DefaultStyle().WithFG(ColorHiCyan),
			func(v float64) string { return fmtBytesCompact(uint64(max(0, v))) + "/s" })
	}
}

type countEntry struct {
	key   string
	value uint64
}

func sortedCountEntries(m map[string]uint64) []countEntry {
	items := make([]countEntry, 0, len(m))
	for k, v := range m {
		items = append(items, countEntry{key: k, value: v})
	}
	slices.SortFunc(items, func(a, b countEntry) int {
		if c := cmp.Compare(b.value, a.value); c != 0 {
			return c
		}
		return cmp.Compare(a.key, b.key)
	})
	return items
}

func (a *App) renderStatsDNSAndProbes(s *Screen, x, y, w, h int, st *api.ObserveStatsResponse) {
	row := y
	put := func(text string, style Style) {
		if row < y+h {
			s.PutTruncated(x, row, w, text, style)
			row++
		}
	}
	put("── DNS Telemetry ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if st.DNS == nil || st.DNS.Queries == 0 {
		put("  No DNS queries observed in this window.", DefaultStyle().WithFG(ColorGray))
	} else {
		d := st.DNS
		cachePct := float64(d.CacheHits) * 100 / float64(d.Queries)
		errPct := float64(d.Errors) * 100 / float64(d.Queries)
		put(fmt.Sprintf("  Queries: %d  ·  Cache Hits: %d (%.1f%%)  ·  Errors: %d (%.1f%%)  ·  Avg %.1fms · P95 %.1fms",
			d.Queries, d.CacheHits, cachePct, d.Errors, errPct, d.AvgMS, d.P95MS), DefaultStyle().WithFG(ColorHiWhite))
		row++
		if len(d.ByRCode) > 0 && row < y+h {
			put("── DNS RCodes ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
			for _, it := range sortedCountEntries(d.ByRCode) {
				if row >= y+h {
					break
				}
				bar := renderMiniBar(float64(it.value)/float64(d.Queries), 16)
				stC := DefaultStyle().WithFG(ColorGreen)
				if it.key == "SERVFAIL" {
					stC = DefaultStyle().WithFG(ColorHiRed)
				} else if it.key != "NOERROR" {
					stC = DefaultStyle().WithFG(ColorYellow)
				}
				put(fmt.Sprintf("  %-14s %6d  [%s]", it.key, it.value, bar), stC)
			}
			row++
		}
		if len(d.ByUpstream) > 0 && row < y+h {
			put("── DNS Upstreams ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
			for _, it := range sortedCountEntries(d.ByUpstream) {
				if row >= y+h {
					break
				}
				bar := renderMiniBar(float64(it.value)/float64(d.Queries), 16)
				put(fmt.Sprintf("  %-28s %6d  [%s]", it.key, it.value, bar), DefaultStyle().WithFG(ColorCyan))
			}
		}
	}
	row++
	if row+2 < y+h {
		put("── Inbound & WAN Probes ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
		sm := st.Summary
		put(fmt.Sprintf("  Inbound Flows: %d (%d active) · ↑%s ↓%s (↑%s/s ↓%s/s)",
			sm.InboundFlows, sm.InboundActiveFlows,
			fmtBytes(sm.InboundUploadBytes), fmtBytes(sm.InboundDownloadBytes),
			fmtBytes(sm.InboundUploadRateBPS), fmtBytes(sm.InboundDownloadRateBPS)), DefaultStyle())
		if p := st.InboundProbes; p != nil {
			put(fmt.Sprintf("  No local listener: TCP SYN=%d · UDP=%d · Budget Dropped=%d",
				p.TCPSYNNoLocalListener, p.UDPNoLocalListener, p.BudgetDropped), DefaultStyle().WithFG(ColorMagenta))
		}
	}
}

type rankedRow struct {
	label string
	flows uint64
	up    uint64
	down  uint64
}

func renderRankedTable(s *Screen, x, y, w, h int, title string, rows []rankedRow, barColor Color) {
	if h < 2 || w < 20 {
		return
	}
	s.PutTruncated(x, y, w, "── "+title+" ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if len(rows) == 0 {
		s.PutTruncated(x+1, y+1, w-2, "(none)", DefaultStyle().WithFG(ColorGray))
		return
	}
	var maxBytes uint64
	for _, r := range rows {
		maxBytes = max(maxBytes, r.up+r.down)
	}
	showBar := w >= 48 && maxBytes > 0
	const barW, statsW = 8, 21
	for i := range min(h-1, len(rows)) {
		r := rows[i]
		extra := 0
		if showBar {
			extra = barW + 1
		}
		nameW := max(8, w-statsW-extra)
		s.PutTruncated(x, y+1+i, nameW, r.label, DefaultStyle())
		if showBar {
			ratio := float64(r.up+r.down) / float64(maxBytes)
			s.PutString(x+nameW, y+1+i, barW, renderMiniBar(ratio, barW), DefaultStyle().WithFG(barColor))
		}
		stats := fmt.Sprintf("%4d ↑%-6s ↓%-6s", r.flows, fmtBytesCompact(r.up), fmtBytesCompact(r.down))
		s.PutRight(x+nameW+extra, y+1+i, w-nameW-extra, stats, DefaultStyle().WithFG(ColorGray))
	}
}

func (a *App) renderTopTable(s *Screen, x, y, w, h int, title string, entries []api.ObserveTopEntry) {
	rows := make([]rankedRow, len(entries))
	for i, e := range entries {
		rows[i] = rankedRow{label: e.Label, flows: e.Flows, up: e.UploadBytes, down: e.DownloadBytes}
	}
	renderRankedTable(s, x, y, w, h, title, rows, ColorCyan)
}

func (a *App) renderGeoTable(s *Screen, x, y, w, h int, geo []api.ObserveGeoStat) {
	rows := make([]rankedRow, len(geo))
	for i, g := range geo {
		rows[i] = rankedRow{
			label: fmt.Sprintf("%s (%s)", cmp.Or(g.CountryName, g.CountryCode), g.CountryCode),
			flows: g.Flows,
			up:    g.UploadBytes,
			down:  g.DownloadBytes,
		}
	}
	renderRankedTable(s, x, y, w, h, "Top Countries", rows, ColorGreen)
}
