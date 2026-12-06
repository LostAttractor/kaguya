// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/pluginhost"
	dns "github.com/miekg/dns"
)

func httpDemoInstance(id, host string, fn plugin.HTTPMiddleware) Instance {
	return Instance{
		ID: id, Type: "demo",
		Plugin: &plugin.Instance{HTTP: fn},
		Plan:   plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope(host)}}},
	}
}

func TestHTTPScopeEnforcementAndTraceRecorder(t *testing.T) {
	authority, _ := http3TestAuthority(t)
	var (
		matchedCalls, otherCalls    int
		sawScope                    string
		sawLoggerID, sawConn, sawID any
		sawTracing                  bool
	)
	obs := newTestFlowObserver(false)
	host := testHost(t, Options{Authority: authority, Observer: obs},
		httpDemoInstance("api-rewriter", "api.example.com", func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			matchedCalls++
			sawScope, sawTracing = ex.MatchedScope, ex.Tracing()
			logger := ex.Logger()
			sawLoggerID, sawConn, sawID = logger.Data["plugin_instance"], logger.Data["connection_id"], logger.Data["request_id"]
			ex.Trace().SetRule("rewrite_api")
			ex.Trace().SetReason("matched_api_path")
			ex.Trace().SetOutcome("rewritten")
			ex.Trace().SetAttr("route", "items")
			ex.Trace().SetAttr("api_token", "super-secret")
			ex.Trace().Event("rule_eval", plugin.TraceAttr{Key: "stage", Value: "request"})
			ex.Request.Head.URL.Path = "/api/items"
			ex.Request.Head.Header.Set("X-Rewritten", "1")
			return next(ctx, ex)
		}),
		httpDemoInstance("other-only", "other.example.com", func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			otherCalls++
			return next(ctx, ex)
		}),
	)
	handler := host.handlerForFlow("https", plugin.Flow{Host: "api.example.com", Port: 443}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response("ok"), nil
	}), http.DefaultClient)

	// 1. Observer idle: scope enforced, zero tracing, lazy logger binds connection_id & request_id.
	w := httptest.NewRecorder()
	idleReq := httptest.NewRequest(http.MethodGet, "https://api.example.com/v1", nil)
	handler.ServeHTTP(w, idleReq.WithContext(plugin.WithIDs(idleReq.Context(), "conn-42", "")))
	if w.Code != http.StatusOK || matchedCalls != 1 || otherCalls != 0 {
		t.Fatalf("idle status=%d matched=%d other=%d", w.Code, matchedCalls, otherCalls)
	}
	if sawScope != "api.example.com" || sawLoggerID != "api-rewriter" || sawConn != "conn-42" || sawID == "" || sawID == nil || sawTracing {
		t.Fatalf("idle binding: scope=%q logger=%v conn=%v req=%v tracing=%v", sawScope, sawLoggerID, sawConn, sawID, sawTracing)
	}

	// 2. Full inspect active: TraceRecorder attached and merged into PluginStepTrace + Plugins.
	obs.active.Store(true)
	host.SetInspect(InspectConfig{Enabled: true, Scope: testScope("api.example.com"), RedactHeaders: true})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://api.example.com/v1?token=hidden", nil))
	if w.Code != http.StatusOK || !sawTracing {
		t.Fatalf("full inspect status=%d tracing=%v", w.Code, sawTracing)
	}
	ev := obs.next(t)
	if !slices.Equal(ev.Plugins, []string{"api-rewriter"}) || !ev.PluginMutated || len(ev.PluginSteps) != 1 {
		t.Fatalf("full inspect plugins=%v mutated=%v steps=%+v", ev.Plugins, ev.PluginMutated, ev.PluginSteps)
	}
	step := ev.PluginSteps[0]
	if step.InstanceID != "api-rewriter" || step.MatchedScope != "api.example.com" || step.Action != "rewrite" ||
		step.Rule != "rewrite_api" || step.Reason != "matched_api_path" || step.Outcome != "rewritten" ||
		step.Attributes["route"] != "items" || step.Attributes["api_token"] != "[REDACTED]" ||
		len(step.Events) != 1 || step.Events[0].Name != "rule_eval" || step.Events[0].Attributes["stage"] != "request" {
		t.Fatalf("unexpected step trace: %+v", step)
	}

	// 3. Metadata-only mode: preserves PluginSteps/Plugins/PluginMutated without URL/headers/bodies/RewrittenURL.
	obs.active.Store(false)
	host.SetInspect(InspectConfig{})
	obs.metadata.Store(new(time.Now()))
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "https://api.example.com/v1?secret=123", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !sawTracing {
		t.Fatalf("metadata mode status=%d tracing=%v", w.Code, sawTracing)
	}
	metaEv := obs.next(t)
	if metaEv.MetadataSession == nil || metaEv.URL != "" || len(metaEv.RequestHeaders) != 0 ||
		len(metaEv.ResponseHeaders) != 0 || metaEv.RequestBody != nil || metaEv.ResponseBody != nil {
		t.Fatalf("metadata-only event leaked sensitive data: %+v", metaEv)
	}
	if !slices.Equal(metaEv.Plugins, []string{"api-rewriter"}) || !metaEv.PluginMutated ||
		len(metaEv.PluginSteps) != 1 || metaEv.PluginSteps[0].Rule != "rewrite_api" || metaEv.PluginSteps[0].RewrittenURL != "" {
		t.Fatalf("metadata-only steps = %+v", metaEv.PluginSteps)
	}
}

