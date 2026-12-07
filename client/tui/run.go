// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/LostAttractor/kaguya/api"
	apiclient "github.com/LostAttractor/kaguya/api/client"
)

type asyncMsg struct {
	gen   uint64
	ctx   context.Context
	apply func(*App)
}

func (m asyncMsg) current(app *App) bool {
	return app.AcceptGen(m.gen) && m.ctx.Err() == nil
}

type streamMsg struct {
	gen uint64
	ev  api.ObserveStreamEvent
}

type stateMsg struct {
	gen uint64
	st  StreamState
	err error
}

func isClientError(err error) bool {
	apiErr, ok := errors.AsType[*apiclient.Error](err)
	return ok && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500
}

func refreshResult[T any](resp *T, err error, apply func(*App, *T)) func(*App) {
	return func(a *App) {
		if err == nil {
			apply(a, resp)
		} else if isClientError(err) {
			if a.streamState != StreamFailed {
				a.requestError = err.Error()
			}
		} else {
			a.SetToast(err.Error(), true)
		}
	}
}

// Run opens the terminal in raw alt-screen mode and executes the interactive
// Moon console until the user quits or ctx is canceled.
func Run(ctx context.Context, in io.Reader, out io.Writer, backend Backend, cfg Config) error {
	termSess, err := openTerminal(in, out)
	if err != nil {
		return err
	}
	defer termSess.Close()

	w, h := termSess.Size()
	screen := NewScreen(w, h, cfg.Color)
	app := NewApp(cfg)

	runCtx, cancel := context.WithCancel(ctx)

	keyCh := make(chan KeyEvent, 64)
	stopKeys, err := startTerminalKeys(runCtx, in.(*os.File), keyCh)
	if err != nil {
		cancel()
		return err
	}
	defer func() {
		cancel()
		stopKeys()
	}()

	msgCh := make(chan asyncMsg, 256)
	streamCh := make(chan streamMsg, 256)
	stateCh := make(chan stateMsg, 16)

	var streamMu sync.Mutex
	var streamCancel context.CancelFunc

	stopStream := func() {
		streamMu.Lock()
		if streamCancel != nil {
			streamCancel()
			streamCancel = nil
		}
		streamMu.Unlock()
	}

	startStream := func(gen uint64) {
		streamMu.Lock()
		if streamCancel != nil {
			streamCancel()
			streamCancel = nil
		}
		req := app.StreamRequest()
		if len(req.Channels) == 0 {
			streamMu.Unlock()
			app.SetStreamStateForGen(gen, StreamIdle)
			return
		}
		subCtx, subCancel := context.WithCancel(runCtx)
		streamCancel = subCancel
		streamMu.Unlock()

		go runStreamLoop(subCtx, gen, backend, req, streamCh, stateCh)
	}

	dispatchContext := func(ctx context.Context, gen uint64, fn func(context.Context) func(*App)) {
		go func() {
			apply := fn(ctx)
			if apply == nil {
				return
			}
			select {
			case msgCh <- asyncMsg{gen: gen, ctx: ctx, apply: apply}:
			case <-ctx.Done():
			}
		}()
	}

	dispatch := func(gen uint64, fn func(context.Context) func(*App)) {
		dispatchContext(runCtx, gen, fn)
	}

	var historyCtx context.Context
	var cancelHistory context.CancelFunc
	var historyPending bool
	refreshHistory := func(gen uint64) {
		if cancelHistory != nil {
			cancelHistory()
		}
		historyPending = app.paused
		if historyPending {
			return
		}
		if app.view != ViewL7 && app.view != ViewDNS {
			return
		}
		historyCtx, cancelHistory = context.WithCancel(runCtx)
		if app.view == ViewL7 {
			l7Req := api.L7QueryRequest{Filter: app.EffectiveL7Filter(), Limit: 200}
			dispatchContext(historyCtx, gen, func(c context.Context) func(*App) {
				resp, err := backend.QueryL7(c, l7Req)
				return refreshResult(resp, err, (*App).ApplyL7Query)
			})
		}
		if app.view == ViewDNS {
			dnsReq := api.DNSQueryRequest{Filter: app.EffectiveDNSFilter(), Limit: 200}
			dispatchContext(historyCtx, gen, func(c context.Context) func(*App) {
				resp, err := backend.QueryDNS(c, dnsReq)
				return refreshResult(resp, err, (*App).ApplyDNSQuery)
			})
		}
	}

	ctrlBackend, hasControl := backend.(ControlBackend)

	refreshControl := func(gen uint64) {
		if !hasControl {
			return
		}
		dispatch(gen, func(c context.Context) func(*App) {
			st, err := ctrlBackend.Status(c)
			return refreshResult(st, err, (*App).ApplyStatus)
		})
		dispatch(gen, func(c context.Context) func(*App) {
			sel, err := ctrlBackend.Selectors(c)
			return refreshResult(sel, err, (*App).ApplySelectors)
		})
		dispatch(gen, func(c context.Context) func(*App) {
			cg, err := ctrlBackend.ClientGroups(c)
			return refreshResult(cg, err, (*App).ApplyClientGroups)
		})
	}

	// Best-effort read-only observe status metadata (does not trigger flow collection).
	refreshObserveMeta := func(gen uint64, silent bool) {
		ignoreOrApply := func(apply func(*App), err error) func(*App) {
			if err != nil && silent {
				return nil
			}
			return apply
		}
		dispatch(gen, func(c context.Context) func(*App) {
			st, err := backend.InspectStatus(c)
			return ignoreOrApply(refreshResult(st, err, (*App).ApplyInspectStatus), err)
		})
		dispatch(gen, func(c context.Context) func(*App) {
			st, err := backend.KeylogStatus(c)
			return ignoreOrApply(refreshResult(st, err, (*App).ApplyKeylogStatus), err)
		})
		dispatch(gen, func(c context.Context) func(*App) {
			caps, err := backend.ObserveCapabilities(c)
			return ignoreOrApply(refreshResult(caps, err, (*App).ApplyCapabilities), err)
		})
	}

	// refreshView fetches only the endpoints required by the active workspace tab,
	// avoiding loading Observe flows/topology/stats/L7/DNS when viewing Control.
	refreshView := func(gen uint64) {
		switch app.view {
		case ViewControl:
			refreshControl(gen)
			refreshObserveMeta(gen, true)
		case ViewFlows:
			flowReq := api.FlowQueryRequest{
				Filter: app.EffectiveFlowFilter(),
				SortBy: app.sortBy,
				Order:  app.order,
				Limit:  cmp.Or(cfg.FlowQueryLimit, 200),
			}
			dispatch(gen, func(c context.Context) func(*App) {
				resp, err := backend.QueryFlows(c, flowReq)
				return refreshResult(resp, err, (*App).ApplyFlowQuery)
			})
			refreshObserveMeta(gen, false)
		case ViewL7, ViewDNS:
			// SSE only replays flows; history is loaded by stateCh once subscribed
			// (or if stream startup fails) so live events are not missed in between.
			refreshObserveMeta(gen, false)
		case ViewStats:
			statsReq := api.ObserveStatsRequest{Window: app.window, TopK: 10, Filter: app.EffectiveFlowFilter()}
			dispatch(gen, func(c context.Context) func(*App) {
				resp, err := backend.ObserveStats(c, statsReq)
				return refreshResult(resp, err, (*App).ApplyStats)
			})
			refreshObserveMeta(gen, false)
		case ViewTopology:
			if hasControl {
				topoReq := api.TopologyRequest{Window: app.window, Filter: app.EffectiveFlowFilter()}
				dispatch(gen, func(c context.Context) func(*App) {
					resp, err := ctrlBackend.ObserveTopology(c, topoReq)
					return refreshResult(resp, err, (*App).ApplyTopology)
				})
			}
			refreshObserveMeta(gen, false)
		}
	}

	reloadGeneration := func() {
		gen := app.NextFilterGen()
		if cancelHistory != nil {
			cancelHistory()
		}
		historyPending = false
		if app.view.RequiresObserve() {
			app.SetStreamStateForGen(gen, StreamConnecting)
		} else {
			app.SetStreamStateForGen(gen, StreamIdle)
		}
		refreshView(gen)
		startStream(gen)
	}

	executeAction := func(act Action) bool {
		switch act.Kind {
		case ActionQuit:
			return true
		case ActionResubscribe:
			reloadGeneration()
		case ActionRefreshAll:
			screen.Invalidate()
			reloadGeneration()
		case ActionLoadFlowExplain:
			id := act.Target
			localFlow, hasLocalFlow := app.flowByID(id)
			var localL7 []api.L7Exchange
			if hasLocalFlow {
				localL7 = app.l7.newestFirst()
			}
			dispatch(app.FilterGen(), func(c context.Context) func(*App) {
				resp, err := backend.ExplainFlow(c, id, &api.FlowExplainRequest{Detail: "predicates"})
				if err != nil && hasLocalFlow && hasControl {
					if apiErr, ok := errors.AsType[*apiclient.Error](err); ok && apiErr.StatusCode == 404 {
						req := buildExplainRequestFromFlow(localFlow, localL7)
						if fallback, fErr := ctrlBackend.Explain(c, req, false); fErr == nil && fallback != nil {
							var origGen uint32
							if localFlow.Rule != nil {
								origGen = localFlow.Rule.Generation
							}
							resp = &api.FlowExplainResponse{
								Schema:             api.ObserveSchemaVersion,
								FlowID:             localFlow.ID,
								OriginalGeneration: origGen,
								CurrentGeneration:  fallback.Generation,
								Drifted:            origGen != 0 && fallback.Generation != 0 && origGen != fallback.Generation,
								OriginalRule:       localFlow.Rule,
								Flow:               localFlow,
								Explain:            fallback,
							}
							err = nil
						}
					}
				}
				return func(a *App) { a.ApplyFlowExplain(id, resp, err) }
			})
			if app.inspFlow != nil {
				break
			}
			fallthrough
		case ActionLoadFlowDetail:
			id := act.Target
			dispatch(app.FilterGen(), func(c context.Context) func(*App) {
				resp, err := backend.Flow(c, id)
				return func(a *App) { a.ApplyFlowDetail(id, resp, err) }
			})
		case ActionLoadL7Body:
			id := act.Target
			dispatch(app.FilterGen(), func(c context.Context) func(*App) {
				resp, err := backend.L7Body(c, id)
				return func(a *App) { a.ApplyL7Body(id, resp, err) }
			})
			if app.inspL7 != nil {
				break
			}
			fallthrough
		case ActionLoadL7Detail:
			id := act.Target
			dispatch(app.FilterGen(), func(c context.Context) func(*App) {
				resp, err := backend.L7Exchange(c, id)
				return func(a *App) { a.ApplyL7Detail(id, resp, err) }
			})
		case ActionToggleInspect:
			next := true
			if app.inspectSt != nil && app.inspectSt.Config.Enabled {
				next = false
			}
			dispatch(0, func(c context.Context) func(*App) {
				st, err := backend.UpdateInspect(c, api.InspectUpdateRequest{Enabled: new(next)})
				return func(a *App) {
					if err != nil {
						a.SetToast("Inspect toggle failed: "+err.Error(), true)
						return
					}
					a.ApplyInspectStatus(st)
					switch {
					case st.Active:
						a.SetToast("MITM L7 inspect enabled", false)
					case st.Config.Enabled:
						a.SetToast("MITM L7 inspect enabled (MITM disabled)", true)
					default:
						a.SetToast("MITM L7 inspect disabled", false)
					}
				}
			})
		case ActionInspectHost:
			host := act.Target
			dispatch(0, func(c context.Context) func(*App) {
				st, err := backend.UpdateInspect(c, api.InspectUpdateRequest{
					Enabled:  new(true),
					AddHosts: []string{host},
				})
				return func(a *App) {
					if err != nil {
						a.SetToast("Inspect host failed: "+err.Error(), true)
						return
					}
					a.ApplyInspectStatus(st)
					if st.Active {
						a.SetToast("Enabled MITM L7 inspect for "+host, false)
					} else {
						a.SetToast("Added "+host+" to L7 inspect (MITM disabled)", true)
					}
				}
			})
		case ActionExport:
			snap := act.Export
			if snap == nil {
				return false
			}
			dispatch(0, func(c context.Context) func(*App) {
				err := ExecuteExport(c, snap, backend)
				return func(a *App) {
					if err != nil {
						a.SetToast("Export failed: "+err.Error(), true)
						return
					}
					a.SetToast("Exported to "+snap.Path, false)
				}
			})
		case ActionToggleKeylog:
			next := true
			if app.keylogSt != nil && app.keylogSt.Enabled {
				next = false
			}
			dispatch(0, func(c context.Context) func(*App) {
				st, err := backend.UpdateKeylog(c, api.KeylogUpdateRequest{Enabled: new(next)})
				return func(a *App) {
					if err != nil {
						a.SetToast("Keylog toggle failed: "+err.Error(), true)
						return
					}
					a.ApplyKeylogStatus(st)
					if st.Enabled {
						a.SetToast("TLS keylog capture enabled", false)
					} else {
						a.SetToast("TLS keylog capture disabled", false)
					}
				}
			})
		case ActionToggleKernelEvents:
			if !hasControl {
				app.SetToast("Kernel flow toggle unavailable on this backend", true)
				return false
			}
			next := true
			if app.capabilities != nil && app.capabilities.KernelFlowEventsConfigured {
				next = false
			}
			dispatch(0, func(c context.Context) func(*App) {
				caps, err := ctrlBackend.UpdateObserveSettings(c, api.ObserveSettingsRequest{KernelFlowEvents: new(next)})
				return func(a *App) {
					if err != nil {
						a.SetToast("Kernel flow events update failed: "+err.Error(), true)
						return
					}
					a.ApplyCapabilities(caps)
					if caps.KernelFlowEventsEnabled {
						a.SetToast("Kernel flow events enabled", false)
					} else if caps.KernelFlowEventsConfigured {
						a.SetToast("Kernel flow events configured (waiting for reader)", false)
					} else {
						a.SetToast("Kernel flow events disabled", false)
					}
				}
			})
		case ActionCycleHistorySize:
			if !hasControl {
				app.SetToast("Ring buffer control unavailable on this backend", true)
				return false
			}
			cur := 0
			if app.capabilities != nil {
				cur = app.capabilities.FlowHistorySize
			}
			presets := []int{0, 2048, 8192, 32768}
			next := presets[0]
			for _, p := range presets {
				if p > cur {
					next = p
					break
				}
			}
			dispatch(0, func(c context.Context) func(*App) {
				caps, err := ctrlBackend.UpdateObserveSettings(c, api.ObserveSettingsRequest{FlowHistorySize: new(next)})
				return func(a *App) {
					if err != nil {
						a.SetToast("Ring buffer resize failed: "+err.Error(), true)
						return
					}
					a.ApplyCapabilities(caps)
					if caps.FlowHistorySize == 0 {
						a.SetToast("Ring buffer: 0 (Pure Streaming mode)", false)
					} else {
						a.SetToast(fmt.Sprintf("Ring buffer: %d flows (+ Live Stream)", caps.FlowHistorySize), false)
					}
				}
			})
		case ActionClearServerFlows:
			if !hasControl {
				app.SetToast("Clear router history unavailable on this backend", true)
				return false
			}
			dispatch(0, func(c context.Context) func(*App) {
				resp, err := ctrlBackend.ClearFlows(c)
				return func(a *App) {
					if err != nil {
						a.SetToast("Clear router history failed: "+err.Error(), true)
						return
					}
					a.SetToast(fmt.Sprintf("Cleared router history (%d flows, %d DNS)", resp.ClearedFlows, resp.ClearedDNS), false)
				}
			})
		case ActionRefreshControl:
			if !app.view.RequiresObserve() {
				stopStream()
				if cancelHistory != nil {
					cancelHistory()
				}
				historyPending = false
				gen := app.NextFilterGen()
				app.SetStreamStateForGen(gen, StreamIdle)
			}
			refreshControl(0)
			refreshObserveMeta(0, true)
		case ActionSelectNode:
			if !hasControl {
				return false
			}
			group, nodeID := act.Target, act.Arg
			dispatch(0, func(c context.Context) func(*App) {
				_, err := ctrlBackend.SelectNode(c, group, nodeID)
				if err != nil {
					return func(a *App) { a.SetToast("Select node failed: "+err.Error(), true) }
				}
				sel, _ := ctrlBackend.Selectors(c)
				return func(a *App) {
					a.ApplySelectors(sel)
					a.SetToast("Selected node in "+group, false)
				}
			})
		case ActionResetSelector:
			if !hasControl {
				return false
			}
			group := act.Target
			dispatch(0, func(c context.Context) func(*App) {
				_, err := ctrlBackend.ResetSelector(c, group)
				if err != nil {
					return func(a *App) { a.SetToast("Reset selector failed: "+err.Error(), true) }
				}
				sel, _ := ctrlBackend.Selectors(c)
				return func(a *App) {
					a.ApplySelectors(sel)
					a.SetToast("Reset override for "+group, false)
				}
			})
		case ActionReloadConfig:
			if !hasControl {
				return false
			}
			dispatch(0, func(c context.Context) func(*App) {
				op, err := ctrlBackend.SubmitOperation(c, api.OperationRequest{Kind: "reload"})
				return func(a *App) {
					if err != nil {
						a.SetToast("Reload failed: "+err.Error(), true)
						return
					}
					a.SetToast("Queued config reload (op "+op.ID+")", false)
				}
			})
		case ActionRefreshResources:
			if !hasControl {
				return false
			}
			dispatch(0, func(c context.Context) func(*App) {
				op, err := ctrlBackend.RefreshResources(c)
				return func(a *App) {
					if err != nil {
						a.SetToast("Resource refresh failed: "+err.Error(), true)
						return
					}
					a.SetToast("Queued resource refresh (op "+op.ID+")", false)
				}
			})
		case ActionFreeExplain:
			if !hasControl || act.ExplainReq == nil {
				app.SetToast("Explain unavailable on this backend", true)
				return false
			}
			query, req := act.Target, *act.ExplainReq
			dispatch(0, func(c context.Context) func(*App) {
				resp, err := ctrlBackend.Explain(c, req, false)
				return func(a *App) { a.ApplyFreeExplain(query, resp, err) }
			})
		}
		return false
	}

	initGen := app.FilterGen()
	refreshView(initGen)
	startStream(initGen)

	// Coalesce high-rate traffic frames to ~30fps, and refresh lightweight status
	// every 2s while on the Control view without opening an Observe stream.
	renderTicker := time.NewTicker(33 * time.Millisecond)
	defer renderTicker.Stop()
	controlTicker := time.NewTicker(2 * time.Second)
	defer controlTicker.Stop()

	app.Render(screen)
	if err := screen.Flush(out); err != nil {
		return err
	}
	dirty := false

	for {
		select {
		case <-runCtx.Done():
			return nil
		case <-termSess.ResizeCh():
			nw, nh := termSess.Size()
			screen.Resize(nw, nh)
			dirty = true
		case ev, ok := <-keyCh:
			if !ok {
				return nil
			}
			prevView := app.view
			act := app.HandleKey(ev)
			if app.view != prevView && act.Kind != ActionResubscribe && act.Kind != ActionRefreshAll && act.Kind != ActionRefreshControl {
				reloadGeneration()
			}
			if executeAction(act) {
				return nil
			}
			if historyPending && !app.paused {
				refreshHistory(app.FilterGen())
			}
			app.Render(screen)
			if err := screen.Flush(out); err != nil {
				return err
			}
			dirty = false
		case msg := <-msgCh:
			if msg.current(app) {
				if msg.ctx == historyCtx && app.paused {
					historyPending = true
					continue
				}
				msg.apply(app)
				dirty = true
			}
		case st := <-stateCh:
			// SSE only replays flows. Load DNS/L7 after subscribing, or once if startup fails.
			loadHistory := app.streamState == StreamConnecting || st.st == StreamLive
			if app.SetStreamStateForGen(st.gen, st.st) {
				if loadHistory {
					refreshHistory(st.gen)
				}
				if st.err != nil {
					app.requestError = st.err.Error()
				}
				dirty = true
			}
		case ev := <-streamCh:
			applied, flowsDirty := app.applyStreamEventDeferred(ev.gen, ev.ev)
			if applied {
				dirty = true
			}
			// Drain up to 64 queued stream events in one batch and sort flows once.
		drain:
			for range 64 {
				select {
				case more := <-streamCh:
					a, fd := app.applyStreamEventDeferred(more.gen, more.ev)
					if a {
						dirty = true
					}
					flowsDirty = flowsDirty || fd
				default:
					break drain
				}
			}
			if dirty {
				app.finishStreamBatch(flowsDirty)
			}
		case <-controlTicker.C:
			if app.view == ViewControl && hasControl && !app.paused {
				dispatch(0, func(c context.Context) func(*App) {
					st, err := ctrlBackend.Status(c)
					return refreshResult(st, err, (*App).ApplyStatus)
				})
			}
		case now := <-renderTicker.C:
			if app.ExpireToast(now) {
				dirty = true
			}
			if dirty {
				app.Render(screen)
				if err := screen.Flush(out); err != nil {
					return err
				}
				dirty = false
			}
		}
	}
}

