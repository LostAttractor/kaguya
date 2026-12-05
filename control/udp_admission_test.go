// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/common/stats"
	"github.com/LostAttractor/kaguya/component/outbound"
	"github.com/LostAttractor/kaguya/component/outbound/dialer"
	"github.com/LostAttractor/kaguya/component/sniffing"
	"github.com/LostAttractor/kaguya/pkg/outbound/netproxy"
)

type failedPacketDialer struct{ calls int }

func (*failedPacketDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("fixture dial failure")
}
func (d *failedPacketDialer) ListenPacket(context.Context, string) (net.PacketConn, error) {
	d.calls++
	return nil, errors.New("fixture packet failure")
}

func TestFailedUDPFallbackIsNotEstablished(t *testing.T) {
	data := new(failedPacketDialer)
	option := new(dialer.GlobalOption)
	group := func(name string, checked bool, kind outbound.GroupKind) *outbound.DialerGroup {
		d := dialer.NewDialer(netproxy.NewRuntime(netproxy.Layer{Data: data}), option, &dialer.Property{Name: name}, checked, name)
		g := outbound.NewDialerGroup(option, name, kind, []*dialer.Dialer{d}, []*dialer.Annotation{{}}, dialer.DialerSelectionPolicy{})
		t.Cleanup(func() { _ = g.Close() })
		return g
	}
	direct := group("direct", false, outbound.GroupKindSingleAlwaysAlive)
	block := group("block", false, outbound.GroupKindInvisible)
	unavailable := group("unavailable", true, outbound.GroupKindSelector)
	pool := new(UdpEndpointPool)
	t.Cleanup(pool.closeAll)
	c := &ControlPlane{udpEndpoints: pool, outbounds: []*outbound.DialerGroup{direct, block, unavailable}, noConnectivityOutbound: consts.OutboundDirect}
	src, dst := netip.MustParseAddrPort("192.0.2.1:12345"), netip.MustParseAddrPort("198.51.100.1:443")
	endpoint := &UdpEndpoint{firstDst: dst, NatTimeout: time.Minute, pending: &udpSetup{routingResult: &routingResult{Outbound: 2}, sniffer: sniffing.NewPacketSniffer(nil)}}
	before := stats.DefaultStore.DirectFallbackConnections()
	lock, _ := pool.UdpEndpointKeyLocker.Lock(src)
	pool.addLocked(src, endpoint)
	err := c.initializeUDP(t.Context(), nil, endpoint, src, dst, &udpPacket{data: []byte("packet")})
	pool.UdpEndpointKeyLocker.Unlock(src, lock)
	if data.calls != 1 || endpoint.conn != nil {
		t.Fatalf("fixture missed failed association: calls=%d conn=%v err=%v", data.calls, endpoint.conn, err)
	}
	if got := stats.DefaultStore.DirectFallbackConnections(); got != before {
		t.Fatalf("failed association added established fallback: before=%d after=%d err=%v", before, got, err)
	}
}

func TestUDPSetupRetriesAtPacketCapAfterSlowSlotFrees(t *testing.T) {
	data := new(failedPacketDialer)
	option := new(dialer.GlobalOption)
	d := dialer.NewDialer(netproxy.NewRuntime(netproxy.Layer{Data: data}), option, &dialer.Property{Name: "direct"}, false, "direct")
	direct := outbound.NewDialerGroup(option, "direct", outbound.GroupKindSingleAlwaysAlive, []*dialer.Dialer{d}, []*dialer.Annotation{{}}, dialer.DialerSelectionPolicy{})
	t.Cleanup(func() { _ = direct.Close() })
	pool := new(UdpEndpointPool)
	t.Cleanup(pool.closeAll)
	c := &ControlPlane{udpEndpoints: pool, outbounds: []*outbound.DialerGroup{direct}}
	src, dst := netip.MustParseAddrPort("192.0.2.3:23457"), netip.MustParseAddrPort("198.51.100.3:443")
	endpoint := &UdpEndpoint{firstDst: dst, NatTimeout: time.Minute, pending: &udpSetup{routingResult: &routingResult{Outbound: 0}, sniffer: sniffing.NewPacketSniffer(nil)}}
	for range maxUDPSetupPackets {
		if !endpoint.pending.appendPacket(&udpPacket{data: []byte("pkt")}) {
			t.Fatal("failed to fill setup packets")
		}
	}
	lock, _ := pool.UdpEndpointKeyLocker.Lock(src)
	defer pool.UdpEndpointKeyLocker.Unlock(src, lock)
	pool.addLocked(src, endpoint)

	// Saturate slow slot so the 65th packet drops without wedging.
	var slow atomic.Int32
	slow.Store(maxConcurrentUDPSlowWork)
	slot := &udpWriteSlot{slow: &slow}
	if err := c.initializeUDP(t.Context(), slot, endpoint, src, dst, &udpPacket{data: []byte("retry1")}); err != nil {
		t.Fatalf("unexpected error while slow slot saturated: %v", err)
	}
	if data.calls != 0 {
		t.Fatalf("unexpected dial while slow slot saturated: calls=%d", data.calls)
	}
	slow.Store(0)

	// Next packet must retry initialization instead of returning early on appendPacket failure.
	_ = c.initializeUDP(t.Context(), slot, endpoint, src, dst, &udpPacket{data: []byte("retry2")})
	if data.calls != 1 {
		t.Fatalf("expected setup retry after slow slot freed: calls=%d", data.calls)
	}
}
