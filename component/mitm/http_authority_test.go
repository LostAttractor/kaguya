// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/quic-go"
	"github.com/LostAttractor/quic-go/http3"
)

func testMultiSANCert(t *testing.T, dnsNames ...string) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CDN CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: dnsNames[0]},
		DNSNames:              dnsNames,
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey, Leaf: leafCert}, caCert
}

// Keep the client TLS connection fixed to example.com while sending alternate
// :authority streams. Authorities covered by the upstream CDN certificate's
// SANs reuse the original upstream TLS identity and connection; uncovered
// scoped authorities route over their own CA-verified upstream TLS connection
// (never leaking plugin-mutated requests onto the original connection and
// never returning 421).
func TestDomainFrontingAuthorities(t *testing.T) {
	for _, protocol := range []string{"h2", "h3"} {
		for _, preserve := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/preserve_route=%t", protocol, preserve), func(t *testing.T) {
				testDomainFrontingAuthorities(t, protocol, preserve)
			})
		}
	}
}

func testDomainFrontingAuthorities(t *testing.T, protocol string, preserve bool) {
	authority, roots := http3TestAuthority(t)
	cdnCert, cdnCA := testMultiSANCert(t, "example.com", "app.example", "passport.example")
	rewriteCert, rewriteCA := testMultiSANCert(t, "rewrite.example")
	victimCert, victimCA := testMultiSANCert(t, "victim.example")
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(cdnCA)
	upstreamRoots.AddCert(rewriteCA)
	upstreamRoots.AddCert(victimCA)
	upstreamTLS := &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		switch hello.ServerName {
		case "rewrite.example":
			return &rewriteCert, nil
		case "victim.example":
			return &victimCert, nil
		default:
			return &cdnCert, nil
		}
	}}
	logger, _, ended := observationLogger()
	var mu sync.Mutex
	wraps, dials, plans := make(map[string]int), make(map[string]int), make(map[string]int)
	var instances []Instance
	for _, host := range []string{"example.com", "app.example", "victim.example", "spoof.example"} {
		p := &testPlugin{plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope(host), PreserveRoute: host == "example.com" && preserve}}}}
		p.bind = func(flow plugin.Flow) plugin.HTTPMiddleware {
			if flow.Host != host || !flow.Source.IsValid() || !flow.Destination.IsValid() {
				t.Errorf("incorrect middleware flow for %s: %+v", host, flow)
			}
			mu.Lock()
			wraps[host]++
			mu.Unlock()
			return func(ctx context.Context, e *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				e.Request.Head.Header.Add("X-Test-Scope", host)
				if e.Request.Head.URL.Path == "/rewrite" {
					e.Request.Head.URL.Host, e.Request.Head.Host = "rewrite.example", "rewrite.example"
				} else if e.Request.Head.URL.Path == "/pathrewrite" {
					e.Request.Head.URL.Path, e.Request.Head.URL.RawQuery = "/changed", "rewritten=true"
				}
				resp, err := next(ctx, e)
				if resp != nil {
					resp.Head.Header.Set("X-Response-Scope", host)
				}
				return resp, err
			}
		}
		instances = append(instances, Instance{ID: host, Plugin: p.instance()})
	}
	wantProtocol := 2
	if protocol == "h3" {
		wantProtocol = 3
	}
	upstreamHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantName := "example.com"
		if r.URL.Path == "/rewrite" {
			wantName = "rewrite.example"
		} else if r.Host == "victim.example" {
			wantName = "victim.example"
		} else if r.Host == "spoof.example" {
			t.Errorf("spoof.example request reached upstream without valid TLS: %s", r.TLS.ServerName)
		}
		if r.TLS.ServerName != wantName || r.ProtoMajor != wantProtocol {
			t.Errorf("incorrect upstream identity/protocol: %s %s %s", r.Host, r.TLS.ServerName, r.Proto)
		}
		w.Header().Set("Alt-Svc", `h3="`+r.Host+`:443"`)
		fmt.Fprintf(w, "%s/%s/%s", r.TLS.ServerName, r.Host, strings.Join(r.Header.Values("X-Test-Scope"), ","))
	})
	var upstreamTCP string
	var upstreamUDP net.Addr
	if protocol == "h2" {
		upstream := httptest.NewUnstartedServer(upstreamHandler)
		upstream.EnableHTTP2 = true
		upstream.TLS = upstreamTLS
		upstream.StartTLS()
		t.Cleanup(upstream.Close)
		upstreamTCP = upstream.Listener.Addr().String()
	} else {
		upstreamUDP = http3TestUpstream(t, upstreamTLS, upstreamHandler)
	}
	host := testHost(t, Options{Authority: authority, UpstreamTLSConfig: &tls.Config{RootCAs: upstreamRoots}, Logger: logger}, instances...)
	planner := func(r *http.Request) (UpstreamPlan, error) {
		name := r.URL.Hostname()
		mu.Lock()
		plans[name]++
		mu.Unlock()
		recordDial := func(address string) {
			if address != net.JoinHostPort(name, "443") {
				t.Errorf("dialed stale authority: %s, want %s", address, name)
			}
			mu.Lock()
			dials[name]++
			mu.Unlock()
		}
		return UpstreamPlan{Key: name, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			recordDial(address)
			return (&net.Dialer{}).DialContext(ctx, network, upstreamTCP)
		}, DialPacket: func(_ context.Context, address string) (net.PacketConn, net.Addr, error) {
			recordDial(address)
			packets, err := net.ListenPacket("udp4", "127.0.0.1:0")
			return packets, upstreamUDP, err
		}}, nil
	}
	client := authorityTestClient(t, host, roots, protocol, planner)
	var connection string
	request := func(name, path, want string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = name
		resp, err := client.Do(r)
		if err != nil {
			t.Error(err)
			return
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		wantAltSvc := `h3=":443"`
		wantScope := name
		if name == "passport.example" {
			wantAltSvc, wantScope = `h3="passport.example:443"`, ""
		}
		if path == "/rewrite" {
			wantAltSvc = ""
		}
		if err != nil || resp.StatusCode != 200 || string(body) != want || resp.Header.Get("Alt-Svc") != wantAltSvc || resp.Header.Get("X-Response-Scope") != wantScope {
			t.Errorf("%s%s: status=%d body=%q Alt-Svc=%q err=%v", name, path, resp.StatusCode, body, resp.Header.Get("Alt-Svc"), err)
		}
		if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 || resp.TLS.PeerCertificates[0].VerifyHostname("passport.example") == nil {
			t.Error("expected a single-host downstream certificate")
		}
		entry := ended.next(t)
		mu.Lock()
		defer mu.Unlock()
		if connection == "" {
			connection = entry.Data["connection_id"].(string)
		}
		if connection == "" || entry.Data["connection_id"] != connection {
			t.Errorf("request did not reuse the same client connection: %v", entry.Data)
		}
	}
	request("example.com", "/", "example.com/example.com/example.com")
	request("app.example", "/", "example.com/app.example/app.example")
	request("app.example", "/pathrewrite", "example.com/app.example/app.example")
	request("passport.example", "/", "example.com/passport.example/")
	request("app.example", "/rewrite", "rewrite.example/rewrite.example/app.example")
	// An authority not covered by the upstream CDN certificate's SANs must not
	// reuse the example.com upstream connection; instead it routes and verifies
	// TLS independently for its own authority without returning 421.
	request("victim.example", "/", "victim.example/victim.example/victim.example")
	// If the target authority has no valid certificate of its own, TLS
	// verification fails with 502 on both H2 and H3 without closing the healthy
	// example.com downstream connection or leaking headers to example.com.
	{
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "spoof.example"
		resp, err := client.Do(r)
		if err != nil {
			t.Fatalf("spoof.example request error: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("unverifiable isolated authority status = %d, want 502", resp.StatusCode)
		}
		_ = ended.next(t)
	}
	var requests sync.WaitGroup
	for i := range 8 {
		requests.Go(func() {
			if i%2 == 0 {
				request("app.example", "/", "example.com/app.example/app.example")
			} else {
				request("app.example", "/rewrite", "rewrite.example/rewrite.example/app.example")
			}
		})
	}
	requests.Wait()
	mu.Lock()
	defer mu.Unlock()
	for _, name := range []string{"example.com", "app.example", "passport.example", "rewrite.example", "victim.example"} {
		wantWraps, wantDials := 0, 0
		if name == "example.com" || name == "app.example" || name == "victim.example" {
			wantWraps = 1
		}
		if name == "example.com" || name == "rewrite.example" || name == "victim.example" {
			wantDials = 1
		}
		if wraps[name] != wantWraps || dials[name] != wantDials {
			t.Errorf("%s: wraps=%d dials=%d, want %d/%d", name, wraps[name], dials[name], wantWraps, wantDials)
		}
	}
	if plans["example.com"] != 1 || plans["app.example"] != 0 || plans["passport.example"] != 0 {
		t.Fatalf("authority/path changes reselected the original route: %v", plans)
	}
}

func authorityTestClient(t *testing.T, host *Host, roots *x509.CertPool, protocol string, planner UpstreamPlanner) *http.Client {
	t.Helper()
	if protocol == "h2" {
		client, _ := tcpDrainClient(t, host, roots, protocol, planner)
		return client
	}
	intercepted, packets := http3TestPacketConn(t), http3TestPacketConn(t)
	flow := plugin.Flow{Host: "example.com", Port: 443,
		Source: netip.MustParseAddrPort(packets.LocalAddr().String()), Destination: netip.MustParseAddrPort(intercepted.LocalAddr().String())}
	served := make(chan error, 1)
	go func() { served <- host.ServePacketConn(intercepted, flow, planner, planner) }()
	transport := &http3.Transport{TLSClientConfig: &tls.Config{RootCAs: roots},
		Dial: func(ctx context.Context, _ string, cfg *tls.Config, qc *quic.Config) (*quic.Conn, error) {
			return quic.Dial(ctx, packets, intercepted.LocalAddr(), cfg, qc)
		}}
	t.Cleanup(func() {
		_ = transport.Close()
		_ = host.Close()
		select {
		case err := <-served:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("HTTP/3 authority test failed to stop")
		}
	})
	return &http.Client{Transport: transport, Timeout: 3 * time.Second}
}

func TestSameAuthorityHostNormalization(t *testing.T) {
	for _, tc := range []struct {
		authority, host string
		match           bool
	}{
		{"WWW.EXAMPLE.:443", "www.example", true},
		{"192.0.2.1", "::ffff:192.0.2.1", true},
		{"[::ffff:c000:201]", "192.0.2.1", true},
		{"192.0.2.01", "192.0.2.1", false},
		{"[fe80::1%25eth0]", "fe80:0::1%eth0", true},
		{"[fe80::1%25eth0]", "fe80::1%ETH0", false},
	} {
		if got := sameAuthority(tc.authority, tc.host, 443, "https"); got != tc.match {
			t.Errorf("sameAuthority(%q, %q) = %v, want %v", tc.authority, tc.host, got, tc.match)
		}
	}
}

func TestHTTPAuthorityAdmissionBoundaries(t *testing.T) {
	for _, test := range []struct {
		name, scheme, authority, reason string
		protocol, status                int
	}{
		{"scoped H2", "https", "APP.EXAMPLE.:00443", "", 2, 200},
		{"outside scope covered", "https", "passport.example", "", 2, 200},
		{"excluded host covered", "https", "private.example", "", 2, 200},
		{"declared at different port covered", "https", "port.example", "", 2, 200},
		{"uncovered host", "https", "other.test", "", 2, 200},
		{"scoped but uncovered host", "https", "scope.test", "", 2, 200},
		{"nested host", "https", "nested.app.example", "", 2, 200},
		{"IP SAN", "https", "192.0.2.1", "", 2, 200},
		{"uncovered IP", "https", "192.0.2.2", "", 2, 200},
		{"different scoped port", "https", "port.example:8443", "authority_port_mismatch", 2, 421},
		{"same hostname different port", "https", "example.com:8443", "authority_port_mismatch", 2, 421},
		{"HTTP1 remains destination bound", "https", "app.example", "authority_mismatch", 1, 421},
		{"HTTP3 coalescing", "https", "app.example", "", 3, 200},
		{"cleartext remains destination bound", "http", "app.example", "authority_mismatch", 2, 421},
		{"invalid authority", "https", "user:secret@app.example/private?token=secret", "invalid_authority", 2, 421},
		{"empty authority", "https", "", "invalid_authority", 2, 421},
	} {
		t.Run(test.name, func(t *testing.T) {
			logger, hook, ended := observationLogger()
			p := &testPlugin{plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: plugin.Scope{
				{Host: "private.example", Ports: []uint16{443}, Exclude: true},
				{Host: "example.com", Ports: []uint16{80, 443}},
				{Host: "app.example", Ports: []uint16{80, 443}},
				{Host: "private.example", Ports: []uint16{443}},
				{Host: "port.example", Ports: []uint16{8443}},
				{Host: "scope.test", Ports: []uint16{443}},
			}}}}, http: func(ctx context.Context, e *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				return next(ctx, e)
			}}
			h := testHost(t, Options{Authority: &localca.Authority{}, Logger: logger}, Instance{Plugin: p.instance()})
			port := uint16(443)
			if test.scheme == "http" {
				port = 80
			}
			called := false
			handler := h.handlerForFlow(test.scheme, plugin.Flow{Host: "example.com", Port: port}, roundTripFunc(func(*http.Request) (*http.Response, error) {
				called = true
				return response("ok"), nil
			}), http.DefaultClient)
			r := httptest.NewRequest(http.MethodGet, test.scheme+"://example.com/", nil)
			r.Host, r.ProtoMajor = test.authority, test.protocol
			r.Proto = fmt.Sprintf("HTTP/%d.0", test.protocol)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			entry := ended.next(t)
			if w.Code != test.status || called != (test.status == 200) {
				t.Fatalf("status=%d upstream=%t; want %d", w.Code, called, test.status)
			}
			if test.reason != "" && entry.Data["reason"] != test.reason {
				t.Fatalf("missing rejection reason: %v", entry.Data)
			}
			if entry.Data["connection_host"] != "example.com" || entry.Data["request_authority"] == "" {
				t.Fatalf("missing authority identities: %v", entry.Data)
			}
			if test.reason == "invalid_authority" {
				for _, entry := range hook.AllEntries() {
					text, _ := entry.String()
					if strings.Contains(text, "secret") || strings.Contains(text, "/private") {
						t.Fatalf("invalid authority leaked into logs: %s", text)
					}
				}
			}
		})
	}
}

