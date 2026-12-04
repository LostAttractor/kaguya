// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"
	"net"

	"github.com/LostAttractor/kaguya/common/macaddr"
	surgeapi "github.com/LostAttractor/kaguya/plugins/surge/api"
)

func (e *Engine) MigrateScriptStore(ctx context.Context, request surgeapi.ScriptStoreMigrateRequest) (surgeapi.ScriptStoreMigrateResponse, error) {
	from, fromErr := macaddr.ParseClient(request.FromMAC)
	to, toErr := macaddr.ParseClient(request.ToMAC)
	if fromErr != nil || toErr != nil || from == to {
		return surgeapi.ScriptStoreMigrateResponse{}, ErrScriptStoreInvalid
	}
	if e.options.Runtime == nil {
		return surgeapi.ScriptStoreMigrateResponse{}, ErrScriptStoreUnavailable
	}
	moved, err := e.options.Runtime.data.migrate(ctx, from, to)
	return surgeapi.ScriptStoreMigrateResponse{
		Instance: e.options.InstanceID, FromMAC: net.HardwareAddr(from[:]).String(), ToMAC: net.HardwareAddr(to[:]).String(), KeysMoved: moved,
	}, err
}
