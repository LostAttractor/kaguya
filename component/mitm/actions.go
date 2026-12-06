// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/pluginhost"
)

var (
	ErrActionUnavailable = &plugin.ActionError{Status: http.StatusServiceUnavailable, Message: "plugin action runtime is unavailable"}
	ErrActionNotFound    = &plugin.ActionError{Status: http.StatusNotFound, Message: "plugin instance not found"}
	ErrActionUnsupported = &plugin.ActionError{Status: http.StatusNotFound, Message: "plugin instance does not support actions"}
)

// InvokeAction dispatches an admin-gated action to the named plugin instance,
// retaining the instance and joining host drain while the action runs.
func (h *Host) InvokeAction(ctx context.Context, instance, action string, body json.RawMessage) (result plugin.ActionResult, err error) {
	if h == nil {
		return plugin.ActionResult{}, ErrActionUnavailable
	}
	h.mu.Lock()
	if !h.started || h.closed || h.workersStopped || h.forceContext.Err() != nil {
		h.mu.Unlock()
		return plugin.ActionResult{}, ErrActionUnavailable
	}
	for _, p := range h.instances {
		if p.ID != instance {
			continue
		}
		if p.Plugin == nil || p.Plugin.Actions == nil {
			h.mu.Unlock()
			return plugin.ActionResult{}, ErrActionUnsupported
		}
		handler := p.Plugin.Actions
		if !p.owner.Retain() {
			h.mu.Unlock()
			return plugin.ActionResult{}, ErrActionUnavailable
		}
		h.requests.Add(1)
		h.mu.Unlock()
		// Retain protects resources; request admission also joins the host drain.
		defer h.requests.Done()
		defer p.owner.Release()
		p.owner.Stats.Begin()
		started := time.Now()
		panicked := true
		defer func() {
			p.owner.Stats.End()
			outcome := pluginhost.OutcomeOK
			if panicked || err != nil {
				outcome = pluginhost.OutcomeError
			}
			p.owner.Stats.Record(pluginhost.StageAction, outcome, time.Since(started))
		}()
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(h.forceContext, cancel)
		defer stop()
		result, err = handler(ctx, plugin.ActionRequest{Name: action, Body: body})
		panicked = false
		return result, err
	}
	h.mu.Unlock()
	return plugin.ActionResult{}, ErrActionNotFound
}
