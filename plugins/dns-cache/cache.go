// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package dnscache provides bounded DNS response caching independently of
// upstream selection. Only raw upstream responses enter this cache.
package dnscache

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	cachepolicy "github.com/LostAttractor/kaguya/pkg/dnscache"
	dns "github.com/miekg/dns"
)

var Plugin = plugin.Definition{
	Configure: Configure,
	Commands:  Commands,
}

type settings struct {
	Size        int      `plugin:"size" default:"32768"`
	MemoryLimit int      `plugin:"memory_limit" default:"67108864"`
	FixedTTL    []string `plugin:"fixed_domain_ttl"`
}

type key struct {
	upstream plugin.DNSUpstreamKey
	query    cachepolicy.Query
}
type cachedResponse struct {
	wire     []byte
	origin   string
	protocol string
	outbound string
}

type Cache struct {
	store    *cachepolicy.Store[key, cachedResponse]
	fixed    map[string]uint32
	bypasses atomic.Uint64
}

func Configure(spec plugin.Spec) (plugin.Configured, error) {
	conf, fixed, err := parseSettings(spec)
	if err != nil {
		return plugin.Configured{}, err
	}
	return plugin.Configured{
		Config: conf,
		Plan:   dnsPlan(),
		Build: func(_ context.Context, services plugin.RuntimeServices) (plugin.Plugin, error) {
			c := &Cache{store: cachepolicy.NewStore[key, cachedResponse](conf.Size, conf.MemoryLimit), fixed: fixed}
			if services.Metrics != nil {
				if err := services.Metrics.Register(c); err != nil {
					return nil, fmt.Errorf("cache metrics: %w", err)
				}
			}
			return c, nil
		},
	}, nil
}

func parseSettings(spec plugin.Spec) (settings, map[string]uint32, error) {
	var conf settings
	if err := plugin.DecodeSettings(spec.Config, &conf); err != nil {
		return conf, nil, err
	}
	if conf.Size < 1 || conf.MemoryLimit < 65536 {
		return conf, nil, fmt.Errorf("size must be positive; memory_limit must be at least 65536")
	}
	fixed := make(map[string]uint32)
	for _, item := range conf.FixedTTL {
		name, value, ok := strings.Cut(item, ":")
		trimmedName := strings.TrimSpace(name)
		ttl, err := strconv.ParseUint(strings.TrimSpace(value), 10, 31)
		if !ok || trimmedName == "" || err != nil {
			return conf, nil, fmt.Errorf("invalid value in fixed_domain_ttl; expected domain:ttl")
		}
		fixed[dns.CanonicalName(trimmedName)] = uint32(ttl)
	}
	return conf, fixed, nil
}

func dnsPlan() plugin.Plan { return plugin.Plan{DNS: []plugin.DNSScope{{}}} }

func cacheKeyWithMessage(request *plugin.DNSExchange) (key, *dns.Msg, bool) {
	// An answer is attributable only to a known resolver and egress.
	if request.Egress == "" || request.Upstream == "" {
		return key{}, nil, false
	}
	message := request.MessageCopy()
	if !clientCacheEDNS(message) {
		return key{}, nil, false
	}
	query, ok := cachepolicy.QueryKey(message)
	if !ok {
		return key{}, nil, false
	}
	return key{upstream: request.UpstreamKey(), query: query}, message, true
}

func cacheKey(request *plugin.DNSExchange) (key, bool) {
	k, _, ok := cacheKeyWithMessage(request)
	return k, ok
}

func queryKey(request *plugin.DNSExchange) (cachepolicy.Query, bool) {
	message := request.MessageCopy()
	if !clientCacheEDNS(message) {
		return cachepolicy.Query{}, false
	}
	return cachepolicy.QueryKey(message)
}

// Until the client cache implements each option's response semantics, option
// queries and replies pass through. Exact query matching alone cannot establish
// ECS scope or make NSID, Cookies and other transaction data replayable.
func clientCacheEDNS(m *dns.Msg) bool {
	opt, valid := cachepolicy.EDNS(m)
	return valid && (opt == nil || len(opt.Option) == 0)
}

