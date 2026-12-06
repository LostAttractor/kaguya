// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package plugin defines protocol-independent plugin lifecycle, explicit
// capabilities, unified HTTP/DNS exchanges, and host observability primitives.
package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"reflect"

	"github.com/LostAttractor/kaguya/client/plugincli"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
	"github.com/prometheus/client_golang/prometheus"
	logrus "github.com/sirupsen/logrus"
)

// SourceOrigin comes only from verified ingress, never inferred from a MAC, IP or PID.
type SourceOrigin uint8

const (
	SourceUnknown SourceOrigin = iota
	SourceLocal
	SourceLAN
)

// Flow retains the original captured Source/Destination tuple. Host/Port identify
// the incoming authority admitted before middleware; H2/H3 fronting can select a
// different business host on the same connection. It is not proof of TLS identity.
type Flow struct {
	Host                string
	Port                uint16
	Source, Destination netip.AddrPort
	// SourceMAC is the original kernel ingress identity, or zero for callers
	// without LAN metadata. It is independent of per-destination IP selection.
	SourceMAC    [6]byte
	SourceOrigin SourceOrigin
}

// HTTPHandler handles one intercepted HTTP request/response exchange.
type HTTPHandler func(context.Context, *HTTPExchange) (*HTTPResponse, error)

// HTTPMiddleware intercepts an HTTP exchange and may call next synchronously,
// mutate request/response, return a local response, or abort/fail.
type HTTPMiddleware func(context.Context, *HTTPExchange, HTTPHandler) (*HTTPResponse, error)

// DestinationRewrite changes the destination before flow controls and routing,
// keeping the original port unless Port is nonzero. Applies to direct and proxy.
// Filter uses ordinary routing predicates; To contains at least one target IP.
type DestinationRewrite struct {
	Filter  []*config_parser.Function
	To      []netip.Addr
	Port    uint16
	Sources []config_parser.RuleSource
}

// DestinationRewrites is ordered: the first matching predicate wins.
// The rewritten target is routed without recursively evaluating destination rules.
type DestinationRewrites []DestinationRewrite

// Plan is immutable after preparation; the host takes ownership without copying it.
type Plan struct {
	// RequiredOutbounds keeps auxiliary-request policies loaded without adding routing or capture rules.
	RequiredOutbounds   []string
	DNS                 []DNSScope
	HTTP                []HTTPScope
	Destinations        DestinationRewrites
	EarlyRoutes, Routes []*config_parser.RoutingRule
}

// IsZero reports whether p declares no host effects.
func (p Plan) IsZero() bool {
	return len(p.RequiredOutbounds) == 0 && len(p.DNS) == 0 && len(p.HTTP) == 0 &&
		len(p.Destinations) == 0 && len(p.EarlyRoutes) == 0 && len(p.Routes) == 0
}

// MergePlans preserves declaration order without modifying its read-only inputs.
func MergePlans(plans ...Plan) Plan {
	var merged Plan
	for _, plan := range plans {
		merged.RequiredOutbounds = append(merged.RequiredOutbounds, plan.RequiredOutbounds...)
		merged.DNS = append(merged.DNS, plan.DNS...)
		merged.HTTP = append(merged.HTTP, plan.HTTP...)
		merged.Destinations = append(merged.Destinations, plan.Destinations...)
		merged.EarlyRoutes = append(merged.EarlyRoutes, plan.EarlyRoutes...)
		merged.Routes = append(merged.Routes, plan.Routes...)
	}
	return merged
}

// HTTPScope couples an interception scope with its routing effect. Requests
// are processed before routing unless the plugin declares that it preserves
// the target and cannot answer locally. Effects cannot expand the scope.
type HTTPScope struct {
	Scope
	PreserveRoute bool
}

// Instance explicitly declares every runtime capability provided by a live
// plugin instance. Unused capabilities remain nil.
type Instance struct {
	// HTTP handles matched HTTP exchanges directly. Set either HTTP or BindHTTP, not both.
	HTTP HTTPMiddleware
	// BindHTTP optionally pre-binds per-connection/per-authority middleware (for
	// example, filtering a large module list once per admitted host/port).
	BindHTTP func(Flow) HTTPMiddleware

	DNS              DNSMiddleware
	DNSCache         DNSUpstreamCache
	DNSObserver      DNSObserver
	DNSResolver      DNSResolver
	DNSAddressPolicy DNSAddressPolicy

	// Worker runs once after activation; errors are logged and mark worker state
	// failed. It must honor ctx cancellation and join its goroutines before returning.
	Worker func(context.Context) error
	// Actions handles admin-gated RPCs routed to POST /api/plugins/{instance}/actions/{action...}.
	Actions ActionHandler
	// Report returns a JSON-serializable status snapshot (excluding credentials).
	Report func() any
	// Health optionally reports degraded or failed plugin health to status views.
	Health func() HealthStatus

	ExplainHTTP     func(context.Context, HTTPExplainRequest) HTTPExplanation
	ExplainDNS      func(context.Context, DNSExplainRequest) DNSExplanation
	ExplainDNSCache func(context.Context, DNSCacheExplainRequest) DNSCacheExplanation

	// Metrics optionally exports domain-specific Prometheus collectors,
	// auto-registered onto the instance's prefixed registry.
	Metrics prometheus.Collector
	// Close releases instance resources after worker exit and host drain.
	Close func() error

	// State optionally holds a plugin-private handle (for example, to update
	// metadata in Prepared.Commit when an instance is reused across reloads).
	// The host never inspects State.
	State any
}

