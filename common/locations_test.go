// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package common

import "testing"

func TestCacheDirectoryDefaults(t *testing.T) {
	for _, test := range []struct {
		name, cache, want string
	}{
		{name: "default", want: "/var/lib/kaguya"},
		{name: "custom", cache: "/new/state", want: "/new/state"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("KAGUYA_LOCATION_CACHE", test.cache)
			if got := CacheDirectory(); got != test.want {
				t.Fatalf("cache directory = %q, want %q", got, test.want)
			}
		})
	}
}
