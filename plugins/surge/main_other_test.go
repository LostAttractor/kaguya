//go:build !cgo || surge_nodejs

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"os"
	"testing"

	"github.com/LostAttractor/kaguya/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.InstallOfflineResolver()
	os.Exit(m.Run())
}
