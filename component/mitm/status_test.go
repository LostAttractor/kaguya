// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/api"
	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
)

func TestStatusSeparatesHTTPFromLifecycle(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("http_disabled=%t", disabled), func(t *testing.T) {
			plan := plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("example.test")}}, DNS: []plugin.DNSScope{{Names: []string{"example.test"}}}}
			host, err := New(Options{DisableHTTP: disabled, Authority: &localca.Authority{}},
				Instance{ID: "http", Type: "mixed", Plugin: (&testPlugin{plan: plan}).instance(), Plan: plan},
				Instance{ID: "worker", Type: "worker", Plugin: (&testPlugin{}).instance()})
			if err != nil {
				t.Fatal(err)
			}
			defer host.Close()
			if len(host.Plan().DNS) != 1 {
				t.Fatal("HTTP switch discarded non-HTTP declarations")
			}
			for _, state := range []string{"prepared", "active", "draining"} {
				if state == "active" {
					err = host.Start(t.Context())
				} else if state == "draining" {
					err = host.Close()
				}
				if err != nil {
					t.Fatal(err)
				}
				status := host.Status().Plugins
				p := status[0]
				wantReason := state
				if disabled {
					wantReason = "mitm_disabled"
				} else if state == "active" {
					wantReason = ""
				}
				if !p.Enabled || p.State != state || p.HTTPScopes != 1 || p.DNSScopes != 1 || p.HTTPReason != wantReason || p.HTTPActive != (wantReason == "") {
					t.Fatalf("HTTP status: %+v", p)
				}
				if !status[1].Enabled || status[1].State != state || status[1].HTTPActive || status[1].HTTPReason != "no_scopes" {
					t.Fatalf("non-HTTP status: %+v", status[1])
				}
			}
		})
	}
}

func TestStatusWithoutInstancesKeepsBodyBudget(t *testing.T) {
	budget := membuffer.NewBudget(4096)
	host, err := New(Options{BodyMemory: budget})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	status := host.Status()
	if len(status.Plugins) != 0 || status.BufferMemory != api.BufferMemoryStatus(budget.Status()) {
		t.Fatalf("empty host lost process budget: %+v", status)
	}
}

type reportingPlugin struct {
	testPlugin
	Secret string
	detail any
}

func (p *reportingPlugin) Report() any { return p.detail }

func TestLoadIndependentFactoriesAndReports(t *testing.T) {
	section := &config_parser.Section{Name: "example"}
	client := &http.Client{}
	budget := NewBodyMemoryBudget()
	for _, label := range []string{"first", "second"} {
		definitions := map[string]plugin.Definition{
			"example": testDefinition(func(_ context.Context, spec plugin.Spec, services plugin.RuntimeServices) (*plugin.Instance, error) {
				if spec.Config != section || services.BaseDir != "/fixture" || services.HTTPClient != client || services.Logger.Data["plugin_instance"] != "instance" {
					t.Fatal("setup did not receive instance-local services")
				}
				rp := &reportingPlugin{Secret: "private-credential", detail: map[string]string{"label": label}}
				return &plugin.Instance{Report: rp.Report, State: rp}, nil
			}),
		}
		host, err := loadTestPlugins(t.Context(), definitions, []plugin.Spec{{ID: "instance", Type: "example", Config: section}}, Options{BodyMemory: budget}, plugin.ResourceServices{}, plugin.RuntimeServices{BaseDir: "/fixture", HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = host.Close() })
		for _, state := range []string{"prepared", "active", "draining"} {
			switch state {
			case "active":
				err = host.Start(context.Background())
			case "draining":
				err = host.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			status := host.Status()
			if len(status.Plugins) != 1 || status.Plugins[0].State != state || string(status.Plugins[0].Details) != `{"label":"`+label+`"}` {
				t.Fatalf("incorrect instance status: %+v", status)
			}
			if memory := status.BufferMemory; memory != api.BufferMemoryStatus(budget.Status()) {
				t.Fatalf("lost process buffer budget: %+v", memory)
			}
			wire, err := json.Marshal(status)
			if err != nil || strings.Contains(string(wire), "private-credential") {
				t.Fatalf("status serialized implementation state: %s, %v", wire, err)
			}
		}
	}
}
