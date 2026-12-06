// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package status

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/LostAttractor/kaguya/pkg/terminaltext"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
)

func colorPluginState(theme clitable.Theme, state string) func(string) string {
	switch strings.ToLower(state) {
	case "active", "running", "loaded", "ready":
		return theme.OK
	case "disabled", "inactive", "stopped":
		return theme.Dim
	case "error", "failed", "degraded", "unavailable":
		return theme.Error
	default:
		return theme.Warn
	}
}

func formatPluginHealth(theme clitable.Theme, inst api.PluginInstanceStatus) string {
	health := strings.ToLower(terminaltext.Compact(inst.Health))
	if health == "" && strings.EqualFold(inst.WorkerState, "failed") {
		health = "failed"
	}
	switch {
	case health == "" && !inst.Enabled:
		return theme.Dim("disabled")
	case health == "":
		return theme.Dim("-")
	case health == "healthy":
		return theme.OK(health)
	case health == "failed":
		return theme.Error(health)
	default:
		return theme.Warn(health)
	}
}

func formatPluginCapabilities(caps []string) string {
	parts := make([]string, 0, len(caps))
	for _, capName := range caps {
		if clean := terminaltext.Compact(capName); clean != "" {
			parts = append(parts, clean)
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ",")
}

func formatPluginScopes(theme clitable.Theme, inst api.PluginInstanceStatus) string {
	var parts []string
	if inst.HTTPActive || inst.HTTPScopes > 0 || len(inst.HTTPScopePatterns) > 0 || slices.Contains(inst.Capabilities, "http") {
		switch reason := terminaltext.Compact(inst.HTTPReason); {
		case inst.HTTPActive:
			parts = append(parts, theme.OK(fmt.Sprintf("http:%d", inst.HTTPScopes)))
		case !inst.Enabled && inst.HTTPScopes > 0:
			parts = append(parts, theme.Dim(fmt.Sprintf("http:%d", inst.HTTPScopes)))
		case !inst.Enabled:
			parts = append(parts, theme.Dim("http:disabled"))
		case reason != "" && reason != "no_scopes" && inst.HTTPScopes > 0:
			parts = append(parts, theme.Warn(fmt.Sprintf("http:%d(%s)", inst.HTTPScopes, reason)))
		case reason != "" && reason != "no_scopes":
			parts = append(parts, theme.Warn("http:"+reason))
		default:
			parts = append(parts, fmt.Sprintf("http:%d", inst.HTTPScopes))
		}
	}
	for _, item := range []struct {
		label string
		count int
	}{{"dns", inst.DNSScopes}, {"routes", inst.Routes}, {"dnat", inst.DestinationRules}} {
		if item.count > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", item.label, item.count))
		}
	}
	if len(parts) == 0 {
		return theme.Dim("-")
	}
	return strings.Join(parts, " ")
}

func formatPluginStatsCell(theme clitable.Theme, stats *api.PluginInstanceStats) string {
	if stats == nil {
		return theme.Dim("-")
	}
	var parts []string
	add := func(label string, count, mut, errs uint64) {
		if count == 0 && mut == 0 && errs == 0 {
			return
		}
		item := fmt.Sprintf("%s:%d", label, count)
		if errs > 0 {
			item += "/" + theme.Error(fmt.Sprintf("%de", errs))
		}
		parts = append(parts, item)
	}
	add("http", stats.HTTPInvocations, stats.HTTPMutations, stats.HTTPErrors)
	add("dns", stats.DNSInvocations, stats.DNSMutations, stats.DNSErrors)
	add("act", stats.ActionCalls, 0, stats.ActionErrors)
	if len(parts) == 0 {
		return theme.Dim("-")
	}
	return strings.Join(parts, " ")
}

