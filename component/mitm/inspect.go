// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"slices"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
)

const (
	DefaultInspectMaxBodyBytes int64 = 64 << 10 // 64 KiB
	MaxInspectMaxBodyBytes     int64 = 4 << 20  // 4 MiB hard cap
	maxInspectorBudgetCap      int64 = 32 << 20 // 32 MiB sub-budget ceiling
)

// InspectConfig selects L7 inspection by host rules or compiled plugin scopes.
type InspectConfig struct {
	Enabled       bool
	Scope         plugin.Scope
	Plugins       []string
	CaptureBody   bool
	MaxBodyBytes  int64
	RedactHeaders bool
	pluginScopes  []plugin.Scope
}

// DefaultInspectConfig returns safe inspection defaults: disabled, metadata
// only, sensitive headers redacted, and 64 KiB body cap.
func DefaultInspectConfig() InspectConfig {
	return InspectConfig{
		Enabled:       false,
		CaptureBody:   false,
		MaxBodyBytes:  DefaultInspectMaxBodyBytes,
		RedactHeaders: true,
	}
}

func normalizeInspectConfig(cfg InspectConfig) InspectConfig {
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = DefaultInspectMaxBodyBytes
	}
	if cfg.MaxBodyBytes > MaxInspectMaxBodyBytes {
		cfg.MaxBodyBytes = MaxInspectMaxBodyBytes
	}
	if len(cfg.Scope) > 0 {
		cloned := make(plugin.Scope, len(cfg.Scope))
		for i, rule := range cfg.Scope {
			rule.Ports = slices.Clone(rule.Ports)
			cloned[i] = rule
		}
		cfg.Scope = cloned
	} else {
		cfg.Scope = nil
	}
	return cfg
}

func (i *InspectConfig) matches(host string, port uint16) bool {
	return i.Scope.Match(host, port) || slices.ContainsFunc(i.pluginScopes, func(scope plugin.Scope) bool {
		return scope.Match(host, port)
	})
}

func (h *Host) inspectablePlugin(id string) []plugin.HTTPScope {
	for _, p := range h.instances {
		if p.ID == id {
			return p.plan.HTTP
		}
	}
	return nil
}

// HasInspectablePlugin reports whether id declares an allowed HTTP scope.
func (h *Host) HasInspectablePlugin(id string) bool {
	return slices.ContainsFunc(h.inspectablePlugin(id), func(scope plugin.HTTPScope) bool {
		return hasAllowedInspectRule(scope.Scope)
	})
}

func hasAllowedInspectRule(scope plugin.Scope) bool {
	return slices.ContainsFunc(scope, func(rule plugin.HostRule) bool { return !rule.Exclude })
}

// Active reports whether inspection is enabled and has an allowed scope.
func (i InspectConfig) Active() bool {
	return i.Enabled && (len(i.pluginScopes) > 0 || hasAllowedInspectRule(i.Scope))
}

func newInspectorBudget(bufferMemoryLimit int64) *membuffer.Budget {
	if bufferMemoryLimit <= 0 {
		bufferMemoryLimit = DefaultBufferMemoryLimit
	}
	limit := min(maxInspectorBudgetCap, bufferMemoryLimit/4)
	if limit <= 0 {
		limit = 1
	}
	return membuffer.NewBudget(limit)
}

// SetInspect atomically updates the runtime L7 inspection policy on h.
func (h *Host) SetInspect(cfg InspectConfig) {
	if h == nil {
		return
	}
	normalized := normalizeInspectConfig(cfg)
	normalized.pluginScopes = nil
	normalized.Plugins = nil
	for _, id := range cfg.Plugins {
		if slices.Contains(normalized.Plugins, id) {
			continue
		}
		before := len(normalized.pluginScopes)
		for _, scope := range h.inspectablePlugin(id) {
			if hasAllowedInspectRule(scope.Scope) {
				normalized.pluginScopes = append(normalized.pluginScopes, scope.Scope)
			}
		}
		if len(normalized.pluginScopes) > before {
			normalized.Plugins = append(normalized.Plugins, id)
		}
	}
	for {
		current := h.inspect.Load()
		if current != nil && inspectConfigEqual(current, &normalized) || h.inspect.CompareAndSwap(current, &normalized) {
			return
		}
	}
}

// Inspect returns a copy of the current runtime L7 inspection configuration.
func (h *Host) Inspect() InspectConfig {
	if h == nil {
		return DefaultInspectConfig()
	}
	cur := h.inspect.Load()
	if cur == nil {
		return DefaultInspectConfig()
	}
	cfg := normalizeInspectConfig(*cur)
	cfg.Plugins = slices.Clone(cfg.Plugins)
	return cfg
}

// InspectBudgetStatus reports memory usage of the dedicated inspector body sub-budget.
func (h *Host) InspectBudgetStatus() membuffer.Status {
	if h == nil || h.inspectBudget == nil {
		return membuffer.Status{}
	}
	return h.inspectBudget.Status()
}

func inspectConfigEqual(a, b *InspectConfig) bool {
	var ca, cb InspectConfig
	if a != nil {
		ca = *a
	} else {
		ca = DefaultInspectConfig()
	}
	if b != nil {
		cb = *b
	} else {
		cb = DefaultInspectConfig()
	}
	if ca.Enabled != cb.Enabled ||
		ca.CaptureBody != cb.CaptureBody ||
		ca.MaxBodyBytes != cb.MaxBodyBytes ||
		ca.RedactHeaders != cb.RedactHeaders ||
		!slices.Equal(ca.Plugins, cb.Plugins) ||
		len(ca.Scope) != len(cb.Scope) {
		return false
	}
	for i := range ca.Scope {
		if ca.Scope[i].Host != cb.Scope[i].Host ||
			ca.Scope[i].Exclude != cb.Scope[i].Exclude ||
			!slices.Equal(ca.Scope[i].Ports, cb.Scope[i].Ports) {
			return false
		}
	}
	return true
}
