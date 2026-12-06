// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"context"
	"net/http"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
)

type deferredTestPlugin struct{}

func (*deferredTestPlugin) Plan() plugin.Plan { panic("live Plan must not run") }
func (*deferredTestPlugin) Close() error      { return nil }

func TestPluginPreparationDoesNotConstructInstances(t *testing.T) {
	t.Setenv("KAGUYA_LOCATION_CACHE", t.TempDir())
	loadCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	builds := 0
	definition := plugin.Definition{
		Configure: func(plugin.Spec) (plugin.Configured, error) {
			return plugin.WithResources(plugin.ResourceOptions{
				Prepare: func(ctx context.Context, services plugin.ResourceServices) (plugin.Prepared, error) {
					if services.HTTPClient == nil || ctx.Err() != nil {
						t.Fatal("resources lost their preparation services")
					}
					return plugin.Prepared{
						Build: func(ctx context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
							builds++
							if ctx != t.Context() || ctx.Err() != nil || services.HTTPClient != nil {
								t.Fatal("factory retained the resource context or download client")
							}
							return &plugin.Instance{}, nil
						},
					}, nil
				},
			}), nil
		},
	}
	conf := mitmConfigForTest(t, `plugins { fixture { type: fixture } }`)
	configuration, err := configurePlugins(conf, map[string]plugin.Definition{"fixture": definition})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := loadMITM(loadCtx, conf, nil, http.DefaultClient, nil, configuration, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Host != nil || prepared.BuildHost == nil || builds != 0 {
		t.Fatal("loading static resources constructed a live host")
	}
	cancel()
	for range 2 {
		if err := prepared.Build(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if prepared.Host == nil || builds != 1 {
		t.Fatalf("builds=%d, host=%v", builds, prepared.Host)
	}
	if err := prepared.Host.Close(); err != nil {
		t.Fatal(err)
	}
}
