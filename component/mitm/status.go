// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"encoding/json"
	"net"
	"strconv"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/component/plugin"
)

func formatHTTPScopePatterns(scopes []plugin.HTTPScope) []string {
	if len(scopes) == 0 {
		return nil
	}
	var patterns []string
	seen := make(map[string]struct{})
	add := func(pattern string) {
		if pattern == "" {
			return
		}
		if _, exists := seen[pattern]; exists {
			return
		}
		seen[pattern] = struct{}{}
		patterns = append(patterns, pattern)
	}
	for _, scope := range scopes {
		for _, rule := range scope.Scope {
			if rule.Host == "" {
				continue
			}
			prefix := ""
			if rule.Exclude {
				prefix = "!"
			}
			if len(rule.Ports) == 0 || isDefaultHTTPPorts(rule.Ports) {
				add(prefix + rule.Host)
				continue
			}
			for _, port := range rule.Ports {
				if port == 0 {
					continue
				}
				add(prefix + net.JoinHostPort(rule.Host, strconv.Itoa(int(port))))
			}
		}
	}
	return patterns
}

func isDefaultHTTPPorts(ports []uint16) bool {
	if len(ports) != 2 {
		return false
	}
	return (ports[0] == 80 && ports[1] == 443) || (ports[0] == 443 && ports[1] == 80)
}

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
		workerState, workerErr := p.owner.WorkerStatus()
		statsSnap := p.owner.StatsSnapshot()
		result = append(result, api.PluginInstanceStatus{
			ID:                p.ID,
			Type:              p.Type,
			Enabled:           true,
			State:             state,
			Capabilities:      p.owner.Capabilities(),
			WorkerState:       workerState,
			WorkerError:       workerErr,
			HTTPActive:        reason == "",
			HTTPReason:        reason,
			HTTPScopes:        len(p.owner.Plan.HTTP),
			HTTPScopePatterns: formatHTTPScopePatterns(p.owner.Plan.HTTP),
			DNSScopes:         len(p.owner.Plan.DNS),
			DestinationRules:  len(p.owner.Plan.Destinations),
			Routes:            len(p.owner.Plan.EarlyRoutes) + len(p.owner.Plan.Routes),
			Stats:             &statsSnap,
			Operations:        p.owner.Operations(),
		})
	}
	h.mu.Unlock()
	for i, p := range h.instances {
		health := p.owner.Health()
		result[i].Health = string(health.State)
		result[i].HealthReason = health.Reason
		if p.Plugin != nil && p.Plugin.Report != nil {
			details, err := json.Marshal(p.Plugin.Report())
			if err != nil {
				h.options.Logger.WithField("plugin_instance", p.ID).WithError(err).Warn("Marshal plugin status report failed")
				continue
			}
			result[i].Details = details
		}
	}
	return api.PluginStatus{Plugins: result, BufferMemory: h.BufferMemoryStatus()}
}
