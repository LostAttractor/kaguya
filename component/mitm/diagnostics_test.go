// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"reflect"
	"testing"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/plugin"
	dns "github.com/miekg/dns"
)

type diagnosticTestPlugin struct {
	explainHTTP func(context.Context, plugin.HTTPExplainRequest) plugin.HTTPExplanation
	explainDNS  func(context.Context, plugin.DNSExplainRequest) plugin.DNSExplanation
	wrapped     bool
}

func (p *diagnosticTestPlugin) instance() *plugin.Instance {
	return &plugin.Instance{
		BindHTTP: func(plugin.Flow) plugin.HTTPMiddleware {
			p.wrapped = true
			return func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				return next(ctx, ex)
			}
		},
		DNS: func(ctx context.Context, ex *plugin.DNSExchange, next plugin.DNSHandler) (*plugin.DNSResponse, error) {
			return next(ctx, ex)
		},
		ExplainHTTP: p.explainHTTP,
		ExplainDNS:  p.explainDNS,
	}
}

func TestExplainDNSRewritePreservesCanonicalPacket(t *testing.T) {
	for _, egress := range []string{"", "path/proxy"} {
		query := new(dns.Msg).SetQuestion("original.example.", dns.TypeTXT)
		query.Question[0].Qclass = dns.ClassCHAOS
		query.RecursionDesired, query.CheckingDisabled = false, true
		query.SetEdns0(1232, true)
		query.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_LOCAL{Code: 65001, Data: []byte{1, 2, 3}}}
		original := query.Copy()
		dnsReq := plugin.DNSRequest{DNSPacket: plugin.DNSMessage(query), Egress: egress}
		rewrite := &diagnosticTestPlugin{explainDNS: func(_ context.Context, req plugin.DNSExplainRequest) plugin.DNSExplanation {
			message := req.Query.MessageCopy()
			message.Question[0].Name = "rewritten.example."
			return plugin.DNSExplanation{Complete: true, Response: message}
		}}
		visited := false
		inspect := &diagnosticTestPlugin{explainDNS: func(_ context.Context, req plugin.DNSExplainRequest) plugin.DNSExplanation {
			visited = true
			expected := original.Copy()
			expected.Question[0].Name = "rewritten.example."
			if !reflect.DeepEqual(req.Query.MessageCopy(), expected) {
				t.Fatalf("packet lost fields: %s", req.Query.MessageCopy())
			}
			if req.Query.Chain != 7 || req.Query.Egress != egress || req.Query.Upstream != "" {
				t.Fatal("plugin namespace or unknown upstream changed")
			}
			return plugin.DNSExplanation{Complete: true}
		}}
		plan := plugin.Plan{DNS: []plugin.DNSScope{{}}}
		host := &Host{dnsChain: 7, instances: []Instance{{ID: "rewrite", Plugin: rewrite.instance(), plan: plan}, {ID: "inspect", Plugin: inspect.instance(), plan: plan}}}
		// Stale API fields must never reconstruct the downstream query.
		result := host.ExplainDNS(t.Context(), plugin.DNSExplainRequest{
			Query: dnsReq,
			DNS:   &api.DiagnosticDNS{Name: "stale.example.", Type: "A", Class: "IN"},
		})
		if !result.Complete || !visited {
			t.Fatalf("chain did not reach next plugin: %+v", result)
		}
		if !reflect.DeepEqual(dnsReq.MessageCopy(), original) {
			t.Fatal("explanation mutated caller packet")
		}
	}
}

func TestExplainHTTPScopeMatchesRuntimeChain(t *testing.T) {
	for _, scopes := range [][]plugin.HTTPScope{
		{{Scope: plugin.Scope{{Host: "private.example", Exclude: true}, {Host: "*"}}}},
		{{Scope: plugin.Scope{{Host: "*"}, {Host: "private.example", Exclude: true}}}},
		{{Scope: plugin.Scope{{Host: "*", Exclude: true}}}, {Scope: plugin.Scope{{Host: "private.example", Ports: []uint16{443}}}}},
	} {
		explained := false
		p := &diagnosticTestPlugin{explainHTTP: func(context.Context, plugin.HTTPExplainRequest) plugin.HTTPExplanation {
			explained = true
			return plugin.HTTPExplanation{Complete: true}
		}}
		host := &Host{instances: []Instance{{ID: "test", Plugin: p.instance(), plan: plugin.Plan{HTTP: scopes}}}}
		for _, port := range []uint16{0, 80, 443} {
			p.wrapped, explained = false, false
			host.chain(plugin.Flow{Host: "private.example", Port: port}, func(context.Context, *plugin.HTTPExchange) (*plugin.HTTPResponse, error) { return nil, nil })
			host.ExplainHTTP(t.Context(), plugin.HTTPExplainRequest{Flow: api.DiagnosticFlow{Destination: api.DiagnosticTarget{IP: "private.example", Port: int(port)}}})
			if explained != p.wrapped {
				t.Fatalf("scope mismatch at port %d", port)
			}
		}
	}
}
