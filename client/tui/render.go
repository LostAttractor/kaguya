// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

// Render draws the complete Moon TUI frame onto s.
func (a *App) Render(s *Screen) {
	w, h := s.Width(), s.Height()
	s.Clear(DefaultStyle())
	if w < 24 || h < 8 {
		s.PutTruncated(0, 0, w, "Terminal too small for Moon UI (min 24x8)", DefaultStyle().WithFG(ColorYellow))
		return
	}

	a.renderHeader(s, w)
	a.renderTabBar(s, w)

	bodyTop := 2
	bodyH := h - 3 // 2 header lines + 1 footer line
	if a.promptError != "" {
		bodyH--
		s.PutTruncated(0, h-2, w, a.promptError, DefaultStyle().WithFG(ColorYellow))
	} else if a.inputMode == InputExportPrompt && a.view == ViewL7 {
		bodyH--
		label := "Bodies off  ·  Tab to include captured bodies"
		if a.exportBodies {
			label = "Bodies on   ·  Tab to omit captured bodies"
		}
		s.PutTruncated(0, h-2, w, label, DefaultStyle().WithFG(ColorHiCyan))
	}
	if bodyH < 3 {
		bodyH = 3
	}

	switch a.view {
	case ViewStats:
		a.renderStatsView(s, 0, bodyTop, w, bodyH)
	case ViewTopology:
		a.renderTopologyView(s, 0, bodyTop, w, bodyH)
	case ViewControl:
		a.renderControlView(s, 0, bodyTop, w, bodyH)
	default:
		a.renderSplitWorkspace(s, 0, bodyTop, w, bodyH)
	}

	a.renderFooter(s, w, h-1)

	if a.inputMode == InputHelp {
		a.renderHelpOverlay(s, w, h)
	}
}