// InstanceState extracts a typed plugin-private handle stored in inst.State.
func InstanceState[T any](inst *Instance) (T, bool) {
	var zero T
	if inst == nil {
		return zero, false
	}
	val, ok := inst.State.(T)
	return val, ok
}

// HasHTTP reports whether the instance implements HTTP middleware.
func (i *Instance) HasHTTP() bool {
	return i != nil && (i.HTTP != nil || i.BindHTTP != nil)
}

// HasDNS reports whether the instance implements any DNS capability.
func (i *Instance) HasDNS() bool {
	return i != nil && (i.DNS != nil || i.DNSCache != nil || i.DNSObserver != nil || i.DNSResolver != nil || i.DNSAddressPolicy != nil)
}

// HTTPMiddlewareFor returns the HTTPMiddleware bound to flow, or nil when the
// instance provides no HTTP capability.
func (i *Instance) HTTPMiddlewareFor(flow Flow) HTTPMiddleware {
	if i == nil {
		return nil
	}
	if i.BindHTTP != nil {
		return i.BindHTTP(flow)
	}
	return i.HTTP
}

// Capabilities returns the sorted canonical names of all non-nil capabilities on i.
func (i *Instance) Capabilities() []string {
	if i == nil {
		return nil
	}
	entries := [...]struct {
		ok   bool
		name string
	}{
		{i.Actions != nil, "actions"},
		{i.DNS != nil, "dns"},
		{i.DNSAddressPolicy != nil, "dns_address_policy"},
		{i.DNSCache != nil, "dns_cache"},
		{i.DNSObserver != nil, "dns_observer"},
		{i.DNSResolver != nil, "dns_resolver"},
		{i.ExplainDNS != nil, "explain_dns"},
		{i.ExplainDNSCache != nil, "explain_dns_cache"},
		{i.ExplainHTTP != nil, "explain_http"},
		{i.Health != nil, "health"},
		{i.HasHTTP(), "http"},
		{i.Metrics != nil, "metrics"},
		{i.Report != nil, "report"},
		{i.Worker != nil, "worker"},
	}
	var caps []string
	for _, e := range entries {
		if e.ok {
			caps = append(caps, e.name)
		}
	}
	return caps
}

// Validate checks internal consistency of i and verifies that declared scopes
// in plan are backed by matching runtime capabilities.
func (i *Instance) Validate(plan Plan) error {
	if i == nil {
		return errors.New("plugin: instance is nil")
	}
	if i.HTTP != nil && i.BindHTTP != nil {
		return errors.New("plugin: Instance must set either HTTP or BindHTTP, not both")
	}
	if len(plan.HTTP) > 0 && !i.HasHTTP() {
		return errors.New("plugin: Plan.HTTP requires Instance.HTTP or Instance.BindHTTP")
	}
	if len(plan.DNS) > 0 && !i.HasDNS() {
		return errors.New("plugin: Plan.DNS requires at least one DNS capability")
	}
	return nil
}

type Spec struct {
	ID, Type string
	Config   *config_parser.Section
}

// BuildFunc constructs a live plugin Instance using host RuntimeServices.
type BuildFunc func(ctx context.Context, services RuntimeServices) (*Instance, error)

// PrepareFunc loads and validates external inputs during resource preparation.
type PrepareFunc func(ctx context.Context, services ResourceServices) (Prepared, error)

// Definition is the compile-time entry point exported as `var Plugin plugin.Definition`.
// Commands is optional and must not initialize runtime resources or perform I/O.
type Definition struct {
	// Configure parses and validates Spec.Config without I/O, workers or
	// mutations to Spec.Config.
	Configure func(Spec) (Configured, error)
	// Commands optionally registers CLI subcommands mounted under `kaguya plugins <type>`.
	Commands plugincli.CommandBuilder
}

