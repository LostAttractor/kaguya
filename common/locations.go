// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package common

import "os"

const defaultCacheDirectory = "/var/lib/kaguya"

// Directory resolution never creates files or directories. Each writer creates
// only the state it needs; loading configuration must not create /etc/kaguya.
func CacheDirectory() string {
	if dir := os.Getenv("KAGUYA_LOCATION_CACHE"); dir != "" {
		return dir
	}
	return defaultCacheDirectory
}
