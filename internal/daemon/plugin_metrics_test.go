// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/control"
	"github.com/prometheus/client_golang/prometheus"
)

type endpointMetricsPlugin struct{ counter prometheus.Counter }

func TestMetricsEndpointPublishesPluginLifecycle(t *testing.T) {
	t.Setenv("KAGUYA_LOCATION_CACHE", t.TempDir())
	var current *endpointMetricsPlugin
	var pluginMetrics mitm.Metrics
	handler := newRuntimeMetricsHandler(func() (control.RegistryUsage, bool) { return control.RegistryUsage{}, false }, &pluginMetrics)
	definitions := map[string]plugin.Definition{"fixture": {Configure: func(plugin.Spec) (plugin.Configured, error) {
		return plugin.WithResources(plugin.ResourceOptions{
			Prepare: func(context.Context, plugin.ResourceServices) (plugin.Prepared, error) {
				return plugin.Prepared{
					Build: func(_ context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
						current = &endpointMetricsPlugin{counter: prometheus.NewCounter(prometheus.CounterOpts{Name: "fixture_events_total", Help: "Endpoint fixture events."})}
						return &plugin.Instance{State: current}, services.Metrics.Register(current.counter)
					},
				}, nil
			},
		}), nil
	}}}
	load := func() *mitm.Host {
		conf := mitmConfigForTest(t, "plugins { local { type: fixture } }")
		plugins, err := configurePlugins(conf, definitions)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := loadMITM(t.Context(), conf, nil, nil, nil, plugins, nil, nil, nil, &pluginMetrics, nil)
		if err == nil {
			err = prepared.Build(t.Context())
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = prepared.Host.Close() })
		return prepared.Host
	}
	first := load()
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	current.counter.Add(5) // Collection is independent of listener state.
	scrape := func() string {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/metrics", nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	metric := `kaguya_plugin_fixture_events_total{plugin_instance="local",plugin_type="fixture"} `
	assert := func(want string) {
		t.Helper()
		body := scrape()
		if !strings.Contains(body, metric+want+"\n") || !strings.Contains(body, "kaguya_external_counter_read_errors_total") || !strings.Contains(body, "kaguya_plugin_instance_start_time_seconds") {
			t.Fatalf("missing combined metrics: %s", body)
		}
	}
	assert("5")
	second := load()
	assert("5")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	assert("0")
	current.counter.Add(3)
	assert("3")
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if body := scrape(); strings.Contains(body, "kaguya_plugin_") {
		t.Fatalf("closed instance remains exposed: %s", body)
	}
}
