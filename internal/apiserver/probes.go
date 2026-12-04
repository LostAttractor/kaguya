// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package apiserver

import (
	"errors"
	"net/http"

	"github.com/LostAttractor/kaguya/api"
)

func (s *Handler) serveProbe(w http.ResponseWriter, r *http.Request, who caller) {
	var request api.ProbeRequest
	if !apiBody(w, r, &request) {
		return
	}
	if request.Outbound == "" {
		apiError(w, http.StatusBadRequest, "outbound is required")
		return
	}
	response, err := s.options.Probes.Probe(request, r.RemoteAddr)
	if err != nil {
		switch {
		case errors.Is(err, api.ErrProbeOutbound):
			apiError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, api.ErrProbeNode):
			apiError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, api.ErrProbeUnsupported):
			apiError(w, http.StatusConflict, err.Error())
		default:
			apiError(w, http.StatusInternalServerError, "could not request connectivity probe")
		}
		return
	}
	writeAPIStatus(w, response, http.StatusAccepted)
}
