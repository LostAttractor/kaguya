// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"github.com/LostAttractor/kaguya/component/mitm/verify"
	"github.com/LostAttractor/kaguya/component/plugin"
)

// MITMTests belongs to the current immutable host generation. API owners
// drain requests before replacing that host.
func (c *planeHTTP) MITMTests() *mitmverify.Service {
	if host := c.MITMHost(); host != nil {
		for _, instance := range host.Instances() {
			if tests, ok := plugin.InstanceState[*mitmverify.Service](instance.Plugin); ok {
				return tests
			}
		}
	}
	return nil
}