// StaticOptions configures a plugin whose Plan depends only on parsed config
// (no remote/external resource loading phase).
type StaticOptions struct {
	Config    any
	Equal     func(other any) bool
	Preflight func(ctx context.Context) error
	Plan      Plan
	Build     BuildFunc
}

// ResourceOptions configures a plugin that loads external inputs (modules,
// scripts, geodata) during Prepare before returning Prepared{Key, Plan, Build, Commit}.
type ResourceOptions struct {
	Config    any
	Equal     func(other any) bool
	Preflight func(ctx context.Context) error
	Prepare   PrepareFunc
}

// Configured holds validated, immutable plugin configuration (no I/O or live handles).
// Construct values via Static or WithResources so static and resource modes are
// mutually exclusive by construction.
type Configured struct {
	mode      configuredMode
	config    any
	equal     func(other any) bool
	preflight func(ctx context.Context) error
	plan      Plan
	build     BuildFunc
	prepare   PrepareFunc
}

type configuredMode uint8

const (
	modeInvalid configuredMode = iota
	modeStatic
	modeResource
)

// Static constructs a static-mode Configured value.
func Static(opts StaticOptions) Configured {
	return Configured{
		mode:      modeStatic,
		config:    opts.Config,
		equal:     opts.Equal,
		preflight: opts.Preflight,
		plan:      opts.Plan,
		build:     opts.Build,
	}
}

// WithResources constructs a resource-loading Configured value.
func WithResources(opts ResourceOptions) Configured {
	return Configured{
		mode:      modeResource,
		config:    opts.Config,
		equal:     opts.Equal,
		preflight: opts.Preflight,
		prepare:   opts.Prepare,
	}
}

// Validate verifies that c was constructed via Static or WithResources with its
// required constructor callback populated.
func (c Configured) Validate() error {
	switch c.mode {
	case modeStatic:
		if c.build == nil {
			return errors.New("Static configuration requires a non-nil Build function")
		}
		return nil
	case modeResource:
		if c.prepare == nil {
			return errors.New("WithResources configuration requires a non-nil Prepare function")
		}
		return nil
	default:
		return errors.New("Configured must be constructed via plugin.Static or plugin.WithResources")
	}
}

func (c Configured) IsResourceMode() bool                       { return c.mode == modeResource }
func (c Configured) ConfigValue() any                           { return c.config }
func (c Configured) HasCustomEqual() bool                       { return c.equal != nil }
func (c Configured) PreflightFunc() func(context.Context) error { return c.preflight }
func (c Configured) StaticPlan() Plan                           { return c.plan }
func (c Configured) BuildFunc() BuildFunc                       { return c.build }
func (c Configured) PrepareFunc() PrepareFunc                   { return c.prepare }

// ConfigEqual compares prev against next using c's Equal callback if set, or reflect.DeepEqual.
func (c Configured) ConfigEqual(prev, next any) bool {
	if c.equal != nil {
		return c.equal(prev)
	}
	return reflect.DeepEqual(prev, next)
}

// Prepared holds validated, immutable external inputs (no workers, open handles,
// or retained preparation contexts).
type Prepared struct {
	// Key identifies all validated external inputs affecting the instance or Plan.
	Key string
	// Plan declares all static effects before Build runs.
	Plan Plan
	// Build constructs a live instance from the prepared inputs captured by this closure.
	Build BuildFunc
	// Commit optionally publishes candidate-local metadata to target after the
	// candidate is accepted, including when Key is unchanged and target is reused.
	// It must be safe alongside requests/reports and perform no I/O.
	Commit func(*Instance) error
}

// ResourceServices is supplied during Prepare only.
// Callers must not retain HTTPClient or the preparation context after Prepare returns.
type ResourceServices struct {
	BaseDir          string
	ResourceCacheDir string
	Logger           *logrus.Entry
	HTTPClient       *http.Client
}

// NetworkLink is a host-independent summary of a network interface.
type NetworkLink struct {
	Index        int
	Name         string
	MasterIndex  int
	Flags        net.Flags
	HardwareAddr net.HardwareAddr
}

// InterfaceMonitor is a borrowed host event source. Plugins own NewScope results
// and close those scopes, never the monitor itself.
type InterfaceMonitor interface {
	NewScope() InterfaceScope
}

// InterfaceScope owns one plugin instance's interface subscriptions.
// Closing it unregisters callbacks and joins in-flight deliveries.
type InterfaceScope interface {
	NameByIndex(index int) string
	MatchingLinks(patterns []string) []NetworkLink
	RegisterSync(name string, initial func(NetworkLink) error, added, removed func(NetworkLink)) error
	RegisterWithPatternSync(pattern string, initial func(NetworkLink) error, added, removed func(NetworkLink)) error
	SetChangeCallback(func())
	SetResetCallback(func())
	Close() error
}

