// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

// HandleKey processes one keyboard event and returns an optional async Action.
func (a *App) HandleKey(ev KeyEvent) Action {
	if ev.Key == KeyCtrlC {
		return Action{Kind: ActionQuit}
	}
	switch a.inputMode {
	case InputHelp:
		if ev.Key == KeyEsc || ev.Key == KeyEnter || (ev.Key == KeyRune && (ev.Rune == '?' || ev.Rune == 'q')) {
			a.inputMode = InputNormal
		}
		return Action{}
	case InputQuickFilter, InputExprFilter, InputExportPrompt, InputExplainPrompt:
		return a.handlePromptKey(ev)
	}

	// Normal mode
	switch ev.Key {
	case KeyMouseWheelUp:
		return a.moveCursor(-3)
	case KeyMouseWheelDown:
		return a.moveCursor(3)
	case KeyMouseClick:
		return a.handleMouseClick(ev.MouseX, ev.MouseY)
	case KeyEsc:
		if a.split != SplitNone {
			a.closeInspector()
		}
		return Action{}
	case KeyTab, KeyBackTab:
		if a.split != SplitNone {
			if a.focus == FocusList {
				a.focus = FocusInspector
			} else {
				a.focus = FocusList
			}
		}
		return Action{}
	case KeyEnter:
		if a.view == ViewTopology {
			if qf, ok := a.topologyQuickFilterForSelected(); ok {
				a.flowQuickFilter = qf
				a.view = ViewFlows
				a.SetToast("Filtered Flows: "+qf, false)
				return Action{Kind: ActionResubscribe}
			}
			return Action{}
		}
		if a.view == ViewControl && a.ctrlTab%len(controlTabNames) == 1 {
			rows := a.selectorRows()
			if a.ctrlSel >= 0 && a.ctrlSel < len(rows) {
				r := rows[a.ctrlSel]
				return Action{Kind: ActionSelectNode, Target: r.group, Arg: r.nodeID}
			}
			return Action{}
		}
		return a.openInspector()
	case KeyUp:
		return a.moveCursor(-1)
	case KeyDown:
		return a.moveCursor(1)
	case KeyPgUp, KeyCtrlU:
		return a.moveCursor(-max(a.lastListRows/2, 5))
	case KeyPgDn, KeyCtrlD:
		return a.moveCursor(max(a.lastListRows/2, 5))
	case KeyHome:
		return a.jumpTop()
	case KeyEnd:
		return a.jumpBottom()
	case KeyLeft:
		return a.cycleSubTab(-1)
	case KeyRight:
		return a.cycleSubTab(1)
	case KeyCtrlL:
		return Action{Kind: ActionRefreshAll}
	case KeyRune:
		return a.handleNormalRune(ev.Rune)
	}
	return Action{}
}

func (a *App) cycleSubTab(delta int) Action {
	if a.split != SplitNone {
		n := a.inspectorTabCount()
		a.inspTab = (a.inspTab + delta + n) % n
		a.inspScroll = 0
		return Action{}
	}
	switch a.view {
	case ViewStats:
		n := len(statsTabNames)
		a.statsTab = (a.statsTab + delta + n) % n
	case ViewTopology:
		n := len(topologyTabColumns)
		a.topoTab = (a.topoTab + delta + n) % n
		a.topoSel, a.topoScroll = 0, 0
	case ViewControl:
		n := len(controlTabNames)
		a.ctrlTab = (a.ctrlTab + delta + n) % n
		a.ctrlSel, a.ctrlScroll = 0, 0
	}
	return Action{}
}

func (a *App) handleMouseClick(mx, my int) Action {
	// Row 1 is the workspace tab bar.
	if my == 1 {
		for _, reg := range a.tabHitRegions {
			if mx >= reg.x0 && mx < reg.x1 {
				return a.switchView(reg.mode)
			}
		}
		return Action{}
	}
	// Rows >= 3 in list views select the clicked row (or focus the inspector pane).
	if my >= 3 && (a.view == ViewFlows || a.view == ViewL7 || a.view == ViewDNS) && a.split != SplitFull {
		rowIdx := my - 3
		inListX := a.split != SplitRight || a.lastListWidth <= 0 || mx < a.lastListWidth
		if inListX && rowIdx >= 0 && rowIdx < a.lastListRows {
			sel, scroll := a.selectedPtr()
			n := a.currentListLen()
			if sel != nil {
				target := *scroll + rowIdx
				if target >= 0 && target < n {
					wasSelected := *sel == target
					*sel = target
					a.autoFollow = (*sel == 0)
					a.focus = FocusList
					a.clampSelection()
					if wasSelected && a.split == SplitNone {
						return a.openInspector()
					}
					if a.split != SplitNone {
						return a.loadSelectedForInspector()
					}
				}
			}
		} else if a.split != SplitNone {
			a.focus = FocusInspector
		}
	}
	return Action{}
}

