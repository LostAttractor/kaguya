// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package api

import "time"

type ResourceRefreshStatus struct {
	Operation *Operation `json:"operation,omitempty"`
	NextCheck time.Time  `json:"next_check,omitzero"`
}