func (a *App) renderHeader(s *Screen, w int) {
	barBg := DefaultStyle().WithBG(235).WithFG(ColorHiWhite)
	s.FillRect(0, 0, w, 1, ' ', barBg)

	x := 0
	badge := DefaultStyle().WithBG(ColorCyan).WithFG(ColorBlack).WithBold()
	x += s.PutString(x, 0, 8, " MOON ", badge)
	x++

	ep := cmp.Or(a.cfg.Endpoint, "local")
	x += s.PutTruncated(x, 0, max(10, min(28, w/4)), ep, barBg.WithFG(ColorWhite))
	if a.generation > 0 {
		x += s.PutString(x, 0, 12, fmt.Sprintf(" gen:%d", a.generation), barBg.WithFG(ColorGray))
	}

	// Stream status pill
	x++
	var stLabel string
	var stStyle Style
	switch a.streamState {
	case StreamLive:
		stLabel = " ● LIVE "
		stStyle = DefaultStyle().WithBG(ColorGreen).WithFG(ColorBlack).WithBold()
	case StreamIdle:
		stLabel = " ● CONTROL "
		stStyle = DefaultStyle().WithBG(ColorBlue).WithFG(ColorHiWhite).WithBold()
	case StreamPaused:
		if a.pausedDropped > 0 {
			stLabel = fmt.Sprintf(" ⏸ PAUSED(+%d, !%d) ", len(a.pausedEvents), a.pausedDropped)
		} else {
			stLabel = fmt.Sprintf(" ⏸ PAUSED(+%d) ", len(a.pausedEvents))
		}
		stStyle = DefaultStyle().WithBG(ColorYellow).WithFG(ColorBlack).WithBold()
	case StreamFailed:
		stLabel = " × STREAM ERROR "
		stStyle = DefaultStyle().WithBG(ColorRed).WithFG(ColorHiWhite).WithBold()
	case StreamReconnecting:
		stLabel = " ↻ RECONNECT "
		stStyle = DefaultStyle().WithBG(ColorRed).WithFG(ColorHiWhite).WithBold()
	default:
		stLabel = " … CONNECTING "
		stStyle = DefaultStyle().WithBG(ColorGray).WithFG(ColorHiWhite)
	}
	x += s.PutString(x, 0, 32, stLabel, stStyle)

	// Capture & Ring Buffer indicators
	if a.capabilities != nil && x+14 < w {
		x++
		if a.capabilities.FlowHistorySize == 0 {
			x += s.PutString(x, 0, 10, " STREAM ", DefaultStyle().WithBG(ColorBlue).WithFG(ColorHiWhite).WithBold())
		} else {
			x += s.PutString(x, 0, 14, fmt.Sprintf(" RING:%d ", a.capabilities.FlowHistorySize), DefaultStyle().WithBG(238).WithFG(ColorHiCyan).WithBold())
		}
		if a.capabilities.KernelFlowEventsEnabled && x+10 < w {
			x++
			x += s.PutString(x, 0, 9, " KFLOW ", DefaultStyle().WithBG(ColorCyan).WithFG(ColorBlack).WithBold())
		}
	}
	if a.inspectSt != nil && a.inspectSt.Active && x+12 < w {
		x++
		x += s.PutString(x, 0, 14, " L7:ON ", DefaultStyle().WithBG(ColorMagenta).WithFG(ColorHiWhite).WithBold())
	}
	if a.keylogSt != nil && a.keylogSt.Enabled && x+12 < w {
		x++
		x += s.PutString(x, 0, 14, " KEYLOG:ON ", DefaultStyle().WithBG(ColorRed).WithFG(ColorHiWhite).WithBold())
	}
	if a.stats != nil && a.stats.InboundProbes != nil {
		p := a.stats.InboundProbes
		if totalProbes := p.TCPSYNNoLocalListener + p.UDPNoLocalListener + p.BudgetDropped; totalProbes > 0 && x+16 < w {
			x++
			x += s.PutString(x, 0, 18, fmt.Sprintf(" PROBES:%d ", totalProbes), DefaultStyle().WithBG(ColorYellow).WithFG(ColorBlack).WithBold())
		}
	}

	// Right-aligned live throughput & flow counts
	var rightParts []string
	if a.stats != nil && a.view.RequiresObserve() {
		sm := a.stats.Summary
		rightParts = append(rightParts, fmt.Sprintf("↑%s/s ↓%s/s", fmtBytes(sm.UploadRateBPS), fmtBytes(sm.DownloadRateBPS)))
		rightParts = append(rightParts, fmt.Sprintf("active:%d", sm.ActiveConnections))
	} else if a.status != nil {
		rightParts = append(rightParts, fmt.Sprintf("up:%s", a.status.Uptime.Truncate(time.Second)))
		rightParts = append(rightParts, fmt.Sprintf("conns:%d", a.status.Stats.ActiveConnections))
		rightParts = append(rightParts, fmt.Sprintf("↑%s ↓%s", fmtBytes(a.status.Stats.UploadBytes), fmtBytes(a.status.Stats.DownloadBytes)))
	}
	if a.view.RequiresObserve() || len(a.flows) > 0 {
		rightParts = append(rightParts, fmt.Sprintf("flows:%d", len(a.flows)))
	}
	rightStr := strings.Join(rightParts, " · ") + " "
	rw := DisplayWidth(rightStr)
	if x+rw+1 <= w {
		s.PutString(w-rw, 0, rw, rightStr, barBg.WithFG(ColorHiCyan))
	}
}