func (a *App) handleNormalRune(r rune) Action {
	switch r {
	case 'q':
		return Action{Kind: ActionQuit}
	case '?':
		a.inputMode = InputHelp
		return Action{}
	case '1':
		return a.switchView(ViewFlows)
	case '2':
		return a.switchView(ViewL7)
	case '3':
		return a.switchView(ViewDNS)
	case '4':
		return a.switchView(ViewStats)
	case '5':
		return a.switchView(ViewTopology)
	case '6':
		return a.switchView(ViewControl)
	case 'j':
		return a.moveCursor(1)
	case 'k':
		return a.moveCursor(-1)
	case 'g':
		return a.jumpTop()
	case 'G':
		return a.jumpBottom()
	case 'h', '[':
		return a.cycleSubTab(-1)
	case 'l', ']':
		return a.cycleSubTab(1)
	case 'd':
		if a.view == ViewStats {
			a.chartMode = (a.chartMode + 1) % 3
			names := []string{"Throughput (↓/↑)", "Proxy vs Direct", "Flows & Errors"}
			a.SetToast("Chart: "+names[a.chartMode], false)
		}
		return Action{}
	case 'v':
		if !a.supportsInspector() {
			return Action{}
		}
		switch a.split {
		case SplitNone:
			return a.openInspector()
		case SplitBottom:
			a.split = SplitRight
		case SplitRight:
			a.split = SplitFull
			a.focus = FocusInspector
		case SplitFull:
			a.split = SplitBottom
			a.focus = FocusList
		}
		return Action{}
	case '/':
		label := "Flows filter"
		switch a.view {
		case ViewL7:
			label = "L7 filter"
		case ViewDNS:
			label = "DNS filter"
		}
		a.startPrompt(InputQuickFilter, label, a.activeQuickFilter())
		return Action{}
	case 'f':
		if a.view == ViewL7 || a.view == ViewDNS {
			a.SetToast("Expr (-e) filter applies to Flows/Stats; use / for "+a.view.Name(), false)
			return Action{}
		}
		a.startPrompt(InputExprFilter, "Expr (-e)", a.exprFilter)
		return Action{}
	case 'c':
		switch a.view {
		case ViewL7:
			a.l7QuickFilter = ""
			a.l7Filter = a.cfg.L7Filter
		case ViewDNS:
			a.dnsQuickFilter = ""
		default:
			a.flowQuickFilter = ""
			a.exprFilter = ""
			a.activeOnly = false
			a.mitmOnly = false
			a.inboundOnly = false
		}
		a.SetToast("Cleared "+a.view.Name()+" filters", false)
		return Action{Kind: ActionResubscribe}
	case 'i':
		if a.view == ViewL7 || a.view == ViewDNS {
			a.SetToast("Inbound-only filter applies to Flows/Stats", false)
			return Action{}
		}
		a.inboundOnly = !a.inboundOnly
		state := "off"
		if a.inboundOnly {
			state = "on"
		}
		a.SetToast("Inbound-only filter: "+state, false)
		return Action{Kind: ActionResubscribe}
	case 'a':
		if a.view == ViewL7 || a.view == ViewDNS {
			a.SetToast("Active-only filter applies to Flows/Stats", false)
			return Action{}
		}
		a.activeOnly = !a.activeOnly
		state := "off"
		if a.activeOnly {
			state = "on"
		}
		a.SetToast("Active-only filter: "+state, false)
		return Action{Kind: ActionResubscribe}
	case 'm':
		if a.view == ViewL7 || a.view == ViewDNS {
			a.SetToast("MITM-only filter applies to Flows/Stats", false)
			return Action{}
		}
		a.mitmOnly = !a.mitmOnly
		state := "off"
		if a.mitmOnly {
			state = "on"
		}
		a.SetToast("MITM-only filter: "+state, false)
		return Action{Kind: ActionResubscribe}
	case 's':
		idx := slices.Index(sortFields, a.sortBy)
		a.sortBy = sortFields[(idx+1)%len(sortFields)]
		a.sortFlows(a.selectedFlowID())
		a.SetToast("Sort: "+a.sortBy+" ("+a.order+")", false)
		return Action{}
	case 'S':
		if a.order == "asc" {
			a.order = "desc"
		} else {
			a.order = "asc"
		}
		a.sortFlows(a.selectedFlowID())
		a.SetToast("Sort: "+a.sortBy+" ("+a.order+")", false)
		return Action{}
	case 'w':
		idx := slices.Index(windows, a.window)
		a.window = windows[(idx+1)%len(windows)]
		a.SetToast("Window: "+a.window, false)
		return Action{Kind: ActionResubscribe}
	case ' ', 'p':
		return a.togglePause()
	case 'x':
		switch a.view {
		case ViewFlows:
			a.flows = nil
			clear(a.flowIndex)
			clear(a.liveFlowAt)
			clear(a.removedFlows)
			a.effectiveStatsCache = nil
		case ViewL7:
			a.l7.reset(nil)
			clear(a.l7Details)
			a.l7DetailOrder = nil
		case ViewDNS:
			a.dns.reset(nil)
			a.effectiveStatsCache = nil
		default:
			a.SetToast("No local buffer to clear on "+a.view.Name(), true)
			return Action{}
		}
		a.clampSelection()
		a.closeInspector()
		a.SetToast("Cleared local "+a.view.Name()+" buffer", false)
		return Action{}
	case 'e':
		if f, ok := a.selectedFlow(); ok {
			a.openInspector()
			a.inspLoading = true
			return Action{Kind: ActionLoadFlowExplain, Target: f.ID}
		}
		return Action{}
	case 'b':
		if ex, ok := a.selectedL7(); ok {
			a.openInspector()
			a.inspLoading = true
			return Action{Kind: ActionLoadL7Body, Target: ex.ID}
		}
		return Action{}
	case 'I':
		return Action{Kind: ActionToggleInspect}
	case 'H':
		if f, ok := a.selectedFlow(); ok {
			host := cmp.Or(f.Domain, f.SNI, f.DestIP)
			if host != "" {
				return Action{Kind: ActionInspectHost, Target: host}
			}
		}
		return Action{}
	case 'K':
		return Action{Kind: ActionToggleKeylog}
	case 'T':
		return Action{Kind: ActionToggleKernelEvents}
	case 'B':
		return Action{Kind: ActionCycleHistorySize}
	case 'X':
		return Action{Kind: ActionClearServerFlows}
	case 'F':
		return a.filterFromSelection()
	case 'E':
		a.startPrompt(InputExplainPrompt, "Explain (e.g. github.com:443)", a.freeExplainQuery)
		return Action{}
	case 'O':
		if a.view == ViewControl {
			return Action{Kind: ActionReloadConfig}
		}
		return Action{}
	case 'U':
		if a.view == ViewControl {
			return Action{Kind: ActionRefreshResources}
		}
		return Action{}
	case 'R':
		if a.view == ViewControl && a.ctrlTab%len(controlTabNames) == 1 {
			rows := a.selectorRows()
			if a.ctrlSel >= 0 && a.ctrlSel < len(rows) {
				return Action{Kind: ActionResetSelector, Target: rows[a.ctrlSel].group}
			}
		}
		return Action{}
	case 'W':
		switch a.view {
		case ViewFlows, ViewL7, ViewDNS, ViewStats:
		default:
			a.SetToast("Export is not available on "+a.view.Name(), true)
			return Action{}
		}
		a.exportBodies = false
		ts := time.Now().Format("20060102-150405")
		ext := "jsonl"
		prompt := "Export (.jsonl)"
		switch a.view {
		case ViewFlows:
			prompt = "Export (.jsonl/.csv)"
		case ViewL7:
			ext = "har"
			prompt = "Export (.har/.jsonl)"
		}
		defaultPath := fmt.Sprintf("moon-%s-%s.%s", strings.ToLower(strings.ReplaceAll(a.view.Name(), " ", "-")), ts, ext)
		a.startPrompt(InputExportPrompt, prompt, defaultPath)
		return Action{}
	case 'r':
		a.SetToast("Refreshing...", false)
		return Action{Kind: ActionRefreshAll}
	}
	return Action{}
}

