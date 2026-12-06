// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/component/plugin"
	dns "github.com/miekg/dns"
)

func TestObserveDNSPluginStepsAndFilter(t *testing.T) {
	mw := &plugin.Instance{
		DNS: func(ctx context.Context, ex *plugin.DNSExchange, next plugin.DNSHandler) (*plugin.DNSResponse, error) {
			q, _ := ex.Question()
			if q.Name == "blocked.example." {
				ex.Trace().SetRule("block_ads")
				ex.Trace().SetReason("matched_adlist")
				ex.Trace().SetOutcome("local_nxdomain")
				ex.Trace().SetAttr("list", "ads")
				ex.Trace().SetAttr("upstream", "https://user:pass@dns.nextdns.io/secret-id?token=abc")
				ex.Trace().SetAttr("servers", "https://dns.example/secret?k=1, tls://dotuser:dotpass@dot.example:853, udp://1.1.1.1:53")
				ex.Trace().Event("dns_attempt",
					plugin.TraceAttr{Key: "upstream", Value: "doh://u:p@doh.example/private?auth=xyz"},
					plugin.TraceAttr{Key: "servers", Value: "h3://edge.example:443/secret-path?x=9"},
				)
				reply := new(dns.Msg).SetRcode(ex.MessageCopy(), dns.RcodeNameError)
				return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(reply), Origin: "https://doh.example/dns-query?token=secret"}, nil
			}
			ex.Trace().SetRule("default_pass")
			return next(ctx, ex)
		},
	}
	host, err := mitm.New(mitm.Options{DisableHTTP: true}, mitm.Instance{ID: "adguard", Type: "dns-router", Plugin: mw, Plan: plugin.Plan{DNS: []plugin.DNSScope{{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })

	hub := NewObserveHub(ObserveHubOptions{FlowHistorySize: 32})
	t.Cleanup(func() { _ = hub.Close() })
	plane := &ControlPlane{mitmHost: host, observeHubOverride: hub}

	for _, name := range []string{"allowed.example.", "blocked.example."} {
		req := dnsTestRequest(t, name, 1)
		req.Source = netip.MustParseAddrPort("192.0.2.10:53000")
		if err := plane.processDNS(t.Context(), req, routingResult{RuleId: RouteRuleNone}, false, func(_ context.Context, q *plugin.DNSExchange) (*plugin.DNSResponse, error) {
			return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(q.MessageCopy())), Origin: "udp://1.1.1.1:53"}, nil
		}, func([]byte) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}

	all, err := hub.QueryDNS(t.Context(), api.DNSQueryRequest{})
	if err != nil || len(all.Queries) != 2 {
		t.Fatalf("all queries = %+v, err=%v", all, err)
	}
	blocked := all.Queries[0] // newest first
	if blocked.QName != "blocked.example" || !blocked.PluginMutated || !slices.Equal(blocked.Plugins, []string{"adguard"}) || len(blocked.PluginSteps) != 1 {
		t.Fatalf("blocked record = %+v", blocked)
	}
	step := blocked.PluginSteps[0]
	if step.Rule != "block_ads" || step.Upstream != "https://doh.example" ||
		step.Attributes["upstream"] != "https://dns.nextdns.io" ||
		step.Attributes["servers"] != "https://dns.example,tls://dot.example:853,udp://1.1.1.1:53" ||
		len(step.Events) != 1 || step.Events[0].Attributes["upstream"] != "doh://doh.example" ||
		step.Events[0].Attributes["servers"] != "h3://edge.example:443" {
		t.Fatalf("step redaction mismatch: %+v", step)
	}
	for _, secret := range []string{"user", "pass", "secret", "token", "dotuser", "dotpass", "private", "auth"} {
		if strings.Contains(step.Upstream, secret) {
			t.Fatalf("secret %q leaked into step.Upstream=%q", secret, step.Upstream)
		}
		for k, v := range step.Attributes {
			if strings.Contains(v, secret) {
				t.Fatalf("secret %q leaked into attr %q=%q", secret, k, v)
			}
		}
		for _, ev := range step.Events {
			for k, v := range ev.Attributes {
				if strings.Contains(v, secret) {
					t.Fatalf("secret %q leaked into event %q attr %q=%q", secret, ev.Name, k, v)
				}
			}
		}
	}

	for _, tc := range []struct {
		name      string
		filter    api.DNSFilter
		wantCount int
		wantFirst string
	}{
		{"mutated_only", api.DNSFilter{MutatedOnly: true}, 1, "blocked.example"},
		{"by_id_ci", api.DNSFilter{Plugins: []string{"ADGUARD"}}, 2, ""},
		{"by_type", api.DNSFilter{Plugins: []string{"dns-router"}}, 2, ""},
		{"missing_plugin", api.DNSFilter{Plugins: []string{"nonexistent"}}, 0, ""},
		{"search_reason", api.DNSFilter{Search: "matched_adlist"}, 1, "blocked.example"},
	} {
		res, err := hub.QueryDNS(t.Context(), api.DNSQueryRequest{Filter: tc.filter})
		if err != nil || len(res.Queries) != tc.wantCount || (tc.wantFirst != "" && res.Queries[0].QName != tc.wantFirst) {
			t.Fatalf("%s: res=%+v err=%v", tc.name, res, err)
		}
	}
}

func TestObserveL7TraceBudgetAndPluginFilter(t *testing.T) {
	ev := &mitm.HTTPExchangeEvent{
		ID: "ex-1", StartedAt: time.Now(), Method: "GET", Host: "api.example.com", Path: "/items", Status: 200,
		Plugins: []string{"demo-1"}, PluginMutated: true,
		PluginSteps: []mitm.PluginStepTrace{{
			InstanceID: "demo-1", Type: "demo", MatchedScope: "api.example.com", Duration: 2 * time.Millisecond,
			Action: "rewrite", Rule: "rewrite_json", Reason: "matched_rule", Outcome: "rewritten",
			Attributes: map[string]string{"payload_kind": strings.Repeat("a", 200)},
			Events:     []plugin.TraceEvent{{Name: "body_decoded", OffsetMs: 1.25, Attributes: map[string]string{"encoding": strings.Repeat("b", 200)}}},
		}},
	}
	in := convertMITMExchangeEvent(ev)
	if !slices.Equal(in.Detail.Exchange.Plugins, []string{"demo-1"}) || len(in.Detail.PluginSteps) != 1 {
		t.Fatalf("convertMITMExchangeEvent lost plugin trace: %+v", in.Detail)
	}
	step := in.Detail.PluginSteps[0]
	if step.Rule != "rewrite_json" || step.Reason != "matched_rule" || step.Outcome != "rewritten" || len(step.Events) != 1 || step.Events[0].OffsetMS != 1.25 {
		t.Fatalf("converted L7PluginStep = %+v", step)
	}

	withoutTrace := in.Detail
	withoutTrace.PluginSteps = []api.L7PluginStep{{InstanceID: step.InstanceID, Type: step.Type, MatchedScope: step.MatchedScope, Action: step.Action}}
	if baseBytes, fullBytes := l7DetailBytes(&withoutTrace), l7DetailBytes(&in.Detail); fullBytes <= baseBytes+400 {
		t.Fatalf("l7DetailBytes did not account for Attributes/Events: base=%d full=%d", baseBytes, fullBytes)
	}

	cloned := cloneL7Detail(in.Detail)
	cloned.Exchange.Plugins[0] = "mutated"
	cloned.PluginSteps[0].Attributes["payload_kind"] = "mutated"
	cloned.PluginSteps[0].Events[0].Attributes["encoding"] = "mutated"
	if in.Detail.Exchange.Plugins[0] != "demo-1" || in.Detail.PluginSteps[0].Attributes["payload_kind"] == "mutated" || in.Detail.PluginSteps[0].Events[0].Attributes["encoding"] == "mutated" {
		t.Fatal("cloneL7Detail aliased Plugins/Attributes/Events")
	}

	filter, err := CompileL7Filter(api.L7Filter{Plugins: []string{"DEMO-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if !filter.MatchAt(&in.Detail.Exchange, nil, time.Now()) {
		t.Fatal("CompiledL7Filter did not match ex.Plugins when detail == nil")
	}
	for search, want := range map[string]bool{"MO-1": true, "unrelated": false} {
		filter, err := CompileL7Filter(api.L7Filter{Search: search})
		if err != nil {
			t.Fatal(err)
		}
		if got := filter.Match(&in.Detail.Exchange, nil); got != want {
			t.Errorf("plugin ID search %q = %t, want %t", search, got, want)
		}
	}
}
