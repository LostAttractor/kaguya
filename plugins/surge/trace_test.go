// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/plugin/plugintest"
	dns "github.com/miekg/dns"
)

func TestSurgeHTTPTraceAttributionAndOutcomes(t *testing.T) {
	module := moduleScopeModule(t, "trace-mod", "trace.test", `
[Header Rewrite]
http-request ^https://trace\.test/header header-add X-Req-Rewritten yes
http-response ^https://trace\.test/header header-add X-Resp-Rewritten yes

[URL Rewrite]
^https://trace\.test/redirect https://trace.test/target 302
^https://trace\.test/reject - reject

[Map Local]
^https://trace\.test/local data-type=text data="mapped" status-code=201

[Body Rewrite]
http-response ^https://trace\.test/body 'before' 'after'

[Script]
reqscript = type=http-request,pattern=^https://trace\.test/script,script-path=req.js
`, map[string]string{
		"reqscript": `$done({response:{status:202,body:"from-script"}});`,
	})
	outcomes := plugin.NewOutcomeRecorder()
	e := moduleScopeEngine(t, module)
	e.options.Outcomes = outcomes
	inst := e.Instance()

	noUpstream := func(context.Context, *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
		t.Fatal("unexpected upstream call")
		return nil, nil
	}
	for _, tc := range []struct {
		name        string
		url         string
		upstream    plugin.HTTPHandler
		wantStatus  int
		wantBody    string
		wantRule    string
		wantReason  string
		wantOutcome string
		wantEvent   string
		check       func(*testing.T, *plugintest.HTTPResult)
	}{
		{
			name: "header_rewrite", url: "https://trace.test/header",
			upstream: func(_ context.Context, ex *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
				if ex.Request.Head.Header.Get("X-Req-Rewritten") != "yes" {
					t.Errorf("request header not rewritten")
				}
				return ex.Respond(http.StatusOK, nil, []byte("ok"))
			},
			wantStatus: http.StatusOK, wantReason: "header_rewrite", wantEvent: "header_rewrite",
			check: func(t *testing.T, res *plugintest.HTTPResult) {
				if res.Header.Get("X-Resp-Rewritten") != "yes" {
					t.Fatalf("response header not rewritten: %v", res.Header)
				}
			},
		},
		{
			name: "url_rewrite_redirect", url: "https://trace.test/redirect", upstream: noUpstream,
			wantStatus: http.StatusFound, wantReason: "url_rewrite_302", wantOutcome: "local_response",
		},
		{
			name: "url_rewrite_reject", url: "https://trace.test/reject", upstream: noUpstream,
			wantStatus: http.StatusForbidden, wantReason: "url_rewrite_reject", wantOutcome: "local_response",
		},
		{
			name: "map_local", url: "https://trace.test/local", upstream: noUpstream,
			wantStatus: http.StatusCreated, wantBody: "mapped", wantReason: "map_local", wantOutcome: "local_response",
		},
		{
			name: "body_rewrite", url: "https://trace.test/body",
			upstream: func(_ context.Context, ex *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
				return ex.Respond(http.StatusOK, http.Header{"Content-Type": {"text/plain"}}, []byte("before"))
			},
			wantStatus: http.StatusOK, wantBody: "after", wantReason: "body_rewrite", wantOutcome: "rewrite",
		},
		{
			name: "script_and_outcomes", url: "https://trace.test/script", upstream: noUpstream,
			wantStatus: http.StatusAccepted, wantBody: "from-script", wantRule: "script:reqscript", wantReason: "script_synthetic", wantOutcome: "synthetic",
			check: func(t *testing.T, _ *plugintest.HTTPResult) {
				snap := outcomes.Snapshot()
				if !slices.ContainsFunc(snap, func(op plugin.OperationCount) bool {
					return op.Operation == "script:http-request" && op.Outcome == "synthetic" && op.Count == 1
				}) {
					t.Fatalf("missing script outcome: %+v", snap)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex := plugintest.NewHTTPExchange(httptest.NewRequest(http.MethodGet, tc.url, nil), e.options.BodyMemory)
			res, err := plugintest.RunHTTP(t.Context(), inst, ex, tc.upstream)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.wantStatus || (tc.wantBody != "" && string(res.Body) != tc.wantBody) {
				t.Fatalf("response = %d %q, want %d %q", res.StatusCode, res.Body, tc.wantStatus, tc.wantBody)
			}
			if res.Trace.Reason != tc.wantReason || (tc.wantOutcome != "" && res.Trace.Outcome != tc.wantOutcome) || (tc.wantRule != "" && res.Trace.Rule != tc.wantRule) {
				t.Fatalf("unexpected trace: %+v", res.Trace)
			}
			if tc.wantEvent != "" && !slices.ContainsFunc(res.Trace.Events, func(ev plugin.TraceEvent) bool { return ev.Name == tc.wantEvent }) {
				t.Fatalf("missing event %q: %+v", tc.wantEvent, res.Trace)
			}
			if tc.check != nil {
				tc.check(t, res)
			}
		})
	}
}

func TestSurgeDNSTraceAttribution(t *testing.T) {
	module := moduleScopeModule(t, "dns-trace", "", `
[Host]
static.test = 192.0.2.10
alias.test = target.test
custom.test = server:192.0.2.54
doh.test = server:https://dns.nextdns.io/secret-id?token=abc
`, nil)
	inst := moduleScopeEngine(t, module).Instance()

	resolveEcho := func(_ context.Context, q *plugin.DNSExchange, _ []string) (*plugin.DNSResponse, error) {
		return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(q.MessageCopy()))}, nil
	}
	for _, tc := range []struct {
		name        string
		qname       string
		useResolver bool
		next        plugin.DNSHandler
		wantReason  string
		wantOutcome string
		wantServers string
	}{
		{name: "static_address", qname: "static.test.", wantReason: "host_address", wantOutcome: "local_response"},
		{
			name: "alias", qname: "alias.test.", wantReason: "host_alias", wantOutcome: "alias",
			next: func(_ context.Context, q *plugin.DNSExchange) (*plugin.DNSResponse, error) {
				reply := new(dns.Msg).SetReply(q.MessageCopy())
				rr, _ := dns.NewRR("target.test. 60 IN A 192.0.2.20")
				reply.Answer = []dns.RR{rr}
				return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(reply)}, nil
			},
		},
		{name: "server", qname: "custom.test.", wantReason: "host_server", wantOutcome: "upstream_select"},
		{name: "doh_server_redacted", qname: "doh.test.", useResolver: true, wantReason: "host_server", wantOutcome: "upstream_select", wantServers: "https://dns.nextdns.io"},
		{name: "unmatched", qname: "unmatched.test.", wantReason: "no_host_match", wantOutcome: "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex := plugintest.NewDNSExchange(tc.qname, dns.TypeA)
			if tc.useResolver {
				ex = plugin.NewDNSExchange(ex.DNSRequest, plugin.DNSExchangeOptions{Trace: plugin.NewTraceRecorder(), Resolve: resolveEcho})
			}
			res, err := plugintest.RunDNS(t.Context(), inst, ex, tc.next)
			if err != nil {
				t.Fatal(err)
			}
			if res.Trace.Reason != tc.wantReason || res.Trace.Outcome != tc.wantOutcome {
				t.Fatalf("unexpected trace: %+v", res.Trace)
			}
			if tc.wantServers != "" && res.Trace.Attributes["servers"] != tc.wantServers {
				t.Fatalf("servers = %q, want %q (%+v)", res.Trace.Attributes["servers"], tc.wantServers, res.Trace)
			}
		})
	}
}

func TestSurgeHealth(t *testing.T) {
	m := cronModule(t, "[Script]\njob=type=generic,script-path=job.js")
	m.Name = "health-mod"
	e := cronTestEngine(t, m, map[string]string{"job": "$done();"}, 1)

	if h := e.Health(); h.State != plugin.HealthHealthy {
		t.Fatalf("expected healthy engine, got %+v", h)
	}
	e.options.Modules[0].cacheState = "cached"
	e.commitResources(e.options.Modules)
	if h := e.Health(); h.State != plugin.HealthDegraded || h.Reason == "" {
		t.Fatalf("expected degraded health on cached fallback module, got %+v", h)
	}
	e.options.Modules[0].cacheState = ""
	e.commitResources(e.options.Modules)

	e.tasks.mu.Lock()
	e.tasks.active = true
	e.tasks.lanQueryFailed = true
	e.tasks.mu.Unlock()
	if h := e.Health(); h.State != plugin.HealthDegraded || h.Reason == "" {
		t.Fatalf("expected degraded health on LAN query failure, got %+v", h)
	}
}
