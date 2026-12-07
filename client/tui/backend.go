// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"context"
	"io"

	"github.com/LostAttractor/kaguya/api"
	apiclient "github.com/LostAttractor/kaguya/api/client"
)

// ViewMode selects the primary TUI workspace tab.
type ViewMode uint8

const (
	ViewFlows ViewMode = iota
	ViewL7
	ViewDNS
	ViewStats
	ViewTopology
	ViewControl
)

func (v ViewMode) RequiresObserve() bool {
	return v != ViewControl
}

func (v ViewMode) Name() string {
	switch v {
	case ViewFlows:
		return "Flows"
	case ViewL7:
		return "L7 HTTP"
	case ViewDNS:
		return "DNS"
	case ViewStats:
		return "Stats"
	case ViewTopology:
		return "Topology"
	case ViewControl:
		return "Control"
	default:
		return "Flows"
	}
}

// SplitMode controls inspector pane layout.
type SplitMode uint8

const (
	SplitNone SplitMode = iota
	SplitBottom
	SplitRight
	SplitFull
)

// FocusPane identifies which pane receives scroll/navigation keys.
type FocusPane uint8

const (
	FocusList FocusPane = iota
	FocusInspector
)

// InputMode identifies whether a prompt/overlay is capturing keystrokes.
type InputMode uint8

const (
	InputNormal InputMode = iota
	InputQuickFilter
	InputExprFilter
	InputExportPrompt
	InputExplainPrompt
	InputHelp
)

// StreamState describes live SSE connectivity.
type StreamState uint8

const (
	StreamConnecting StreamState = iota
	StreamLive
	StreamPaused
	StreamReconnecting
	StreamFailed
	StreamIdle
)

// Config configures a Moon interactive TUI session.
type Config struct {
	Endpoint       string
	InitialView    ViewMode
	FlowFilter     api.FlowFilter
	FlowQueryLimit int
	L7Filter       api.L7Filter
	DNSFilter      api.DNSFilter
	Window         string
	SortBy         string
	Order          string
	Color          bool
}

// Backend abstracts the Moon HTTP/SSE client so the TUI is testable without a daemon.
type Backend interface {
	StreamObserve(ctx context.Context, req api.ObserveStreamRequest, lastEventID string) (EventStream, error)
	QueryFlows(ctx context.Context, req api.FlowQueryRequest) (*api.FlowQueryResponse, error)
	Flow(ctx context.Context, id string) (*api.FlowDetailResponse, error)
	ExplainFlow(ctx context.Context, id string, req *api.FlowExplainRequest) (*api.FlowExplainResponse, error)
	QueryL7(ctx context.Context, req api.L7QueryRequest) (*api.L7QueryResponse, error)
	L7Exchange(ctx context.Context, id string) (*api.L7ExchangeDetail, error)
	L7Body(ctx context.Context, id string) (*api.L7BodyResponse, error)
	QueryDNS(ctx context.Context, req api.DNSQueryRequest) (*api.DNSQueryResponse, error)
	ObserveStats(ctx context.Context, req api.ObserveStatsRequest) (*api.ObserveStatsResponse, error)
	InspectStatus(ctx context.Context) (*api.InspectStatus, error)
	UpdateInspect(ctx context.Context, cfg api.InspectUpdateRequest) (*api.InspectStatus, error)
	KeylogStatus(ctx context.Context) (*api.KeylogStatus, error)
	UpdateKeylog(ctx context.Context, req api.KeylogUpdateRequest) (*api.KeylogStatus, error)
	ObserveCapabilities(ctx context.Context) (*api.ObserveCapabilities, error)
	ExportL7(ctx context.Context, req *api.L7ExportRequest, out io.Writer) error
}

// ControlBackend is an optional extension implemented by ClientBackend that
// exposes topology, runtime observe settings, routing diagnostics, and daemon
// control actions (status, selectors, client groups, operations).
type ControlBackend interface {
	ObserveTopology(ctx context.Context, req api.TopologyRequest) (*api.TopologyResponse, error)
	UpdateObserveSettings(ctx context.Context, req api.ObserveSettingsRequest) (*api.ObserveCapabilities, error)
	ClearFlows(ctx context.Context) (*api.FlowClearResponse, error)
	Explain(ctx context.Context, req api.ExplainRequest, self bool) (*api.ExplainResponse, error)
	Status(ctx context.Context) (*api.StatusSnapshot, error)
	Selectors(ctx context.Context) (*api.SelectorsResponse, error)
	SelectNode(ctx context.Context, group, nodeID string) (*api.SelectorState, error)
	ResetSelector(ctx context.Context, group string) (*api.SelectorState, error)
	ClientGroups(ctx context.Context) (*api.ClientGroups, error)
	SubmitOperation(ctx context.Context, req api.OperationRequest) (*api.Operation, error)
	RefreshResources(ctx context.Context) (*api.Operation, error)
}

// EventStream reads ObserveStreamEvents from an SSE stream.
type EventStream interface {
	Next() (api.ObserveStreamEvent, error)
	LastEventID() string
	Close() error
}

// ClientBackend adapts *apiclient.Client to Backend.
type ClientBackend struct {
	Client *apiclient.Client
}