func (c *Cache) LookupDNSUpstream(request *plugin.DNSExchange) *plugin.DNSResponse {
	k, query, ok := cacheKeyWithMessage(request)
	if !ok {
		return nil
	}
	now := time.Now()
	if entry, hit := c.store.Lookup(k, now); hit {
		return replayResponse(entry, query, now)
	}
	return nil
}

// RecordDNSUpstream counts once per upstream query; queries outside the cache's
// key semantics bypass it. The query is not bound to an upstream candidate.
func (c *Cache) RecordDNSUpstream(request *plugin.DNSExchange, hit bool) {
	// Only a query within the key semantics can hit.
	if !hit {
		if _, ok := queryKey(request); !ok {
			c.bypasses.Add(1)
			return
		}
	}
	c.store.Record(hit)
}

func replayResponse(entry cachepolicy.Record[cachedResponse], query *dns.Msg, now time.Time) *plugin.DNSResponse {
	var message dns.Msg
	if err := message.Unpack(entry.Value.wire); err != nil {
		return nil
	}
	elapsed := uint32(max(0, now.Sub(entry.ReceivedAt)/time.Second))
	cachepolicy.Age(&message, elapsed)
	cachepolicy.Replay(&message, query)
	return &plugin.DNSResponse{
		DNSPacket:  plugin.DNSMessage(&message),
		ReceivedAt: entry.ReceivedAt,
		Cached:     true,
		Origin:     entry.Value.origin,
		Protocol:   entry.Value.protocol,
		Outbound:   entry.Value.outbound,
	}
}

func (c *Cache) StoreDNSUpstream(request *plugin.DNSExchange, response *plugin.DNSResponse) *plugin.DNSResponse {
	k, query, ok := cacheKeyWithMessage(request)
	if !ok {
		return response
	}
	if response.ReceivedAt.IsZero() {
		response = response.Copy()
		response.ReceivedAt = time.Now()
	}
	// Wire is authoritative. Never repair an opaque/malformed packet by
	// unpacking loosely and then discarding the original bytes.
	m := response.MessageCopy()
	if !clientCacheEDNS(m) || request.ValidateResponse(response, false) != nil {
		return response
	}
	ttl, fixed := c.fixed[dns.CanonicalName(query.Question[0].Name)]
	if fixed && !cachepolicy.Signed(m) {
		for _, rr := range m.Answer {
			rr.Header().Ttl = ttl
		}
		m.AuthenticatedData = false
		response = response.Copy()
		response.DNSPacket = plugin.DNSMessage(m)
	}
	if fixed && ttl == 0 {
		return response
	}
	if ttl = cachepolicy.Prepare(query.Question[0].Qtype, m); ttl == 0 {
		return response
	}
	cachepolicy.StripOPT(m)
	at := response.ReceivedAt
	expires := at.Add(time.Duration(ttl) * time.Second)
	if !time.Now().Before(expires) {
		return response
	}
	wire, err := m.Pack()
	if err != nil {
		return response
	}
	bytes := len(wire) + len(k.upstream.Endpoint) + len(k.upstream.Egress) + len(k.query.Question.Name) + len(k.query.Options) +
		len(response.Origin) + len(response.Protocol) + len(response.Outbound) + 256
	cached := cachedResponse{
		wire:     wire,
		origin:   response.Origin,
		protocol: response.Protocol,
		outbound: response.Outbound,
	}
	c.store.Put(k, cachepolicy.Record[cachedResponse]{Value: cached, ReceivedAt: at, Expires: expires}, bytes)
	return response
}

func (c *Cache) Run(ctx context.Context) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			c.store.Expire(now)
		}
	}
}

func (c *Cache) Report() any {
	s := c.store.Snapshot()
	return Report{
		Entries:     s.Entries,
		Limit:       s.Limit,
		Bytes:       s.Bytes,
		MemoryLimit: s.MemoryLimit,
		Hits:        s.Hits,
		Misses:      s.Misses,
	}
}
