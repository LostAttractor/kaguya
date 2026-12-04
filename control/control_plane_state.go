// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"context"
	"net/netip"
	"sync"
	"sync/atomic"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/common/clientmatch"
	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/component/outbound"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/settings"
	"github.com/LostAttractor/kaguya/config"
)

// Outbounds are immutable after preparation; callbacks consume the published snapshot.
type planeOutbounds struct {
	outbounds              []*outbound.DialerGroup
	outboundReleases       []func() error
	borrowedOutbounds      map[*outbound.DialerGroup]bool
	connectivityOutbounds  atomic.Pointer[[]*outbound.DialerGroup]
	criticalOutbounds      []bool
	outboundCheckAsync     []bool
	noConnectivityOutbound consts.OutboundIndex
}

type planeTraffic struct {
	tcpConnections   *tcpConnectionTracker
	udpTaskPool      *udpTaskPool
	udpSlowWork      atomic.Int32
	udpEndpoints     *UdpEndpointPool
	tcpSetupCtx      context.Context
	cancelTCPSetups  context.CancelFunc
	udpDraining      atomic.Bool
	abortConnections atomic.Bool
}

type planeHTTP struct {
	mitmHost         *mitm.Host
	pendingMITM      *PreparedMITM
	pluginStatus     api.PluginStatus
	mitmPlan         plugin.Plan // Accepted, expanded routing inputs; immutable.
	mitmMu           sync.RWMutex
	mitmHandoff      *mitmHandoff
	retiredHosts     sync.WaitGroup
	workerRoundTrips sync.WaitGroup
	mitmClients      clientmatch.Matcher
	mitmEnabled      bool
	httpClients      httpClientAdmission
}

type planeAPI struct {
	settings   *settings.Store
	settingsMu sync.Mutex
	apiListen  string
	apiPort    uint16
	clients    map[string]config.Client
	apiBypass  []netip.AddrPort
}
