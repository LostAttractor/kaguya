// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package apiserver

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebHandlerEnforcesLocalIPHost(t *testing.T) {
	served := false
	h := NewHandler(Options{}).WithWeb(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "http://evil.example:9080/", nil)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9080}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if served || w.Code != http.StatusForbidden {
		t.Fatalf("DNS-rebound Web UI request was not rejected: served=%v code=%d", served, w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9080/", nil)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9080}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !served || w.Code != http.StatusOK {
		t.Fatalf("local IP Web UI request failed: served=%v code=%d", served, w.Code)
	}
}

func TestServerCloseJoinsDetachedMonitoring(t *testing.T) {
	srv, err := Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	srv.SetHandler(NewHandler(Options{
		AllowLANAnonymous: true,
		ResolveClient:     verifiedTestLAN,
		Metrics: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
		}),
	}))
	req := httptest.NewRequest(http.MethodGet, "https://"+srv.Addr().String()+"/metrics", nil)
	req.TLS = &tls.ConnectionState{}
	srv.tls = new(apiTLSIdentity)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, srv.Addr()))
	req = req.WithContext(context.WithValue(req.Context(), tlsGenerationKey{}, &tlsConnectionGeneration{identity: srv.tls}))
	go srv.ServeHTTP(httptest.NewRecorder(), req)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("metrics handler did not start")
	}

	closed := make(chan struct{})
	go func() {
		srv.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Server.Close returned before detached monitoring handler finished")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Server.Close hung after detached handler returned")
	}
}

func TestPprofRejectsInvalidSecondsWithoutTogglingContention(t *testing.T) {
	for _, target := range []string{"/debug/pprof/block?seconds=0", "/debug/pprof/block?seconds=bad", "/debug/pprof/mutex?seconds=-1"} {
		w := httptest.NewRecorder()
		profiles.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", target, w.Code)
		}
	}
	if contentionProfiles["/debug/pprof/block"].active != 0 || contentionProfiles["/debug/pprof/mutex"].active != 0 {
		t.Fatal("invalid seconds left contention profile active")
	}
}
