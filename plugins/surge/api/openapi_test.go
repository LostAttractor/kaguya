// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package api

import (
	"reflect"
	"testing"

	"github.com/LostAttractor/kaguya/internal/testutil"
)

func TestOpenAPIMatchesWireTypes(t *testing.T) {
	schemas := testutil.LoadSchemas(t, "openapi.json")
	schemas.Check(t,
		reflect.TypeFor[SurgeStatus](),
		reflect.TypeFor[ScriptTaskStatus](),
		reflect.TypeFor[ScriptRunRequest](),
		reflect.TypeFor[ScriptRunResponse](),
		reflect.TypeFor[ScriptStoreMigrateRequest](),
		reflect.TypeFor[ScriptStoreMigrateResponse](),
	)
}
