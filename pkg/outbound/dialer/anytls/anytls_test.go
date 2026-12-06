package anytls

import "testing"

func TestParseAnytlsURL(t *testing.T) {
	for _, tc := range []struct {
		link, name, sni, auth string
		insecure              bool
	}{
		{"anytls://pw@example.com:443?sni=a.example&insecure=1#HK-1", "HK-1", "a.example", "pw", true},
		{"anytls://pw@example.com:443#HK-2", "HK-2", "example.com", "pw", false},
		{"anytls://pw@[2001:db8::1]:443/?insecure=1", "", "2001:db8::1", "pw", true},
		{"anytls://user:pass@example.com:8443?insecure=true#HK-3", "HK-3", "example.com", "user:pass", true},
	} {
		s, name, err := parseAnytlsURL(tc.link)
		if err != nil {
			t.Fatalf("%s: %v", tc.link, err)
		}
		if name != tc.name || s.Sni != tc.sni || s.Insecure != tc.insecure || s.Auth != tc.auth {
			t.Fatalf("%s: name=%q sni=%q insecure=%v auth=%q", tc.link, name, s.Sni, s.Insecure, s.Auth)
		}
	}

	for _, invalid := range []string{
		"anytls://pw@:443",
		"anytls://pw@example.com",
		"anytls://pw@example.com:0",
		"anytls://pw@example.com:65536",
		"anytls://pw@example.com:abc",
		"anytls://pw@example.com:443:8443",
	} {
		if _, _, err := parseAnytlsURL(invalid); err == nil {
			t.Fatalf("parseAnytlsURL(%q) succeeded, want error", invalid)
		}
	}
}
