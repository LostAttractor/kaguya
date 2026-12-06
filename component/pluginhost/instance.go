// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package pluginhost owns protocol-independent plugin instances, stats, and workers.
package pluginhost

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/common/resource"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/prometheus/client_golang/prometheus"
	log "github.com/sirupsen/logrus"
)

const (
	WorkerNone    = "none"
	WorkerPending = "pending"
	WorkerRunning = "running"
	WorkerStopped = "stopped"
	WorkerFailed  = "failed"
)

// Instance is shared by protocol hosts while their requests drain. Every host
// owns one reference; an instance's worker runs once, independently of any host.
type Instance struct {
	ID, Type string
	Plugin   *plugin.Instance
	Plan     plugin.Plan
	Metrics  *prometheus.Registry
	Stats    *Stats
	Outcomes *plugin.OutcomeRecorder

	input       instanceInput
	mu          sync.Mutex
	refs        int
	nextStopID  uint64
	parentStops map[uint64]func() bool
	started     time.Time
	cancel      context.CancelFunc
	done        chan struct{}
	workerState string
	workerErr   string
	logger      *log.Entry
}

func newInstanceRegistry(typ, id string) (*prometheus.Registry, prometheus.Registerer) {
	reg := prometheus.NewRegistry()
	scoped := prometheus.WrapRegistererWithPrefix("kaguya_plugin_", prometheus.WrapRegistererWith(prometheus.Labels{
		"plugin_type": typ, "plugin_instance": id,
	}, reg))
	return reg, scoped
}

// Adopt wraps an already-built *plugin.Instance as a managed host Instance.
// Internal host components (such as mitmverify) may use reserved IDs validated
// by plugin.ValidInternalID.
func Adopt(id, typ string, implementation *plugin.Instance, plan plugin.Plan) *Instance {
	inst := newManagedInstance(id, typ, implementation, plan, plugin.NewOutcomeRecorder(), log.WithField("plugin_instance", id))
	if id != "" && typ != "" {
		reg, scoped := newInstanceRegistry(typ, id)
		if err := registerInstanceCollectors(scoped, inst); err == nil {
			inst.Metrics = reg
		}
	}
	return inst
}

func newManagedInstance(id, typ string, implementation *plugin.Instance, plan plugin.Plan, outcomes *plugin.OutcomeRecorder, logger *log.Entry) *Instance {
	workerState := WorkerNone
	if implementation != nil && implementation.Worker != nil {
		workerState = WorkerPending
	}
	if outcomes == nil {
		outcomes = plugin.NewOutcomeRecorder()
	}
	if logger == nil {
		logger = log.WithField("plugin_instance", id)
	}
	inst := &Instance{
		ID:          id,
		Type:        typ,
		Plugin:      implementation,
		Plan:        plan,
		Outcomes:    outcomes,
		refs:        1,
		workerState: workerState,
		logger:      logger,
	}
	inst.Stats = NewStats(inst.workerUpMetric)
	return inst
}

func (i *Instance) workerUpMetric() float64 {
	state, _ := i.WorkerStatus()
	if state == WorkerRunning {
		return 1
	}
	return 0
}

// Logger returns the instance's pre-scoped logger entry.
func (i *Instance) Logger() *log.Entry {
	if i == nil || i.logger == nil {
		return log.NewEntry(log.StandardLogger())
	}
	return i.logger
}

// Capabilities returns the sorted canonical capability names declared by i.Plugin.
func (i *Instance) Capabilities() []string {
	if i == nil || i.Plugin == nil {
		return nil
	}
	return i.Plugin.Capabilities()
}

