// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dns

import (
	"github.com/LostAttractor/kaguya/config"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
)

type RequestRouting struct {
	Rules    []*config_parser.RoutingRule `plugin:"_"`
	Fallback *config_parser.Function      `plugin:"fallback"`
}

type ResponseRouting struct {
	Rules    []*config_parser.RoutingRule `plugin:"_"`
	Fallback *config_parser.Function      `plugin:"fallback"`
}

type Routing struct {
	Request  RequestRouting  `plugin:"request"`
	Response ResponseRouting `plugin:"response"`
}

type Config struct {
	IPVersionPrefer int                    `plugin:"ipversion_prefer"`
	Upstream        []config.KeyableString `plugin:"upstream"`
	Routing         Routing                `plugin:"routing"`
}