func (a *App) renderTabBar(s *Screen, w int) {
	bg := DefaultStyle().WithBG(236).WithFG(ColorWhite)
	s.FillRect(0, 1, w, 1, ' ', bg)

	x := 1
	a.tabHitRegions = a.tabHitRegions[:0]
	topoCount := 0
	if a.topology != nil {
		topoCount = len(a.topology.Nodes)
	}
	compact := w < 140
	tabs := []struct {
		key   string
		short string
		mode  ViewMode
		cnt   int
	}{
		{"1", "Flows", ViewFlows, len(a.flows)},
		{"2", "L7", ViewL7, len(a.l7.rows)},
		{"3", "DNS", ViewDNS, len(a.dns.rows)},
		{"4", "Stats", ViewStats, -1},
		{"5", "Topo", ViewTopology, topoCount},
		{"6", "Ctrl", ViewControl, -1},
	}
	for _, tab := range tabs {
		name := tab.mode.Name()
		if compact {
			name = tab.short
		}
		label := fmt.Sprintf(" %s:%s ", tab.key, name)
		if !compact {
			label = fmt.Sprintf(" [%s] %s ", tab.key, name)
		}
		if tab.cnt > 0 {
			if compact {
				label = fmt.Sprintf(" %s:%s(%d) ", tab.key, name, tab.cnt)
			} else {
				label = fmt.Sprintf(" [%s] %s(%d) ", tab.key, name, tab.cnt)
			}
		}
		st := bg.WithFG(ColorGray)
		if a.view == tab.mode {
			st = DefaultStyle().WithBG(ColorBlue).WithFG(ColorHiWhite).WithBold()
		}
		startX := x
		written := s.PutString(x, 1, w-x, label, st)
		x += written
		a.tabHitRegions = append(a.tabHitRegions, tabHitRegion{mode: tab.mode, x0: startX, x1: x})
		if !compact {
			x++
		}
	}

	// Active filter & sort badges on the right — scoped to the active view so
	// the filter bar always matches the current tab's REST query & SSE stream.
	var chips []string
	chips = append(chips, "win:"+a.window)
	switch a.view {
	case ViewFlows, ViewStats:
		if a.view == ViewFlows {
			dir := "↓"
			if a.order == "asc" {
				dir = "↑"
			}
			chips = append(chips, "sort:"+a.sortBy+dir)
		}
		if a.activeOnly {
			chips = append(chips, "ACTIVE")
		}
		if a.mitmOnly {
			chips = append(chips, "MITM")
		}
		if a.inboundOnly {
			chips = append(chips, "INBOUND")
		}
		if a.flowQuickFilter != "" {
			chips = append(chips, "/"+a.flowQuickFilter)
		}
		if a.exprFilter != "" {
			chips = append(chips, "-e:"+a.exprFilter)
		}
	case ViewL7:
		if a.l7QuickFilter != "" {
			chips = append(chips, "/"+a.l7QuickFilter)
		}
	case ViewDNS:
		if a.dnsQuickFilter != "" {
			chips = append(chips, "/"+a.dnsQuickFilter)
		}
	}
	chipStr := strings.Join(chips, " · ") + " "
	avail := w - x - 1
	if avail > 8 {
		cw := min(DisplayWidth(chipStr), avail)
		s.PutTruncated(w-cw, 1, cw, chipStr, bg.WithFG(ColorYellow))
	}
}

func (a *App) renderSplitWorkspace(s *Screen, x, y, w, h int) {
	switch a.split {
	case SplitNone:
		a.lastListRows = max(1, h-1)
		a.lastListWidth = w
		a.renderListPane(s, x, y, w, h)
	case SplitFull:
		a.lastListRows = max(1, h-1)
		a.lastListWidth = 0
		a.renderInspectorPane(s, x, y, w, h)
	case SplitBottom:
		listH := max(4, (h*55)/100)
		inspH := h - listH
		if inspH < 5 {
			inspH = min(5, h-3)
			listH = h - inspH
		}
		a.lastListRows = max(1, listH-1)
		a.lastListWidth = w
		a.renderListPane(s, x, y, w, listH)
		a.renderInspectorPane(s, x, y+listH, w, inspH)
	case SplitRight:
		if w < 70 {
			// Fallback gracefully to bottom split on narrow terminals.
			listH := max(4, (h*55)/100)
			a.lastListRows = max(1, listH-1)
			a.lastListWidth = w
			a.renderListPane(s, x, y, w, listH)
			a.renderInspectorPane(s, x, y+listH, w, h-listH)
			return
		}
		listW := (w * 56) / 100
		inspW := w - listW - 1
		a.lastListRows = max(1, h-1)
		a.lastListWidth = listW
		a.renderListPane(s, x, y, listW, h)
		s.DrawVLine(x+listW, y, h, '│', DefaultStyle().WithFG(ColorGray))
		a.renderInspectorPane(s, x+listW+1, y, inspW, h)
	}
}

func (a *App) renderListPane(s *Screen, x, y, w, h int) {
	switch a.view {
	case ViewFlows:
		a.renderFlowsList(s, x, y, w, h)
	case ViewL7:
		a.renderL7List(s, x, y, w, h)
	case ViewDNS:
		a.renderDNSList(s, x, y, w, h)
	}
}

