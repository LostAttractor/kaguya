// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dnsrouter

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
	dns "github.com/miekg/dns"
)

func testRouterInstance(t *testing.T, body string, outcomes *plugin.OutcomeRecorder) (*plugin.Instance, *Router) {
	t.Helper()
	sections, err := config_parser.Parse("router {" + body + "}")
	if err != nil {
		t.Fatal(err)
	}
	configured, err := Configure(plugin.Spec{Config: sections[0]})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	prepared, err := configured.PrepareFunc()(t.Context(), plugin.ResourceServices{BaseDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := prepared.Build(t.Context(), plugin.RuntimeServices{BaseDir: dir, Outcomes: outcomes})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := plugin.InstanceState[*Router](inst)
	if !ok {
		t.Fatalf("unexpected instance state: %T", inst.State)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return inst, r
}

func testRouter(t *testing.T, body string) *Router {
	t.Helper()
	_, r := testRouterInstance(t, body, nil)
	return r
}

func TestAsisPreservesDownstreamError(t *testing.T) {
	r := testRouter(t, "")
	m := new(dns.Msg).SetQuestion("failed.example.", dns.TypeA)
	wire, _ := new(dns.Msg).SetReply(m).Pack()
	want := errors.New("downstream exchange failed")
	_, err := r.HandleDNS(t.Context(), plugin.NewDNSExchange(plugin.DNSRequest{DNSPacket: plugin.DNSMessage(m), Source: netip.MustParseAddrPort("192.0.2.1:1234"), OriginalDestination: netip.MustParseAddrPort("192.0.2.53:53")}, plugin.DNSExchangeOptions{}), func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		return &plugin.DNSResponse{DNSPacket: plugin.DNSWire(wire)}, want
	})
	if !errors.Is(err, want) {
		t.Fatalf("downstream error lost: %v", err)
	}
}

func TestRouterRequestResponsePolicyAndPreference(t *testing.T) {
	for _, prefer := range []string{"", "ipversion_prefer:4"} {
		t.Run(prefer, func(t *testing.T) {
			r := testRouter(t, prefer+`
upstream { first:'udp://192.0.2.53:53' second:'udp://192.0.2.54:53' }
routing { request { qname(full:blocked.example) -> reject fallback:first }
response { upstream(first) -> second fallback:accept } }
`)
			m := new(dns.Msg).SetQuestion("test.example.", dns.TypeAAAA)
			wire, _ := m.Pack()
			request := plugin.NewDNSExchange(plugin.DNSRequest{DNSPacket: plugin.DNSWire(wire), Network: "udp", Source: netip.MustParseAddrPort("192.0.2.1:1234"), OriginalDestination: netip.MustParseAddrPort("192.0.2.53:53")}, plugin.DNSExchangeOptions{})
			var mu sync.Mutex
			var calls []string
			request.DialContext = func(_ context.Context, network, target, hostname string) (net.Conn, error) {
				mu.Lock()
				calls = append(calls, network+" "+target)
				mu.Unlock()
				conn, peer := net.Pipe()
				go func() {
					defer peer.Close()
					data := make([]byte, 65535)
					n, err := peer.Read(data)
					if err != nil {
						return
					}
					q := new(dns.Msg)
					if q.Unpack(data[:n]) != nil {
						return
					}
					q.Response = true
					if q.Question[0].Qtype == dns.TypeA {
						q.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("198.51.100.1")}}
					} else {
						q.Answer = []dns.RR{&dns.AAAA{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60}, AAAA: net.ParseIP("2001:db8::1")}}
					}
					wire, _ := q.Pack()
					_, _ = peer.Write(wire)
				}()
				return conn, nil
			}
			response, err := r.HandleDNS(t.Context(), request, func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
				t.Fatal("unexpected asis")
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if (len(response.MessageCopy().Answer) == 0) != (prefer != "") {
				t.Fatalf("family preference: %s", response.MessageCopy())
			}
			mu.Lock()
			defer mu.Unlock()
			if len(calls) < 2 || !strings.Contains(strings.Join(calls, ","), "192.0.2.54:53") {
				t.Fatalf("response reroute missing: %v", calls)
			}
			blocked := request.Copy()
			query := blocked.MessageCopy()
			query.Question[0].Name = "blocked.example."
			query.Question[0].Qtype = dns.TypeA
			blocked.DNSPacket = plugin.DNSMessage(query)
			response, err = r.HandleDNS(t.Context(), blocked, nil)
			if err != nil || len(response.MessageCopy().Answer) != 0 {
				t.Fatalf("request rejection: %+v %v", response, err)
			}
		})
	}
}

