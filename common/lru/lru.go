// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package lru provides a small, non-thread-safe bounded LRU cache.
// Callers synchronize access with their own mutex.
package lru

import "container/list"

type entry[K comparable, V any] struct {
	key   K
	value V
}

// Cache is a fixed-capacity least-recently-used map.
type Cache[K comparable, V any] struct {
	limit int
	items map[K]*list.Element
	order list.List
}

// New creates an LRU cache holding at most limit entries (minimum 1).
func New[K comparable, V any](limit int) *Cache[K, V] {
	if limit < 1 {
		limit = 1
	}
	return &Cache[K, V]{
		limit: limit,
		items: make(map[K]*list.Element, min(limit, 64)),
	}
}

// Get looks up key and marks it most recently used when present.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	if c == nil {
		var zero V
		return zero, false
	}
	elem, ok := c.items[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.order.MoveToFront(elem)
	return elem.Value.(entry[K, V]).value, true
}

// Contains reports whether key is present and marks it most recently used.
func (c *Cache[K, V]) Contains(key K) bool {
	_, ok := c.Get(key)
	return ok
}

// Put inserts or updates key and evicts the least recently used entry if full.
func (c *Cache[K, V]) Put(key K, value V) (evictedKey K, evictedValue V, evicted bool) {
	if c == nil {
		return evictedKey, evictedValue, false
	}
	if elem, ok := c.items[key]; ok {
		elem.Value = entry[K, V]{key: key, value: value}
		c.order.MoveToFront(elem)
		return evictedKey, evictedValue, false
	}
	if c.order.Len() >= c.limit {
		if oldest := c.order.Back(); oldest != nil {
			old := oldest.Value.(entry[K, V])
			c.order.Remove(oldest)
			delete(c.items, old.key)
			evictedKey, evictedValue, evicted = old.key, old.value, true
		}
	}
	c.items[key] = c.order.PushFront(entry[K, V]{key: key, value: value})
	return evictedKey, evictedValue, evicted
}

// Delete removes key if present.
func (c *Cache[K, V]) Delete(key K) bool {
	if c == nil {
		return false
	}
	elem, ok := c.items[key]
	if !ok {
		return false
	}
	c.order.Remove(elem)
	delete(c.items, key)
	return true
}

// Len returns the number of entries currently stored.
func (c *Cache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	return c.order.Len()
}

// Clear removes all entries.
func (c *Cache[K, V]) Clear() {
	if c == nil {
		return
	}
	clear(c.items)
	c.order.Init()
}
