// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/component/plugin"
)

func TestHTTPUploadBodyCloseDoesNotLeakAfterFunc(t *testing.T) {
	connCtx, connCancel := context.WithCancel(t.Context())
	defer connCancel()

	for range 32 {
		b := &httpUploadBody{
			ReadCloser: io.NopCloser(strings.NewReader("payload")),
			conn:       connCtx,
			done:       make(chan struct{}),
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = b.Read(make([]byte, 4))
		}()
		go func() {
			defer wg.Done()
			_ = b.Close()
		}()
		wg.Wait()
		b.mu.Lock()
		leaked := b.stop != nil
		b.mu.Unlock()
		if leaked {
			t.Fatal("httpUploadBody retained AfterFunc callback after Close")
		}
	}
}

func TestAuthorityRejectsBracketedHostnameAndH2HostConflict(t *testing.T) {
	if _, ok := parseAuthority("[example.com]", "https"); ok {
		t.Fatal("parseAuthority accepted bracketed non-IPv6 hostname")
	}
	if _, ok := parseAuthority("[example.com]:443", "https"); ok {
		t.Fatal("parseAuthority accepted bracketed non-IPv6 hostname with port")
	}

	flow := plugin.Flow{Host: "example.com", Port: 443}
	for _, tc := range []struct {
		name  string
		hosts []string
		want  string
	}{
		{"matching single Host", []string{"example.com"}, ""},
		{"conflicting Host", []string{"evil.example"}, "invalid_authority"},
		{"duplicate Host", []string{"example.com", "example.com"}, "invalid_authority"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
			r.ProtoMajor = 2
			r.Host = "example.com"
			r.Header["Host"] = tc.hosts
			_, reason := admitRequestAuthority(r, "https", flow)
			if reason != tc.want {
				t.Fatalf("admitRequestAuthority reason = %q, want %q", reason, tc.want)
			}
		})
	}
}

func TestInspectOnlyModePreservesSamePortAltSvc(t *testing.T) {
	cert, caCert := testMultiSANCert(t, "inspect.example")
	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"; ma=60, h3=":8443"; ma=60`)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	upstream.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	upstream.StartTLS()
	defer upstream.Close()

	inspect := DefaultInspectConfig()
	inspect.Enabled = true
	inspect.Scope = plugin.Scope{{Host: "inspect.example", Ports: []uint16{443}}}
	h := testHost(t, Options{Authority: &localca.Authority{}, Inspect: &inspect, UpstreamTLSConfig: &tls.Config{RootCAs: roots}})
	handler, closeHandler := h.Handler("https", "inspect.example", 443, func(r *http.Request) (UpstreamPlan, error) {
		return UpstreamPlan{
			Key: "inspect-upstream",
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			},
		}, nil
	})
	defer closeHandler()

	req := httptest.NewRequest(http.MethodGet, "https://inspect.example:443/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Alt-Svc"); got != `h3=":443"; ma=60` {
		t.Fatalf("Alt-Svc = %q, want %q", got, `h3=":443"; ma=60`)
	}
}
