// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package hysteria2

import (
	"crypto/tls"
	"testing"

	"github.com/LostAttractor/kaguya/pkg/outbound/protocol"
)

func TestParseServerAddrString(t *testing.T) {
	for _, tc := range []struct {
		addr     string
		wantHost string
		wantPort string
		wantErr  bool
	}{
		{"example.com", "example.com", "443", false},
		{"example.com:8443", "example.com", "8443", false},
		{"example.com:20000-30000", "example.com", "20000-30000", false},
		{"[2001:db8::1]", "2001:db8::1", "443", false},
		{"2001:db8::1", "2001:db8::1", "443", false},
		{"[2001:db8::1]:8443", "2001:db8::1", "8443", false},
		{"", "", "", true},
		{":443", "", "", true},
		{"[]", "", "", true},
		{"[]:443", "", "", true},
		{"a:b:c", "", "", true},
		{"example.com:443:8443", "", "", true},
	} {
		host, port, err := parseServerAddrString(tc.addr)
		if (err != nil) != tc.wantErr {
			t.Fatalf("parseServerAddrString(%q) err=%v, wantErr=%v", tc.addr, err, tc.wantErr)
		}
		if !tc.wantErr && (host != tc.wantHost || port != tc.wantPort) {
			t.Fatalf("parseServerAddrString(%q) = (%q, %q), want (%q, %q)", tc.addr, host, port, tc.wantHost, tc.wantPort)
		}
	}
}

func TestNewDialerRejectsInvalidServerAddressAndPortZero(t *testing.T) {
	for _, addr := range []string{"", ":443", "example.com:0", "example.com:65536", "example.com:443:8443"} {
		_, err := NewDialer(nil, protocol.Header{
			ProxyAddress: addr,
			TlsConfig:    &tls.Config{},
		})
		if err == nil {
			t.Fatalf("NewDialer(%q) succeeded, want error", addr)
		}
	}
}
