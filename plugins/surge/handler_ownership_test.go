// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
)

func TestSurgeResponseUsesOriginalRequestAfterHandoff(t *testing.T) {
	module, err := Parse(`[Header Rewrite]
http-response ^https://example\.com/ header-add X-Outer yes
`, nil)
	if err != nil {
		t.Fatal(err)
	}
	module.Hostnames = []string{"example.com"}
	engine := newTestEngine(t, EngineOptions{Modules: []*Module{module}})
	request := plugin.NewHTTPRequest(httptest.NewRequestWithContext(t.Context(), "GET", "https://example.com/", nil), engine.options.BodyMemory)
	defer request.Body().Close()

	replacementCtx, cancelReplacement := context.WithCancel(t.Context())
	cancelReplacement()
	replacement := plugin.NewHTTPRequest(request.Head.WithContext(replacementCtx), engine.options.BodyMemory)
	defer replacement.Body().Close()

	flow := plugin.Flow{Host: "example.com", Port: 443}
	mw := engine.BindHTTP(flow)
	response, err := mw(t.Context(), &plugin.HTTPExchange{Request: request, Flow: flow}, func(_ context.Context, exchange *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
		response := exchange.NewResponse(&http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody})
		exchange.Request = replacement
		return response, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Close()
	if response.Head.Request != request.Head || response.Head.Header.Get("X-Outer") != "yes" {
		t.Fatalf("response lost the original request or skipped the outer rewrite: %v", response.Head.Header)
	}
}