func (a *App) filterFromSelection() Action {
	switch a.view {
	case ViewFlows:
		if f, ok := a.selectedFlow(); ok {
			if dom := cmp.Or(f.Domain, f.SNI); dom != "" {
				a.flowQuickFilter = "d:" + dom
			} else if f.DestIP != "" {
				a.flowQuickFilter = "dst:" + f.DestIP
			} else {
				return Action{}
			}
			a.SetToast("Filtered Flows: "+a.flowQuickFilter, false)
			return Action{Kind: ActionResubscribe}
		}
	case ViewL7:
		if ex, ok := a.selectedL7(); ok && ex.Host != "" {
			a.flowQuickFilter = "d:" + ex.Host
			a.view = ViewFlows
			a.closeInspector()
			a.SetToast("Filtered Flows: "+a.flowQuickFilter, false)
			return Action{Kind: ActionResubscribe}
		}
	case ViewDNS:
		if q, ok := a.selectedDNS(); ok && q.QName != "" {
			a.flowQuickFilter = "d:" + strings.TrimSuffix(q.QName, ".")
			a.view = ViewFlows
			a.closeInspector()
			a.SetToast("Filtered Flows: "+a.flowQuickFilter, false)
			return Action{Kind: ActionResubscribe}
		}
	case ViewTopology:
		if qf, ok := a.topologyQuickFilterForSelected(); ok {
			a.flowQuickFilter = qf
			a.view = ViewFlows
			a.SetToast("Filtered Flows: "+qf, false)
			return Action{Kind: ActionResubscribe}
		}
	}
	return Action{}
}

