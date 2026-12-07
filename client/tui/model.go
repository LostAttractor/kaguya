// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

const (
	maxBufferedFlows   = 2000
	maxBufferedL7      = 2000
	maxBufferedDNS     = 2000
	maxCachedL7Details = 512
	maxPausedEvents    = 2000
	maxFilterHistory   = 50
)

type tabHitRegion struct {
	mode ViewMode
	x0   int
	x1   int
}

var (
	sortFields = []string{"updated_at", "started_at", "bytes", "download_bytes", "upload_bytes", "duration_ms"}
	windows    = []string{"1m", "15m", "1h", "24h", "all"}
)

// App holds the full interactive state of the Moon TUI.
type App struct {
	cfg Config

	view         ViewMode
	split        SplitMode
	focus        FocusPane
	inputMode    InputMode
	streamState  StreamState
	requestError string

	// Data stores
	filterGen        uint64
	generation       uint32
	flows            []api.FlowRecord
	flowIndex        map[string]int
	windowStart      time.Time
	activeSnapshotAt time.Time
	liveFlowAt       map[string]time.Time
	removedFlows     map[string]time.Time
	l7               recentRows[api.L7Exchange]
	l7Details        map[string]*api.L7ExchangeDetail
	l7DetailOrder    []string
	dns              recentRows[api.DNSQueryRecord]
	stats            *api.ObserveStatsResponse
	topology         *api.TopologyResponse
	status           *api.StatusSnapshot
	selectors        *api.SelectorsResponse
	clientGroups     *api.ClientGroups
	freeExplain      *api.ExplainResponse
	freeExplainQuery string
	inspectSt        *api.InspectStatus
	keylogSt         *api.KeylogStatus
	capabilities     *api.ObserveCapabilities

	// Pause queue
	paused        bool
	pausedEvents  []api.ObserveStreamEvent
	pausedDropped uint64
	droppedTotal  uint64

	// Selection & scrolling per view
	flowSel    int
	flowScroll int
	l7Sel      int
	l7Scroll   int
	dnsSel     int
	dnsScroll  int
	statsTab   int
	chartMode  int
	topoTab    int
	topoSel    int
	topoScroll int
	ctrlTab    int
	ctrlSel    int
	ctrlScroll int
	autoFollow bool

	// Filters & sorting
	baseFlowFilter  api.FlowFilter
	l7Filter        api.L7Filter
	baseDNSFilter   api.DNSFilter
	flowQuickFilter string
	l7QuickFilter   string
	dnsQuickFilter  string
	exprFilter      string
	activeOnly      bool
	mitmOnly        bool
	inboundOnly     bool
	sortBy          string
	order           string
	window          string

	// Prompt editor
	inputBuf     []rune
	inputCursor  int
	filterHist   []string
	histPos      int
	promptLabel  string
	promptError  string
	exportBodies bool

	// Inspector state
	inspFlowID    string
	inspFlow      *api.FlowDetailResponse
	inspExplain   *api.FlowExplainResponse
	inspL7ID      string
	inspL7        *api.L7ExchangeDetail
	inspBody      *api.L7BodyResponse
	l7BodyCache   l7BodyRenderCache
	inspTab       int
	inspScroll    int
	inspLoading   bool
	inspLocal     bool
	inspErr       string
	lastInspLines int
	lastInspRows  int

	// Toast / status notification
	toast     string
	toastWarn bool
	toastExp  time.Time

	lastListRows        int
	lastListWidth       int
	tabHitRegions       []tabHitRegion
	effectiveStatsCache *api.ObserveStatsResponse
}