func TestHTTPErrorSafeMessage(t *testing.T) {
	authority, _ := http3TestAuthority(t)
	host := testHost(t, Options{Authority: authority}, httpDemoInstance("limiter", "example.com", func(context.Context, *plugin.HTTPExchange, plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
		return nil, &plugin.HTTPError{Status: http.StatusTooManyRequests, Message: "rate limit exceeded", Err: errors.New("internal key=secret-123")}
	}))
	handler := host.handlerForFlow("http", plugin.Flow{Host: "example.com", Port: 80}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected upstream call")
		return nil, nil
	}), http.DefaultClient)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	if body := strings.TrimSpace(w.Body.String()); w.Code != http.StatusTooManyRequests || body != "rate limit exceeded" || strings.Contains(body, "secret-123") {
		t.Fatalf("status=%d body=%q, want 429 safe message only", w.Code, body)
	}
}

type testCapTransport struct {
	rt         func(*http.Request) (*http.Response, error)
	lastPolicy string
	sawInsec   bool
}

func (t *testCapTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.rt(r)
}
func (t *testCapTransport) RoundTripPolicy(r *http.Request, policy string) (*http.Response, error) {
	t.lastPolicy = policy
	return t.rt(r)
}
func (t *testCapTransport) RoundTripInsecure(r *http.Request) (*http.Response, error) {
	t.sawInsec = true
	return t.rt(r)
}

