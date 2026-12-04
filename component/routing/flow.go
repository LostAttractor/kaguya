// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package routing

import (
	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
)

// FlowRule adds a control effect without selecting a routing outbound.
type FlowRule struct {
	Filter  []*config_parser.Function
	Action  consts.MatchAction
	Sources []config_parser.RuleSource
}