func (a *App) switchView(v ViewMode) Action {
	if a.view == v {
		return Action{}
	}
	a.view = v
	a.focus = FocusList
	if v == ViewStats || v == ViewTopology || v == ViewControl {
		a.closeInspector()
	}
	a.clampSelection()
	if v == ViewControl {
		return Action{Kind: ActionRefreshControl}
	}
	if a.split != SplitNone {
		return a.loadSelectedForInspector()
	}
	return Action{Kind: ActionResubscribe}
}

func (a *App) togglePause() Action {
	a.paused = !a.paused
	if a.paused {
		if a.streamState == StreamLive {
			a.streamState = StreamPaused
		}
		a.SetToast("Paused live updates (Space to resume)", false)
		return Action{}
	}
	queued := a.pausedEvents
	dropped := a.pausedDropped
	a.pausedEvents = nil
	a.pausedDropped = 0
	if dropped > 0 {
		a.streamState = StreamConnecting
		a.SetToast(
			fmt.Sprintf("Pause buffer overflowed (%d event(s) dropped, unrecoverable history gap); resyncing...", dropped),
			true,
		)
		return Action{Kind: ActionRefreshAll}
	}
	if a.streamState == StreamPaused {
		a.streamState = StreamLive
	}
	selected := a.selectedFlowID()
	flowsDirty := false
	for _, ev := range queued {
		if a.applyEvent(ev, true) {
			flowsDirty = true
		}
	}
	if flowsDirty {
		a.sortFlows(selected)
	}
	a.clampSelection()
	a.SetToast(fmt.Sprintf("Resumed (%d queued events applied)", len(queued)), false)
	return Action{}
}

func (a *App) moveCursor(delta int) Action {
	if a.focus == FocusInspector && a.split != SplitNone {
		a.inspScroll = max(0, a.inspScroll+delta)
		return Action{}
	}
	sel, _ := a.selectedPtr()
	if sel == nil {
		return Action{}
	}
	n := a.currentListLen()
	if n == 0 {
		return Action{}
	}
	next := min(max(*sel+delta, 0), n-1)
	if next == *sel {
		return Action{}
	}
	*sel = next
	a.autoFollow = (*sel == 0)
	a.clampSelection()
	if a.split != SplitNone {
		return a.loadSelectedForInspector()
	}
	return Action{}
}

func (a *App) jumpTop() Action {
	if a.focus == FocusInspector && a.split != SplitNone {
		a.inspScroll = 0
		return Action{}
	}
	sel, scroll := a.selectedPtr()
	if sel == nil {
		return Action{}
	}
	*sel, *scroll = 0, 0
	a.autoFollow = true
	if a.split != SplitNone {
		return a.loadSelectedForInspector()
	}
	return Action{}
}

func (a *App) jumpBottom() Action {
	if a.focus == FocusInspector && a.split != SplitNone {
		if a.lastInspLines > 0 && a.lastInspRows > 0 {
			a.inspScroll = max(0, a.lastInspLines-a.lastInspRows)
		} else {
			a.inspScroll += 50
		}
		return Action{}
	}
	sel, _ := a.selectedPtr()
	if sel == nil {
		return Action{}
	}
	n := a.currentListLen()
	if n == 0 {
		return Action{}
	}
	*sel = n - 1
	a.autoFollow = false
	a.clampSelection()
	if a.split != SplitNone {
		return a.loadSelectedForInspector()
	}
	return Action{}
}