func (b ClientBackend) StreamObserve(ctx context.Context, req api.ObserveStreamRequest, lastEventID string) (EventStream, error) {
	return b.Client.StreamObserveWithLastID(ctx, req, lastEventID)
}
func (b ClientBackend) QueryFlows(ctx context.Context, req api.FlowQueryRequest) (*api.FlowQueryResponse, error) {
	return b.Client.QueryFlows(ctx, req)
}
func (b ClientBackend) Flow(ctx context.Context, id string) (*api.FlowDetailResponse, error) {
	return b.Client.Flow(ctx, id)
}
func (b ClientBackend) ExplainFlow(ctx context.Context, id string, req *api.FlowExplainRequest) (*api.FlowExplainResponse, error) {
	return b.Client.ExplainFlow(ctx, id, req)
}
func (b ClientBackend) QueryL7(ctx context.Context, req api.L7QueryRequest) (*api.L7QueryResponse, error) {
	return b.Client.QueryL7(ctx, req)
}
func (b ClientBackend) L7Exchange(ctx context.Context, id string) (*api.L7ExchangeDetail, error) {
	return b.Client.L7Exchange(ctx, id)
}
func (b ClientBackend) L7Body(ctx context.Context, id string) (*api.L7BodyResponse, error) {
	return b.Client.L7Body(ctx, id)
}
func (b ClientBackend) QueryDNS(ctx context.Context, req api.DNSQueryRequest) (*api.DNSQueryResponse, error) {
	return b.Client.QueryDNS(ctx, req)
}
func (b ClientBackend) ObserveStats(ctx context.Context, req api.ObserveStatsRequest) (*api.ObserveStatsResponse, error) {
	return b.Client.ObserveStats(ctx, req)
}
func (b ClientBackend) InspectStatus(ctx context.Context) (*api.InspectStatus, error) {
	return b.Client.InspectStatus(ctx)
}
func (b ClientBackend) UpdateInspect(ctx context.Context, cfg api.InspectUpdateRequest) (*api.InspectStatus, error) {
	return b.Client.UpdateInspect(ctx, cfg)
}
func (b ClientBackend) KeylogStatus(ctx context.Context) (*api.KeylogStatus, error) {
	return b.Client.KeylogStatus(ctx)
}
func (b ClientBackend) UpdateKeylog(ctx context.Context, req api.KeylogUpdateRequest) (*api.KeylogStatus, error) {
	return b.Client.UpdateKeylog(ctx, req)
}
func (b ClientBackend) ObserveCapabilities(ctx context.Context) (*api.ObserveCapabilities, error) {
	return b.Client.ObserveCapabilities(ctx)
}
func (b ClientBackend) ExportL7(ctx context.Context, req *api.L7ExportRequest, out io.Writer) error {
	return b.Client.ExportL7(ctx, req, out)
}
func (b ClientBackend) ObserveTopology(ctx context.Context, req api.TopologyRequest) (*api.TopologyResponse, error) {
	return b.Client.ObserveTopology(ctx, req)
}
func (b ClientBackend) UpdateObserveSettings(ctx context.Context, req api.ObserveSettingsRequest) (*api.ObserveCapabilities, error) {
	return b.Client.UpdateObserveSettings(ctx, req)
}
func (b ClientBackend) ClearFlows(ctx context.Context) (*api.FlowClearResponse, error) {
	return b.Client.ClearFlows(ctx)
}
func (b ClientBackend) Explain(ctx context.Context, req api.ExplainRequest, self bool) (*api.ExplainResponse, error) {
	return b.Client.Explain(ctx, req, self)
}
func (b ClientBackend) Status(ctx context.Context) (*api.StatusSnapshot, error) {
	return b.Client.Status(ctx)
}
func (b ClientBackend) Selectors(ctx context.Context) (*api.SelectorsResponse, error) {
	return b.Client.Selectors(ctx)
}
func (b ClientBackend) SelectNode(ctx context.Context, group, nodeID string) (*api.SelectorState, error) {
	return b.Client.SelectNode(ctx, group, nodeID)
}
func (b ClientBackend) ResetSelector(ctx context.Context, group string) (*api.SelectorState, error) {
	return b.Client.ResetSelector(ctx, group)
}
func (b ClientBackend) ClientGroups(ctx context.Context) (*api.ClientGroups, error) {
	return b.Client.ClientGroups(ctx)
}
func (b ClientBackend) SubmitOperation(ctx context.Context, req api.OperationRequest) (*api.Operation, error) {
	return b.Client.SubmitOperation(ctx, req)
}
func (b ClientBackend) RefreshResources(ctx context.Context) (*api.Operation, error) {
	return b.Client.RefreshResources(ctx)
}

// ActionKind tells the event loop what async side-effect a keypress requested.
type ActionKind uint8

const (
	ActionNone ActionKind = iota
	ActionQuit
	ActionResubscribe
	ActionLoadFlowDetail
	ActionLoadFlowExplain
	ActionLoadL7Detail
	ActionLoadL7Body
	ActionToggleInspect
	ActionToggleKeylog
	ActionInspectHost
	ActionExport
	ActionRefreshAll
	ActionToggleKernelEvents
	ActionCycleHistorySize
	ActionClearServerFlows
	ActionRefreshControl
	ActionSelectNode
	ActionResetSelector
	ActionReloadConfig
	ActionRefreshResources
	ActionFreeExplain
)

// ExportSnapshot freezes the active view, filters, and local records at the
// exact moment the user confirms an export so subsequent tab switches or edits
// cannot race with or corrupt the in-flight export.
type ExportSnapshot struct {
	Path  string
	View  ViewMode
	Flows []api.FlowRecord
	L7Req *api.L7ExportRequest
	DNS   []api.DNSQueryRecord
	Stats *api.ObserveStatsResponse
}

// Action describes a requested async side effect from App.HandleKey.
type Action struct {
	Kind       ActionKind
	Target     string
	Arg        string
	Export     *ExportSnapshot
	ExplainReq *api.ExplainRequest
}