// NewApp constructs a new Moon TUI state machine.
func NewApp(cfg Config) *App {
	win := cmp.Or(cfg.Window, "15m")
	sortBy := cmp.Or(cfg.SortBy, "updated_at")
	order := cmp.Or(cfg.Order, "desc")
	initialStreamState := StreamConnecting
	if !cfg.InitialView.RequiresObserve() {
		initialStreamState = StreamIdle
	}
	a := &App{
		cfg:            cfg,
		view:           cfg.InitialView,
		split:          SplitNone,
		focus:          FocusList,
		streamState:    initialStreamState,
		filterGen:      1,
		flowIndex:      make(map[string]int),
		liveFlowAt:     make(map[string]time.Time),
		removedFlows:   make(map[string]time.Time),
		l7:             newRecentRows(maxBufferedL7, func(row api.L7Exchange) string { return row.ID }, func(row api.L7Exchange) time.Time { return row.StartedAt }),
		l7Details:      make(map[string]*api.L7ExchangeDetail),
		dns:            newRecentRows(maxBufferedDNS, func(row api.DNSQueryRecord) string { return row.ID }, func(row api.DNSQueryRecord) time.Time { return row.Timestamp }),
		autoFollow:     true,
		baseFlowFilter: cfg.FlowFilter,
		l7Filter:       cfg.L7Filter,
		baseDNSFilter:  cfg.DNSFilter,
		exprFilter:     cfg.FlowFilter.Expr,
		activeOnly:     cfg.FlowFilter.ActiveOnly,
		mitmOnly:       cfg.FlowFilter.MITMOnly,
		sortBy:         sortBy,
		order:          order,
		window:         win,
		histPos:        -1,
		lastListRows:   20,
	}
	a.setHistoryWindows()
	return a
}

func (a *App) activeQuickFilter() string {
	switch a.view {
	case ViewL7:
		return a.l7QuickFilter
	case ViewDNS:
		return a.dnsQuickFilter
	default:
		return a.flowQuickFilter
	}
}

func (a *App) setActiveQuickFilter(val string) error {
	switch a.view {
	case ViewL7:
		f, err := ParseL7QuickFilter(val, a.cfg.L7Filter)
		if err != nil {
			return err
		}
		a.l7Filter = f
		a.l7QuickFilter = val
	case ViewDNS:
		a.dnsQuickFilter = val
	default:
		a.flowQuickFilter = val
	}
	return nil
}

// EffectiveFlowFilter builds the active server-side FlowFilter from base + interactive edits.
func (a *App) EffectiveFlowFilter() api.FlowFilter {
	base := a.baseFlowFilter
	base.Window = a.window
	base.ActiveOnly = a.activeOnly
	base.MITMOnly = a.mitmOnly
	base.Expr = a.exprFilter
	f := ParseQuickFilter(a.flowQuickFilter, base)
	if a.inboundOnly {
		f.Directions = []string{"inbound"}
	}
	return f
}

// EffectiveL7Filter builds the active server-side L7Filter.
func (a *App) EffectiveL7Filter() api.L7Filter {
	f := a.l7Filter
	f.Window = a.window
	return f
}

// EffectiveDNSFilter builds the active server-side DNSFilter.
func (a *App) EffectiveDNSFilter() api.DNSFilter {
	base := a.baseDNSFilter
	base.Window = a.window
	return ParseDNSQuickFilter(a.dnsQuickFilter, base)
}

// StreamRequest builds the view-scoped SSE ObserveStreamRequest so inactive
// views (especially Control/Overview) never activate unused daemon pipelines
// such as topology rebuilding, kernel flow telemetry, or L7/DNS capture.
func (a *App) StreamRequest() api.ObserveStreamRequest {
	l7f := a.EffectiveL7Filter()
	dnsf := a.EffectiveDNSFilter()
	req := api.ObserveStreamRequest{
		Filter:     a.EffectiveFlowFilter(),
		L7Filter:   &l7f,
		DNSFilter:  &dnsf,
		Window:     a.window,
		ThrottleMS: 1000,
		BatchMS:    150,
	}
	switch a.view {
	case ViewControl:
		// Control/Overview uses lightweight /status, /selectors, and /client-groups
		// endpoints without opening an Observe SSE stream.
		return req
	case ViewFlows:
		req.Channels = []string{"flows", "keylog_status"}
		req.Snapshot = true
	case ViewL7:
		req.Channels = []string{"l7"}
		req.IncludeL7Detail = true
	case ViewDNS:
		req.Channels = []string{"dns"}
	case ViewStats:
		req.Channels = []string{"stats"}
		req.Snapshot = true
	case ViewTopology:
		req.Channels = []string{"topology"}
		req.Snapshot = true
	default:
		req.Channels = []string{"flows", "keylog_status"}
		req.Snapshot = true
	}
	return req
}

// SetToast displays a transient status message in the bottom bar.
func (a *App) SetToast(msg string, warn bool) {
	a.toast = msg
	a.toastWarn = warn
	a.toastExp = time.Now().Add(3500 * time.Millisecond)
}