func (a *App) supportsInspector() bool {
	return a.view == ViewFlows || a.view == ViewL7 || a.view == ViewDNS
}

func (a *App) openInspector() Action {
	if !a.supportsInspector() || a.currentListLen() == 0 {
		return Action{}
	}
	if a.split == SplitNone {
		a.split = SplitBottom
	}
	a.inspScroll = 0
	return a.loadSelectedForInspector()
}

func (a *App) resetInspector(flowID, l7ID string) {
	a.inspFlowID, a.inspL7ID = flowID, l7ID
	a.inspFlow, a.inspExplain = nil, nil
	a.inspL7, a.inspBody = nil, nil
	a.l7BodyCache = l7BodyRenderCache{}
	a.inspErr, a.inspLoading, a.inspLocal = "", false, false
	a.inspScroll = 0
}

func (a *App) closeInspector() {
	a.split = SplitNone
	a.focus = FocusList
	a.resetInspector("", "")
}

func (a *App) loadSelectedForInspector() Action {
	if f, ok := a.selectedFlow(); ok {
		if a.inspFlowID != f.ID {
			a.resetInspector(f.ID, "")
		}
		if a.inspFlow == nil {
			// In pure streaming mode (FlowHistorySize == 0), terminal flows are not
			// retained on the router, so synthesize local streamed detail immediately.
			if a.capabilities != nil && a.capabilities.FlowHistorySize == 0 && f.State != "active" {
				a.inspFlow = buildLocalFlowDetail(f, a.l7.newestFirst(), a.dns.newestFirst(), a.flows)
				a.inspLocal = true
				return Action{}
			}
			a.inspLoading = true
			return Action{Kind: ActionLoadFlowDetail, Target: f.ID}
		}
	} else if ex, ok := a.selectedL7(); ok {
		if a.inspL7ID != ex.ID {
			a.resetInspector("", ex.ID)
		}
		if a.inspL7 == nil {
			if cached, hasCached := a.l7Details[ex.ID]; hasCached {
				a.inspL7 = cached
				a.inspLocal = true
				if a.capabilities != nil && a.capabilities.FlowHistorySize == 0 {
					return Action{}
				}
			}
			a.inspLoading = a.inspL7 == nil
			return Action{Kind: ActionLoadL7Detail, Target: ex.ID}
		}
	} else {
		a.resetInspector("", "")
	}
	return Action{}
}

func (a *App) selectedFlow() (api.FlowRecord, bool) {
	if a.view != ViewFlows || a.flowSel < 0 || a.flowSel >= len(a.flows) {
		return api.FlowRecord{}, false
	}
	return a.flows[a.flowSel], true
}

func (a *App) selectedL7() (api.L7Exchange, bool) {
	if a.view != ViewL7 || a.l7Sel < 0 || a.l7Sel >= len(a.l7.rows) {
		return api.L7Exchange{}, false
	}
	return a.l7.at(a.l7Sel), true
}

func (a *App) selectedDNS() (api.DNSQueryRecord, bool) {
	if a.view != ViewDNS || a.dnsSel < 0 || a.dnsSel >= len(a.dns.rows) {
		return api.DNSQueryRecord{}, false
	}
	return a.dns.at(a.dnsSel), true
}

func (a *App) startPrompt(mode InputMode, label, initial string) {
	a.inputMode = mode
	a.promptLabel = label
	a.inputBuf = []rune(initial)
	a.inputCursor = len(a.inputBuf)
	a.histPos = len(a.filterHist)
}

