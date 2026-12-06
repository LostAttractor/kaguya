// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package apiserver

import (
	"bytes"
	"context"
	"crypto/tls"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/LostAttractor/kaguya/api"
)

func apiStatusTestReq(method, path, key, body string) *http.Request {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, "https://127.0.0.1:9443"+path, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, "https://127.0.0.1:9443"+path, nil)
	}
	r.Host = "127.0.0.1:9443"
	r.RemoteAddr = "127.0.0.1:50000"
	r.TLS = &tls.ConnectionState{}
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9443}))
	if method != http.MethodGet {
		r.Header.Set("X-Kaguya-API", "1")
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	return r
}

func TestStatusRedactsPluginDetailsForNonAdmin(t *testing.T) {
	shared := &api.StatusSnapshot{
		Plugins: []api.PluginInstanceStatus{{
			ID:                "edge",
			Type:              "demo",
			Enabled:           true,
			State:             "active",
			Capabilities:      []string{"http", "health", "report"},
			Health:            "degraded",
			HealthReason:      "high latency",
			WorkerState:       "running",
			HTTPActive:        true,
			HTTPScopes:        1,
			HTTPScopePatterns: []string{"api.example.com"},
			DNSScopes:         1,
			Stats:             &api.PluginInstanceStats{HTTPInvocations: 12, HTTPMutations: 4},
			Operations:        []api.PluginOperationCount{{Operation: "rewrite", Outcome: "ok", Count: 4}},
			Details:           jsonv1.RawMessage(`{"secret_note":"admin-only"}`),
		}},
	}
	handler := NewHandler(Options{
		AdminKey: "admin-key",
		UserKey:  "user-key",
		Status:   func() *api.StatusSnapshot { return shared },
	})

	fetch := func(key string) api.StatusSnapshot {
		t.Helper()
		req := apiStatusTestReq(http.MethodGet, "/api/status", key, "")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status(%s) = %d: %s", key, w.Code, w.Body.String())
		}
		var out api.StatusSnapshot
		if err := jsonv2.Unmarshal(w.Body.Bytes(), &out, jsonv1.FormatDurationAsNano(true)); err != nil {
			t.Fatal(err)
		}
		return out
	}

	userSnap := fetch("user-key")
	if len(userSnap.Plugins) != 1 {
		t.Fatalf("user plugins = %+v", userSnap.Plugins)
	}
	up := userSnap.Plugins[0]
	if len(up.Details) != 0 {
		t.Fatalf("non-admin received Details: %s", up.Details)
	}
	if up.Health != "degraded" || !slices.Equal(up.Capabilities, []string{"http", "health", "report"}) ||
		up.Stats == nil || up.Stats.HTTPInvocations != 12 || len(up.Operations) != 1 {
		t.Fatalf("non-admin missing plugin status fields: %+v", up)
	}

	adminSnap := fetch("admin-key")
	if len(adminSnap.Plugins) != 1 || string(adminSnap.Plugins[0].Details) != `{"secret_note":"admin-only"}` {
		t.Fatalf("admin did not receive Details (shared snapshot mutated?): %+v", adminSnap.Plugins)
	}
}

type dnsFilterCaptureStore struct {
	stubObserveStore
	got api.DNSQueryRequest
}

func (s *dnsFilterCaptureStore) QueryDNS(_ context.Context, req api.DNSQueryRequest) (api.DNSQueryResponse, error) {
	s.got = req
	return api.DNSQueryResponse{Schema: api.ObserveSchemaVersion, Queries: []api.DNSQueryRecord{}}, nil
}

func TestMoonDNSQueryDecodesPluginAndMutatedFilters(t *testing.T) {
	store := &dnsFilterCaptureStore{}
	handler := NewHandler(Options{
		AdminKey:    "admin-key",
		MoonEnabled: true,
		Observe:     store,
	})
	body := `{"filter":{"plugins":["adguard","dns-router"],"mutated_only":true}}`
	req := apiStatusTestReq(http.MethodPost, "/api/moon/dns/query", "admin-key", body)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if !store.got.Filter.MutatedOnly || !slices.Equal(store.got.Filter.Plugins, []string{"adguard", "dns-router"}) {
		t.Fatalf("decoded DNSFilter = %+v", store.got.Filter)
	}
}