func runStreamLoop(ctx context.Context, gen uint64, backend Backend, req api.ObserveStreamRequest, out chan<- streamMsg, stateCh chan<- stateMsg) {
	backoff := 250 * time.Millisecond
	lastID := ""
	for {
		if ctx.Err() != nil {
			return
		}
		stream, err := backend.StreamObserve(ctx, req, lastID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if isClientError(err) {
				select {
				case stateCh <- stateMsg{gen: gen, st: StreamFailed, err: err}:
				case <-ctx.Done():
				}
				return
			}
			select {
			case stateCh <- stateMsg{gen: gen, st: StreamReconnecting}:
			case <-ctx.Done():
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 5*time.Second)
			continue
		}
		select {
		case stateCh <- stateMsg{gen: gen, st: StreamLive}:
		case <-ctx.Done():
			_ = stream.Close()
			return
		}
		receivedEvent := false
		for {
			ev, err := stream.Next()
			if err != nil {
				if id := stream.LastEventID(); id != "" {
					lastID = id
				}
				_ = stream.Close()
				if ctx.Err() != nil {
					return
				}
				select {
				case stateCh <- stateMsg{gen: gen, st: StreamReconnecting}:
				default:
				}
				break
			}
			if !receivedEvent {
				receivedEvent = true
				backoff = 250 * time.Millisecond
			}
			if id := stream.LastEventID(); id != "" {
				lastID = id
			}
			select {
			case out <- streamMsg{gen: gen, ev: ev}:
			case <-ctx.Done():
				_ = stream.Close()
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}

// ExecuteExport writes a snapshotted TUI export atomically via a same-directory
// mode-0600 temp file and rename, preserving any existing destination file on error.
func ExecuteExport(ctx context.Context, snap *ExportSnapshot, backend Backend) error {
	if snap == nil || snap.Path == "" {
		return fmt.Errorf("export path is required")
	}
	switch snap.View {
	case ViewFlows, ViewL7, ViewDNS, ViewStats:
	default:
		return fmt.Errorf("export is not supported for %s view", snap.View.Name())
	}
	clean := filepath.Clean(snap.Path)
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".csv":
		if snap.View != ViewFlows {
			return fmt.Errorf("CSV export is only available for flows")
		}
	case ".har":
		if snap.View != ViewL7 {
			return fmt.Errorf("HAR export is only available for L7 exchanges")
		}
	}
	dir := filepath.Dir(clean)
	tmp, err := os.CreateTemp(dir, ".kaguya-export-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		return err
	}

	writeJSONLine := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = tmp.Write(append(b, '\n'))
		return err
	}

	switch snap.View {
	case ViewFlows:
		format := "jsonl"
		if strings.EqualFold(filepath.Ext(snap.Path), ".csv") {
			format = "csv"
		}
		if err := api.WriteFlowRecords(ctx, tmp, snap.Flows, format); err != nil {
			return err
		}
	case ViewL7:
		if backend == nil {
			return fmt.Errorf("export backend unavailable")
		}
		if err := backend.ExportL7(ctx, snap.L7Req, tmp); err != nil {
			return err
		}
	case ViewDNS:
		for _, rec := range snap.DNS {
			if err := writeJSONLine(rec); err != nil {
				return err
			}
		}
	case ViewStats:
		if snap.Stats != nil {
			if err := writeJSONLine(snap.Stats); err != nil {
				return err
			}
		}
	}

	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, clean); err != nil {
		return err
	}
	renamed = true
	return nil
}
