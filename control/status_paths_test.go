// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"testing"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/common"
	"github.com/LostAttractor/kaguya/common/stats"
)

func TestIndexTrafficStatsIncludesRetiredGroupTotals(t *testing.T) {
	snapshot := stats.TrafficSnapshot{
		Paths: map[stats.Path]api.PathStats{
			{NodeID: "current", Outbound: "proxy", Network: common.NetworkTCP4}: {TotalConnections: 1, UploadBytes: 50},
		},
		RetiredGroups: map[string][common.NetworkTypeCount]api.PathStats{"proxy": {{TotalConnections: 2, UploadBytes: 100}}},
		Networks:      [common.NetworkTypeCount]api.PathStats{{TotalConnections: 4, UploadBytes: 200}},
	}
	index := indexTrafficStats(snapshot)
	if sumNetworkStats(snapshot.Networks).UploadBytes != 200 || sumNetworkStats(index.groups["proxy"]).UploadBytes != 150 || index.nodes[groupNodeKey{group: "proxy", nodeID: "current"}].UploadBytes != 50 {
		t.Fatalf("aggregate counters leaked into node detail: %+v", index)
	}
}