func (a *App) renderFlowsList(s *Screen, x, y, w, h int) {
	hdrStyle := DefaultStyle().WithFG(ColorCyan).WithBold().WithUnderline()
	if a.focus == FocusList {
		hdrStyle = DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	}
	s.FillRect(x, y, w, 1, ' ', hdrStyle)

	// Responsive column layout
	wide := w >= 115
	medium := w >= 80
	colTime := 8
	colProto := 5
	colVerdict := 14
	colIface := 16
	colTraffic := 15
	colDur := 6
	colFlags := 4
	fixed := colTime + 1 + colProto + 1 + colVerdict + 1 + colTraffic + 1 + colDur + 1 + colFlags + 3
	if wide {
		fixed += colIface + 1
	}
	if !medium {
		colTraffic = 11
		colVerdict = 10
		fixed = colTime + 1 + colProto + 1 + colVerdict + 1 + colTraffic + 3
	}
	rem := max(16, w-fixed)
	colSrc := max(10, (rem*38)/100)
	colDst := max(12, rem-colSrc)
	if wide && colSrc > 26 {
		colDst += colSrc - 26
		colSrc = 26
	}

	right := x + w
	cx := x
	s.PutString(cx, y, min(colTime, right-cx), "TIME", hdrStyle)
	cx += colTime + 1
	s.PutString(cx, y, min(colVerdict, right-cx), "VERDICT", hdrStyle)
	cx += colVerdict + 1
	s.PutString(cx, y, min(colSrc, right-cx), "SOURCE", hdrStyle)
	cx += colSrc + 2
	s.PutString(cx, y, min(colDst, right-cx), "DESTINATION", hdrStyle)
	cx += colDst + 1
	if wide {
		s.PutString(cx, y, min(colIface, right-cx), "IFACE", hdrStyle)
		cx += colIface + 1
	}
	s.PutString(cx, y, min(colProto, right-cx), "PROTO", hdrStyle)
	cx += colProto + 1
	s.PutString(cx, y, min(colTraffic, right-cx), "TRAFFIC", hdrStyle)
	if medium {
		cx += colTraffic + 1
		s.PutString(cx, y, min(colDur, right-cx), "DUR", hdrStyle)
		cx += colDur + 1
		s.PutString(cx, y, min(colFlags, right-cx), "FLG", hdrStyle)
	}

	if len(a.flows) == 0 {
		msg := "No matching flows yet. Waiting for traffic..."
		if a.flowQuickFilter != "" || a.exprFilter != "" || a.activeOnly || a.mitmOnly || a.inboundOnly {
			msg = "No flows match the active filter. Press 'c' to clear."
		}
		s.PutTruncated(x+2, y+2, w-4, msg, DefaultStyle().WithFG(ColorGray))
		return
	}

	rows := h - 1
	a.clampSelection()
	for i := range rows {
		idx := a.flowScroll + i
		if idx >= len(a.flows) {
			break
		}
		f := a.flows[idx]
		rowY := y + 1 + i
		selected := idx == a.flowSel
		base := DefaultStyle()
		if selected {
			if a.focus == FocusList {
				base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			} else {
				base = DefaultStyle().WithBG(236).WithFG(ColorWhite)
			}
			s.FillRect(x, rowY, w, 1, ' ', base)
		} else if f.State == "closed" {
			base = DefaultStyle().WithFG(ColorGray)
		}

		ts := f.UpdatedAt
		if ts.IsZero() {
			ts = f.StartedAt
		}
		verdictText, vStyle := flowVerdictBadge(f, base)
		src := formatSource(f)
		dst := formatDest(f)
		proto := cmp.Or(f.L7Protocol, f.Protocol)
		traffic := fmt.Sprintf("↑%s ↓%s", fmtBytesCompact(f.UploadBytes), fmtBytesCompact(f.DownloadBytes))
		dur := fmtDurMS(f.DurationMS)
		flags := flowFlags(f)

		cx = x
		s.PutString(cx, rowY, min(colTime, right-cx), ts.Format("15:04:05"), base.WithDim())
		cx += colTime + 1
		s.PutTruncated(cx, rowY, min(colVerdict, right-cx), verdictText, vStyle)
		cx += colVerdict + 1
		s.PutTruncated(cx, rowY, min(colSrc, right-cx), src, base)
		cx += colSrc
		s.PutString(cx, rowY, min(2, right-cx), "→ ", base.WithFG(ColorGray))
		cx += 2
		s.PutTruncated(cx, rowY, min(colDst, right-cx), dst, base.WithFG(ColorHiWhite))
		cx += colDst + 1
		if wide {
			s.PutTruncated(cx, rowY, min(colIface, right-cx), cmp.Or(formatFlowIfacePath(f), "-"), base.WithFG(ColorGray))
			cx += colIface + 1
		}
		s.PutTruncated(cx, rowY, min(colProto, right-cx), proto, base.WithFG(ColorCyan))
		cx += colProto + 1
		s.PutTruncated(cx, rowY, min(colTraffic, right-cx), traffic, base)
		if medium {
			cx += colTraffic + 1
			s.PutRight(cx, rowY, min(colDur, right-cx), dur, base.WithDim())
			cx += colDur + 1
			s.PutString(cx, rowY, min(colFlags, right-cx), flags, base.WithFG(ColorYellow).WithBold())
		}
	}
}

