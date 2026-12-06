// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"context"
	"net/url"
	"testing"

	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/component/mitm/verify"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/pluginhost"
)

// Control tests exercise the host contract without a concrete plugin runtime.
type controlTestPlugin struct {
	plan        plugin.Plan
	handle      func(context.Context, *plugin.HTTPExchange, plugin.HTTPHandler) (*plugin.HTTPResponse, error)
	observeFlow func(plugin.Flow)
	details     any
}

func (p *controlTestPlugin) Plan() plugin.Plan { return p.plan }

func (p *controlTestPlugin) instance() *plugin.Instance {
	inst := &plugin.Instance{
		State: p,
		BindHTTP: func(flow plugin.Flow) plugin.HTTPMiddleware {
			if p.observeFlow != nil {
				p.observeFlow(flow)
			}
			return func(ctx context.Context, e *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				if p.handle == nil {
					return next(ctx, e)
				}
				return p.handle(ctx, e, next)
			}
		},
	}
	if p.details != nil {
		inst.Report = p.Report
	}
	return inst
}

func (p *controlTestPlugin) Report() any { return p.details }

func mitmRoutingPlugin(hosts ...string) *controlTestPlugin {
	var scope plugin.Scope
	for _, host := range hosts {
		scope = append(scope, plugin.HostRule{Host: host, Ports: []uint16{80, 443}})
	}
	return &controlTestPlugin{plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: scope, PreserveRoute: true}}}}
}

func rewriteTestPlugin(t *testing.T, targets map[string]string) *controlTestPlugin {
	t.Helper()
	urls := make(map[string]*url.URL)
	for path, target := range targets {
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		urls[path] = u
	}
	p := mitmRoutingPlugin("original.example")
	p.plan.HTTP[0].PreserveRoute = false
	p.handle = func(ctx context.Context, e *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
		if target := urls[e.Request.Head.URL.Path]; target != nil {
			e.Request.Head.URL = target.Clone()
			e.Request.Head.Host = target.Host
		}
		return next(ctx, e)
	}
	return p
}

func testMITMAdmission(t *testing.T, host *mitm.Host) *mitm.Admission {
	t.Helper()
	admission, err := host.Admit()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admission.Release)
	return admission
}

func testPluginPlan(p any) plugin.Plan {
	if planner, ok := p.(interface{ Plan() plugin.Plan }); ok {
		return planner.Plan()
	}
	return plugin.Plan{}
}

func asPluginInstance(extension any) *plugin.Instance {
	switch p := extension.(type) {
	case nil:
		return nil
	case *plugin.Instance:
		return p
	case *mitmverify.Service:
		return p.Instance()
	case interface{ instance() *plugin.Instance }:
		return p.instance()
	default:
		panic("unsupported test plugin type")
	}
}

func controlTestHost(t *testing.T, extension any, authority *localca.Authority) *mitm.Host {
	t.Helper()
	plan := testPluginPlan(extension)
	if authority == nil && len(plan.HTTP) > 0 {
		authority = &localca.Authority{}
	}
	options := mitm.Options{Authority: authority}
	inst := asPluginInstance(extension)
	if diagnostic, ok := extension.(*mitmverify.Service); ok {
		options.Diagnostic = pluginhost.Adopt("test", "test", inst, diagnostic.Plan())
		defer options.Diagnostic.Release()
	}
	host, err := mitm.New(options, mitm.Instance{ID: "test", Type: "test", Plugin: inst, Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	return host
}