// ExpireToast clears an expired toast and reports whether the UI needs a redraw.
func (a *App) ExpireToast(now time.Time) bool {
	if a.toast != "" && !now.Before(a.toastExp) {
		a.toast = ""
		return true
	}
	return false
}

// SetStreamState updates the live stream indicator.
func (a *App) SetStreamState(st StreamState) {
	if a.paused && st == StreamLive {
		a.streamState = StreamPaused
		return
	}
	a.streamState = st
}

func liveEventTime(evTS, recTS time.Time) time.Time {
	if !evTS.IsZero() && !recTS.IsZero() {
		if evTS.After(recTS) {
			return evTS
		}
		return recTS
	}
	if !evTS.IsZero() {
		return evTS
	}
	return recTS
}

func (a *App) isFlowRemovedForSnapshot(id string, recTS, snapTS time.Time) bool {
	remTS, removed := a.removedFlows[id]
	if !removed {
		return false
	}
	if remTS.IsZero() {
		return true
	}
	if !recTS.IsZero() && recTS.After(remTS) {
		return false
	}
	if !snapTS.IsZero() && snapTS.After(remTS) && recTS.IsZero() {
		return false
	}
	return true
}

func preferExistingFlow(existing, snap api.FlowRecord, isLive bool, liveTS, snapTS time.Time) bool {
	if existing.UpdatedAt.After(snap.UpdatedAt) {
		return true
	}
	if snap.UpdatedAt.After(existing.UpdatedAt) {
		return false
	}
	if existing.State == "closed" && snap.State != "closed" {
		return true
	}
	if isLive && !snapTS.IsZero() && (liveTS.IsZero() || liveTS.After(snapTS)) {
		return true
	}
	return false
}

// ApplyFlowQuery merges a REST flow snapshot using resp.ObservedAt so newer
// live SSE updates and deletions from the same generation are preserved.
func (a *App) ApplyFlowQuery(resp *api.FlowQueryResponse) {
	if resp == nil {
		return
	}
	if resp.Generation != 0 {
		a.generation = resp.Generation
	}
	snapTS := resp.ObservedAt
	a.advanceWindow(snapTS)
	olderThanSnapshot := !a.activeSnapshotAt.IsZero() && !snapTS.After(a.activeSnapshotAt)
	merged := make(map[string]api.FlowRecord, len(resp.Flows)+len(a.flows))
	for _, f := range resp.Flows {
		// The current index already reflects the complete SSE snapshot and subsequent events.
		if f.State == "active" && olderThanSnapshot {
			continue
		}
		if a.isFlowRemovedForSnapshot(f.ID, f.UpdatedAt, snapTS) {
			continue
		}
		merged[f.ID] = f
	}
	for _, existing := range a.flows {
		liveTS, isLive := a.liveFlowAt[existing.ID]
		if snapFlow, inSnap := merged[existing.ID]; inSnap {
			if preferExistingFlow(existing, snapFlow, isLive, liveTS, snapTS) {
				merged[existing.ID] = existing
			}
			continue
		}
		if olderThanSnapshot || (existing.State == "active" && resp.NextCursor != "") {
			merged[existing.ID] = existing
			continue
		}
		if snapTS.IsZero() {
			if isLive {
				merged[existing.ID] = existing
			}
			continue
		}
		if existing.UpdatedAt.After(snapTS) || (isLive && (liveTS.IsZero() || liveTS.After(snapTS))) {
			merged[existing.ID] = existing
		}
	}

	selected := a.selectedFlowID()
	a.flows = slices.Collect(maps.Values(merged))
	a.effectiveStatsCache = nil
	a.sortFlows(selected)
	a.clampSelection()
}

// ApplyL7Query merges a REST L7 snapshot using resp.ObservedAt so newer live
// SSE exchanges from the same generation are not wiped by a late query.
func (a *App) ApplyL7Query(resp *api.L7QueryResponse) {
	if resp == nil {
		return
	}
	a.advanceWindow(resp.ObservedAt)
	a.l7.merge(resp.Exchanges, resp.ObservedAt, &a.l7Sel, a.followNewest(ViewL7))
	a.clampSelection()
}

// ApplyDNSQuery merges a REST DNS snapshot using resp.ObservedAt so newer live
// SSE queries from the same generation are not wiped by a late query.
func (a *App) ApplyDNSQuery(resp *api.DNSQueryResponse) {
	if resp == nil {
		return
	}
	a.advanceWindow(resp.ObservedAt)
	a.dns.merge(resp.Queries, resp.ObservedAt, &a.dnsSel, a.followNewest(ViewDNS))
	a.effectiveStatsCache = nil
	a.clampSelection()
}

