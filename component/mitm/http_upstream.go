// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/LostAttractor/kaguya/common/keylog"
	"github.com/LostAttractor/kaguya/component/plugin"
)

// bindUpstreamRequest receives the private wire request from NewHostRequest
// after its caller verified the request still targets the incoming authority.
// Its URL is still shared with the plugin, which must keep the business authority.
func bindUpstreamRequest(r *http.Request, originalAuthority string) {
	r.URL = r.URL.Clone()
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	r.URL.Host = originalAuthority
}

// Select the original route lazily, once per downstream connection. Local
// responses and target rewrites need no original plan. Failed planning can be
// retried. Successful plans stay fixed, but plannedTransport checks their
// lifetime before every pool lookup, including after an unsuccessful dial.
func (h *Host) connectionTransport(scheme string, flow plugin.Flow, planner UpstreamPlanner, packet bool) *plannedTransport {
	return h.connectionTransportWithKeyLog(scheme, flow, planner, packet, keylog.ConnMeta{
		Host: flow.Host,
		Peer: flow.Destination.String(),
	})
}

func (h *Host) connectionTransportWithKeyLog(scheme string, flow plugin.Flow, planner UpstreamPlanner, packet bool, meta keylog.ConnMeta) *plannedTransport {
	var mu sync.Mutex
	var original UpstreamPlan
	var stateful atomic.Bool
	transport := h.plannedTransportWithKeyLog(planner, packet, meta)
	transport.keylogFlowPort = flow.Port
	transport.originalHost = normalizeAuthorityHost(flow.Host)
	// Cache only validated selections. Pool lookup checks their lifetime on
	// every use, but need not revalidate an immutable plan's structure.
	selectPlan := transport.plan
	transport.plan = func(r *http.Request) (UpstreamPlan, error) {
		if r.URL.Scheme != scheme || !sameAuthority(r.URL.Host, flow.Host, flow.Port, scheme) {
			return selectPlan(r)
		}
		if stateful.Load() {
			return selectPlan(r)
		}
		mu.Lock()
		locked := true
		defer func() {
			if locked {
				mu.Unlock()
			}
		}()
		if err := r.Context().Err(); err != nil {
			return UpstreamPlan{}, err
		}
		if stateful.Load() {
			locked = false
			mu.Unlock()
			return selectPlan(r)
		}
		if original.Key == "" {
			selected, err := selectPlan(r)
			if err != nil {
				return UpstreamPlan{}, err
			}
			// Stateful discovery plans carry per-attempt Next/Close handles and
			// cannot be shared across concurrent streams or reused after Close.
			if selected.Next != nil || selected.Close != nil {
				stateful.Store(true)
				return selected, nil
			}
			original = selected
		}
		return original, nil
	}
	return transport
}