func TestAttributedAuxiliaryHTTPClient(t *testing.T) {
	base := &testCapTransport{rt: func(*http.Request) (*http.Response, error) { return response("aux-ok"), nil }}
	rawClient := &http.Client{Transport: base}

	if got := wrapPluginHTTPClient(rawClient, "inst-a", nil, nil); got != rawClient {
		t.Fatal("idle wrapPluginHTTPClient allocated wrapper")
	}

	tr := plugin.NewTraceRecorder()
	wrapped := wrapPluginHTTPClient(rawClient, "inst-a", nil, tr)
	pt, okPolicy := wrapped.Transport.(plugin.PolicyTransport)
	it, okInsec := wrapped.Transport.(plugin.InsecureTransport)
	if !okPolicy || !okInsec {
		t.Fatalf("wrapped transport capabilities policy=%v insecure=%v", okPolicy, okInsec)
	}

	doCheck := func(resp *http.Response, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	mustNewReq := func(method, rawURL string) *http.Request {
		r, err := http.NewRequestWithContext(t.Context(), method, rawURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	doCheck(wrapped.Do(mustNewReq(http.MethodPost, "https://aux.example/check?token=secret")))
	doCheck(pt.RoundTripPolicy(mustNewReq(http.MethodGet, "https://aux.example/policy"), "proxy-a"))
	if base.lastPolicy != "proxy-a" {
		t.Fatalf("RoundTripPolicy lost policy=%q", base.lastPolicy)
	}
	doCheck(it.RoundTripInsecure(mustNewReq(http.MethodGet, "https://aux.example/insec")))
	if !base.sawInsec {
		t.Fatal("RoundTripInsecure not called")
	}
	snap := tr.Snapshot()
	if len(snap.Events) != 3 || snap.Events[0].Name != "aux_http" || snap.Events[0].Attributes["host"] != "aux.example" || snap.Events[0].Attributes["status"] != "200" {
		t.Fatalf("unexpected aux_http trace events: %+v", snap.Events)
	}

	innerTrace := plugin.NewTraceRecorder()
	inner := wrapPluginHTTPClient(wrapped, "inst-b", nil, innerTrace)
	doCheck(inner.Do(mustNewReq(http.MethodGet, "https://aux.example/inner")))
	inactive := wrapPluginHTTPClient(inner, "inst-c", nil, nil)
	doCheck(inactive.Do(mustNewReq(http.MethodGet, "https://aux.example/inactive")))
	if outer, inner := len(tr.Snapshot().Events), len(innerTrace.Snapshot().Events); outer != 3 || inner != 1 {
		t.Fatalf("auxiliary HTTP events after nested calls: outer=%d inner=%d", outer, inner)
	}
}

func TestAutomaticStatsAndPluginInstanceStatus(t *testing.T) {
	var metrics Metrics
	authority, _ := http3TestAuthority(t)
	definitions := map[string]plugin.Definition{
		"mixed": {
			Configure: func(plugin.Spec) (plugin.Configured, error) {
				plan := plugin.Plan{
					HTTP: []plugin.HTTPScope{{Scope: plugin.Scope{
						{Host: "api.example.com", Ports: []uint16{80, 443}},
						{Host: "custom.example.com", Ports: []uint16{8443}},
						{Host: "excluded.example.com", Ports: []uint16{80, 443}, Exclude: true},
					}}},
					DNS: []plugin.DNSScope{{Names: []string{"api.example.com"}}},
				}
				return plugin.Static(plugin.StaticOptions{
					Plan: plan,
					Build: func(_ context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
						return &plugin.Instance{
							HTTP: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
								switch ex.Request.Head.URL.Path {
								case "/pass":
									services.Outcomes.Record("http_check", "pass")
									return next(ctx, ex)
								case "/rewrite":
									services.Outcomes.Record("http_check", "rewrite")
									ex.Request.Head.Header.Set("X-Mutated", "yes")
									return next(ctx, ex)
								case "/local":
									return ex.Respond(http.StatusAccepted, nil, []byte("local"))
								default:
									return nil, errors.New("boom")
								}
							},
							DNS: func(ctx context.Context, ex *plugin.DNSExchange, next plugin.DNSHandler) (*plugin.DNSResponse, error) {
								return next(ctx, ex)
							},
							Actions: func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
								if req.Name == "fail" {
									return plugin.ActionResult{}, errors.New("action failed")
								}
								return plugin.ActionResult{Status: http.StatusOK}, nil
							},
							Health: func() plugin.HealthStatus { return plugin.Degraded("upstream slow") },
							Report: func() any { return map[string]int{"rules": 3} },
						}, nil
					},
				}), nil
			},
		},
	}

	host, err := loadTestPlugins(t.Context(), definitions, []plugin.Spec{{ID: "edge", Type: "mixed"}}, Options{Authority: authority, Metrics: &metrics}, plugin.ResourceServices{}, plugin.RuntimeServices{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Execute HTTP requests with NO observer active (tests lightweight stats classification).
	handler := host.handlerForFlow("https", plugin.Flow{Host: "api.example.com", Port: 443}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response("upstream"), nil
	}), http.DefaultClient)
	for _, path := range []string{"/pass", "/rewrite", "/local", "/err"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "https://api.example.com"+path, nil))
	}

	// Execute DNS query and actions (1 ok, 1 error).
	dnsReq := plugin.NewDNSExchange(plugin.DNSRequest{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetQuestion("api.example.com.", dns.TypeA))}, plugin.DNSExchangeOptions{})
	if _, err := host.HandleDNS(t.Context(), dnsReq, func(_ context.Context, q *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(q.MessageCopy()))}, nil
	}, func(*plugin.DNSResponse) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := host.InvokeAction(t.Context(), "edge", "ping", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := host.InvokeAction(t.Context(), "edge", "fail", nil); err == nil {
		t.Fatal("expected action error")
	}

	status := host.Status()
	if len(status.Plugins) != 1 {
		t.Fatalf("plugins = %+v", status.Plugins)
	}
	p := status.Plugins[0]
	wantPatterns := []string{"api.example.com", "custom.example.com:8443", "!excluded.example.com"}
	if p.Health != "degraded" || p.HealthReason != "upstream slow" || !p.HTTPActive || p.HTTPScopes != 1 || p.DNSScopes != 1 || !slices.Equal(p.HTTPScopePatterns, wantPatterns) {
		t.Fatalf("unexpected status metadata: %+v", p)
	}
	for _, capName := range []string{"http", "dns", "actions", "health", "report"} {
		if !slices.Contains(p.Capabilities, capName) {
			t.Fatalf("missing capability %q in %v", capName, p.Capabilities)
		}
	}
	if p.Stats == nil || p.Stats.HTTPInvocations != 4 || p.Stats.HTTPMutations != 2 || p.Stats.HTTPErrors != 1 ||
		p.Stats.DNSInvocations != 1 || p.Stats.ActionCalls != 2 || p.Stats.ActionErrors != 1 || p.Stats.Active != 0 || len(p.Operations) != 2 {
		t.Fatalf("unexpected Stats/Operations: stats=%+v ops=%+v", p.Stats, p.Operations)
	}
	var report map[string]int
	if err := json.Unmarshal(p.Details, &report); err != nil || report["rules"] != 3 {
		t.Fatalf("unexpected Details: %s (%v)", p.Details, err)
	}

	// Verify Prometheus single-source-of-truth metrics match Stats.
	families, err := metrics.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var promHTTPInvocations float64
	for _, fam := range families {
		if fam.GetName() != "kaguya_plugin_invocations_total" {
			continue
		}
		for _, m := range fam.Metric {
			for _, lbl := range m.Label {
				if lbl.GetName() == "stage" && lbl.GetValue() == pluginhost.StageHTTP {
					promHTTPInvocations += m.GetCounter().GetValue()
				}
			}
		}
	}
	if promHTTPInvocations != float64(p.Stats.HTTPInvocations) {
		t.Fatalf("prometheus http invocations=%v != status=%d", promHTTPInvocations, p.Stats.HTTPInvocations)
	}
}

