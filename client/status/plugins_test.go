// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package status

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/api"
	"github.com/jedib0t/go-pretty/v6/text"
)

func assertPluginOutput(t *testing.T, label, out string, want, forbid []string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Fatalf("%s missing %q:\n%s", label, s, out)
		}
	}
	for _, s := range forbid {
		if strings.Contains(out, s) {
			t.Fatalf("%s unexpectedly contained %q:\n%s", label, s, out)
		}
	}
}

func TestRenderPluginsRealisticSummaryAndMultibyteWrap(t *testing.T) {
	withoutStatusColors(t)
	snap := api.PluginStatus{
		CompiledPlugins: []string{"bilijump", "surge", "youtube"},
		BufferMemory:    api.BufferMemoryStatus{Limit: 256 << 20, Peak: 1480 << 10},
		Plugins: []api.PluginInstanceStatus{
			{ID: "surge", Type: "surge", Enabled: true, State: "active", Capabilities: []string{"http", "routing", "dnat"}, Health: "healthy", HTTPActive: true, HTTPScopes: 12, DestinationRules: 8, Routes: 3, Details: json.RawMessage(`{"enabled":true}`)},
			{ID: "bilijump", Type: "bilijump", Enabled: true, State: "active", Capabilities: []string{"http", "worker"}, Health: "healthy", WorkerState: "running", HTTPActive: true, HTTPScopes: 1, Details: json.RawMessage(`{"awaiting_danmaku":0,"cached":0,"configured_model":"gpt-6.1-sol","danmaku_prefix_ms":120000,"danmaku_window_ms":15000,"failed":0,"invalid_cookie":0,"missing_cookie":0,"no_subtitle":0,"partial":0,"queued":0,"retry_wait":0,"running":0,"skipped":0,"task_timeout_ms":120000}`)},
			{ID: "kaguya-mitm-test", Type: "mitm-test", Enabled: true, State: "active", Capabilities: []string{"http"}, Health: "healthy", HTTPActive: true, HTTPScopes: 1},
		},
	}

	out := RenderPlugins(snap, true)
	assertPluginOutput(t, "RenderPlugins", out,
		[]string{"Plugins  bilijump, surge, youtube", "Buffers  0.00 / 256.00 MiB", "HEALTH", "CAPS", "http:12", "routes:3", "dnat:8", "bilijump: configured_model=gpt-6.1-sol", "(11 zero counters hidden; -v for full)"},
		[]string{"surge: enabled=true", "kaguya-mitm-test:"},
	)
	for line := range strings.SplitSeq(out, "\n") {
		if w := text.StringWidthWithoutEscSequences(line); w > 100 {
			t.Fatalf("RenderPlugins line exceeded 100 cols (%d): %q", w, line)
		}
	}

	// Multibyte instance ID continuation indentation must use display width (10), not byte length (14).
	cjkOut := RenderPlugins(api.PluginStatus{Plugins: []api.PluginInstanceStatus{{
		ID: "代理插件", Type: "custom", Enabled: true, State: "active", Capabilities: []string{"http"}, Health: "healthy", HTTPActive: true, HTTPScopes: 1,
		Details: json.RawMessage(`{"alpha":"11111111111111111111","beta":"22222222222222222222","gamma":"33333333333333333333","delta":"44444444444444444444"}`),
	}}}, true)
	_, after, found := strings.Cut(cjkOut, "\n代理插件: ")
	if !found {
		t.Fatalf("missing CJK plugin summary:\n%s", cjkOut)
	}
	lines := strings.Split(strings.TrimSuffix(after, "\n"), "\n")
	wantIndent := text.StringWidthWithoutEscSequences("代理插件: ")
	if len(lines) < 2 || wantIndent != 10 || len(lines[1])-len(strings.TrimLeft(lines[1], " ")) != wantIndent {
		t.Fatalf("CJK wrap indent mismatch (want %d):\n%s", wantIndent, cjkOut)
	}
}