func (a *App) renderL7List(s *Screen, x, y, w, h int) {
	hdrStyle := DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	s.FillRect(x, y, w, 1, ' ', hdrStyle)

	colTime, colMethod, colStatus, colProto, colSize, colDur := 8, 7, 6, 7, 9, 7
	fixed := colTime + 1 + colMethod + 1 + colStatus + 1 + colProto + 1 + colSize + 1 + colDur + 2
	colTarget := max(14, w-fixed)

	right := x + w
	cx := x
	s.PutString(cx, y, min(colTime, right-cx), "TIME", hdrStyle)
	cx += colTime + 1
	s.PutString(cx, y, min(colMethod, right-cx), "METHOD", hdrStyle)
	cx += colMethod + 1
	s.PutString(cx, y, min(colStatus, right-cx), "STATUS", hdrStyle)
	cx += colStatus + 1
	s.PutString(cx, y, min(colProto, right-cx), "PROTO", hdrStyle)
	cx += colProto + 1
	s.PutString(cx, y, min(colTarget, right-cx), "HOST + PATH", hdrStyle)
	cx += colTarget + 1
	s.PutString(cx, y, min(colSize, right-cx), "SIZE", hdrStyle)
	cx += colSize + 1
	s.PutString(cx, y, min(colDur, right-cx), "DUR", hdrStyle)

	if len(a.l7.rows) == 0 {
		msg := "No L7 HTTP/WS/gRPC exchanges captured yet. Press 'I' to enable MITM inspect."
		if a.l7QuickFilter != "" {
			msg = "No L7 exchanges match the active filter. Press 'c' to clear."
		}
		s.PutTruncated(x+2, y+2, w-4, msg, DefaultStyle().WithFG(ColorGray))
		return
	}

	rows := h - 1
	a.clampSelection()
	for i := range rows {
		idx := a.l7Scroll + i
		if idx >= len(a.l7.rows) {
			break
		}
		ex := a.l7.at(idx)
		rowY := y + 1 + i
		selected := idx == a.l7Sel
		base := DefaultStyle()
		if selected {
			base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			s.FillRect(x, rowY, w, 1, ' ', base)
		}

		statusStr := strconv.Itoa(ex.Status)
		if ex.Status == 0 {
			statusStr = cmp.Or(ex.Outcome, "-")
		}
		stStyle := base
		switch {
		case ex.Status >= 500 || ex.Outcome == "error":
			stStyle = base.WithFG(ColorHiRed).WithBold()
		case ex.Status >= 400:
			stStyle = base.WithFG(ColorYellow).WithBold()
		case ex.Status >= 300:
			stStyle = base.WithFG(ColorCyan)
		case ex.Status >= 200:
			stStyle = base.WithFG(ColorGreen)
		}
		target := ex.Host + ex.Path
		if len(ex.Plugins) > 0 {
			tag := strings.Join(ex.Plugins, ",")
			if ex.PluginMutated {
				tag += "*"
			}
			target = "[" + tag + "] " + target
		} else if ex.PluginMutated {
			target = "* " + target
		}

		cx = x
		s.PutString(cx, rowY, min(colTime, right-cx), ex.StartedAt.Format("15:04:05"), base.WithDim())
		cx += colTime + 1
		s.PutTruncated(cx, rowY, min(colMethod, right-cx), ex.Method, base.WithFG(ColorHiBlue).WithBold())
		cx += colMethod + 1
		s.PutTruncated(cx, rowY, min(colStatus, right-cx), statusStr, stStyle)
		cx += colStatus + 1
		s.PutTruncated(cx, rowY, min(colProto, right-cx), shortL7Proto(ex.Protocol, ex.Kind), base.WithFG(ColorMagenta))
		cx += colProto + 1
		s.PutTruncated(cx, rowY, min(colTarget, right-cx), target, base)
		cx += colTarget + 1
		s.PutRight(cx, rowY, min(colSize, right-cx), fmtBytesCompact(uint64(max(0, ex.ResponseBytes))), base)
		cx += colSize + 1
		s.PutRight(cx, rowY, min(colDur, right-cx), fmt.Sprintf("%.0fms", ex.DurationMS), base.WithDim())
	}
}