type tracingDNSCache struct{ hit bool }

func (c *tracingDNSCache) LookupDNSUpstream(req *plugin.DNSExchange) *plugin.DNSResponse {
	req.Trace().SetRule("cache_lookup")
	if c.hit {
		req.Trace().SetOutcome("hit")
		return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(req.MessageCopy())), Cached: true, Origin: "udp://1.1.1.1:53"}
	}
	req.Trace().SetOutcome("miss")
	return nil
}
func (*tracingDNSCache) RecordDNSUpstream(*plugin.DNSExchange, bool) {}
func (*tracingDNSCache) StoreDNSUpstream(_ *plugin.DNSExchange, r *plugin.DNSResponse) *plugin.DNSResponse {
	return r
}

func TestDNSTraceCollectorStagesAndIdleZeroTrace(t *testing.T) {
	cacheImpl := &tracingDNSCache{}
	var mwTracingIdle bool
	plan := plugin.Plan{DNS: []plugin.DNSScope{{}}}
	host := testHost(t, Options{DisableHTTP: true},
		Instance{ID: "router", Type: "dns-router", Plan: plan, Plugin: &plugin.Instance{
			DNS: func(ctx context.Context, ex *plugin.DNSExchange, _ plugin.DNSHandler) (*plugin.DNSResponse, error) {
				if !ex.Tracing() {
					mwTracingIdle = true
				}
				ex.Trace().SetRule("route_corp")
				ex.Trace().SetReason("corp_suffix")
				ex.Trace().SetOutcome("resolved")
				ex.Trace().SetAttr("group", "corp")
				ex.Trace().Event("dns_rule_hit", plugin.TraceAttr{Key: "qtype", Value: "A"})
				return ex.Resolve(ctx, []string{"1.1.1.1:53"})
			},
		}},
		Instance{ID: "resolver", Type: "dns-resolver", Plugin: &plugin.Instance{
			DNSResolver: func(ctx context.Context, ex *plugin.DNSExchange, servers []string) (*plugin.DNSResponse, error) {
				ex.Trace().SetRule("doh_pool")
				ex.Trace().SetAttr("server", servers[0])
				return ex.ExchangeUpstream(ctx, plugin.DNSUpstream{
					Network: "udp", Address: netip.MustParseAddrPort("1.1.1.1:53"), Endpoint: "udp://1.1.1.1:53",
				}, func(_ context.Context, q *plugin.DNSExchange) (*plugin.DNSResponse, error) {
					return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(q.MessageCopy())), Origin: "udp://1.1.1.1:53", Protocol: "udp"}, nil
				})
			},
		}},
		Instance{ID: "cache", Type: "dns-cache", Plan: plan, Plugin: &plugin.Instance{DNSCache: cacheImpl}},
		Instance{ID: "obs", Type: "dns-obs", Plan: plan, Plugin: &plugin.Instance{
			DNSObserver: func(_ context.Context, ex *plugin.DNSExchange, _ *plugin.DNSResponse) {
				ex.Trace().SetOutcome("recorded")
			},
		}},
	)

	runQuery := func(ctx context.Context) {
		t.Helper()
		req := plugin.NewDNSExchange(plugin.DNSRequest{
			DNSPacket: plugin.DNSMessage(new(dns.Msg).SetQuestion("app.corp.example.", dns.TypeA)),
			Network:   "udp",
		}, plugin.DNSExchangeOptions{})
		if _, err := host.HandleDNS(ctx, req, func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
			return nil, errors.New("unexpected relay")
		}, func(r *plugin.DNSResponse) error {
			host.ObserveDNS(ctx, req, r)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Idle (no WithDNSTrace): ex.Tracing() is false.
	runQuery(t.Context())
	if !mwTracingIdle {
		t.Fatal("DNS middleware saw active tracing without DNSTraceCollector")
	}

	// 2. Traced query with cache miss -> resolver -> observer.
	ctx, collector := WithDNSTrace(t.Context())
	runQuery(ctx)
	steps, plugins, mutated := collector.Snapshot()
	if !mutated || !slices.Equal(plugins, []string{"router", "resolver", "cache", "obs"}) || len(steps) != 4 {
		t.Fatalf("miss trace: mutated=%v plugins=%v steps=%+v", mutated, plugins, steps)
	}
	if steps[0].Stage != "middleware" || steps[0].Action != "upstream_select" || steps[0].Rule != "route_corp" ||
		steps[0].Reason != "corp_suffix" || steps[0].Attributes["group"] != "corp" || len(steps[0].Events) != 1 ||
		steps[1].Stage != "resolver" || steps[1].Action != "upstream_select" || steps[1].Rule != "doh_pool" ||
		steps[2].Stage != "cache" || steps[2].Action != "cache_miss" || steps[2].Rule != "cache_lookup" ||
		steps[3].Stage != "observer" || steps[3].Action != "observe" || steps[3].Outcome != "recorded" {
		t.Fatalf("unexpected miss steps: %+v", steps)
	}

	// 3. Traced query with cache hit.
	cacheImpl.hit = true
	ctxHit, hitCollector := WithDNSTrace(t.Context())
	runQuery(ctxHit)
	hitSteps, _, _ := hitCollector.Snapshot()
	if len(hitSteps) != 4 || hitSteps[2].Stage != "cache" || hitSteps[2].Action != "cache_hit" || hitSteps[2].Outcome != "hit" {
		t.Fatalf("cache hit steps = %+v", hitSteps)
	}
}

func TestDNSMiddlewareMutationUsesDeliveredResponse(t *testing.T) {
	for _, tc := range []struct {
		name       string
		rewrite    bool
		selectFork bool
		action     string
	}{
		{name: "ignored_fork", action: "pass"},
		{name: "rewritten_response", rewrite: true, action: "rewrite_response"},
		{name: "redirected_fork", selectFork: true, action: "rewrite_query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := testHost(t, Options{DisableHTTP: true}, Instance{
				ID: "router", Type: "dns-router", Plan: plugin.Plan{DNS: []plugin.DNSScope{{}}},
				Plugin: &plugin.Instance{DNS: func(ctx context.Context, req *plugin.DNSExchange, next plugin.DNSHandler) (*plugin.DNSResponse, error) {
					resp, err := next(ctx, req)
					if err != nil {
						return nil, err
					}
					fork := req.Fork()
					fork.Destination = netip.MustParseAddrPort("192.0.2.53:53")
					if !tc.selectFork {
						msg := fork.MessageCopy()
						msg.Question[0].Qtype = dns.TypeAAAA
						fork.DNSPacket = plugin.DNSMessage(msg)
					}
					forkResp, err := next(ctx, fork)
					if err != nil || tc.selectFork {
						return forkResp, err
					}
					if tc.rewrite {
						msg := resp.MessageCopy()
						msg.Rcode = dns.RcodeNameError
						resp.DNSPacket = plugin.DNSMessage(msg)
					}
					return resp, nil
				}},
			})
			ctx, collector := WithDNSTrace(t.Context())
			req := plugin.NewDNSExchange(plugin.DNSRequest{
				DNSPacket: plugin.DNSMessage(new(dns.Msg).SetQuestion("example.com.", dns.TypeA)),
				Network:   "udp",
			}, plugin.DNSExchangeOptions{})
			_, err := host.HandleDNS(ctx, req, func(_ context.Context, q *plugin.DNSExchange) (*plugin.DNSResponse, error) {
				return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(q.MessageCopy()))}, nil
			}, func(*plugin.DNSResponse) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			steps, _, mutated := collector.Snapshot()
			if len(steps) != 1 || steps[0].Action != tc.action || mutated != (tc.action != "pass") {
				t.Fatalf("mutation = %t, steps = %+v, want action %q", mutated, steps, tc.action)
			}
		})
	}
}

