// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package api

import "encoding/json"

// PluginStatus keeps process-wide resources independent of instance selection.
type PluginStatus struct {
	CompiledPlugins []string               `json:"compiled_plugins"`
	BufferMemory    BufferMemoryStatus     `json:"buffer_memory"`
	Plugins         []PluginInstanceStatus `json:"plugins,omitempty"`
}

// PluginInstanceStats summarizes host-owned invocation counters and average
// wall-clock latencies for a live plugin instance. Values project from the
// same atomic counters exported to Prometheus.
type PluginInstanceStats struct {
	HTTPInvocations uint64  `json:"http_invocations,omitzero"`
	HTTPMutations   uint64  `json:"http_mutations,omitzero"`
	HTTPErrors      uint64  `json:"http_errors,omitzero"`
	HTTPAvgMS       float64 `json:"http_avg_ms,omitzero"`
	DNSInvocations  uint64  `json:"dns_invocations,omitzero"`
	DNSMutations    uint64  `json:"dns_mutations,omitzero"`
	DNSErrors       uint64  `json:"dns_errors,omitzero"`
	DNSAvgMS        float64 `json:"dns_avg_ms,omitzero"`
	ActionCalls     uint64  `json:"action_calls,omitzero"`
	ActionErrors    uint64  `json:"action_errors,omitzero"`
	Active          int64   `json:"active,omitzero"`
}

// PluginOperationCount reports one plugin-recorded (operation, outcome) count
// projected from RuntimeServices.Outcomes.
type PluginOperationCount struct {
	Operation string `json:"operation"`
	Outcome   string `json:"outcome"`
	Count     uint64 `json:"count"`
}

// PluginInstanceStatus excludes plugin configuration and its credentials.
// Reports may include explicit script output, such as notifications; Details
// is omitted from HTTP responses without administrator privileges.
type PluginInstanceStatus struct {
	ID               string                 `json:"id"`
	Type             string                 `json:"type"`
	Enabled          bool                   `json:"enabled"`
	State            string                 `json:"state"`
	Capabilities     []string               `json:"capabilities,omitempty"`
	Health           string                 `json:"health,omitempty"`
	HealthReason     string                 `json:"health_reason,omitempty"`
	WorkerState      string                 `json:"worker_state,omitempty"`
	WorkerError      string                 `json:"worker_error,omitempty"`
	HTTPActive        bool                   `json:"http_active,omitzero"`
	HTTPReason        string                 `json:"http_reason,omitempty"`
	HTTPScopes        int                    `json:"http_scopes,omitzero"`
	HTTPScopePatterns []string               `json:"http_scope_patterns,omitempty"` // Display summary of declared scopes.
	DNSScopes         int                    `json:"dns_scopes,omitzero"`
	DestinationRules int                    `json:"destination_rules,omitzero"`
	Routes           int                    `json:"routes,omitzero"`
	Stats            *PluginInstanceStats   `json:"stats,omitempty"`
	Operations       []PluginOperationCount `json:"operations,omitempty"`
	Details          json.RawMessage        `json:"details,omitempty"`
}

// BufferMemoryStatus describes the process-wide MITM body buffer budget.
// Limit, Used and Peak are bytes; Denied counts rejected reservations.
type BufferMemoryStatus struct {
	Limit  int64  `json:"limit"`
	Used   int64  `json:"used"`
	Peak   int64  `json:"peak"`
	Denied uint64 `json:"denied"`
}