func TestExplicitServerAndAsisPreserveWire(t *testing.T) {
	r := testRouter(t, "routing { request { fallback:reject } }")
	m := new(dns.Msg).SetQuestion("explicit.example.", dns.TypeA)
	request := plugin.NewDNSExchange(plugin.DNSRequest{DNSPacket: plugin.DNSMessage(m), ServerAssigned: true}, plugin.DNSExchangeOptions{})
	called := false
	_, err := r.HandleDNS(t.Context(), request, func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		called = true
		return nil, nil
	})
	if err != nil || !called {
		t.Fatal("general policy overrode explicit server")
	}
}

func TestRouterTraceReportHealthAndOutcomes(t *testing.T) {
	outcomes := plugin.NewOutcomeRecorder()
	inst, _ := testRouterInstance(t, `
		ipversion_prefer: 4
		upstream { primary: 'udp://192.0.2.53:53' }
		routing { request { qname(full:blocked.example) -> reject fallback: asis } }
	`, outcomes)
	if h := inst.Health(); h.State != plugin.HealthHealthy {
		t.Fatalf("health = %+v", h)
	}
	rep, ok := inst.Report().(Report)
	if !ok || rep.IPVersionPrefer != 4 || rep.RequestRules != 1 || len(rep.Upstreams) != 1 || rep.Upstreams[0] != "primary" {
		t.Fatalf("report = %+v", inst.Report())
	}

	req := func(name string, opts plugin.DNSExchangeOptions) *plugin.DNSExchange {
		return plugin.NewDNSExchange(plugin.DNSRequest{
			DNSPacket:           plugin.DNSMessage(new(dns.Msg).SetQuestion(name, dns.TypeA)),
			Source:              netip.MustParseAddrPort("192.0.2.1:1234"),
			OriginalDestination: netip.MustParseAddrPort("192.0.2.53:53"),
		}, opts)
	}

	// Rejected query and ServerAssigned bypass emit expected trace attribution.
	rejectTrace := plugin.NewTraceRecorder()
	if _, err := inst.DNS(t.Context(), req("blocked.example.", plugin.DNSExchangeOptions{Trace: rejectTrace}), nil); err != nil {
		t.Fatal(err)
	}
	if snap := rejectTrace.Snapshot(); snap.Outcome != "reject" || snap.Reason != "request_policy_reject" {
		t.Fatalf("reject trace = %+v", snap)
	}

	bypassTrace := plugin.NewTraceRecorder()
	bq := req("blocked.example.", plugin.DNSExchangeOptions{Trace: bypassTrace})
	bq.ServerAssigned = true
	if _, err := inst.DNS(t.Context(), bq, func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if snap := bypassTrace.Snapshot(); snap.Outcome != "bypass" || snap.Reason != "server_assigned" {
		t.Fatalf("bypass trace = %+v", snap)
	}
	if len(outcomes.Snapshot()) == 0 {
		t.Fatal("expected recorded router outcomes")
	}

	// Explicit resolver redacts DoH/H3/TLS userinfo/path/query/fragment via TraceRecorder.
	resolverTrace := plugin.NewTraceRecorder()
	rq := req("doh.example.", plugin.DNSExchangeOptions{
		Trace: resolverTrace,
		DialContext: func(context.Context, string, string, string) (net.Conn, error) {
			return nil, context.DeadlineExceeded
		},
	})
	_, _ = inst.DNSResolver(t.Context(), rq, []string{
		"https://user:pass@dns.nextdns.io/secret-id?token=abc#frag",
		"h3://user:pass@dns.example.test/secret?k=v",
		"tls://user:pass@dns.example.test:853",
	})
	want := "https://dns.nextdns.io,h3://dns.example.test,tls://dns.example.test:853"
	if snap := resolverTrace.Snapshot(); snap.Attributes["servers"] != want {
		t.Fatalf("resolver servers = %q, want %q", snap.Attributes["servers"], want)
	}
}
