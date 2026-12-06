// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dnscache

import (
	"time"

	dns "github.com/miekg/dns"
)

// Key separates identical questions across resolver and policy namespaces.
type Key struct {
	Namespace string
	Query     Query
}

type cachedMessage struct {
	wire   []byte
	hasOPT bool
}

// Cache is a bounded, memory-only response cache. Keys must include the caller's
// resolver/policy namespace as well as QueryKey. Entries hold immutable packed
// messages; returned messages belong to the caller. No maintenance goroutine is
// needed: expiration is checked on lookup and capacity bounds retained entries.
type Cache struct {
	store *Store[Key, cachedMessage]
}

// New creates an entry- and byte-bounded cache. Nonpositive limits disable it.
// The byte budget includes packed data, keys and conservative entry overhead;
// it is not a process RSS limit.
func New(entries, memoryBytes int) *Cache {
	if memoryBytes <= 0 {
		entries = 0
	}
	return &Cache{store: NewStore[Key, cachedMessage](entries, memoryBytes)}
}

// Get also reports when the stored answer expires.
func (c *Cache) Get(key Key, now time.Time) (*dns.Msg, time.Time, bool) {
	m, expires, _, ok := c.get(key, now)
	return m, expires, ok
}

// GetForQuery returns an aged response replayed for query, omitting OPT when
// the cached upstream answer did not carry EDNS0.
func (c *Cache) GetForQuery(key Key, query *dns.Msg, now time.Time) (*dns.Msg, time.Time, bool) {
	m, expires, hasOPT, ok := c.get(key, now)
	if !ok {
		return nil, time.Time{}, false
	}
	Replay(m, query)
	if !hasOPT {
		StripOPT(m)
	}
	return m, expires, true
}

func (c *Cache) get(key Key, now time.Time) (*dns.Msg, time.Time, bool, bool) {
	e, ok := c.store.Get(key, now)
	if !ok {
		return nil, time.Time{}, false, false
	}
	m := new(dns.Msg)
	if err := m.Unpack(e.Value.wire); err != nil {
		return nil, time.Time{}, false, false
	}
	Age(m, uint32(max(0, now.Sub(e.ReceivedAt)/time.Second)))
	return m, e.Expires, e.Value.hasOPT, true
}

// Put stores an owned, validated and correlated reply. Prepare and packing may
// modify m; no references to it are retained. The caller owns wire validation,
// request correlation and EDNS policy. Receipt time is not renewed by hits.
// Put returns when the stored answer expires, or the zero time if m was not
// stored.
func (c *Cache) Put(key Key, qtype uint16, m *dns.Msg, received time.Time) time.Time {
	if c.store.limit <= 0 || c.store.memoryLimit <= 0 {
		return time.Time{}
	}
	hasOPT := m != nil && m.IsEdns0() != nil
	ttl := Prepare(qtype, m)
	if ttl == 0 {
		return time.Time{}
	}
	StripOPT(m)
	wire, err := m.Pack()
	bytes := len(wire) + len(key.Namespace) + len(key.Query.Question.Name) + len(key.Query.Options) + 512
	if err != nil || bytes > c.store.memoryLimit {
		return time.Time{}
	}
	expires := received.Add(time.Duration(ttl) * time.Second)
	if !c.store.Put(key, Record[cachedMessage]{Value: cachedMessage{wire: wire, hasOPT: hasOPT}, ReceivedAt: received, Expires: expires}, bytes) {
		return time.Time{}
	}
	return expires
}
