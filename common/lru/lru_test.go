// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package lru

import "testing"

func TestCacheEvictionAndPromotion(t *testing.T) {
	c := New[string, int](2)
	c.Put("a", 1)
	c.Put("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("Get(a) = %d, %t; want 1, true", v, ok)
	}
	if evictedKey, evictedVal, evicted := c.Put("c", 3); !evicted || evictedKey != "b" || evictedVal != 2 {
		t.Fatalf("Put(c) evicted = (%q, %d, %t); want (\"b\", 2, true)", evictedKey, evictedVal, evicted)
	}
	if c.Contains("b") {
		t.Fatal("expected b to be evicted")
	}
	if !c.Contains("a") || !c.Contains("c") || c.Len() != 2 {
		t.Fatalf("unexpected cache state: len=%d", c.Len())
	}
	if !c.Delete("a") || c.Delete("a") {
		t.Fatal("unexpected Delete behavior")
	}
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("Len() after Clear = %d, want 0", c.Len())
	}
}
