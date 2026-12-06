// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

var topologyTabColumns = []struct {
	key   string
	label string
}{
	{"all", "All Nodes"},
	{"source", "Sources"},
	{"policy", "Policy"},
	{"mitm", "MITM"},
	{"outbound", "Outbound"},
	{"destination", "Destinations"},
	{"interfaces", "Interfaces"},
}

var controlTabNames = []string{
	"Overview & Capture",
	"Selectors",
	"Clients & Plugins",
	"Explain",
}

// selectorRow flattens all selector groups + candidate nodes for cursor navigation.
type selectorRow struct {
	group      string
	nodeID     string
	nodeName   string
	active     bool
	overridden bool
	health     api.NodeHealth
	latencyMS  *float64
	isDefault  bool
}

func (a *App) topologyFilteredNodes() []api.TopologyNode {
	if a.topology == nil {
		return nil
	}
	col := topologyTabColumns[a.topoTab%len(topologyTabColumns)].key
	if col == "interfaces" {
		return nil
	}
	var out []api.TopologyNode
	for _, n := range a.topology.Nodes {
		if col == "all" || strings.EqualFold(n.Column, col) {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) selectorRows() []selectorRow {
	if a.selectors == nil {
		return nil
	}
	var rows []selectorRow
	for _, sel := range a.selectors.Selectors {
		for _, n := range sel.Nodes {
			rows = append(rows, selectorRow{
				group:      sel.Name,
				nodeID:     n.ID,
				nodeName:   cmp.Or(n.Name, n.ID),
				active:     n.ID == sel.NodeID,
				overridden: sel.Overridden && n.ID == sel.NodeID,
				health:     n.Health,
				latencyMS:  n.LatencyMS,
				isDefault:  n.ID == sel.DefaultNodeID,
			})
		}
	}
	return rows
}

func (a *App) renderTopologyView(s *Screen, x, y, w, h int) {
	if a.topology == nil {
		s.PutTruncated(x+2, y+2, w-4, "Waiting for live topology snapshot...", DefaultStyle().WithFG(ColorGray))
		return
	}
	topo := a.topology
	row := y

	// Summary KPI line
	hdr := fmt.Sprintf("Topology (%s) · %d nodes · %d edges · %d interfaces  ([ / ] column · Enter filter flows)",
		cmp.Or(topo.Window, a.window), len(topo.Nodes), len(topo.Edges), len(topo.Interfaces))
	s.PutTruncated(x+1, row, w-2, hdr, DefaultStyle().WithFG(ColorHiWhite).WithBold())
	row++

	// Sub-tab bar
	activeTab := a.topoTab % len(topologyTabColumns)
	topoLabels := make([]string, len(topologyTabColumns))
	for i, tc := range topologyTabColumns {
		topoLabels[i] = tc.label
	}
	renderSubTabBar(s, x, row, w, topoLabels, activeTab, "")
	row++

	if row >= y+h-1 {
		return
	}
	colKey := topologyTabColumns[activeTab].key
	if colKey == "interfaces" {
		a.renderTopologyInterfaces(s, x, row, w, y+h-row)
		return
	}

	nodes := a.topologyFilteredNodes()
	a.lastListRows = max(1, y+h-row-1)
	if len(nodes) == 0 {
		s.PutTruncated(x+2, row+1, w-4, "No topology nodes in this column yet.", DefaultStyle().WithFG(ColorGray))
		return
	}
	a.topoSel = min(max(a.topoSel, 0), len(nodes)-1)
	if a.topoSel < a.topoScroll {
		a.topoScroll = a.topoSel
	} else if a.topoSel >= a.topoScroll+a.lastListRows {
		a.topoScroll = a.topoSel - a.lastListRows + 1
	}

	// Table header
	hdrStyle := DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	s.FillRect(x, row, w, 1, ' ', hdrStyle)
	colCol, colKind, colAct, colFl, colBytes := 11, 10, 6, 7, 17
	colLabel := max(14, w-colCol-colKind-colAct-colFl-colBytes-8)
	cx := x + 1
	s.PutString(cx, row, colCol, "COLUMN", hdrStyle)
	cx += colCol + 1
	s.PutString(cx, row, colKind, "KIND", hdrStyle)
	cx += colKind + 1
	s.PutString(cx, row, colLabel, "NODE / INTERFACE", hdrStyle)
	cx += colLabel + 1
	s.PutRight(cx, row, colAct, "ACT", hdrStyle)
	cx += colAct + 1
	s.PutRight(cx, row, colFl, "FLOWS", hdrStyle)
	cx += colFl + 1
	s.PutRight(cx, row, colBytes, "TRAFFIC", hdrStyle)
	row++

	for i := range a.lastListRows {
		idx := a.topoScroll + i
		if idx >= len(nodes) {
			break
		}
		n := nodes[idx]
		ry := row + i
		base := DefaultStyle()
		if idx == a.topoSel {
			base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			s.FillRect(x, ry, w, 1, ' ', base)
		}

		label := cmp.Or(n.Label, n.ID)
		if n.Interface != "" && !strings.Contains(label, n.Interface) {
			label += " [" + n.Interface + "]"
		}
		if n.Health != "" && n.Health != "unknown" {
			label += " (" + n.Health + ")"
		}
		colStyle := base.WithFG(ColorCyan)
		switch n.Column {
		case "source":
			colStyle = base.WithFG(ColorGreen)
		case "policy":
			colStyle = base.WithFG(ColorYellow)
		case "mitm":
			colStyle = base.WithFG(ColorMagenta)
		case "outbound":
			colStyle = base.WithFG(ColorHiCyan)
		}

		cx = x + 1
		s.PutTruncated(cx, ry, colCol, strings.ToUpper(n.Column), colStyle)
		cx += colCol + 1
		s.PutTruncated(cx, ry, colKind, cmp.Or(n.Kind, "-"), base.WithFG(ColorGray))
		cx += colKind + 1
		s.PutTruncated(cx, ry, colLabel, label, base.WithFG(ColorHiWhite))
		cx += colLabel + 1
		actStyle := base.WithFG(ColorGray)
		if n.ActiveFlows > 0 {
			actStyle = base.WithFG(ColorGreen).WithBold()
		}
		s.PutRight(cx, ry, colAct, strconv.FormatInt(n.ActiveFlows, 10), actStyle)
		cx += colAct + 1
		s.PutRight(cx, ry, colFl, strconv.FormatUint(n.TotalFlows, 10), base)
		cx += colFl + 1
		traffic := fmt.Sprintf("↑%s ↓%s", fmtBytesCompact(n.UploadBytes), fmtBytesCompact(n.DownloadBytes))
		s.PutRight(cx, ry, colBytes, traffic, base.WithFG(ColorGray))
	}
}

func (a *App) renderTopologyInterfaces(s *Screen, x, y, w, h int) {
	ifaces := a.topology.Interfaces
	if len(ifaces) == 0 {
		s.PutTruncated(x+2, y+1, w-4, "No interface telemetry reported.", DefaultStyle().WithFG(ColorGray))
		return
	}
	a.lastListRows = max(1, h-1)
	a.topoSel = min(max(a.topoSel, 0), len(ifaces)-1)
	if a.topoSel < a.topoScroll {
		a.topoScroll = a.topoSel
	} else if a.topoSel >= a.topoScroll+a.lastListRows {
		a.topoScroll = a.topoSel - a.lastListRows + 1
	}

	hdrStyle := DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	s.FillRect(x, y, w, 1, ' ', hdrStyle)
	cx := x + 1
	s.PutString(cx, y, 16, "INTERFACE", hdrStyle)
	cx += 17
	s.PutString(cx, y, 10, "KIND", hdrStyle)
	cx += 11
	s.PutString(cx, y, 10, "ROLE", hdrStyle)
	cx += 11
	s.PutString(cx, y, 12, "MASTER", hdrStyle)
	cx += 13
	s.PutString(cx, y, 6, "STATE", hdrStyle)
	cx += 7
	s.PutRight(cx, y, 7, "ACTIVE", hdrStyle)
	cx += 8
	s.PutRight(cx, y, 8, "FLOWS", hdrStyle)
	cx += 9
	s.PutTruncated(cx, y, max(8, x+w-cx), "TRAFFIC", hdrStyle)

	for i := range a.lastListRows {
		idx := a.topoScroll + i
		if idx >= len(ifaces) {
			break
		}
		ifc := ifaces[idx]
		ry := y + 1 + i
		base := DefaultStyle()
		if idx == a.topoSel {
			base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			s.FillRect(x, ry, w, 1, ' ', base)
		}
		state := "down"
		stStyle := base.WithFG(ColorHiRed)
		if ifc.Up {
			state = "up"
			stStyle = base.WithFG(ColorGreen).WithBold()
		}
		cx = x + 1
		s.PutTruncated(cx, ry, 16, ifc.Name, base.WithFG(ColorHiWhite))
		cx += 17
		s.PutTruncated(cx, ry, 10, cmp.Or(ifc.Kind, "-"), base.WithFG(ColorCyan))
		cx += 11
		s.PutTruncated(cx, ry, 10, cmp.Or(ifc.Role, "-"), base)
		cx += 11
		s.PutTruncated(cx, ry, 12, cmp.Or(ifc.MasterName, "-"), base.WithFG(ColorGray))
		cx += 13
		s.PutString(cx, ry, 6, state, stStyle)
		cx += 7
		s.PutRight(cx, ry, 7, strconv.FormatInt(ifc.ActiveFlows, 10), base)
		cx += 8
		s.PutRight(cx, ry, 8, strconv.FormatUint(ifc.TotalFlows, 10), base)
		cx += 9
		traffic := fmt.Sprintf("↑%s ↓%s", fmtBytesCompact(ifc.UploadBytes), fmtBytesCompact(ifc.DownloadBytes))
		s.PutTruncated(cx, ry, max(8, x+w-cx), traffic, base.WithFG(ColorGray))
	}
}

func (a *App) topologyQuickFilterForSelected() (string, bool) {
	if a.topology == nil {
		return "", false
	}
	colKey := topologyTabColumns[a.topoTab%len(topologyTabColumns)].key
	if colKey == "interfaces" {
		if a.topoSel >= 0 && a.topoSel < len(a.topology.Interfaces) {
			name := a.topology.Interfaces[a.topoSel].Name
			if name != "" {
				return "in:" + name, true
			}
		}
		return "", false
	}
	nodes := a.topologyFilteredNodes()
	if a.topoSel < 0 || a.topoSel >= len(nodes) {
		return "", false
	}
	n := nodes[a.topoSel]
	switch n.Column {
	case "source":
		if mac, ok := strings.CutPrefix(n.ID, "src:mac:"); ok && mac != "" {
			return "mac:" + mac, true
		}
		if ip, ok := strings.CutPrefix(n.ID, "src:ip:"); ok && ip != "" {
			return "src:" + ip, true
		}
		if proc, ok := strings.CutPrefix(n.ID, "src:proc:"); ok && proc != "" {
			return "proc:" + proc, true
		}
		if n.Interface != "" {
			return "in:" + n.Interface, true
		}
	case "outbound":
		if n.Label != "" {
			return "out:" + n.Label, true
		}
	case "destination":
		if n.Kind == "domain" && n.Label != "" {
			return "d:" + n.Label, true
		}
		if n.Kind == "country" && n.Geo != nil && n.Geo.CountryCode != "" {
			return "cc:" + n.Geo.CountryCode, true
		}
		if n.Label != "" {
			return n.Label, true
		}
	case "mitm":
		return "mitm", true
	}
	if n.Label != "" {
		return n.Label, true
	}
	return "", false
}

func (a *App) renderControlView(s *Screen, x, y, w, h int) {
	row := y

	// Sub-tab bar
	activeTab := a.ctrlTab % len(controlTabNames)
	renderSubTabBar(s, x, row, w, controlTabNames, activeTab, "([ / ] switch tab · r refresh)")
	row++
	s.DrawHLine(x, row, w, '─', DefaultStyle().WithFG(ColorGray))
	row++

	if row >= y+h {
		return
	}
	remH := y + h - row

	switch activeTab {
	case 0:
		a.renderControlOverview(s, x+1, row, w-2, remH)
	case 1:
		a.renderControlSelectors(s, x, row, w, remH)
	case 2:
		a.renderControlClientsPlugins(s, x+1, row, w-2, remH)
	default:
		a.renderControlExplain(s, x+1, row, w-2, remH)
	}
}

func (a *App) renderControlOverview(s *Screen, x, y, w, h int) {
	row := y
	put := func(text string, st Style) {
		if row < y+h {
			s.PutTruncated(x, row, w, text, st)
			row++
		}
	}

	put("── Daemon Status ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if a.status == nil {
		put("  Loading daemon status... (press r to refresh)", DefaultStyle().WithFG(ColorGray))
	} else {
		st := a.status
		uptime := st.Uptime.Truncate(time.Second).String()
		reloadStr := "-"
		if !st.LastReloadAt.IsZero() {
			reloadStr = st.LastReloadAt.Format("2006-01-02 15:04:05")
		}
		put(fmt.Sprintf("  Version: %-16s  Uptime: %-12s  Last Reload: %s", cmp.Or(st.Version, "-"), uptime, reloadStr), DefaultStyle().WithFG(ColorHiWhite))
		put(fmt.Sprintf("  Groups: %-4d  Plugins: %-4d  Active Conns: %-6d  Total ↑%s ↓%s",
			len(st.Groups), len(st.Plugins), st.Stats.ActiveConnections,
			fmtBytes(st.Stats.UploadBytes), fmtBytes(st.Stats.DownloadBytes)), DefaultStyle())
	}
	row++

	put("── Observability & Runtime Controls ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	ringMode := "unknown"
	kernelMode := "unknown"
	geoDesc := "unavailable"
	if a.capabilities != nil {
		c := a.capabilities
		if c.FlowHistorySize == 0 {
			ringMode = "0 (Pure Streaming · zero router retention)"
		} else {
			ringMode = fmt.Sprintf("%d flows (Ring Buffer + Live Stream)", c.FlowHistorySize)
		}
		kernelMode = fmt.Sprintf("enabled=%v configured=%v supported=%v", c.KernelFlowEventsEnabled, c.KernelFlowEventsConfigured, c.KernelFlowEventsSupported)
		if c.GeoIP.Available {
			geoDesc = fmt.Sprintf("%s (%s, city=%v, asn=%v)", c.GeoIP.Source, cmp.Or(c.GeoIP.DatabaseType, "default"), c.GeoIP.HasCity, c.GeoIP.HasASN)
		}
	}
	l7Mode := "off"
	if a.inspectSt != nil {
		l7Mode = fmt.Sprintf("active=%v enabled=%v captured=%d budget=%s/%s",
			a.inspectSt.Active, a.inspectSt.Config.Enabled, a.inspectSt.CapturedCount,
			fmtBytes(uint64(max(0, a.inspectSt.BudgetUsed))), fmtBytes(uint64(max(0, a.inspectSt.BudgetLimit))))
	}
	klMode := "off"
	if a.keylogSt != nil {
		klMode = fmt.Sprintf("enabled=%v handshakes=%d lines=%d", a.keylogSt.Enabled, a.keylogSt.HandshakesTotal, a.keylogSt.LinesTotal)
	}
	put("  [B] Ring Buffer:     "+ringMode, DefaultStyle().WithFG(ColorYellow))
	put("  [T] Kernel Events:   "+kernelMode, DefaultStyle())
	put("  [I] MITM L7 Inspect: "+l7Mode, DefaultStyle())
	put("  [K] TLS Keylog:      "+klMode, DefaultStyle())
	put("      GeoIP Database:  "+geoDesc, DefaultStyle().WithFG(ColorGray))
	put("  [X] Clear Router Flow/DNS History   [O] Reload Config   [U] Refresh Resources   [E] Explain Route", DefaultStyle().WithFG(ColorGreen).WithBold())
	row++

	if a.status != nil && len(a.status.Tables) > 0 && row+2 < y+h {
		put("── Kernel & Userspace Tables ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
		for _, tb := range a.status.Tables {
			if row >= y+h {
				break
			}
			var pctStr, bar string
			st := DefaultStyle()
			if tb.Limit > 0 {
				ratio := float64(tb.Used) / float64(tb.Limit)
				pctStr = fmt.Sprintf("%5.1f%%", ratio*100)
				bar = renderMiniBar(ratio, 12)
				if ratio >= 0.85 {
					st = st.WithFG(ColorHiRed).WithBold()
				} else if ratio >= 0.65 {
					st = st.WithFG(ColorYellow)
				}
			} else {
				pctStr = "  inf "
				bar = strings.Repeat("·", 12)
			}
			line := fmt.Sprintf("  %-22s %-10s %8d / %-8d %s [%s]", tb.Name, tb.Scope, tb.Used, tb.Limit, pctStr, bar)
			if tb.Alert != nil {
				line += " ⚠ " + tb.Alert.Message
				st = DefaultStyle().WithFG(ColorHiRed).WithBold()
			}
			put(line, st)
		}
	}
}

func (a *App) renderControlSelectors(s *Screen, x, y, w, h int) {
	rows := a.selectorRows()
	if len(rows) == 0 {
		s.PutTruncated(x+2, y+1, w-4, "No outbound selectors reported (press r to refresh).", DefaultStyle().WithFG(ColorGray))
		return
	}
	s.PutTruncated(x+1, y, w-2, "Enter: select highlighted node · R: reset group override · j/k: navigate", DefaultStyle().WithFG(ColorYellow))
	y++
	h--
	if h < 2 {
		return
	}
	a.lastListRows = max(1, h-1)
	a.ctrlSel = min(max(a.ctrlSel, 0), len(rows)-1)
	if a.ctrlSel < a.ctrlScroll {
		a.ctrlScroll = a.ctrlSel
	} else if a.ctrlSel >= a.ctrlScroll+a.lastListRows {
		a.ctrlScroll = a.ctrlSel - a.lastListRows + 1
	}

	hdrStyle := DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	s.FillRect(x, y, w, 1, ' ', hdrStyle)
	cx := x + 1
	s.PutString(cx, y, 16, "GROUP", hdrStyle)
	cx += 17
	s.PutString(cx, y, 6, "STATE", hdrStyle)
	cx += 7
	s.PutString(cx, y, 12, "HEALTH", hdrStyle)
	cx += 13
	s.PutRight(cx, y, 9, "LATENCY", hdrStyle)
	cx += 10
	s.PutTruncated(cx, y, max(10, x+w-cx), "NODE", hdrStyle)

	for i := range a.lastListRows {
		idx := a.ctrlScroll + i
		if idx >= len(rows) {
			break
		}
		r := rows[idx]
		ry := y + 1 + i
		base := DefaultStyle()
		if idx == a.ctrlSel {
			base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			s.FillRect(x, ry, w, 1, ' ', base)
		}
		mark := "  "
		markStyle := base.WithFG(ColorGray)
		if r.overridden {
			mark = "★ OVR"
			markStyle = base.WithFG(ColorYellow).WithBold()
		} else if r.active {
			mark = "● ACT"
			markStyle = base.WithFG(ColorGreen).WithBold()
		}
		hStyle := base.WithFG(ColorGray)
		switch r.health {
		case api.NodeHealthHealthy:
			hStyle = base.WithFG(ColorGreen)
		case api.NodeHealthConfirming:
			hStyle = base.WithFG(ColorYellow)
		case api.NodeHealthUnhealthy:
			hStyle = base.WithFG(ColorHiRed).WithBold()
		}
		lat := "-"
		if r.latencyMS != nil {
			lat = fmt.Sprintf("%.0fms", *r.latencyMS)
		}
		cx = x + 1
		s.PutTruncated(cx, ry, 16, r.group, base.WithFG(ColorCyan))
		cx += 17
		s.PutString(cx, ry, 6, mark, markStyle)
		cx += 7
		s.PutTruncated(cx, ry, 12, string(r.health), hStyle)
		cx += 13
		s.PutRight(cx, ry, 9, lat, base.WithFG(ColorGray))
		cx += 10
		name := r.nodeName
		if r.isDefault {
			name += " (default)"
		}
		s.PutTruncated(cx, ry, max(10, x+w-cx), name, base.WithFG(ColorHiWhite))
	}
}

func (a *App) renderControlClientsPlugins(s *Screen, x, y, w, h int) {
	row := y
	put := func(text string, st Style) {
		if row < y+h {
			s.PutTruncated(x, row, w, text, st)
			row++
		}
	}

	put("── Client Groups ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if a.clientGroups == nil || len(a.clientGroups.Groups) == 0 {
		put("  No client groups configured.", DefaultStyle().WithFG(ColorGray))
	} else {
		for _, g := range a.clientGroups.Groups {
			members := strings.Join(g.Members, ", ")
			if members == "" {
				members = "(no members)"
			}
			put(fmt.Sprintf("  %-18s (%d)  %s  %s", g.Name, len(g.Members), g.Description, members), DefaultStyle())
		}
	}
	row++

	put("── Loaded Plugins ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if a.status == nil || len(a.status.Plugins) == 0 {
		put("  No plugin instances loaded.", DefaultStyle().WithFG(ColorGray))
	} else {
		bm := a.status.BufferMemory
		put(fmt.Sprintf("  MITM Body Buffer: used %s / %s (peak %s, denied %d)",
			fmtBytes(uint64(max(0, bm.Used))), fmtBytes(uint64(max(0, bm.Limit))), fmtBytes(uint64(max(0, bm.Peak))), bm.Denied), DefaultStyle().WithFG(ColorGray))
		for _, p := range a.status.Plugins {
			st := DefaultStyle()
			switch {
			case !p.Enabled:
				st = st.WithFG(ColorGray)
			case p.Health == "failed" || p.WorkerState == "failed":
				st = st.WithFG(ColorHiRed)
			case p.Health == "degraded":
				st = st.WithFG(ColorYellow)
			case p.State == "active" || p.State == "running":
				st = st.WithFG(ColorGreen)
			default:
				st = st.WithFG(ColorYellow)
			}
			var parts []string
			if p.Health != "" {
				h := "health=" + p.Health
				if p.HealthReason != "" {
					h += "(" + p.HealthReason + ")"
				}
				parts = append(parts, h)
			}
			if p.WorkerState != "" && p.WorkerState != "none" {
				w := "worker=" + p.WorkerState
				if p.WorkerError != "" {
					w += "(" + p.WorkerError + ")"
				}
				parts = append(parts, w)
			}
			if len(p.Capabilities) > 0 {
				parts = append(parts, "caps="+strings.Join(p.Capabilities, ","))
			}
			if p.HTTPActive || p.HTTPScopes > 0 {
				if p.HTTPActive {
					parts = append(parts, fmt.Sprintf("http=%d", p.HTTPScopes))
				} else if p.HTTPReason != "" && p.HTTPReason != "no_scopes" {
					parts = append(parts, fmt.Sprintf("http=%d(%s)", p.HTTPScopes, p.HTTPReason))
				} else {
					parts = append(parts, fmt.Sprintf("http=%d", p.HTTPScopes))
				}
			}
			if p.DNSScopes > 0 {
				parts = append(parts, fmt.Sprintf("dns=%d", p.DNSScopes))
			}
			if p.Routes > 0 {
				parts = append(parts, fmt.Sprintf("routes=%d", p.Routes))
			}
			if p.DestinationRules > 0 {
				parts = append(parts, fmt.Sprintf("dnat=%d", p.DestinationRules))
			}
			put(fmt.Sprintf("  %-18s type=%-10s state=%-10s %s", p.ID, p.Type, p.State, strings.Join(parts, " ")), st)
		}
	}
}

func (a *App) renderControlExplain(s *Screen, x, y, w, h int) {
	row := y
	put := func(text string, st Style) {
		if row < y+h {
			s.PutTruncated(x, row, w, text, st)
			row++
		}
	}

	put("── Interactive Routing Explain (press 'E' to test a destination) ──", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	put("  Examples: github.com:443  |  udp 8.8.8.8:53  |  https://example.com/api  |  1.1.1.1:443", DefaultStyle().WithFG(ColorGray))
	row++
	if a.freeExplain == nil {
		put("  No explain query run yet. Press 'E' to simulate a flow against live routing rules.", DefaultStyle().WithFG(ColorGray))
		return
	}
	exp := a.freeExplain
	dec := exp.Current.Decision
	put("  Query:    "+a.freeExplainQuery, DefaultStyle().WithFG(ColorHiWhite).WithBold())
	put(fmt.Sprintf("  Decision: %s → %s  (policy=%s · complete=%v · gen=%d)", dec.Verdict, cmp.Or(dec.Outbound, "-"), cmp.Or(dec.Policy, "-"), dec.Complete, exp.Generation), DefaultStyle().WithFG(ColorGreen).WithBold())
	if len(exp.Current.Notes) > 0 {
		put("  Notes:    "+strings.Join(exp.Current.Notes, " · "), DefaultStyle().WithFG(ColorCyan))
	}
	if len(exp.Current.Steps) > 0 {
		row++
		put(fmt.Sprintf("── Evaluation Trace (%d steps) ──", len(exp.Current.Steps)), DefaultStyle().WithFG(ColorHiCyan).WithBold())
		for _, step := range exp.Current.Steps {
			st := DefaultStyle().WithFG(ColorGray)
			if step.Match == "match" {
				st = DefaultStyle().WithFG(ColorHiWhite).WithBold()
			}
			expr := step.Expression
			if expr == "" && len(step.Sources) > 0 {
				expr = step.Sources[0].Expression
			}
			put(fmt.Sprintf("  [%-6s] %-12s %s → %s", step.Match, cmp.Or(step.Policy, step.Section, "-"), expr, cmp.Or(step.Outbound, step.Action, step.Reason, "-")), st)
		}
	}
}

// parseFreeExplainQuery parses a concise interactive query like
// "github.com:443", "udp 8.8.8.8:53", or "https://api.github.com/repos"
// into an api.ExplainRequest.
func parseFreeExplainQuery(raw string) (api.ExplainRequest, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return api.ExplainRequest{}, fmt.Errorf("enter a target like github.com:443 or udp 8.8.8.8:53")
	}
	proto := "tcp"
	target := fields[0]
	if len(fields) >= 2 && (strings.EqualFold(fields[0], "tcp") || strings.EqualFold(fields[0], "udp")) {
		proto = strings.ToLower(fields[0])
		target = fields[1]
	}

	req := api.ExplainRequest{
		Kind:    "flow",
		Detail:  "predicates",
		Resolve: true,
		Flow: api.DiagnosticFlow{
			Protocol: proto,
		},
	}

	lowerTarget := strings.ToLower(target)
	if strings.HasPrefix(lowerTarget, "http://") || strings.HasPrefix(lowerTarget, "https://") {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" {
			return api.ExplainRequest{}, fmt.Errorf("invalid URL %q", target)
		}
		port := 80
		if strings.EqualFold(u.Scheme, "https") {
			port = 443
		}
		if p := u.Port(); p != "" {
			if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 && parsed <= 65535 {
				port = parsed
			}
		}
		host := u.Hostname()
		if addr, err := netip.ParseAddr(host); err == nil {
			req.Flow.Destination.IP = addr.String()
		} else {
			req.Flow.Destination.Domain = host
			if strings.EqualFold(u.Scheme, "https") {
				req.Flow.SNI = new(host)
			}
		}
		req.Flow.Destination.Port = port
		req.Flow.HTTP = &api.DiagnosticHTTP{URL: u.String(), Method: "GET", Host: u.Host}
		return req, nil
	}

	host := strings.Trim(target, "[]")
	port := 443
	if addr, err := netip.ParseAddr(host); err == nil {
		req.Flow.Destination.IP = addr.String()
		req.Flow.Destination.Port = port
		return req, nil
	}
	if h, pStr, err := net.SplitHostPort(target); err == nil {
		p, pErr := strconv.Atoi(pStr)
		if pErr != nil || p <= 0 || p > 65535 {
			return api.ExplainRequest{}, fmt.Errorf("invalid port %q", pStr)
		}
		host = h
		port = p
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		req.Flow.Destination.IP = addr.String()
	} else {
		req.Flow.Destination.Domain = host
		if port == 443 && proto == "tcp" {
			req.Flow.SNI = new(host)
		}
	}
	req.Flow.Destination.Port = port
	return req, nil
}