// ApplyStats updates the current stats snapshot, ignoring older late snapshots.
func (a *App) ApplyStats(resp *api.ObserveStatsResponse) {
	if resp == nil {
		return
	}
	if a.stats != nil && !a.stats.ObservedAt.IsZero() && !resp.ObservedAt.IsZero() && resp.ObservedAt.Before(a.stats.ObservedAt) {
		return
	}
	a.stats = resp
	a.effectiveStatsCache = nil
	if !a.paused {
		a.advanceWindow(resp.ObservedAt)
		a.clampSelection()
	}
	if resp.Generation != 0 {
		a.generation = resp.Generation
	}
}

// ApplyInspectStatus updates cached MITM L7 inspect status.
func (a *App) ApplyInspectStatus(st *api.InspectStatus) {
	if st != nil {
		a.inspectSt = st
	}
}

// ApplyKeylogStatus updates cached TLS keylog status.
func (a *App) ApplyKeylogStatus(st *api.KeylogStatus) {
	if st != nil {
		a.keylogSt = st
	}
}

// ApplyCapabilities updates cached daemon capabilities.
func (a *App) ApplyCapabilities(caps *api.ObserveCapabilities) {
	if caps != nil {
		a.capabilities = caps
		if caps.Generation != 0 {
			a.generation = caps.Generation
		}
	}
}

// ApplyTopology updates the cached live topology snapshot.
func (a *App) ApplyTopology(topo *api.TopologyResponse) {
	if topo == nil {
		return
	}
	if a.topology != nil && !a.topology.ObservedAt.IsZero() && !topo.ObservedAt.IsZero() && topo.ObservedAt.Before(a.topology.ObservedAt) {
		return
	}
	a.topology = topo
	if topo.Generation != 0 {
		a.generation = topo.Generation
	}
}

// ApplyStatus updates cached daemon status snapshot.
func (a *App) ApplyStatus(st *api.StatusSnapshot) {
	if st != nil {
		a.status = st
	}
}

// ApplySelectors updates cached outbound selectors.
func (a *App) ApplySelectors(resp *api.SelectorsResponse) {
	if resp != nil {
		a.selectors = resp
	}
}

// ApplyClientGroups updates cached client groups.
func (a *App) ApplyClientGroups(resp *api.ClientGroups) {
	if resp != nil {
		a.clientGroups = resp
	}
}

// ApplyFreeExplain stores the result of an interactive Explain query.
func (a *App) ApplyFreeExplain(query string, resp *api.ExplainResponse, err error) {
	if err != nil {
		a.SetToast("Explain failed: "+err.Error(), true)
		return
	}
	a.freeExplainQuery = query
	a.freeExplain = resp
	a.closeInspector()
	a.view = ViewControl
	a.ctrlTab = 3
	a.SetToast("Explained: "+query, false)
}

func (a *App) cacheL7Detail(detail *api.L7ExchangeDetail) {
	if detail == nil || detail.Exchange.ID == "" {
		return
	}
	id := detail.Exchange.ID
	if _, exists := a.l7Details[id]; !exists {
		if len(a.l7DetailOrder) >= maxCachedL7Details {
			evict := a.l7DetailOrder[0]
			copy(a.l7DetailOrder, a.l7DetailOrder[1:])
			a.l7DetailOrder[len(a.l7DetailOrder)-1] = id
			delete(a.l7Details, evict)
		} else {
			a.l7DetailOrder = append(a.l7DetailOrder, id)
		}
	}
	cp := *detail
	a.l7Details[id] = &cp
}

// ApplyFlowDetail updates the inspector with a fetched FlowDetailResponse,
// synthesizing local streamed detail when the flow is no longer retained on the daemon.
func (a *App) ApplyFlowDetail(id string, detail *api.FlowDetailResponse, err error) {
	if a.inspFlowID != id {
		return
	}
	a.inspLoading = false
	if err != nil {
		if f, ok := a.flowByID(id); ok {
			a.inspFlow = buildLocalFlowDetail(f, a.l7.newestFirst(), a.dns.newestFirst(), a.flows)
			a.inspLocal = true
			a.inspErr = ""
			return
		}
		a.inspErr = err.Error()
		return
	}
	a.inspErr = ""
	a.inspLocal = false
	a.inspFlow = detail
}

