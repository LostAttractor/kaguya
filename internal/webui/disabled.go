// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
//go:build no_webui

package webui

import (
	"net/http"
	"net/netip"
)

func Handler(string, ...netip.AddrPort) http.Handler { return http.NotFoundHandler() }