func TestRenderPluginsAdaptiveWidthAndColors(t *testing.T) {
	withoutStatusColors(t)
	withStatusTerminalWidth(t, 80)
	colorsEnabled = true
	out := RenderPlugins(api.PluginStatus{
		CompiledPlugins: []string{"surge", "youtube"},
		BufferMemory:    api.BufferMemoryStatus{Used: 1 << 20, Limit: 64 << 20, Peak: 2 << 20, Denied: 4},
		Plugins: []api.PluginInstanceStatus{
			{ID: "surge", Type: "surge", Enabled: true, State: "active", Capabilities: []string{"http", "dnat"}, Health: "healthy", HTTPActive: true, HTTPScopes: 12, DestinationRules: 8, Details: json.RawMessage(`{"model":"alpha\u001b[31m\nnext","beta":"11111111111111111111","gamma":"22222222222222222222","delta":"33333333333333333333"}`)},
			{ID: "broken", Type: "custom", Enabled: true, State: "active", Capabilities: []string{"http", "worker"}, Health: "failed", HealthReason: "upstream auth failed", WorkerState: "failed", WorkerError: "context deadline exceeded", HTTPScopes: 1, HTTPReason: "certificate authority unavailable for long host list"},
		},
	}, true)
	for line := range strings.SplitSeq(out, "\n") {
		if w := text.StringWidthWithoutEscSequences(line); w > 80 {
			t.Fatalf("RenderPlugins exceeded 80 cols (%d): %q", w, line)
		}
	}
	assertPluginOutput(t, "RenderPlugins colors", out, []string{colorize("active", text.FgGreen), colorize("denied 4", text.FgYellow), colorize("failed", text.FgRed)}, nil)
	assertPluginOutput(t, "RenderPlugins plain", text.StripEscape(out), []string{"model=alpha next", "health=failed (upstream auth failed)", "worker=failed (context deadline exceeded)"}, nil)
}

func TestRenderPluginsDNSOnlyTypedStatsAndCoreAlerts(t *testing.T) {
	withoutStatusColors(t)
	withStatusTerminalWidth(t, 0)
	out := RenderPlugins(api.PluginStatus{
		CompiledPlugins: []string{"dns-cache", "dns-router", "youtube"},
		Plugins: []api.PluginInstanceStatus{
			{ID: "dns-cache", Type: "dns-cache", Enabled: true, State: "active", Capabilities: []string{"dns"}, Health: "healthy", DNSScopes: 2, Stats: &api.PluginInstanceStats{DNSInvocations: 120, DNSMutations: 100, DNSAvgMS: 0.4}, Details: json.RawMessage(`{"bytes":123456,"entries":42,"hits":100,"limit":32768,"memory_limit":67108864,"misses":20}`)},
			{ID: "dns-router", Type: "dns-router", Enabled: true, State: "active", Capabilities: []string{"dns"}, Health: "degraded", HealthReason: "fallback upstream", DNSScopes: 3},
			{ID: "youtube", Type: "youtube", Enabled: true, State: "active", Capabilities: []string{"http"}, Health: "healthy", HTTPActive: true, HTTPScopes: 1, Stats: &api.PluginInstanceStats{HTTPInvocations: 6, HTTPMutations: 4, HTTPErrors: 1, HTTPAvgMS: 2.5}, Operations: []api.PluginOperationCount{{Operation: "player", Outcome: "rewritten", Count: 4}, {Operation: "player", Outcome: "not_modified", Count: 2}, {Operation: "config", Outcome: "key_observed", Count: 1}}},
		},
	}, true)
	assertPluginOutput(t, "RenderPlugins DNS/stats", out,
		[]string{"dns:2", "dns:3", "dns:120", "http:6/1e", "memory_limit=67108864", "dns-router: health=degraded (fallback upstream)", "youtube: http: 6 req, 4 mut, 1 err, 2.5ms avg · config: key_observed=1", "player: not_modified=2, rewritten=4"},
		[]string{"e+07", "no_scopes", "0/0"},
	)

	var buf strings.Builder
	Print(&buf, &api.StatusSnapshot{
		Version: "test",
		PluginStatus: api.PluginStatus{Plugins: []api.PluginInstanceStatus{
			{ID: "ok-plugin", Type: "dns-cache", Enabled: true, State: "active", Health: "healthy"},
			{ID: "warn-plugin", Type: "dns-router", Enabled: true, State: "active", Health: "degraded", HealthReason: "fallback upstream"},
			{ID: "bad-worker", Type: "bilijump", Enabled: true, State: "active", Health: "failed", HealthReason: "cookie expired", WorkerState: "failed", WorkerError: "401 unauthorized"},
		}},
	}, false)
	assertPluginOutput(t, "status.Print", buf.String(),
		[]string{"DEGRADED", "plugin warn-plugin: degraded (fallback upstream)", "plugin bad-worker: failed (cookie expired); worker failed (401 unauthorized)"},
		[]string{"ok-plugin"},
	)
}