func TestCoalescedAuthorityInitialStreamRaceAndUnobserved(t *testing.T) {
	t.Run("concurrent initial streams wait for original TLS handshake", func(t *testing.T) {
		authority, roots := http3TestAuthority(t)
		cdnCert, cdnCA := testMultiSANCert(t, "example.com", "app.example")
		upstreamRoots := x509.NewCertPool()
		upstreamRoots.AddCert(cdnCA)
		upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s/%s", r.TLS.ServerName, r.Host)
		}))
		upstream.EnableHTTP2 = true
		upstream.TLS = &tls.Config{Certificates: []tls.Certificate{cdnCert}}
		upstream.StartTLS()
		t.Cleanup(upstream.Close)

		coalEntered := make(chan struct{})
		var coalOnce sync.Once
		p := &testPlugin{
			plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("example.com", "app.example")}}},
			http: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				if ex.Flow.Host == "app.example" {
					coalOnce.Do(func() { close(coalEntered) })
				}
				return next(ctx, ex)
			},
		}
		host := testHost(t, Options{Authority: authority, UpstreamTLSConfig: &tls.Config{RootCAs: upstreamRoots}}, Instance{ID: "p", Plugin: p.instance()})

		dialStarted := make(chan struct{})
		releaseDial := make(chan struct{})
		var dialOnce sync.Once
		planner := func(r *http.Request) (UpstreamPlan, error) {
			return UpstreamPlan{Key: r.URL.Hostname(), Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				dialOnce.Do(func() {
					close(dialStarted)
					<-releaseDial
				})
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}}, nil
		}
		client := authorityTestClient(t, host, roots, "h2", planner)

		type result struct {
			status int
			body   string
			err    error
		}
		origCh := make(chan result, 1)
		go func() {
			r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
			if err != nil {
				origCh <- result{err: err}
				return
			}
			resp, err := client.Do(r)
			if err != nil {
				origCh <- result{err: err}
				return
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			origCh <- result{status: resp.StatusCode, body: string(body), err: err}
		}()

		<-dialStarted

		coalCh := make(chan result, 1)
		go func() {
			r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
			if err != nil {
				coalCh <- result{err: err}
				return
			}
			r.Host = "app.example"
			resp, err := client.Do(r)
			if err != nil {
				coalCh <- result{err: err}
				return
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			coalCh <- result{status: resp.StatusCode, body: string(body), err: err}
		}()

		// Wait until the coalesced stream enters the plugin chain on its way
		// to the SAN check, then release the blocked original dial.
		<-coalEntered
		close(releaseDial)

		orig := <-origCh
		coal := <-coalCh
		if orig.err != nil || orig.status != 200 || orig.body != "example.com/example.com" {
			t.Fatalf("original stream failed: %+v", orig)
		}
		if coal.err != nil || coal.status != 200 || coal.body != "example.com/app.example" {
			t.Fatalf("concurrent coalesced stream failed: %+v", coal)
		}
	})

	t.Run("first-stream-only coalesced authority routes independently", func(t *testing.T) {
		authority, roots := http3TestAuthority(t)
		cdnCert, cdnCA := testMultiSANCert(t, "example.com", "app.example")
		upstreamRoots := x509.NewCertPool()
		upstreamRoots.AddCert(cdnCA)
		upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s/%s", r.TLS.ServerName, r.Host)
		}))
		upstream.EnableHTTP2 = true
		upstream.TLS = &tls.Config{Certificates: []tls.Certificate{cdnCert}}
		upstream.StartTLS()
		t.Cleanup(upstream.Close)

		logger, hook, ended := observationLogger()
		var wraps int
		p := &testPlugin{
			plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("example.com", "app.example")}}},
			bind: func(plugin.Flow) plugin.HTTPMiddleware {
				wraps++
				return func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
					return next(ctx, ex)
				}
			},
		}
		host := testHost(t, Options{Authority: authority, UpstreamTLSConfig: &tls.Config{RootCAs: upstreamRoots}, Logger: logger}, Instance{ID: "p", Plugin: p.instance()})
		var dialed string
		planner := func(r *http.Request) (UpstreamPlan, error) {
			dialed = r.URL.Hostname()
			return UpstreamPlan{Key: dialed, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}}, nil
		}
		client := authorityTestClient(t, host, roots, "h2", planner)

		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "app.example"
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != "app.example/app.example" {
			t.Fatalf("status=%d body=%q err=%v, want 200 app.example/app.example", resp.StatusCode, body, err)
		}
		if dialed != "app.example" || wraps != 2 {
			t.Fatalf("dialed=%q wraps=%d, want app.example / 2", dialed, wraps)
		}
		_ = ended.next(t)
		foundLog := false
		for _, e := range hook.AllEntries() {
			if e.Data["event"] == "mitm_authority_isolated" && e.Data["reason"] == "authority_cert_unobserved" && e.Data["request_host"] == "app.example" {
				foundLog = true
				break
			}
		}
		if !foundLog {
			t.Fatal("expected structured isolation log for authority_cert_unobserved")
		}
	})

	t.Run("isolated wildcard certificate does not poison original peer cert", func(t *testing.T) {
		authority, roots := http3TestAuthority(t)
		subCert, subCA := testMultiSANCert(t, "example.com")
		wildCert, wildCA := testMultiSANCert(t, "*.example.com", "example.com")
		victimCert, victimCA := testMultiSANCert(t, "victim.example.com")
		upstreamRoots := x509.NewCertPool()
		upstreamRoots.AddCert(subCA)
		upstreamRoots.AddCert(wildCA)
		upstreamRoots.AddCert(victimCA)
		upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s/%s", r.TLS.ServerName, r.Host)
		}))
		upstream.EnableHTTP2 = true
		upstream.TLS = &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			switch hello.ServerName {
			case "wild.example.com":
				return &wildCert, nil
			case "victim.example.com":
				return &victimCert, nil
			default:
				return &subCert, nil
			}
		}}
		upstream.StartTLS()
		t.Cleanup(upstream.Close)

		p := &testPlugin{
			plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("example.com", "wild.example.com", "victim.example.com")}}},
			http: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				return next(ctx, ex)
			},
		}
		host := testHost(t, Options{Authority: authority, UpstreamTLSConfig: &tls.Config{RootCAs: upstreamRoots}}, Instance{ID: "p", Plugin: p.instance()})
		planner := func(r *http.Request) (UpstreamPlan, error) {
			name := r.URL.Hostname()
			return UpstreamPlan{Key: name, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}}, nil
		}
		client := authorityTestClient(t, host, roots, "h2", planner)

		// Stream 1: isolated dial to wild.example.com receives a wildcard cert
		// covering *.example.com and example.com, which must NOT populate
		// originalPeerCert for the untouched example.com connection.
		for _, tc := range []struct {
			authority string
			want      string
		}{
			{"wild.example.com", "wild.example.com/wild.example.com"},
			{"victim.example.com", "victim.example.com/victim.example.com"},
		} {
			r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Host = tc.authority
			resp, err := client.Do(r)
			if err != nil {
				t.Fatalf("%s error: %v", tc.authority, err)
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK || string(body) != tc.want {
				t.Fatalf("%s: status=%d body=%q err=%v, want 200 %q", tc.authority, resp.StatusCode, body, err, tc.want)
			}
		}
	})

	t.Run("streaming local original-host response does not stall coalesced stream", func(t *testing.T) {
		authority, roots := http3TestAuthority(t)
		appCert, appCA := testMultiSANCert(t, "app.example")
		upstreamRoots := x509.NewCertPool()
		upstreamRoots.AddCert(appCA)
		upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s/%s", r.TLS.ServerName, r.Host)
		}))
		upstream.EnableHTTP2 = true
		upstream.TLS = &tls.Config{Certificates: []tls.Certificate{appCert}}
		upstream.StartTLS()
		t.Cleanup(upstream.Close)

		pr, pw := io.Pipe()
		defer pw.Close()
		go func() { _, _ = pw.Write([]byte("data: ping\n\n")) }()
		p := &testPlugin{
			plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: testScope("example.com", "app.example")}}},
			http: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
				if ex.Flow.Host == "example.com" {
					return plugin.NewHTTPResponse(&http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
						Body:       pr,
					}, nil), nil
				}
				return next(ctx, ex)
			},
		}
		host := testHost(t, Options{Authority: authority, UpstreamTLSConfig: &tls.Config{RootCAs: upstreamRoots}}, Instance{ID: "p", Plugin: p.instance()})
		planner := func(r *http.Request) (UpstreamPlan, error) {
			return UpstreamPlan{Key: r.URL.Hostname(), Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}}, nil
		}
		client := authorityTestClient(t, host, roots, "h2", planner)

		// Start a long-lived local streaming response on original host example.com.
		origReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		origResp, err := client.Do(origReq)
		if err != nil {
			t.Fatal(err)
		}
		defer origResp.Body.Close()

		// While the local stream body is still open, a coalesced app.example
		// request must not stall waiting on originalPeerCert.
		coalCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		coalReq, err := http.NewRequestWithContext(coalCtx, http.MethodGet, "https://example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}
		coalReq.Host = "app.example"
		coalResp, err := client.Do(coalReq)
		if err != nil {
			t.Fatalf("coalesced stream stalled or failed: %v", err)
		}
		body, err := io.ReadAll(coalResp.Body)
		_ = coalResp.Body.Close()
		if err != nil || coalResp.StatusCode != http.StatusOK || string(body) != "app.example/app.example" {
			t.Fatalf("status=%d body=%q err=%v, want 200 app.example/app.example", coalResp.StatusCode, body, err)
		}
		_ = pw.Close()
	})
}