// ApplyFlowExplain updates the inspector with a fetched FlowExplainResponse.
func (a *App) ApplyFlowExplain(id string, explain *api.FlowExplainResponse, err error) {
	if a.inspFlowID != id {
		return
	}
	a.inspLoading = false
	if err != nil {
		a.SetToast("Explain failed: "+err.Error(), true)
		return
	}
	a.inspExplain = explain
	a.inspTab = 1 // Jump to Network & Rule tab to show result immediately.
	a.SetToast("Loaded live routing explain for "+id, false)
}

// ApplyL7Detail updates the inspector with a fetched L7ExchangeDetail,
// falling back to inline streamed L7Detail or summary when the daemon is in zero-retention mode.
func (a *App) ApplyL7Detail(id string, detail *api.L7ExchangeDetail, err error) {
	if a.inspL7ID != id {
		return
	}
	a.inspLoading = false
	if err != nil {
		if cached, ok := a.l7Details[id]; ok {
			a.inspL7 = cached
			a.inspLocal = true
			a.inspErr = ""
			return
		}
		if ex, ok := a.l7.get(id); ok {
			a.inspL7 = &api.L7ExchangeDetail{
				Schema:   api.ObserveSchemaVersion,
				Exchange: ex,
			}
			a.inspLocal = true
			a.inspErr = ""
			return
		}
		a.inspErr = err.Error()
		return
	}
	a.inspErr = ""
	a.inspLocal = false
	a.inspL7 = detail
	a.cacheL7Detail(detail)
}

// ApplyL7Body updates the inspector with a fetched L7BodyResponse.
func (a *App) ApplyL7Body(id string, body *api.L7BodyResponse, err error) {
	if a.inspL7ID != id {
		return
	}
	a.inspLoading = false
	if err != nil {
		a.SetToast("Body fetch failed: "+err.Error(), true)
		return
	}
	a.inspBody = body
	a.l7BodyCache = l7BodyRenderCache{}
	if body == nil || (body.Request == nil && body.Response == nil) {
		a.SetToast("No captured body stored for "+id, false)
		return
	}
	a.SetToast("Loaded captured bodies for "+id, false)
}

// FilterGen returns the current filter/stream generation ID.
func (a *App) FilterGen() uint64 { return a.filterGen }

// NextFilterGen advances the filter generation ID and resets buffered tables,
// live/tombstone tracking, and pause queues from previous generations.
func (a *App) NextFilterGen() uint64 {
	a.filterGen++
	a.windowStart, a.activeSnapshotAt = time.Time{}, time.Time{}
	a.closeInspector()
	a.requestError = ""
	a.flows = nil
	clear(a.flowIndex)
	clear(a.liveFlowAt)
	clear(a.removedFlows)
	a.l7.reset(nil)
	clear(a.l7Details)
	a.l7DetailOrder = a.l7DetailOrder[:0]
	a.dns.reset(nil)
	a.setHistoryWindows()
	a.stats = nil
	a.effectiveStatsCache = nil
	a.topology = nil
	a.pausedEvents = nil
	a.pausedDropped = 0
	a.clampSelection()
	return a.filterGen
}

// AcceptGen reports whether gen matches the active filter generation (0 = untagged).
func (a *App) AcceptGen(gen uint64) bool {
	return gen == 0 || gen == a.filterGen
}

// SetStreamStateForGen updates stream state only if gen matches the active filter generation.
func (a *App) SetStreamStateForGen(gen uint64, st StreamState) bool {
	if !a.AcceptGen(gen) {
		return false
	}
	a.SetStreamState(st)
	return true
}

// ApplyStreamEventForGen applies an SSE event only if gen matches the active filter generation.
func (a *App) ApplyStreamEventForGen(gen uint64, ev api.ObserveStreamEvent) bool {
	if !a.AcceptGen(gen) {
		return false
	}
	a.ApplyStreamEvent(ev)
	return true
}

