// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"github.com/LostAttractor/kaguya/common"
	"github.com/LostAttractor/kaguya/common/consts"
)

func diagnosticNetworkIndex(proto consts.L4ProtoType, family consts.IpVersionType) common.NetworkIndex {
	network := common.NetworkType{L4Proto: consts.L4ProtoStr_TCP, IpVersion: family.ToIpVersionStr()}
	if proto&consts.L4ProtoType_UDP != 0 {
		network.L4Proto = consts.L4ProtoStr_UDP
	}
	return network.Index()
}
