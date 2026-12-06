// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/LostAttractor/kaguya/common/lru"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/quic-go/http3"
)

type httpAuthority struct {
	host string
	port uint16
}

func (a httpAuthority) String() string { return net.JoinHostPort(a.host, strconv.Itoa(int(a.port))) }

func normalizeAuthorityHost(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	// Accepted IPv4 literals are already canonical. Only IPv6 can need
	// compression or conversion from a mapped address.
	if strings.Contains(host, ":") {
		if ip, err := netip.ParseAddr(host); err == nil {
			host = ip.Unmap().String()
		}
	}
	return host
}

func parseAuthority(authority, scheme string) (httpAuthority, bool) {
	u, err := url.Parse(scheme + "://" + authority)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return httpAuthority{}, false
	}
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !ip.Is6() {
			return httpAuthority{}, false
		}
	}
	p := u.Port()
	if p == "" {
		p = "80"
		if scheme == "https" {
			p = "443"
		}
	}
	port, err := strconv.ParseUint(p, 10, 16)
	if err != nil || port == 0 {
		return httpAuthority{}, false
	}
	host := normalizeAuthorityHost(u.Hostname())
	return httpAuthority{host: host, port: uint16(port)}, host != ""
}

func sameAuthority(authority, host string, port uint16, scheme string) bool {
	requested, ok := parseAuthority(authority, scheme)
	return ok && requested.matches(host, port)
}

func (a httpAuthority) matches(host string, port uint16) bool {
	if a.port != port {
		return false
	}
	if a.host == host {
		return true
	}
	if strings.Contains(host, ":") {
		if ip, err := netip.ParseAddr(host); err == nil {
			return a.host == ip.Unmap().String()
		}
	}
	return strings.EqualFold(a.host, strings.TrimSuffix(host, "."))
}

// HTTPS/H2/H3 authorities select middleware and upstream HTTP routing. The
// connection's authenticated ingress stays fixed for out-of-scope traffic and
// for plugin-scoped authorities covered by the original upstream certificate's
// SANs; uncovered or unobserved plugin-scoped authorities and explicit URL
// rewrites route and verify TLS independently for their target authority.
func admitRequestAuthority(r *http.Request, scheme string, flow plugin.Flow) (plugin.Flow, string) {
	if requestScheme(r, scheme) != scheme {
		return flow, "scheme_mismatch"
	}
	authority, ok := parseAuthority(r.Host, scheme)
	if !ok {
		return flow, "invalid_authority"
	}
	if r.ProtoMajor >= 2 {
		hosts := r.Header["Host"]
		if len(hosts) > 1 {
			return flow, "invalid_authority"
		}
		if len(hosts) == 1 {
			headerAuthority, ok := parseAuthority(hosts[0], scheme)
			if !ok || headerAuthority != authority {
				return flow, "invalid_authority"
			}
		}
	}
	if authority.matches(flow.Host, flow.Port) {
		return flow, ""
	}
	if scheme != "https" || r.ProtoMajor != 2 && r.ProtoMajor != 3 {
		return flow, "authority_mismatch"
	}
	if authority.port != flow.Port {
		return flow, "authority_port_mismatch"
	}
	flow.Host = authority.host
	return flow, ""
}

// HTTP/3 preserves :scheme in the request context; HTTP/2 uses URL.Scheme,
// as does HTTP/1 absolute-form.
// HTTP/1 origin-form inherits the intercepted connection's scheme.
func requestScheme(r *http.Request, connectionScheme string) string {
	if scheme, ok := r.Context().Value(http3.RequestSchemeContextKey).(string); ok && scheme != "" {
		return scheme
	}
	if r.URL.Scheme != "" {
		return r.URL.Scheme
	}
	return connectionScheme
}

// Middleware belongs to each incoming authority, before any plugin rewrite.
// Retain the original chain and the 32 most recently used coalesced chains.
func (h *Host) chainsForFlow(original plugin.Flow, terminal func(plugin.Flow) plugin.HTTPHandler) func(plugin.Flow) httpChain {
	originalChain := h.chain(original, terminal(original))
	chains := lru.New[string, func() httpChain](32)
	var mu sync.Mutex
	return func(flow plugin.Flow) httpChain {
		if flow.Host == original.Host {
			return originalChain
		}
		mu.Lock()
		get, ok := chains.Get(flow.Host)
		if !ok {
			get = sync.OnceValue(func() httpChain {
				return h.chain(flow, terminal(flow))
			})
			chains.Put(flow.Host, get)
		}
		mu.Unlock()
		// Chain construction for one authority must not block unrelated streams.
		return get()
	}
}