// ApplyStreamEvent ingests an SSE event (or buffers it while paused).
func (a *App) ApplyStreamEvent(ev api.ObserveStreamEvent) {
	if a.paused {
		// Always update status indicators even while paused.
		if ev.Type == "keylog_status" && ev.KeylogStatus != nil {
			a.keylogSt = ev.KeylogStatus
			return
		}
		if len(a.pausedEvents) < maxPausedEvents {
			a.pausedEvents = append(a.pausedEvents, ev)
		} else {
			a.pausedDropped++
		}
		return
	}
	a.applyEventNow(ev)
}

func (a *App) applyEventNow(ev api.ObserveStreamEvent) {
	a.applyEvent(ev, false)
	a.clampSelection()
}

func (a *App) applyStreamEventDeferred(gen uint64, ev api.ObserveStreamEvent) (applied, flowsDirty bool) {
	if !a.AcceptGen(gen) {
		return false, false
	}
	if a.paused {
		a.ApplyStreamEvent(ev)
		return true, false
	}
	return true, a.applyEvent(ev, true)
}

func (a *App) finishStreamBatch(flowsDirty bool) {
	if a.paused {
		return
	}
	if flowsDirty {
		a.sortFlows(a.selectedFlowID())
	}
	a.clampSelection()
}

func (a *App) applyEvent(ev api.ObserveStreamEvent, deferSort bool) (flowsDirty bool) {
	if ev.Generation != 0 {
		a.generation = ev.Generation
	}
	a.effectiveStatsCache = nil
	switch ev.Type {
	case "flow_open", "flow_update", "flow_close":
		if ev.Flow != nil {
			a.markFlowLive(ev.Flow.ID, liveEventTime(ev.Timestamp, ev.Flow.UpdatedAt))
			a.upsertFlow(*ev.Flow)
			if deferSort {
				flowsDirty = true
			} else {
				a.sortFlows(a.selectedFlowID())
			}
		}
	case "flow_snapshot":
		if !a.activeSnapshotAt.IsZero() && ev.Timestamp.Before(a.activeSnapshotAt) {
			return false
		}
		a.advanceWindow(ev.Timestamp)
		selected := a.selectedFlowID()
		snapIDs := make(map[string]struct{}, len(ev.Flows))
		for _, f := range ev.Flows {
			if a.isFlowRemovedForSnapshot(f.ID, f.UpdatedAt, ev.Timestamp) {
				continue
			}
			snapIDs[f.ID] = struct{}{}
			if idx, ok := a.flowIndex[f.ID]; ok {
				// Preserve newer live updates that arrived after this snapshot record.
				liveTS, isLive := a.liveFlowAt[f.ID]
				if preferExistingFlow(a.flows[idx], f, isLive, liveTS, ev.Timestamp) {
					continue
				}
				a.flows[idx] = f
				continue
			}
			a.flowIndex[f.ID] = len(a.flows)
			a.flows = append(a.flows, f)
		}
		if ev.ActiveComplete {
			a.activeSnapshotAt = ev.Timestamp
			a.flows = slices.DeleteFunc(a.flows, func(f api.FlowRecord) bool {
				if f.State != "active" {
					return false
				}
				if _, inSnap := snapIDs[f.ID]; inSnap {
					return false
				}
				// Preserve active flows whose updates are strictly newer than the snapshot.
				if !ev.Timestamp.IsZero() {
					if f.UpdatedAt.After(ev.Timestamp) {
						return false
					}
					if liveTS, ok := a.liveFlowAt[f.ID]; ok && liveTS.After(ev.Timestamp) {
						return false
					}
				}
				return true
			})
		}
		if deferSort {
			if ev.ActiveComplete {
				a.rebuildFlowIndex(selected)
			}
			flowsDirty = true
		} else {
			a.sortFlows(selected)
		}
	case "flow_batch":
		selected := a.selectedFlowID()
		for _, f := range ev.Flows {
			a.markFlowLive(f.ID, liveEventTime(ev.Timestamp, f.UpdatedAt))
			a.upsertFlow(f)
		}
		for _, id := range ev.RemovedFlowIDs {
			a.markFlowRemoved(id, ev.Timestamp)
			delete(a.flowIndex, id)
		}
		if len(ev.RemovedFlowIDs) > 0 {
			a.flows = slices.DeleteFunc(a.flows, func(f api.FlowRecord) bool {
				_, keep := a.flowIndex[f.ID]
				return !keep
			})
		}
		if deferSort {
			if len(ev.RemovedFlowIDs) > 0 {
				a.rebuildFlowIndex(selected)
			}
			flowsDirty = true
		} else {
			a.sortFlows(selected)
		}
	case "flow_remove":
		if ev.FlowID != "" {
			a.markFlowRemoved(ev.FlowID, ev.Timestamp)
			if idx, ok := a.flowIndex[ev.FlowID]; ok {
				selected := a.selectedFlowID()
				a.flows = slices.Delete(a.flows, idx, idx+1)
				a.rebuildFlowIndex(selected)
			}
		}
	case "l7":
		if ev.L7 != nil {
			if a.l7.put(*ev.L7, ev.Timestamp) && !a.followNewest(ViewL7) {
				a.l7Sel++
			}
			if ev.L7Detail != nil {
				a.cacheL7Detail(ev.L7Detail)
				if a.inspL7ID == ev.L7.ID && a.inspL7 == nil {
					a.inspL7 = a.l7Details[ev.L7.ID]
					a.inspLocal = true
					a.inspLoading = false
					a.inspErr = ""
				}
			}
		}
	case "dns":
		if ev.DNS != nil {
			if a.dns.put(*ev.DNS, ev.Timestamp) && !a.followNewest(ViewDNS) {
				a.dnsSel++
			}
		}
	case "topology":
		if ev.Topology != nil {
			a.ApplyTopology(ev.Topology)
		}
	case "stats":
		if ev.Stats != nil {
			a.ApplyStats(ev.Stats)
		}
	case "keylog_status":
		if ev.KeylogStatus != nil {
			a.keylogSt = ev.KeylogStatus
		}
	case "reload":
		a.SetToast(fmt.Sprintf("Daemon reloaded (gen %d)", ev.Generation), false)
	case "dropped":
		a.droppedTotal += ev.Dropped
		a.SetToast(fmt.Sprintf("Stream dropped %d events under load", ev.Dropped), true)
	}
	return flowsDirty
}

