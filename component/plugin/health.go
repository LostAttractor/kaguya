// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

// HealthState classifies the runtime health of a plugin instance.
type HealthState string

const (
	HealthHealthy  HealthState = "healthy"
	HealthDegraded HealthState = "degraded"
	HealthFailed   HealthState = "failed"
)

// HealthStatus reports a plugin instance's operational health and optional
// machine/human-readable reason (excluding secrets).
type HealthStatus struct {
	State  HealthState
	Reason string
}

// Healthy returns a healthy status with no degradation reason.
func Healthy() HealthStatus {
	return HealthStatus{State: HealthHealthy}
}

// Degraded returns a degraded health status with a short diagnostic reason.
func Degraded(reason string) HealthStatus {
	return HealthStatus{State: HealthDegraded, Reason: reason}
}

// Failed returns a failed health status with a short diagnostic reason.
func Failed(reason string) HealthStatus {
	return HealthStatus{State: HealthFailed, Reason: reason}
}
