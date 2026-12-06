// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	dns "github.com/miekg/dns"
)

func TestResolveSystemDNSLargeEDNS0AndFallback(t *testing.T) {
	// Start a local UDP DNS server returning a >512-byte TXT response with EDNS0.
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	udpAddr := pc.LocalAddr().(*net.UDPAddr)

	bigTXT := strings.Repeat("a", 200)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var q dns.Msg
			if q.Unpack(buf[:n]) != nil {
				continue
			}
			reply := new(dns.Msg).SetReply(&q)
			reply.SetEdns0(1232, false)
			for range 4 {
				reply.Answer = append(reply.Answer, &dns.TXT{
					Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60},
					Txt: []string{bigTXT},
				})
			}
			wire, err := reply.Pack()
			if err != nil {
				continue
			}
			_, _ = pc.WriteTo(wire, from)
		}
	}()

	// Write a resolv.conf with a bad first nameserver (closed port on loopback? Better: use a custom dialer via resolv.conf with two servers).
	resolv := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(resolv, []byte("nameserver 192.0.2.254\nnameserver 127.0.0.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	origPath := systemResolvConfPath
	systemResolvConfPath = resolv
	t.Cleanup(func() { systemResolvConfPath = origPath })

	origDial := net.DefaultResolver.Dial
	net.DefaultResolver.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		if strings.HasPrefix(address, "192.0.2.254:") {
			return nil, net.ErrClosed
		}
		return (&net.Dialer{}).DialContext(ctx, network, udpAddr.String())
	}
	t.Cleanup(func() { net.DefaultResolver.Dial = origDial })

	query := new(dns.Msg).SetQuestion("large.example.", dns.TypeTXT)
	query.SetEdns0(1232, false)
	req := plugin.NewDNSExchange(plugin.DNSRequest{
		DNSPacket: plugin.DNSMessage(query),
	}, plugin.DNSExchangeOptions{})
	resp, err := resolveSystemDNS(t.Context(), req)
	if err != nil {
		t.Fatalf("resolveSystemDNS failed: %v", err)
	}
	msg := resp.MessageCopy()
	if len(msg.Answer) != 4 {
		t.Fatalf("got %d TXT answers, want 4", len(msg.Answer))
	}

	// Verify multi-server list with "system" uses system resolver instead of dialing literal "system".
	got, err := resolveHostServers(t.Context(), req, []string{"system", "192.0.2.53"}, func(context.Context, *plugin.DNSExchange) (*plugin.DNSResponse, error) {
		return nil, net.ErrClosed
	})
	if err != nil || got == nil || len(got.MessageCopy().Answer) != 4 {
		t.Fatalf("multi-server system race failed: resp=%v err=%v", got, err)
	}
}
