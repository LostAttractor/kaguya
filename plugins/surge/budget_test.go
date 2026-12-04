// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import "github.com/LostAttractor/kaguya/pkg/membuffer"

var testBodyMemory = membuffer.NewBudget(256 << 20)