// SharedStates leases reload-independent state within one base directory, plugin
// type and instance. Keys must identify compatible state, including its storage
// path when configurable. The builder only allocates memory: it must not perform
// I/O or start workers. Restore persisted state lazily after activation instead.
//
// Each successful Acquire returns an idempotent release. Plugins must release
// every lease, including on factory failure, and must not call the state's Close
// directly. The last release closes the state; a failed Close must leave it usable
// for another lease and a later Close retry. Acquiring the same key waits for a
// pending build or Close, honoring ctx cancellation; unrelated keys do not wait.
// The host rejects new leases at shutdown and closes remaining states after all
// plugins have stopped. Standalone factories may use private state instead.
type SharedStates interface {
	Acquire(context.Context, string, func() (io.Closer, error)) (io.Closer, func() error, error)
}

// AcquireSharedState acquires a typed reload-independent state from states.
// When states is nil (e.g., standalone tests), it builds a private instance and
// returns its Close method as the release function.
func AcquireSharedState[T io.Closer](ctx context.Context, states SharedStates, key string, build func() (T, error)) (T, func() error, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, nil, err
	}
	if states == nil {
		value, err := build()
		if err != nil {
			return zero, nil, err
		}
		return value, value.Close, nil
	}
	raw, release, err := states.Acquire(ctx, key, func() (io.Closer, error) {
		return build()
	})
	if err != nil {
		return zero, nil, err
	}
	typed, ok := raw.(T)
	if !ok {
		return zero, nil, errors.Join(fmt.Errorf("plugin: shared state %q has type %T, want %T", key, raw, zero), release())
	}
	return typed, release, nil
}

// DeviceService provides host-verified identities and MITM-enabled devices across reloads.
// Identify returns a zero MAC for unverified direct clients; MITMEnabled returns a detached, deduplicated snapshot.
type DeviceService interface {
	Identify(context.Context, netip.Addr, [6]byte) [6]byte
	MITMEnabled(context.Context) ([][6]byte, error)
}

// GeoIPService provides concurrency-safe runtime IP geolocation and ASN lookups.
// A canceled context stops the caller from waiting for database initialization.
type GeoIPService interface {
	LookupCountry(ctx context.Context, addr netip.Addr) string
	LookupASN(ctx context.Context, addr netip.Addr) (uint32, string)
}

// TLSKeyLogService supplies optional NSS TLS keylog writers for named legs
// (for example, "dns_upstream"). Implementations should be comparable pointers
// so pluginhost reload reuse tracks identity accurately.
type TLSKeyLogService interface {
	KeyLogWriter(leg string) io.Writer
}

type tlsKeyLogFunc struct {
	fn func(leg string) io.Writer
}

func (f *tlsKeyLogFunc) KeyLogWriter(leg string) io.Writer {
	if f == nil || f.fn == nil {
		return nil
	}
	return f.fn(leg)
}

// NewTLSKeyLogFunc wraps a keylog lookup function as a comparable TLSKeyLogService.
func NewTLSKeyLogFunc(fn func(leg string) io.Writer) TLSKeyLogService {
	if fn == nil {
		return nil
	}
	return &tlsKeyLogFunc{fn: fn}
}

// RuntimeServices is provided by the host when constructing a live plugin instance.
// Logger is non-nil and includes plugin_instance. HTTPClient is the daemon's
// long-lived routed client for background Worker runs.
type RuntimeServices struct {
	BaseDir string
	// DataDir is a host-validated per-instance directory under BaseDir for
	// plugins managing custom disk files outside the 8 MiB Storage limit.
	// Empty when BaseDir is empty. Not created eagerly by the host.
	DataDir      string
	Logger       *logrus.Entry
	HTTPClient   *http.Client
	BodyMemory   *membuffer.Budget
	Storage      Storage
	SharedStates SharedStates
	Interfaces   InterfaceMonitor
	Devices      DeviceService
	GeoIP        GeoIPService
	Metrics      prometheus.Registerer
	// Outcomes records plugin-domain (operation, outcome) counts into a single
	// atomic table exported to both Prometheus and PluginInstanceStatus.
	Outcomes  *OutcomeRecorder
	TLSKeyLog TLSKeyLogService
}

func noAutoRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// IsolatedHTTPClient returns a shallow copy of s.HTTPClient with Jar cleared
// and automatic redirect following disabled (http.ErrUseLastResponse), while
// preserving the host's routed Transport and Timeout.
func (s RuntimeServices) IsolatedHTTPClient() *http.Client {
	if s.HTTPClient == nil {
		return &http.Client{CheckRedirect: noAutoRedirect}
	}
	copied := *s.HTTPClient
	copied.Jar = nil
	copied.CheckRedirect = noAutoRedirect
	return &copied
}
