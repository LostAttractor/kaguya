// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/pluginhost"
	logrus "github.com/sirupsen/logrus"
)

var dnsSerial atomic.Uint64

type dnsTraceContextKey struct{}

// DNSTraceCollector collects per-plugin execution steps for one observed DNS
// query when Moon DNS observation is active.
type DNSTraceCollector struct {
	mu    sync.Mutex
	steps []api.DNSPluginStep
}

// WithDNSTrace attaches a new DNSTraceCollector to ctx so HandleDNS and
// ObserveDNS record structured plugin steps without overhead on idle queries.
func WithDNSTrace(ctx context.Context) (context.Context, *DNSTraceCollector) {
	c := &DNSTraceCollector{}
	return context.WithValue(ctx, dnsTraceContextKey{}, c), c
}

func dnsTraceFromContext(ctx context.Context) *DNSTraceCollector {
	if ctx == nil {
		return nil
	}
	c, _ := ctx.Value(dnsTraceContextKey{}).(*DNSTraceCollector)
	return c
}

func (c *DNSTraceCollector) reserveStep() int {
	if c == nil {
		return -1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.steps = append(c.steps, api.DNSPluginStep{})
	return len(c.steps) - 1
}

func (c *DNSTraceCollector) recordStep(idx int, step api.DNSPluginStep) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if idx >= 0 && idx < len(c.steps) {
		c.steps[idx] = step
	} else {
		c.steps = append(c.steps, step)
	}
	c.mu.Unlock()
}