func RenderPlugins(snapshot api.PluginStatus, withSummary bool) string {
	termWidth := getStatusTerminalWidth()
	wrapWidth := 100
	if termWidth > 0 {
		wrapWidth = min(termWidth, 120)
	}
	theme := statusTheme(termWidth)
	wrapTheme := statusTheme(wrapWidth)

	instances := snapshot.Plugins
	memory := snapshot.BufferMemory
	compiledParts := make([]string, 0, len(snapshot.CompiledPlugins))
	for _, name := range snapshot.CompiledPlugins {
		if clean := terminaltext.Line(name); clean != "" {
			compiledParts = append(compiledParts, clean)
		}
	}
	if len(compiledParts) == 0 {
		compiledParts = []string{"none"}
	}
	pluginsHeader := strings.Join(wrapTheme.WrapParts("Plugins  ", "         ", compiledParts, ", ", nil), "\n")
	deniedText := fmt.Sprintf("denied %d", memory.Denied)
	if memory.Denied > 0 {
		deniedText = theme.Warn(deniedText)
	}
	buffersHeader := fmt.Sprintf("Buffers  %.2f / %.2f MiB (peak %.2f MiB, %s)",
		float64(memory.Used)/(1<<20), float64(memory.Limit)/(1<<20), float64(memory.Peak)/(1<<20), deniedText,
	)
	if termWidth > 0 {
		buffersHeader = clitable.Truncate(buffersHeader, termWidth)
	}
	header := pluginsHeader + "\n" + buffersHeader
	if len(instances) == 0 {
		return header + "\n\nPlugins: no configured instances"
	}

	rows := make([]table.Row, 0, len(instances))
	var details strings.Builder
	for _, instance := range instances {
		stateText := terminaltext.Line(instance.State)
		var state any
		if !instance.Enabled {
			if stateText == "" || stateText == "disabled" {
				state = theme.Dim("disabled")
			} else {
				state = clitable.WithParen(stateText, "disabled").Decorate(colorPluginState(theme, stateText))
			}
		} else {
			if stateText == "" {
				state = "-"
			} else {
				state = colorPluginState(theme, stateText)(stateText)
			}
		}
		rows = append(rows, table.Row{
			terminaltext.Line(instance.ID),
			terminaltext.Line(instance.Type),
			state,
			formatPluginHealth(theme, instance),
			formatPluginCapabilities(instance.Capabilities),
			formatPluginScopes(theme, instance),
			formatPluginStatsCell(theme, instance.Stats),
		})
		if withSummary {
			if summary := pluginReportSummary(instance); len(summary) > 0 {
				label := terminaltext.Line(instance.ID) + ": "
				cont := strings.Repeat(" ", text.StringWidthWithoutEscSequences(label))
				decorator := theme.Dim
				switch {
				case strings.EqualFold(instance.Health, "failed") || strings.EqualFold(instance.WorkerState, "failed"):
					decorator = theme.Error
				case strings.EqualFold(instance.Health, "degraded"):
					decorator = theme.Warn
				}
				for _, line := range wrapTheme.WrapParts(label, cont, summary, " · ", decorator) {
					fmt.Fprintf(&details, "\n%s", line)
				}
			}
		}
	}
	cols := []clitable.Column{
		{Header: "INSTANCE", Align: text.AlignLeft, MinWidth: 10, HardMinWidth: 8},
		{Header: "TYPE", Align: text.AlignLeft, DropGroup: 2},
		{Header: "STATE", Align: text.AlignLeft, HardMinWidth: 8},
		{Header: "HEALTH", Align: text.AlignLeft, HardMinWidth: 8},
		{Header: "CAPS", Align: text.AlignLeft, DropGroup: 2},
		{Header: "SCOPES", Align: text.AlignLeft, MinWidth: 8, HardMinWidth: 6},
		{Header: "STATS", Align: text.AlignLeft, DropGroup: 1},
	}
	tableText := theme.AdaptiveTable(cols, rows)
	if details.Len() == 0 {
		return header + "\n\n" + tableText
	}
	return header + "\n\n" + tableText + "\n" + details.String()
}

func summarizePluginStats(stats *api.PluginInstanceStats) []string {
	if stats == nil {
		return nil
	}
	var parts []string
	addProto := func(label string, req, mut, errs uint64, avg float64) {
		if req == 0 && mut == 0 && errs == 0 {
			return
		}
		sub := []string{fmt.Sprintf("%d req", req)}
		if mut > 0 {
			sub = append(sub, fmt.Sprintf("%d mut", mut))
		}
		if errs > 0 {
			sub = append(sub, fmt.Sprintf("%d err", errs))
		}
		if avg > 0 {
			sub = append(sub, fmt.Sprintf("%.1fms avg", avg))
		}
		parts = append(parts, label+": "+strings.Join(sub, ", "))
	}
	addProto("http", stats.HTTPInvocations, stats.HTTPMutations, stats.HTTPErrors, stats.HTTPAvgMS)
	addProto("dns", stats.DNSInvocations, stats.DNSMutations, stats.DNSErrors, stats.DNSAvgMS)
	if stats.ActionCalls > 0 || stats.ActionErrors > 0 {
		sub := []string{fmt.Sprintf("%d calls", stats.ActionCalls)}
		if stats.ActionErrors > 0 {
			sub = append(sub, fmt.Sprintf("%d err", stats.ActionErrors))
		}
		parts = append(parts, "actions: "+strings.Join(sub, ", "))
	}
	if stats.Active > 0 {
		parts = append(parts, fmt.Sprintf("active=%d", stats.Active))
	}
	return parts
}