func (a *App) renderDNSList(s *Screen, x, y, w, h int) {
	hdrStyle := DefaultStyle().WithFG(ColorHiCyan).WithBold().WithUnderline()
	s.FillRect(x, y, w, 1, ' ', hdrStyle)

	colTime, colClient, colType, colRCode, colDur := 8, 16, 6, 9, 7
	fixed := colTime + 1 + colClient + 1 + colType + 1 + colRCode + 1 + colDur + 3
	rem := max(20, w-fixed)
	colQName := max(12, (rem*48)/100)
	colAns := max(8, rem-colQName)

	right := x + w
	cx := x
	s.PutString(cx, y, min(colTime, right-cx), "TIME", hdrStyle)
	cx += colTime + 1
	s.PutString(cx, y, min(colClient, right-cx), "CLIENT", hdrStyle)
	cx += colClient + 1
	s.PutString(cx, y, min(colQName, right-cx), "QNAME", hdrStyle)
	cx += colQName + 1
	s.PutString(cx, y, min(colType, right-cx), "TYPE", hdrStyle)
	cx += colType + 1
	s.PutString(cx, y, min(colRCode, right-cx), "RCODE", hdrStyle)
	cx += colRCode + 1
	s.PutString(cx, y, min(colAns, right-cx), "ANSWERS", hdrStyle)
	cx += colAns + 1
	s.PutString(cx, y, min(colDur, right-cx), "DUR", hdrStyle)

	if len(a.dns.rows) == 0 {
		msg := "No DNS queries observed yet."
		if a.dnsQuickFilter != "" {
			msg = "No DNS queries match the active filter. Press 'c' to clear."
		}
		s.PutTruncated(x+2, y+2, w-4, msg, DefaultStyle().WithFG(ColorGray))
		return
	}

	rows := h - 1
	a.clampSelection()
	for i := range rows {
		idx := a.dnsScroll + i
		if idx >= len(a.dns.rows) {
			break
		}
		q := a.dns.at(idx)
		rowY := y + 1 + i
		selected := idx == a.dnsSel
		base := DefaultStyle()
		if selected {
			base = DefaultStyle().WithBG(238).WithFG(ColorHiWhite).WithBold()
			s.FillRect(x, rowY, w, 1, ' ', base)
		}
		rcStyle := base.WithFG(ColorGreen)
		if q.RCode != "" && q.RCode != "NOERROR" {
			rcStyle = base.WithFG(ColorYellow).WithBold()
		}
		if q.Error != "" || q.RCode == "SERVFAIL" {
			rcStyle = base.WithFG(ColorHiRed).WithBold()
		}
		client := cmp.Or(q.Hostname, q.ClientIP, q.ClientMAC, "-")
		ans := strings.Join(q.AnswerIPs, ", ")
		if ans == "" && len(q.Answers) > 0 {
			ans = q.Answers[0].Value
		}
		if ans == "" {
			ans = cmp.Or(q.Error, "-")
		}
		if len(q.Plugins) > 0 {
			tag := strings.Join(q.Plugins, ",")
			if q.PluginMutated {
				tag += "*"
			}
			ans = "[" + tag + "] " + ans
		} else if q.PluginMutated {
			ans = "* " + ans
		}

		cx = x
		s.PutString(cx, rowY, min(colTime, right-cx), q.Timestamp.Format("15:04:05"), base.WithDim())
		cx += colTime + 1
		s.PutTruncated(cx, rowY, min(colClient, right-cx), client, base)
		cx += colClient + 1
		s.PutTruncated(cx, rowY, min(colQName, right-cx), q.QName, base.WithFG(ColorHiWhite))
		cx += colQName + 1
		s.PutTruncated(cx, rowY, min(colType, right-cx), q.QType, base.WithFG(ColorCyan))
		cx += colType + 1
		s.PutTruncated(cx, rowY, min(colRCode, right-cx), cmp.Or(q.RCode, "-"), rcStyle)
		cx += colRCode + 1
		s.PutTruncated(cx, rowY, min(colAns, right-cx), ans, base)
		cx += colAns + 1
		s.PutRight(cx, rowY, min(colDur, right-cx), fmt.Sprintf("%.1fms", q.DurationMS), base.WithDim())
	}
}