func (a *App) markFlowLive(id string, at time.Time) {
	delete(a.removedFlows, id)
	if prev, ok := a.liveFlowAt[id]; ok && !prev.IsZero() && (at.IsZero() || prev.After(at)) {
		return
	}
	a.liveFlowAt[id] = at
}

func (a *App) markFlowRemoved(id string, at time.Time) {
	delete(a.liveFlowAt, id)
	if len(a.removedFlows) >= maxBufferedFlows {
		clear(a.removedFlows)
	}
	a.removedFlows[id] = at
}

func (a *App) flowByID(id string) (api.FlowRecord, bool) {
	idx, ok := a.flowIndex[id]
	if !ok {
		return api.FlowRecord{}, false
	}
	return a.flows[idx], true
}

func (a *App) upsertFlow(f api.FlowRecord) {
	if idx, ok := a.flowIndex[f.ID]; ok {
		a.flows[idx] = f
		return
	}
	a.flowIndex[f.ID] = len(a.flows)
	a.flows = append(a.flows, f)
}

func (a *App) followNewest(view ViewMode) bool {
	return a.autoFollow && (a.split == SplitNone || a.view != view)
}

func (a *App) selectedFlowID() string {
	if !a.followNewest(ViewFlows) && a.flowSel >= 0 && a.flowSel < len(a.flows) {
		return a.flows[a.flowSel].ID
	}
	return ""
}

// Reconcile late REST pages and SSE updates against the newest server snapshot.
func (a *App) advanceWindow(at time.Time) {
	if at.IsZero() {
		return
	}
	_, duration, _, _, _ := api.NormalizeObserveWindow(a.window)
	if start := at.Add(-duration); duration > 0 && start.After(a.windowStart) {
		a.windowStart = start
		a.setHistoryWindows()
	}
}

func (a *App) setHistoryWindows() {
	since := func(start, end time.Time) time.Time {
		if start.IsZero() && end.IsZero() {
			return a.windowStart
		}
		return start
	}
	a.l7.setWindow(since(a.l7Filter.Since, a.l7Filter.Until), a.l7Filter.Until, &a.l7Sel, a.followNewest(ViewL7))
	a.dns.setWindow(since(a.baseDNSFilter.Since, a.baseDNSFilter.Until), a.baseDNSFilter.Until, &a.dnsSel, a.followNewest(ViewDNS))
	a.effectiveStatsCache = nil
}

