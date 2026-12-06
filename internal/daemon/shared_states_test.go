// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/control"
)

type sharedStateFixture struct{ closes atomic.Int32 }

func (s *sharedStateFixture) Close() error { s.closes.Add(1); return nil }

type sharedStatePlugin struct {
	state   io.Closer
	release func() error
}

func (p *sharedStatePlugin) Close() error { return p.release() }
func (p *sharedStatePlugin) instance() *plugin.Instance {
	return &plugin.Instance{Close: p.Close, State: p}
}

func TestLoadMITMSharesRuntimeStatesAcrossGenerations(t *testing.T) {
	t.Setenv("KAGUYA_LOCATION_CACHE", t.TempDir())
	runtime := control.NewRuntime()
	t.Cleanup(func() { _ = runtime.Close() })
	conf := mitmConfigForTest(t, `mitm { enabled: false } plugins { fixture { type: fixture } }`)
	definition := plugin.Definition{Configure: func(plugin.Spec) (plugin.Configured, error) {
		return plugin.WithResources(plugin.ResourceOptions{
			Prepare: func(context.Context, plugin.ResourceServices) (plugin.Prepared, error) {
				return plugin.Prepared{
					Build: func(ctx context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
						if services.SharedStates == nil {
							t.Fatal("daemon did not supply runtime shared states")
						}
						state, release, err := services.SharedStates.Acquire(ctx, "state", func() (io.Closer, error) { return new(sharedStateFixture), nil })
						if err != nil {
							return nil, err
						}
						return (&sharedStatePlugin{state, release}).instance(), nil
					},
				}, nil
			},
		}), nil
	}}
	configured, err := configurePlugins(conf, map[string]plugin.Definition{"fixture": definition})
	if err != nil {
		t.Fatal(err)
	}
	load := func() *mitm.Host {
		t.Helper()
		// No previous host forces distinct plugin instances, as a changed config does.
		prepared, err := loadMITM(t.Context(), conf, nil, http.DefaultClient, http.DefaultClient, configured, nil, nil, runtime, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := prepared.Build(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = prepared.Host.Close() })
		return prepared.Host
	}
	old, next := load(), load()
	oldInstance, nextInstance := old.Instances()[0], next.Instances()[0]
	if oldInstance == nextInstance {
		t.Fatal("fixture did not construct distinct plugin generations")
	}
	oldState, _ := plugin.InstanceState[*sharedStatePlugin](oldInstance.Plugin)
	nextState, _ := plugin.InstanceState[*sharedStatePlugin](nextInstance.Plugin)
	state := oldState.state.(*sharedStateFixture)
	if nextState.state != state {
		t.Fatal("daemon constructed independent state pools across generations")
	}
	if err := old.Close(); err != nil || state.closes.Load() != 0 {
		t.Fatalf("old host closed state still owned by next host: %v", err)
	}
	if err := next.Close(); err != nil || state.closes.Load() != 1 {
		t.Fatalf("last host did not close shared state: %v", err)
	}
}