func (a *App) renderFooter(s *Screen, w, y int) {
	bg := DefaultStyle().WithBG(235).WithFG(ColorWhite)
	s.FillRect(0, y, w, 1, ' ', bg)

	if a.inputMode == InputQuickFilter || a.inputMode == InputExprFilter || a.inputMode == InputExportPrompt || a.inputMode == InputExplainPrompt {
		prompt := fmt.Sprintf(" %s: ", a.promptLabel)
		px := s.PutString(0, y, min(32, w/2), prompt, DefaultStyle().WithBG(ColorCyan).WithFG(ColorBlack).WithBold())
		before := string(a.inputBuf[:a.inputCursor])
		px += s.PutString(px, y, w-px, before, bg.WithFG(ColorHiWhite))
		curCh := " "
		after := ""
		if a.inputCursor < len(a.inputBuf) {
			curCh = string(a.inputBuf[a.inputCursor : a.inputCursor+1])
			after = string(a.inputBuf[a.inputCursor+1:])
		}
		px += s.PutString(px, y, max(0, w-px), curCh, DefaultStyle().WithBG(ColorHiWhite).WithFG(ColorBlack))
		if after != "" && px < w {
			s.PutTruncated(px, y, w-px, after, bg.WithFG(ColorHiWhite))
		}
		return
	}

	if a.requestError != "" {
		s.PutTruncated(0, y, w, " "+a.requestError, bg.WithFG(ColorYellow).WithBold())
		return
	}

	if a.toast != "" && time.Now().Before(a.toastExp) {
		st := DefaultStyle().WithBG(ColorGreen).WithFG(ColorBlack).WithBold()
		if a.toastWarn {
			st = DefaultStyle().WithBG(ColorYellow).WithFG(ColorBlack).WithBold()
		}
		s.PutTruncated(0, y, w, " "+a.toast+" ", st)
		return
	}

	var hints string
	switch a.view {
	case ViewStats:
		hints = " [/]:tab  d:chart  w:win  /:filter  Space:pause  B:ring  T:kflow  E:explain  W:export  ?:help  q:quit"
	case ViewTopology:
		hints = " j/k:move  [/]:column  Enter/F:filter flows  w:win  Space:pause  r:refresh  ?:help  q:quit"
	case ViewControl:
		hints = " [/]:tab  j/k:move  Enter:select  R:reset  B:ring  T:kflow  I:L7  K:keylog  X:clear  O:reload  U:refresh-res  E:explain  ?:help"
	default:
		hints = " j/k:move  Enter:inspect  F:filter-row  /:filter  f:expr  Space:pause  s/S:sort  w:win  B:ring  T:kflow  I:L7  E:explain  ?:help  q:quit"
	}
	s.PutTruncated(0, y, w, hints, bg.WithFG(ColorGray))
}

func (a *App) renderHelpOverlay(s *Screen, w, h int) {
	boxW := min(w-4, 82)
	boxH := min(h-4, 24)
	if boxW < 30 || boxH < 10 {
		return
	}
	bx := (w - boxW) / 2
	by := (h - boxH) / 2
	bg := DefaultStyle().WithBG(234).WithFG(ColorWhite)
	s.FillRect(bx, by, boxW, boxH, ' ', bg)
	s.DrawBox(bx, by, boxW, boxH, "Moon Interactive CLI — Keybindings (Esc/? to close)", bg.WithFG(ColorHiCyan), bg.WithFG(ColorHiWhite).WithBold())

	helpLines := []string{
		"NAVIGATION & MOUSE                 FILTERING & SORTING",
		"  j/k/↑/↓/Wheel   Move / Scroll      /       Quick filter (dir:inbound in:br-lan)",
		"  PgUp / PgDn     Half-page scroll   f       Routing expression (-e)",
		"  g / G           Top / Bottom       F       Filter Flows from selected row",
		"  1..6 or Click   Flows/L7/DNS/Stats a/i/m   Toggle active / inbound / MITM",
		"                  Topology/Control   c       Clear active view filters",
		"  Enter / Esc     Open/close detail  s / S   Cycle sort field / flip asc-desc",
		"  Tab / v         Focus / Split mode w / d   Cycle window / Stats chart mode",
		"  [ / ] or h / l  Sub-tabs",
		"                                     CAPTURE, STREAMING & DAEMON CONTROL",
		"INSPECTOR & DIAGNOSTICS              Space/p Pause / resume live stream",
		"  e   Live Explain selected flow     B / T   Cycle ring buffer / toggle kflow",
		"  E   Interactive Explain prompt     I / K   Toggle MITM L7 inspect / keylog",
		"  H   Add flow host to L7 inspect    x / X   Clear local / router history",
		"  b   Fetch captured L7 bodies       O / U   Reload config / Refresh resources",
		"  W   Export current view            r / q   Refresh / Quit",
	}
	for i, line := range helpLines {
		if by+1+i >= by+boxH-1 {
			break
		}
		st := bg
		if i == 0 || i == 10 {
			st = bg.WithFG(ColorHiCyan).WithBold()
		}
		s.PutTruncated(bx+2, by+1+i, boxW-4, line, st)
	}
}

