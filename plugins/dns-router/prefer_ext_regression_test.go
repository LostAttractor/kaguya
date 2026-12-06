// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dnsrouter

import (
	"context"
	"fmt"
	"net"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
	dns "github.com/miekg/dns"
)

func TestResponseRoutingAllowsExtResponseIP(t *testing.T) {
	sections, err := config_parser.Parse(`
		dns {
			upstream { primary: 'udp://192.0.2.53:53' }
			routing {
				request { fallback: primary }
				response {
					ip(ext:'geoip.dat:cn') -> accept
					fallback: accept
				}
			}
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Configure(plugin.Spec{Config: sections[0]}); err != nil {
		t.Fatalf("Configure rejected ip(ext:geoip.dat:cn) in response routing: %v", err)
	}
}

func TestIPVersionPreferPreservesNODATASOAAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rcode    int
		withSOA  bool
		wantCode int
		wantNs   int
	}{
		{"nodata with SOA", dns.RcodeSuccess, true, dns.RcodeSuccess, 1},
		{"servfail", dns.RcodeServerFailure, false, dns.RcodeServerFailure, 0},
		{"nxdomain", dns.RcodeNameError, false, dns.RcodeNameError, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := exchangeServer(t, "udp", func(q *dns.Msg) *dns.Msg {
				if q.Question[0].Qtype == dns.TypeA {
					reply := new(dns.Msg).SetReply(q)
					reply.Answer = []dns.RR{&dns.A{
						Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
						A:   net.IPv4(192, 0, 2, 1),
					}}
					return reply
				}
				reply := new(dns.Msg).SetRcode(q, tc.rcode)
				if tc.withSOA {
					reply.Ns = []dns.RR{&dns.SOA{
						Hdr:    dns.RR_Header{Name: "example.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 60},
						Ns:     "ns.example.",
						Mbox:   "hostmaster.example.",
						Minttl: 60,
					}}
				}
				return reply
			})
			r := testRouter(t, fmt.Sprintf(`
				ipversion_prefer: 4
				upstream { primary: 'udp://%s' }
				routing { request { fallback: primary } response { fallback: accept } }
			`, addr))
			req := safetyRequest(dns.TypeAAAA)
			req.DialContext = func(ctx context.Context, network, target, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, target)
			}
			resp, err := r.HandleDNS(t.Context(), req, nil)
			if err != nil || resp == nil {
				t.Fatalf("HandleDNS failed: resp=%v err=%v", resp, err)
			}
			got := resp.MessageCopy()
			if got.Rcode != tc.wantCode || len(got.Ns) != tc.wantNs {
				t.Fatalf("got rcode=%d ns=%d, want rcode=%d ns=%d", got.Rcode, len(got.Ns), tc.wantCode, tc.wantNs)
			}
		})
	}
}