type upperStreamReader struct {
	src     io.ReadCloser
	onClose func()
	closed  bool
}

func (r *upperStreamReader) Read(p []byte) (int, error) {
	n, err := r.src.Read(p)
	if n > 0 {
		copy(p[:n], bytes.ToUpper(p[:n]))
	}
	return n, err
}

func (r *upperStreamReader) Close() error {
	if !r.closed {
		r.closed = true
		if r.onClose != nil {
			r.onClose()
		}
	}
	return r.src.Close()
}

func TestStreamingBodyTransformAndObserveTraceCaptured(t *testing.T) {
	authority, _ := http3TestAuthority(t)
	obs := newTestFlowObserver(true)
	host := testHost(t, Options{Authority: authority, Observer: obs},
		httpDemoInstance("observer-plugin", "stream.example.com", func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			ex.Trace().SetRule("stream_observe")
			resp, err := next(ctx, ex)
			if err != nil {
				return nil, err
			}
			trace := ex.Trace()
			if _, err := resp.Body().Observe(1024, func(body []byte) {
				trace.SetOutcome("stream_observed")
				trace.SetAttr("observed_len", strconv.Itoa(len(body)))
				trace.Event("body_observed", plugin.TraceAttr{Key: "preview", Value: string(body)})
			}); err != nil {
				return nil, err
			}
			return resp, nil
		}),
		httpDemoInstance("transformer-plugin", "stream.example.com", func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			ex.Trace().SetRule("stream_transform")
			resp, err := next(ctx, ex)
			if err != nil {
				return nil, err
			}
			trace := ex.Trace()
			if err := resp.Body().Transform(func(src io.ReadCloser) (io.ReadCloser, error) {
				return &upperStreamReader{
					src: src,
					onClose: func() {
						trace.SetOutcome("stream_transformed")
						trace.SetAttr("stream_mode", "upper")
						trace.Event("stream_done", plugin.TraceAttr{Key: "phase", Value: "transform"})
					},
				}, nil
			}); err != nil {
				return nil, err
			}
			return resp, nil
		}),
	)
	host.SetInspect(InspectConfig{Enabled: true, Scope: testScope("stream.example.com")})
	handler := host.handlerForFlow("https", plugin.Flow{Host: "stream.example.com", Port: 443}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response("hello-stream"), nil
	}), http.DefaultClient)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://stream.example.com/feed", nil))
	if w.Code != http.StatusOK || w.Body.String() != "HELLO-STREAM" {
		t.Fatalf("status=%d body=%q, want 200 HELLO-STREAM", w.Code, w.Body.String())
	}

	ev := obs.next(t)
	if len(ev.PluginSteps) != 2 {
		t.Fatalf("PluginSteps = %+v, want 2", ev.PluginSteps)
	}
	byID := make(map[string]PluginStepTrace, len(ev.PluginSteps))
	for _, s := range ev.PluginSteps {
		byID[s.InstanceID] = s
	}
	tx := byID["transformer-plugin"]
	if tx.Rule != "stream_transform" || tx.Outcome != "stream_transformed" || tx.Attributes["stream_mode"] != "upper" ||
		len(tx.Events) != 1 || tx.Events[0].Name != "stream_done" || tx.Events[0].Attributes["phase"] != "transform" {
		t.Fatalf("transformer step = %+v", tx)
	}
	ob := byID["observer-plugin"]
	if ob.Rule != "stream_observe" || ob.Outcome != "stream_observed" || ob.Attributes["observed_len"] != "12" ||
		len(ob.Events) != 1 || ob.Events[0].Name != "body_observed" || ob.Events[0].Attributes["preview"] != "HELLO-STREAM" {
		t.Fatalf("observer step = %+v", ob)
	}
}

