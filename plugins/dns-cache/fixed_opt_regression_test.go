// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dnscache

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	dns "github.com/miekg/dns"
)

func TestFixedTTLHonorsTTLWithShortNsExtraAndPreservesTruncatedAD(t *testing.T) {
	c := testCache(t, "fixed_domain_ttl { fixed.example: 300 }")
	reqMsg := new(dns.Msg).SetQuestion("fixed.example.", dns.TypeA)
	reqMsg.SetEdns0(1232, true)
	req := plugin.NewDNSExchange(plugin.DNSRequest{
		DNSPacket: plugin.DNSMessage(reqMsg),
		Upstream:  "udp://192.0.2.53:53",
		Egress:    "direct",
	}, plugin.DNSExchangeOptions{})

	// 1. Positive answer whose Ns record has TTL=0 must still cache for 300s and not fabricate OPT when upstream omitted OPT.
	reply := new(dns.Msg).SetReply(reqMsg)
	reply.Answer = []dns.RR{&dns.A{
		Hdr: dns.RR_Header{Name: "fixed.example.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 10},
		A:   net.IPv4(192, 0, 2, 1),
	}}
	reply.Ns = []dns.RR{&dns.NS{
		Hdr: dns.RR_Header{Name: "fixed.example.", Rrtype: dns.TypeNS, Class: dns.ClassINET, Ttl: 0},
		Ns:  "ns1.fixed.example.",
	}}
	stored := c.StoreDNSUpstream(req, &plugin.DNSResponse{
		DNSPacket:  plugin.DNSMessage(reply),
		ReceivedAt: time.Now(),
		Origin:     "udp://192.0.2.53:53",
	})
	if stored.MessageCopy().Answer[0].Header().Ttl != 300 {
		t.Fatalf("returned answer TTL = %d, want 300", stored.MessageCopy().Answer[0].Header().Ttl)
	}
	hit := c.LookupDNSUpstream(req)
	if hit == nil {
		t.Fatal("fixed_domain_ttl entry was not cached when Ns had TTL=0")
	}
	hitMsg := hit.MessageCopy()
	if hitMsg.IsEdns0() != nil {
		t.Fatalf("cache hit fabricated OPT for non-EDNS0 upstream: %v", hitMsg.IsEdns0())
	}
	if hitMsg.Answer[0].Header().Ttl < 295 {
		t.Fatalf("cached TTL = %d, want ~300", hitMsg.Answer[0].Header().Ttl)
	}

	// 2. Truncated reply must not have AD cleared or be repacked by fixed_domain_ttl.
	trunc := new(dns.Msg).SetReply(reqMsg)
	trunc.Truncated = true
	trunc.AuthenticatedData = true
	rawTrunc, err := trunc.Pack()
	if err != nil {
		t.Fatal(err)
	}
	resp := &plugin.DNSResponse{DNSPacket: plugin.DNSWire(rawTrunc), ReceivedAt: time.Now()}
	out := c.StoreDNSUpstream(req, resp)
	if !out.MessageCopy().AuthenticatedData {
		t.Fatal("fixed_domain_ttl cleared AD on truncated reply")
	}

	// 3. Empty-answer NXDOMAIN must not have AD cleared by fixed_domain_ttl.
	nx := new(dns.Msg).SetRcode(reqMsg, dns.RcodeNameError)
	nx.AuthenticatedData = true
	nx.Ns = []dns.RR{&dns.SOA{
		Hdr:    dns.RR_Header{Name: "fixed.example.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 60},
		Ns:     "ns.fixed.example.",
		Mbox:   "hostmaster.fixed.example.",
		Minttl: 60,
	}}
	nxOut := c.StoreDNSUpstream(req, &plugin.DNSResponse{
		DNSPacket:  plugin.DNSMessage(nx),
		ReceivedAt: time.Now(),
		Origin:     "udp://192.0.2.53:53",
	})
	if !nxOut.MessageCopy().AuthenticatedData {
		t.Fatal("fixed_domain_ttl cleared AD on empty-answer NXDOMAIN")
	}
	_ = netip.Addr{}
}
