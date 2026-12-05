// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Response-only modules such as Bilibili Helper / AD, and request scripts alike,
// use single-host certificates. Fronted out-of-scope requests skip scripts.
func TestProxyCertificateIndependentOfScriptPhase(t *testing.T) {
	for _, phase := range []string{"http-request", "http-response"} {
		t.Run(phase, func(t *testing.T) {
			source := `$done({body: $response.body + "-script"});`
			if phase == "http-request" {
				source = `$done({body: $request.body + "-script"});`
			}
			engine, roots := integrationEngine(t, map[string]string{phase: source}, nil)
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
				Subject:               pkix.Name{CommonName: "example.com"},
				DNSNames:              []string{"example.com", "outside.example"},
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
			upstreamRoots := x509.NewCertPool()
			upstreamRoots.AddCert(caCert)
			engine.hostOptions.UpstreamTLSConfig = &tls.Config{RootCAs: upstreamRoots}
			cert := tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
			upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.TLS.ServerName != "example.com" {
					t.Errorf("upstream identity: SNI=%s Host=%s", r.TLS.ServerName, r.Host)
				}
				io.Copy(w, r.Body)
			}))
			upstream.EnableHTTP2 = true
			upstream.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
			upstream.StartTLS()
			t.Cleanup(upstream.Close)
			client := integrationClient(t, engine, roots, func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}, true)
			for _, host := range []string{"example.com", "outside.example"} {
				r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/", strings.NewReader("payload"))
				if err != nil {
					t.Fatal(err)
				}
				r.Host = host
				resp, err := client.Do(r)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				want := "payload"
				if host == "example.com" {
					want += "-script"
				}
				if err != nil || resp.StatusCode != 200 || resp.ProtoMajor != 2 || string(body) != want {
					t.Fatalf("%s: status=%d protocol=%s body=%q read=%v", host, resp.StatusCode, resp.Proto, body, err)
				}
				if resp.TLS.PeerCertificates[0].VerifyHostname("outside.example") == nil {
					t.Fatal("unexpected multi-host downstream certificate")
				}
			}
		})
	}
}