func flowVerdictBadge(f api.FlowRecord, base Style) (string, Style) {
	label := f.Verdict
	if f.Direction == "inbound" {
		label = "IN/" + label
	}
	if f.Outbound != "" && f.Outbound != f.Verdict {
		label += " " + f.Outbound
	}
	if f.NodeName != "" {
		label += "/" + f.NodeName
	}
	switch f.Verdict {
	case "direct":
		if f.Direction == "inbound" {
			return label, base.WithFG(ColorMagenta)
		}
		return label, base.WithFG(ColorGreen)
	case "proxy":
		return label, base.WithFG(ColorCyan)
	case "block":
		return label, base.WithFG(ColorHiRed).WithBold()
	case "mitm":
		return label, base.WithFG(ColorYellow)
	default:
		return label, base
	}
}

func formatFlowIfacePath(f api.FlowRecord) string {
	inIf := cmp.Or(f.IngressInterface, f.Interface)
	if f.BridgePort != "" {
		bp := f.BridgePort
		if f.BridgeVLAN > 0 {
			bp = fmt.Sprintf("%s.%d", bp, f.BridgeVLAN)
		}
		if inIf != "" && inIf != bp {
			inIf += "/" + bp
		} else {
			inIf = bp
		}
	}
	switch {
	case inIf != "" && f.EgressInterface != "":
		return inIf + " → " + f.EgressInterface
	case inIf != "":
		return inIf
	case f.EgressInterface != "":
		return "→ " + f.EgressInterface
	default:
		return ""
	}
}

func formatSource(f api.FlowRecord) string {
	host := cmp.Or(f.Hostname, f.SourceIP)
	if f.ProcessName != "" {
		return host + " (" + f.ProcessName + ")"
	}
	return host
}

func formatDest(f api.FlowRecord) string {
	host := cmp.Or(f.Domain, f.SNI, f.DestIP)
	if f.DestPort > 0 {
		host = fmt.Sprintf("%s:%d", host, f.DestPort)
	}
	if f.DestGeo != nil && f.DestGeo.CountryCode != "" {
		host += " [" + f.DestGeo.CountryCode + "]"
	}
	return host
}

func flowFlags(f api.FlowRecord) string {
	var b [4]byte
	n := 0
	if f.Direction == "inbound" {
		b[n] = 'I'
		n++
	}
	if f.MITM {
		b[n] = 'M'
		n++
	}
	if f.HasKeylog {
		b[n] = 'K'
		n++
	}
	if f.Error != "" || f.CloseReason == "error" || f.CloseReason == "rst" {
		b[n] = '!'
		n++
	}
	if n == 0 {
		return "-"
	}
	return string(b[:n])
}

func shortL7Proto(proto, kind string) string {
	switch kind {
	case "websocket":
		return "ws"
	case "grpc":
		return "grpc"
	}
	switch proto {
	case "HTTP/1.1":
		return "h1"
	case "HTTP/2.0":
		return "h2"
	case "HTTP/3.0":
		return "h3"
	default:
		return cmp.Or(proto, kind, "-")
	}
}

func fmtBytes(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1fGiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1fMiB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1fKiB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func fmtBytesCompact(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1fG", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1fM", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1fK", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func fmtDurMS(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return (time.Duration(ms) * time.Millisecond).Round(100 * time.Millisecond).String()
}
