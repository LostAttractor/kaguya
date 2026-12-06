// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/pluginhost"
)

type resourceStatusPlugin struct{ value int }

func (*resourceStatusPlugin) Plan() plugin.Plan { return plugin.Plan{} }

func TestReusedPluginPublishesOnlyAcceptedResourceStatus(t *testing.T) {
	p := new(resourceStatusPlugin)
	value := 1
	definition := plugin.Definition{
		Configure: func(plugin.Spec) (plugin.Configured, error) {
			return plugin.WithResources(plugin.ResourceOptions{
				Prepare: func(context.Context, plugin.ResourceServices) (plugin.Prepared, error) {
					captured := value
					return plugin.Prepared{
						Key: "same-content",
						Build: func(context.Context, plugin.RuntimeServices) (*plugin.Instance, error) {
							return &plugin.Instance{State: p}, nil
						},
						Commit: func(target *plugin.Instance) error {
							state, _ := plugin.InstanceState[*resourceStatusPlugin](target)
							state.value = captured
							return nil
						},
					}, nil
				},
			}), nil
		},
	}
	configuration, err := pluginhost.Configure(map[string]plugin.Definition{"fixture": definition}, []plugin.Spec{{ID: "fixture", Type: "fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	load := func(previous *Host) *Host {
		t.Helper()
		h, err := Load(t.Context(), configuration, Options{}, plugin.ResourceServices{}, plugin.RuntimeServices{}, previous)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		return h
	}
	first := load(nil)
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	value = 2
	abandoned := load(first)
	if p.value != 1 {
		t.Fatal("preparation changed the active report")
	}
	if err := abandoned.Close(); err != nil {
		t.Fatal(err)
	}
	if p.value != 1 {
		t.Fatal("discarded metadata was published")
	}
	accepted := load(first)
	if !first.SameRuntime(accepted) {
		t.Fatal("metadata change replaced runtime")
	}
	accepted.CommitResources()
	if p.value != 2 {
		t.Fatal("unchanged runtime lost refreshed metadata")
	}
	suspended, err := first.PrepareSuccessor()
	if err != nil {
		t.Fatal(err)
	}
	defer suspended.Close()
	if err := suspended.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p.value != 2 {
		t.Fatal("suspend republished stale metadata")
	}
}