func (a *App) sortFlows(selectedID string) {
	if !a.windowStart.IsZero() && a.baseFlowFilter.Since.IsZero() && a.baseFlowFilter.Until.IsZero() {
		a.flows = slices.DeleteFunc(a.flows, func(f api.FlowRecord) bool {
			last := cmp.Or(f.UpdatedAt, f.StartedAt)
			return f.State != "active" && !last.IsZero() && last.Before(a.windowStart)
		})
	}
	desc := a.order != "asc"
	slices.SortStableFunc(a.flows, func(x, y api.FlowRecord) int {
		var c int
		switch a.sortBy {
		case "started_at":
			c = x.StartedAt.Compare(y.StartedAt)
		case "bytes":
			c = cmp.Compare(x.UploadBytes+x.DownloadBytes, y.UploadBytes+y.DownloadBytes)
		case "upload_bytes":
			c = cmp.Compare(x.UploadBytes, y.UploadBytes)
		case "download_bytes":
			c = cmp.Compare(x.DownloadBytes, y.DownloadBytes)
		case "duration_ms":
			c = cmp.Compare(x.DurationMS, y.DurationMS)
		default:
			c = x.UpdatedAt.Compare(y.UpdatedAt)
		}
		if c == 0 {
			c = cmp.Compare(x.FlowID, y.FlowID)
		}
		if desc {
			return -c
		}
		return c
	})
	if len(a.flows) > maxBufferedFlows {
		a.flows = a.flows[:maxBufferedFlows]
	}
	a.rebuildFlowIndex(selectedID)
}

func (a *App) rebuildFlowIndex(selectedID string) {
	clear(a.flowIndex)
	for i, f := range a.flows {
		a.flowIndex[f.ID] = i
	}
	if idx, ok := a.flowIndex[selectedID]; selectedID != "" && ok {
		a.flowSel = idx
	} else if a.followNewest(ViewFlows) {
		a.flowSel, a.flowScroll = 0, 0
	}
	for id := range a.liveFlowAt {
		if _, ok := a.flowIndex[id]; !ok {
			delete(a.liveFlowAt, id)
		}
	}
}

func (a *App) currentListLen() int {
	switch a.view {
	case ViewFlows:
		return len(a.flows)
	case ViewL7:
		return len(a.l7.rows)
	case ViewDNS:
		return len(a.dns.rows)
	case ViewTopology:
		if a.topology == nil {
			return 0
		}
		if topologyTabColumns[a.topoTab%len(topologyTabColumns)].key == "interfaces" {
			return len(a.topology.Interfaces)
		}
		return len(a.topologyFilteredNodes())
	case ViewControl:
		if a.ctrlTab%len(controlTabNames) == 1 {
			return len(a.selectorRows())
		}
		return 0
	default:
		return 0
	}
}

func (a *App) selectedPtr() (*int, *int) {
	switch a.view {
	case ViewFlows:
		return &a.flowSel, &a.flowScroll
	case ViewL7:
		return &a.l7Sel, &a.l7Scroll
	case ViewDNS:
		return &a.dnsSel, &a.dnsScroll
	case ViewTopology:
		return &a.topoSel, &a.topoScroll
	case ViewControl:
		if a.ctrlTab%len(controlTabNames) == 1 {
			return &a.ctrlSel, &a.ctrlScroll
		}
		return nil, nil
	default:
		return nil, nil
	}
}

func (a *App) inspectorTabCount() int {
	switch a.view {
	case ViewFlows, ViewL7:
		return 4
	case ViewDNS:
		return 1
	default:
		return 1
	}
}

func (a *App) clampSelection() {
	if a.inspFlowID != "" || a.inspL7ID != "" {
		_, flowVisible := a.flowIndex[a.inspFlowID]
		_, exchangeVisible := a.l7.slots[a.inspL7ID]
		if !flowVisible && !exchangeVisible {
			a.closeInspector()
		}
	}
	n := a.currentListLen()
	sel, scroll := a.selectedPtr()
	if sel == nil {
		return
	}
	if n == 0 {
		a.closeInspector()
		*sel, *scroll = 0, 0
		return
	}
	*sel = min(max(*sel, 0), n-1)
	page := max(a.lastListRows, 1)
	if *sel < *scroll {
		*scroll = *sel
	} else if *sel >= *scroll+page {
		*scroll = *sel - page + 1
	}
	maxScroll := max(0, n-page)
	*scroll = min(max(*scroll, 0), maxScroll)
}
