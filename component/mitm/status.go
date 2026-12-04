// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"encoding/json"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/plugin"
)

func (h *Host) Status() api.PluginStatus {
	h.mu.Lock()
	state := "prepared"
	if h.started {
		state = "active"
	}
	if h.closed {
		state = "draining"
	}
	result := make([]api.PluginInstanceStatus, 0, len(h.instances))
	for _, p := range h.instances {
		reason := ""
		switch {
		case len(p.owner.Plan.HTTP) == 0:
			reason = "no_scopes"
		case h.options.DisableHTTP:
			reason = "mitm_disabled"
		case state != "active":
			reason = state
		}
		result = append(result, api.PluginInstanceStatus{
			ID: p.ID, Type: p.Type, Enabled: true, State: state,
			DeclaredScopes: len(p.owner.Plan.HTTP), Scopes: len(p.plan.HTTP),
			HTTPActive: reason == "", HTTPReason: reason, DestinationRules: len(p.plan.Destinations),
		})
	}
	h.mu.Unlock()
	for i, p := range h.instances {
		if reporter, ok := p.Plugin.(plugin.Reporter); ok {
			details, err := json.Marshal(reporter.Report())
			if err != nil {
				h.options.Logger.WithField("plugin_instance", p.ID).WithError(err).Warn("Marshal plugin status report failed")
				continue
			}
			result[i].Details = details
		}
	}
	return api.PluginStatus{Plugins: result, BufferMemory: h.BufferMemoryStatus()}
}