func (a *App) handlePromptKey(ev KeyEvent) Action {
	a.promptError = ""
	switch ev.Key {
	case KeyEsc:
		a.inputMode = InputNormal
		return Action{}
	case KeyTab:
		if a.inputMode == InputExportPrompt && a.view == ViewL7 {
			a.exportBodies = !a.exportBodies
		}
	case KeyEnter:
		val := strings.TrimSpace(string(a.inputBuf))
		mode := a.inputMode
		if mode == InputQuickFilter {
			if err := a.setActiveQuickFilter(val); err != nil {
				a.promptError = err.Error()
				return Action{}
			}
		}
		a.inputMode = InputNormal
		if val != "" && mode != InputExportPrompt {
			if len(a.filterHist) == 0 || a.filterHist[len(a.filterHist)-1] != val {
				a.filterHist = append(a.filterHist, val)
				if len(a.filterHist) > maxFilterHistory {
					a.filterHist = a.filterHist[1:]
				}
			}
		}
		switch mode {
		case InputQuickFilter:
			a.SetToast("Applied "+a.view.Name()+" filter", false)
			return Action{Kind: ActionResubscribe}
		case InputExprFilter:
			a.exprFilter = val
			a.SetToast("Applied expression filter", false)
			return Action{Kind: ActionResubscribe}
		case InputExplainPrompt:
			req, err := parseFreeExplainQuery(val)
			if err != nil {
				a.inputMode = InputExplainPrompt
				a.promptError = err.Error()
				return Action{}
			}
			a.SetToast("Explaining "+val+"...", false)
			return Action{Kind: ActionFreeExplain, Target: val, ExplainReq: &req}
		case InputExportPrompt:
			if val == "" {
				return Action{}
			}
			snap := a.snapshotExport(val)
			return Action{Kind: ActionExport, Target: val, Export: snap}
		}
		return Action{}
	case KeyBackspace:
		if a.inputCursor > 0 {
			a.inputBuf = slices.Delete(a.inputBuf, a.inputCursor-1, a.inputCursor)
			a.inputCursor--
		}
	case KeyDelete:
		if a.inputCursor < len(a.inputBuf) {
			a.inputBuf = slices.Delete(a.inputBuf, a.inputCursor, a.inputCursor+1)
		}
	case KeyLeft:
		if a.inputCursor > 0 {
			a.inputCursor--
		}
	case KeyRight:
		if a.inputCursor < len(a.inputBuf) {
			a.inputCursor++
		}
	case KeyHome, KeyCtrlA:
		a.inputCursor = 0
	case KeyEnd, KeyCtrlE:
		a.inputCursor = len(a.inputBuf)
	case KeyCtrlU:
		a.inputBuf = a.inputBuf[a.inputCursor:]
		a.inputCursor = 0
	case KeyCtrlW:
		if a.inputCursor > 0 {
			i := a.inputCursor
			for i > 0 && a.inputBuf[i-1] == ' ' {
				i--
			}
			for i > 0 && a.inputBuf[i-1] != ' ' {
				i--
			}
			a.inputBuf = slices.Delete(a.inputBuf, i, a.inputCursor)
			a.inputCursor = i
		}
	case KeyUp:
		if a.inputMode != InputExportPrompt && len(a.filterHist) > 0 && a.histPos > 0 {
			a.histPos--
			a.inputBuf = []rune(a.filterHist[a.histPos])
			a.inputCursor = len(a.inputBuf)
		}
	case KeyDown:
		if a.inputMode != InputExportPrompt && len(a.filterHist) > 0 {
			if a.histPos < len(a.filterHist)-1 {
				a.histPos++
				a.inputBuf = []rune(a.filterHist[a.histPos])
			} else {
				a.histPos = len(a.filterHist)
				a.inputBuf = nil
			}
			a.inputCursor = len(a.inputBuf)
		}
	case KeyRune:
		a.inputBuf = slices.Insert(a.inputBuf, a.inputCursor, ev.Rune)
		a.inputCursor++
	}
	return Action{}
}

func (a *App) snapshotExport(path string) *ExportSnapshot {
	snap := &ExportSnapshot{
		Path: path,
		View: a.view,
	}
	switch a.view {
	case ViewFlows:
		snap.Flows = slices.Clone(a.flows)
	case ViewL7:
		format := "har"
		if strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			format = "jsonl"
		}
		var ids []string
		if a.split != SplitNone && a.focus == FocusInspector && a.inspL7ID != "" {
			ids = []string{a.inspL7ID}
		} else {
			ids = make([]string, len(a.l7.rows))
			for i := range ids {
				ids[i] = a.l7.at(i).ID
			}
		}
		snap.L7Req = &api.L7ExportRequest{
			ExchangeIDs:   ids,
			IncludeBodies: a.exportBodies,
			Format:        format,
		}
	case ViewDNS:
		snap.DNS = make([]api.DNSQueryRecord, len(a.dns.rows))
		for i := range snap.DNS {
			snap.DNS[i] = a.dns.at(i)
		}
	case ViewStats:
		if st := a.effectiveStats(); st != nil {
			cp := *st
			snap.Stats = &cp
		}
	}
	return snap
}
