// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"testing"

	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/component/plugin"
)

func TestRequestRoutingScopeContract(t *testing.T) {
	scope := testScope("-private.example", "*.example")
	for _, preserve := range []bool{false, true} {
		h := testHost(t, Options{Authority: &localca.Authority{}}, Instance{ID: "test", Plugin: (&testPlugin{
			plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: scope, PreserveRoute: preserve}}},
		}).instance()})
		want := HTTPRequest
		if preserve {
			want = HTTPInspect
		}
		if h.Match("api.example", 443) != want || h.Match("private.example", 443) != HTTPBypass ||
			h.Match("api.example", 8443) != HTTPBypass || h.Match("outside.test", 443) != HTTPBypass {
			t.Fatal("routing effect changed scope semantics")
		}
	}
}

func TestOverlappingHTTPScopes(t *testing.T) {
	pure := plugin.HTTPScope{Scope: testScope("*.example"), PreserveRoute: true}
	request := plugin.HTTPScope{Scope: testScope("-private.example", "*.example")}
	for _, scopes := range [][]plugin.HTTPScope{{pure, request}, {request, pure}} {
		h := testHost(t, Options{Authority: &localca.Authority{}}, Instance{Plugin: (&testPlugin{plan: plugin.Plan{HTTP: scopes}}).instance()})
		if h.Match("api.example", 443) != HTTPRequest {
			t.Fatal("pure inspection overrode a request-transforming scope")
		}
		if h.Match("private.example", 443) != HTTPInspect {
			t.Fatal("an exclusion erased another scope's independent allowance")
		}
	}
}