func summarizePluginOperations(ops []api.PluginOperationCount) []string {
	grouped := make(map[string][]api.PluginOperationCount)
	for _, op := range ops {
		if name, outcome := terminaltext.Compact(op.Operation), terminaltext.Compact(op.Outcome); name != "" && outcome != "" {
			grouped[name] = append(grouped[name], api.PluginOperationCount{Outcome: outcome, Count: op.Count})
		}
	}
	parts := make([]string, 0, len(grouped))
	for _, name := range slices.Sorted(maps.Keys(grouped)) {
		entries := grouped[name]
		slices.SortFunc(entries, func(a, b api.PluginOperationCount) int { return strings.Compare(a.Outcome, b.Outcome) })
		outcomes := make([]string, len(entries))
		for i, e := range entries {
			outcomes[i] = fmt.Sprintf("%s=%d", e.Outcome, e.Count)
		}
		parts = append(parts, name+": "+strings.Join(outcomes, ", "))
	}
	return parts
}

// Nested reports stay available through --verbose, --json or the plugin's status command.
func pluginReportSummary(instance api.PluginInstanceStatus) []string {
	var parts []string
	health, healthReason := terminaltext.Compact(instance.Health), terminaltext.Compact(instance.HealthReason)
	switch {
	case (strings.EqualFold(health, "degraded") || strings.EqualFold(health, "failed")) && healthReason != "":
		parts = append(parts, fmt.Sprintf("health=%s (%s)", health, healthReason))
	case strings.EqualFold(health, "degraded") || strings.EqualFold(health, "failed"):
		parts = append(parts, "health="+health)
	case healthReason != "":
		parts = append(parts, "health="+healthReason)
	}
	workerState, workerErr := terminaltext.Compact(instance.WorkerState), terminaltext.Compact(instance.WorkerError)
	switch {
	case workerState != "" && !strings.EqualFold(workerState, "none") && workerErr != "":
		parts = append(parts, fmt.Sprintf("worker=%s (%s)", workerState, workerErr))
	case workerState != "" && !strings.EqualFold(workerState, "none") && !strings.EqualFold(workerState, "running"):
		parts = append(parts, "worker="+workerState)
	case (workerState == "" || strings.EqualFold(workerState, "none")) && workerErr != "":
		parts = append(parts, "worker_error="+workerErr)
	}
	parts = append(parts, summarizePluginStats(instance.Stats)...)
	parts = append(parts, summarizePluginOperations(instance.Operations)...)

	var fields map[string]any
	if len(instance.Details) > 0 && json.Unmarshal(instance.Details, &fields) == nil {
		type scalar struct {
			name string
			val  any
		}
		var scalars []scalar
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			switch v := fields[name].(type) {
			case bool:
				if name != "enabled" || v != instance.Enabled {
					scalars = append(scalars, scalar{name, v})
				}
			case float64:
				scalars = append(scalars, scalar{name, v})
			case string:
				scalars = append(scalars, scalar{name, terminaltext.Compact(v)})
			}
		}
		filterZeros, hiddenZero := len(scalars) > 4, 0
		for _, item := range scalars {
			if num, ok := item.val.(float64); ok {
				if filterZeros && num == 0 {
					hiddenZero++
					continue
				}
				parts = append(parts, fmt.Sprintf("%s=%s", terminaltext.Line(item.name), strconv.FormatFloat(num, 'f', -1, 64)))
				continue
			}
			parts = append(parts, fmt.Sprintf("%s=%v", terminaltext.Line(item.name), item.val))
		}
		if hiddenZero > 0 {
			parts = append(parts, fmt.Sprintf("(%d zero counters hidden; -v for full)", hiddenZero))
		}
	}
	return parts
}