func TestHTTPFallbackAndSameLengthResponseSwapClassification(t *testing.T) {
	authority, _ := http3TestAuthority(t)
	obs := newTestFlowObserver(false)
	definitions := map[string]plugin.Definition{
		"swap": {
			Configure: func(plugin.Spec) (plugin.Configured, error) {
				return plugin.Static(plugin.StaticOptions{
					Plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("swap.example.com")}}},
					Build: func(context.Context, plugin.RuntimeServices) (*plugin.Instance, error) {
						return &plugin.Instance{
							HTTP: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
								resp, err := next(ctx, ex)
								if ex.Request.Head.URL.Path == "/fallback" {
									if err != nil {
										return ex.Respond(http.StatusServiceUnavailable, nil, []byte("fallback"))
									}
									return resp, nil
								}
								if err != nil {
									return nil, err
								}
								_ = resp.Close()
								return ex.Respond(http.StatusOK, nil, []byte("xxxx"))
							},
						}, nil
					},
				}), nil
			},
		},
	}
	host, err := loadTestPlugins(t.Context(), definitions, []plugin.Spec{{ID: "swapper", Type: "swap"}}, Options{Authority: authority, Observer: obs}, plugin.ResourceServices{}, plugin.RuntimeServices{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })

	upstream := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/fallback" {
			return nil, errors.New("upstream down")
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Length": {"4"}},
			Body:          io.NopCloser(strings.NewReader("1234")),
			ContentLength: 4,
		}, nil
	})
	handler := host.handlerForFlow("https", plugin.Flow{Host: "swap.example.com", Port: 443}, upstream, http.DefaultClient)

	// 1. Unobserved lightweight stats path: both fallback and same-length swap count as mutations.
	for _, path := range []string{"/fallback", "/swap"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://swap.example.com"+path, nil))
		if path == "/fallback" && w.Code != http.StatusServiceUnavailable {
			t.Fatalf("fallback status = %d", w.Code)
		}
		if path == "/swap" && w.Body.String() != "xxxx" {
			t.Fatalf("swap body = %q", w.Body.String())
		}
	}
	st := host.Status().Plugins[0].Stats
	if st.HTTPInvocations != 2 || st.HTTPMutations != 2 {
		t.Fatalf("unobserved stats = %+v, want 2 invocations and 2 mutations", st)
	}

	// 2. Observed trace collector path: fallback -> local_response, swap -> rewrite.
	obs.active.Store(true)
	host.SetInspect(InspectConfig{Enabled: true, Scope: testScope("swap.example.com")})

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://swap.example.com/fallback", nil))
	fbEv := obs.next(t)
	if !fbEv.PluginMutated || !fbEv.LocalResponse || len(fbEv.PluginSteps) != 1 || fbEv.PluginSteps[0].Action != "local_response" || fbEv.PluginSteps[0].LocalStatus != http.StatusServiceUnavailable {
		t.Fatalf("fallback event = %+v", fbEv)
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://swap.example.com/swap", nil))
	swEv := obs.next(t)
	if !swEv.PluginMutated || swEv.LocalResponse || len(swEv.PluginSteps) != 1 || swEv.PluginSteps[0].Action != "rewrite" {
		t.Fatalf("swap event = %+v", swEv)
	}
}

type panickingDNSCache struct{}

func (panickingDNSCache) LookupDNSUpstream(*plugin.DNSExchange) *plugin.DNSResponse {
	panic("cache lookup boom")
}
func (panickingDNSCache) StoreDNSUpstream(_ *plugin.DNSExchange, r *plugin.DNSResponse) *plugin.DNSResponse {
	return r
}
func (panickingDNSCache) RecordDNSUpstream(*plugin.DNSExchange, bool) {}

func TestDNSCacheLookupPanicReleasesActiveStat(t *testing.T) {
	owner := pluginhost.Adopt("cache", "dns-cache", &plugin.Instance{DNSCache: panickingDNSCache{}}, plugin.Plan{DNS: []plugin.DNSScope{{}}})
	defer owner.Release()
	c := &instrumentedDNSCache{inst: &Instance{ID: "cache", owner: owner}, cache: panickingDNSCache{}}

	func() {
		defer func() { _ = recover() }()
		c.LookupDNSUpstream(nil)
	}()
	if active := owner.StatsSnapshot().Active; active != 0 {
		t.Fatalf("Active after panic = %d, want 0", active)
	}
}