// WorkerStatus returns the current worker lifecycle state and any terminal error.
func (i *Instance) WorkerStatus() (state string, errText string) {
	if i == nil {
		return WorkerNone, ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return cmp.Or(i.workerState, WorkerNone), i.workerErr
}

// Health computes the instance's effective operational health, combining host
// worker failure tracking with the plugin's optional Health callback.
func (i *Instance) Health() plugin.HealthStatus {
	if i == nil {
		return plugin.Failed("nil instance")
	}
	if state, errText := i.WorkerStatus(); state == WorkerFailed {
		if errText != "" {
			return plugin.Failed("worker failed: " + errText)
		}
		return plugin.Failed("worker failed")
	}
	if i.Plugin != nil && i.Plugin.Health != nil {
		status := i.Plugin.Health()
		status.State = cmp.Or(status.State, plugin.HealthHealthy)
		return status
	}
	return plugin.Healthy()
}

// StatsSnapshot returns host-owned invocation and latency counters for i.
func (i *Instance) StatsSnapshot() api.PluginInstanceStats {
	if i == nil || i.Stats == nil {
		return api.PluginInstanceStats{}
	}
	return i.Stats.Snapshot()
}

// Operations projects the instance's OutcomeRecorder into API operation counts.
func (i *Instance) Operations() []api.PluginOperationCount {
	if i == nil || i.Outcomes == nil {
		return nil
	}
	snap := i.Outcomes.Snapshot()
	if len(snap) == 0 {
		return nil
	}
	out := make([]api.PluginOperationCount, len(snap))
	for idx, entry := range snap {
		out[idx] = api.PluginOperationCount{
			Operation: entry.Operation,
			Outcome:   entry.Outcome,
			Count:     entry.Count,
		}
	}
	return out
}

// Retain acquires one protocol host reference while the instance is live.
func (i *Instance) Retain() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.refs == 0 {
		return false
	}
	i.refs++
	return true
}

func (i *Instance) setWorkerResult(state, errText string) {
	i.mu.Lock()
	if state != WorkerStopped || i.workerState == WorkerRunning {
		i.workerState = state
		i.workerErr = errText
	}
	i.mu.Unlock()
}

// Activate starts the instance's optional Worker on first activation and binds
// parent's cancellation. It returns the instance's initial start time and an
// idempotent release function that retires this activation's ownership and
// deregisters its parent cancellation hook. When shared across overlapping
// hosts, the worker stays running until the final active owner releases or
// every active parent cancels.
func (i *Instance) Activate(parent context.Context) (time.Time, func(), error) {
	parent = cmp.Or(parent, context.Background())
	if err := parent.Err(); err != nil {
		return time.Time{}, nil, err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.refs == 0 || i.cancel != nil && len(i.parentStops) == 0 {
		return time.Time{}, nil, net.ErrClosed
	}
	if i.started.IsZero() {
		i.started = time.Now()
		if i.Plugin != nil && i.Plugin.Worker != nil {
			worker := i.Plugin.Worker
			ctx, cancel := context.WithCancel(context.Background())
			i.parentStops = make(map[uint64]func() bool)
			i.cancel, i.done = cancel, make(chan struct{})
			i.workerState, i.workerErr = WorkerRunning, ""
			go func() {
				defer close(i.done)
				var runErr error
				var panicked any
				func() {
					defer func() { panicked = recover() }()
					runErr = worker(ctx)
				}()
				switch {
				case panicked != nil:
					msg := resource.RedactText(fmt.Sprintf("panic: %v", panicked))
					i.setWorkerResult(WorkerFailed, msg)
					i.logger.WithField("panic", msg).Error("Plugin worker panicked")
				case runErr != nil && ctx.Err() == nil:
					redacted := resource.RedactError(runErr)
					i.setWorkerResult(WorkerFailed, redacted.Error())
					i.logger.WithError(redacted).Error("Plugin worker stopped")
				default:
					i.setWorkerResult(WorkerStopped, "")
				}
			}()
		}
	}
	if i.cancel == nil {
		return i.started, func() {}, nil
	}

	// An activation owns the worker until its parent cancels or the host releases it.
	id := i.nextStopID
	i.nextStopID++
	release := func() {
		i.mu.Lock()
		stop := i.parentStops[id]
		if stop == nil {
			i.mu.Unlock()
			return
		}
		delete(i.parentStops, id)
		if len(i.parentStops) == 0 {
			i.cancel()
		}
		i.mu.Unlock()
		stop()
	}
	i.parentStops[id] = context.AfterFunc(parent, release)
	return i.started, release, nil
}

func (i *Instance) Release() error {
	i.mu.Lock()
	i.refs--
	if i.refs != 0 {
		i.mu.Unlock()
		return nil
	}
	stops := i.parentStops
	i.parentStops = nil
	if i.cancel != nil {
		i.cancel()
	}
	done := i.done
	i.mu.Unlock()
	for _, stop := range stops {
		stop()
	}
	if done != nil {
		<-done
	}
	if i.Plugin != nil && i.Plugin.Close != nil {
		return i.Plugin.Close()
	}
	return nil
}