// Snapshot returns the recorded plugin steps, unique participating plugin
// instance IDs in execution order, and whether any step mutated or routed the
// query/response.
func (c *DNSTraceCollector) Snapshot() (steps []api.DNSPluginStep, plugins []string, mutated bool) {
	if c == nil {
		return nil, nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, step := range c.steps {
		if step.InstanceID == "" && step.Stage == "" {
			continue
		}
		steps = append(steps, step)
		if step.InstanceID != "" && !slices.Contains(plugins, step.InstanceID) {
			plugins = append(plugins, step.InstanceID)
		}
		switch step.Action {
		case "rewrite_query", "rewrite_response", "local_response", "upstream_select":
			mutated = true
		}
	}
	if len(steps) == 0 {
		return nil, nil, false
	}
	return steps, plugins, mutated
}

type dnsStep struct {
	inst                  Instance
	collector             *DNSTraceCollector
	tr                    *plugin.TraceRecorder
	slot                  int
	started               time.Time
	hostStage, traceStage string
}

func beginDNSStep(inst Instance, collector *DNSTraceCollector, hostStage, traceStage string) dnsStep {
	s := dnsStep{inst: inst, collector: collector, slot: -1, started: time.Now(), hostStage: hostStage, traceStage: traceStage}
	inst.stats().Begin()
	if collector != nil {
		s.tr = plugin.NewTraceRecorder()
		s.slot = collector.reserveStep()
	}
	return s
}

func (s *dnsStep) bind(ex *plugin.DNSExchange) *plugin.DNSExchange {
	logger := s.inst.logger()
	stepEx := ex.WithStep(logger, s.tr)
	if stepEx != nil && stepEx.Client != nil {
		stepEx.Client = wrapPluginHTTPClient(stepEx.Client, s.inst.ID, logger, s.tr)
	}
	return stepEx
}

func (s *dnsStep) finish(dur time.Duration, action, outcome, upstream string, err error) {
	s.inst.stats().End()
	s.inst.recordDNSStep(s.collector, s.slot, s.tr, s.hostStage, s.traceStage, dur, action, outcome, upstream, err)
}

func (i Instance) recordDNSStep(collector *DNSTraceCollector, slot int, tr *plugin.TraceRecorder, hostStage, traceStage string, dur time.Duration, action, outcome, upstream string, err error) {
	i.stats().Record(hostStage, outcome, dur)
	if collector == nil {
		return
	}
	snap := tr.Snapshot()
	var errText string
	if err != nil {
		errText = diagnosticError(err)
	}
	collector.recordStep(slot, api.DNSPluginStep{
		InstanceID: i.ID, Type: i.Type, Stage: traceStage, DurationMS: durationMS(dur),
		Action: action, Rule: snap.Rule, Reason: snap.Reason, Outcome: snap.Outcome,
		Upstream: upstream, Attributes: snap.Attributes, Events: toAPITraceEvents(snap.Events), Error: errText,
	})
}

// HandleDNS shares the plugin lifecycle with HTTP. The terminal is the core's
// transparent relay; protocol-aware upstream querying belongs to plugins.
func (h *Host) HandleDNS(ctx context.Context, request *plugin.DNSExchange, terminal plugin.DNSHandler, finalize func(*plugin.DNSResponse) error) (*plugin.DNSResponse, error) {
	admission, err := h.Admit()
	if err != nil {
		return nil, err
	}
	defer admission.Release()
	return admission.HandleDNS(ctx, request, terminal, finalize)
}

func (a *Admission) HandleDNS(ctx context.Context, request *plugin.DNSExchange, terminal plugin.DNSHandler, finalize func(*plugin.DNSResponse) error) (*plugin.DNSResponse, error) {
	h := a.host
	if h == nil {
		response, err := terminal(ctx, request)
		if err == nil && response != nil {
			err = finalize(response)
		}
		return response, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(h.forceContext, cancel)
	defer stop()
	collector := dnsTraceFromContext(ctx)
	// An unchanged plugin instance can be shared with a new DNS chain. Results
	// derived by plugins, including in observers invoked by the finalizer, stay
	// separate per chain; raw upstream answers do not depend on it.
	scoped := h.bindDNSExchange(request, collector)
	relay := terminal
	terminal = func(ctx context.Context, query *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		return query.ExchangeUpstream(ctx, plugin.DNSUpstream{Network: query.Network, Address: query.Destination}, relay)
	}
	for i := len(h.instances) - 1; i >= 0; i-- {
		instance := h.instances[i]
		if instance.Plugin == nil || instance.Plugin.DNS == nil || !instance.matchesDNS(scoped.DNSPacket) {
			continue
		}
		next, mw, inst := terminal, instance.Plugin.DNS, instance
		terminal = func(ctx context.Context, query *plugin.DNSExchange) (resp *plugin.DNSResponse, err error) {
			step := beginDNSStep(inst, collector, pluginhost.StageDNS, "middleware")
			var (
				nextMu             sync.Mutex
				calledNext         bool
				nextStart, nextEnd time.Time
				firstResult        [1]dnsNextResult
				nextResults        = firstResult[:0]
				beforePacket       = query.DNSPacket
				beforeDest         = query.Destination
				beforeServerAssign = query.ServerAssigned
			)
			wrappedNext := func(nextCtx context.Context, nextQuery *plugin.DNSExchange) (*plugin.DNSResponse, error) {
				start := time.Now()
				mutated := nextQuery != nil && (!beforePacket.Equal(nextQuery.DNSPacket) ||
					nextQuery.Destination != beforeDest ||
					nextQuery.ServerAssigned != beforeServerAssign)
				nextMu.Lock()
				if !calledNext {
					calledNext, nextStart = true, start
				}
				nextMu.Unlock()
				r, nextErr := next(nextCtx, nextQuery)
				end := time.Now()
				nextMu.Lock()
				if end.After(nextEnd) {
					nextEnd = end
				}
				if r != nil {
					nextResults = append(nextResults, dnsNextResult{response: r, packet: r.DNSPacket, queryMutated: mutated})
				}
				nextMu.Unlock()
				return r, nextErr
			}
			defer func() {
				nextMu.Lock()
				called, start, end, results := calledNext, nextStart, nextEnd, nextResults
				nextMu.Unlock()
				dur := selfDuration(step.started, start, end, called)
				if r := recover(); r != nil {
					step.finish(dur, "error", pluginhost.OutcomeError, "", pluginPanicError(r))
					panic(r)
				}
				action, outcome := classifyDNSMiddlewareStep(called, results, resp, err)
				var upstream string
				if resp != nil && (!called || action == "upstream_select") {
					upstream = resp.Origin
				}
				step.finish(dur, action, outcome, upstream, err)
			}()
			return mw(ctx, step.bind(query), wrappedNext)
		}
	}
	response, err := terminal(ctx, scoped)
	if err == nil && response != nil {
		err = finalize(response)
	}
	return response, err
}

type dnsNextResult struct {
	response     *plugin.DNSResponse
	packet       plugin.DNSPacket
	queryMutated bool
}

func classifyDNSMiddlewareStep(calledNext bool, results []dnsNextResult, resp *plugin.DNSResponse, err error) (string, string) {
	if err != nil {
		return "error", pluginhost.OutcomeError
	}
	if !calledNext {
		if resp != nil && (resp.Protocol != "" || resp.Outbound != "" || resp.Cached || strings.Contains(resp.Origin, "://")) {
			return "upstream_select", pluginhost.OutcomeRewrite
		}
		if resp != nil {
			return "local_response", pluginhost.OutcomeLocalResponse
		}
		return "pass", pluginhost.OutcomePass
	}
	if resp != nil {
		// A middleware can consult several candidates and deliver just one.
		idx := slices.IndexFunc(results, func(result dnsNextResult) bool { return result.response == resp })
		if idx < 0 {
			idx = slices.IndexFunc(results, func(result dnsNextResult) bool { return result.packet.Equal(resp.DNSPacket) })
			if idx < 0 {
				return "rewrite_response", pluginhost.OutcomeRewrite
			}
		} else if !results[idx].packet.Equal(resp.DNSPacket) {
			return "rewrite_response", pluginhost.OutcomeRewrite
		}
		if results[idx].queryMutated {
			return "rewrite_query", pluginhost.OutcomeRewrite
		}
	}
	return "pass", pluginhost.OutcomePass
}

func (h *Host) selectDNSCaches(packet plugin.DNSPacket) []plugin.DNSUpstreamCache {
	return h.selectDNSCachesWithTrace(packet, nil)
}

func (h *Host) selectDNSCachesWithTrace(packet plugin.DNSPacket, collector *DNSTraceCollector) []plugin.DNSUpstreamCache {
	var selected []plugin.DNSUpstreamCache
	for _, instance := range h.dnsCaches {
		if instance.Plugin == nil || instance.Plugin.DNSCache == nil || !instance.matchesDNS(packet) {
			continue
		}
		var tr *plugin.TraceRecorder
		if collector != nil {
			tr = plugin.NewTraceRecorder()
		}
		selected = append(selected, &instrumentedDNSCache{
			inst: instance, cache: instance.Plugin.DNSCache, collector: collector, recorder: tr,
		})
	}
	return selected
}

type instrumentedDNSCache struct {
	inst      *Instance
	cache     plugin.DNSUpstreamCache
	collector *DNSTraceCollector
	recorder  *plugin.TraceRecorder
	mu        sync.Mutex
	dur       time.Duration
	upstream  string
}

func (c *instrumentedDNSCache) stepExchange(req *plugin.DNSExchange) *plugin.DNSExchange {
	if req == nil || (c.inst.logger() == nil && c.recorder == nil) {
		return req
	}
	return req.WithStep(c.inst.logger(), c.recorder)
}

func (c *instrumentedDNSCache) begin() func() {
	stats := c.inst.stats()
	stats.Begin()
	started := time.Now()
	return func() {
		stats.End()
		c.mu.Lock()
		c.dur += time.Since(started)
		c.mu.Unlock()
	}
}

func (c *instrumentedDNSCache) LookupDNSUpstream(req *plugin.DNSExchange) *plugin.DNSResponse {
	defer c.begin()()
	resp := c.cache.LookupDNSUpstream(c.stepExchange(req))
	c.mu.Lock()
	if resp != nil && resp.Origin != "" {
		c.upstream = resp.Origin
	} else if c.upstream == "" && req != nil && req.Upstream != "" {
		c.upstream = req.Upstream
	}
	c.mu.Unlock()
	return resp
}

func (c *instrumentedDNSCache) StoreDNSUpstream(req *plugin.DNSExchange, resp *plugin.DNSResponse) *plugin.DNSResponse {
	defer c.begin()()
	return c.cache.StoreDNSUpstream(c.stepExchange(req), resp)
}

func (c *instrumentedDNSCache) RecordDNSUpstream(req *plugin.DNSExchange, hit bool) {
	started := time.Now()
	c.cache.RecordDNSUpstream(c.stepExchange(req), hit)
	elapsed := time.Since(started)
	c.mu.Lock()
	totalDur, upstream := c.dur+elapsed, c.upstream
	c.mu.Unlock()
	outcome, action := pluginhost.OutcomeMiss, "cache_miss"
	if hit {
		outcome, action = pluginhost.OutcomeHit, "cache_hit"
	}
	c.inst.recordDNSStep(c.collector, -1, c.recorder, pluginhost.StageDNSCache, "cache", totalDur, action, outcome, upstream, nil)
}

func (i Instance) matchesDNS(packet plugin.DNSPacket) bool {
	for _, scope := range i.plan.DNS {
		if scope.MatchPacket(packet) {
			return true
		}
	}
	return false
}

func (i Instance) logger() *logrus.Entry {
	if i.owner != nil {
		return i.owner.Logger()
	}
	return nil
}

func (i Instance) stats() *pluginhost.Stats {
	if i.owner != nil {
		return i.owner.Stats
	}
	return nil
}

func (h *Host) bindDNSExchange(request *plugin.DNSExchange, collector *DNSTraceCollector) *plugin.DNSExchange {
	if request == nil {
		return nil
	}
	var resolve func(context.Context, *plugin.DNSExchange, []string) (*plugin.DNSResponse, error)
	for _, instance := range h.instances {
		if instance.Plugin == nil || instance.Plugin.DNSResolver == nil {
			continue
		}
		resolverInst, resolverFn := instance, instance.Plugin.DNSResolver
		resolve = func(ctx context.Context, query *plugin.DNSExchange, servers []string) (resp *plugin.DNSResponse, err error) {
			step := beginDNSStep(resolverInst, collector, pluginhost.StageDNSResolver, "resolver")
			defer func() {
				dur := time.Since(step.started)
				if r := recover(); r != nil {
					step.finish(dur, "error", pluginhost.OutcomeError, "", pluginPanicError(r))
					panic(r)
				}
				action, outcome, upstream := "upstream_select", pluginhost.OutcomeOK, ""
				if err != nil {
					action, outcome = "error", pluginhost.OutcomeError
				}
				if resp != nil {
					upstream = resp.Origin
				}
				step.finish(dur, action, outcome, upstream, err)
			}()
			return resolverFn(ctx, step.bind(query), servers)
		}
		break
	}
	var selectCaches func(plugin.DNSPacket) []plugin.DNSUpstreamCache
	if len(h.dnsCaches) != 0 {
		if collector == nil {
			selectCaches = h.selectDNSCaches
		} else {
			selectCaches = func(packet plugin.DNSPacket) []plugin.DNSUpstreamCache {
				return h.selectDNSCachesWithTrace(packet, collector)
			}
		}
	}
	return request.WithHostHooks(h.dnsChain, resolve, selectCaches)
}

// ObserveDNS must be called from HandleDNS's finalizer, under its admission.
// Observers declaring non-empty Plan.DNS scopes receive only matching queries.
func (h *Host) ObserveDNS(ctx context.Context, request *plugin.DNSExchange, response *plugin.DNSResponse) {
	if h == nil {
		return
	}
	collector := dnsTraceFromContext(ctx)
	for _, instance := range h.instances {
		if instance.Plugin == nil || instance.Plugin.DNSObserver == nil {
			continue
		}
		if len(instance.plan.DNS) != 0 && !instance.matchesDNS(request.DNSPacket) {
			continue
		}
		h.invokeDNSObserver(ctx, instance, request, response, collector)
	}
}

func (h *Host) invokeDNSObserver(ctx context.Context, instance Instance, request *plugin.DNSExchange, response *plugin.DNSResponse, collector *DNSTraceCollector) {
	step := beginDNSStep(instance, collector, pluginhost.StageDNSObserver, "observer")
	defer func() {
		dur := time.Since(step.started)
		if r := recover(); r != nil {
			step.finish(dur, "error", pluginhost.OutcomeError, "", pluginPanicError(r))
			panic(r)
		}
		step.finish(dur, "observe", pluginhost.OutcomeOK, "", nil)
	}()
	var respCopy *plugin.DNSResponse
	if response != nil {
		respCopy = response.Copy()
	}
	instance.Plugin.DNSObserver(ctx, step.bind(h.bindDNSExchange(request, collector)), respCopy)
}

func durationMS(d time.Duration) float64 {
	return max(0, float64(d)/float64(time.Millisecond))
}

func toAPITraceEvents(events []plugin.TraceEvent) []api.PluginTraceEvent {
	if len(events) == 0 {
		return nil
	}
	out := make([]api.PluginTraceEvent, len(events))
	for i, ev := range events {
		out[i] = api.PluginTraceEvent{Name: ev.Name, OffsetMS: ev.OffsetMs, Attributes: ev.Attributes}
	}
	return out
}

// UseDNSAddress reports whether a proxied flow to host dials its DNS address
// instead of sending the sniffed name.
func (h *Host) UseDNSAddress(host string) bool {
	admission, err := h.Admit()
	if err != nil {
		return false
	}
	defer admission.Release()
	return admission.UseDNSAddress(host)
}

func (a *Admission) UseDNSAddress(host string) bool {
	if a.host == nil {
		return false
	}
	for _, instance := range a.host.instances {
		if instance.Plugin != nil && instance.Plugin.DNSAddressPolicy != nil {
			if use, applicable := instance.Plugin.DNSAddressPolicy(host); applicable {
				return use
			}
		}
	}
	return false
}
