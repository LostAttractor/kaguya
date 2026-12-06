// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	maxOutcomeEntries   = 256
	outcomeOverflowName = "_overflow"
)

var operationsDesc = prometheus.NewDesc(
	"operations_total",
	"Plugin-recorded domain operation counts by operation and outcome.",
	[]string{"operation", "outcome"},
	nil,
)

// OperationCount represents one recorded (operation, outcome) counter value.
type OperationCount struct {
	Operation string
	Outcome   string
	Count     uint64
}

type outcomeKey struct {
	operation string
	outcome   string
}

// OutcomeRecorder is a concurrency-safe, single-source-of-truth counter table
// for plugin domain outcomes. It implements prometheus.Collector
// (operations_total{operation,outcome}, auto-prefixed by the host registry to
// kaguya_plugin_operations_total) and projects the exact same atomic counters
// via Snapshot for PluginInstanceStatus.
type OutcomeRecorder struct {
	mu       sync.RWMutex
	counts   map[outcomeKey]*atomic.Uint64
	overflow atomic.Uint64
	limit    int
}

// NewOutcomeRecorder creates a bounded OutcomeRecorder.
func NewOutcomeRecorder() *OutcomeRecorder {
	return &OutcomeRecorder{
		counts: make(map[outcomeKey]*atomic.Uint64, 16),
		limit:  maxOutcomeEntries,
	}
}

// Record increments the counter for (operation, outcome). It is safe on a nil
// receiver and avoids write locks on already-seen pairs.
func (r *OutcomeRecorder) Record(operation, outcome string) {
	if r == nil {
		return
	}
	op := boundTraceString(strings.TrimSpace(operation), maxTraceKeyLen)
	out := boundTraceString(strings.TrimSpace(outcome), maxTraceKeyLen)
	if op == "" || out == "" {
		return
	}
	if op == outcomeOverflowName && out == outcomeOverflowName {
		r.overflow.Add(1)
		return
	}
	key := outcomeKey{operation: op, outcome: out}

	r.mu.RLock()
	counter := r.counts[key]
	r.mu.RUnlock()
	if counter != nil {
		counter.Add(1)
		return
	}

	r.mu.Lock()
	if r.counts == nil {
		r.counts = make(map[outcomeKey]*atomic.Uint64, 16)
	}
	r.limit = cmp.Or(r.limit, maxOutcomeEntries)
	if existing := r.counts[key]; existing != nil {
		r.mu.Unlock()
		existing.Add(1)
		return
	}
	if len(r.counts) >= r.limit {
		r.mu.Unlock()
		r.overflow.Add(1)
		return
	}
	counter = new(atomic.Uint64)
	counter.Store(1)
	r.counts[key] = counter
	r.mu.Unlock()
}

// Snapshot returns all recorded operation counts sorted by (Operation, Outcome).
func (r *OutcomeRecorder) Snapshot() []OperationCount {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	out := make([]OperationCount, 0, len(r.counts)+1)
	for key, counter := range r.counts {
		if count := counter.Load(); count > 0 {
			out = append(out, OperationCount{Operation: key.operation, Outcome: key.outcome, Count: count})
		}
	}
	r.mu.RUnlock()
	if overflow := r.overflow.Load(); overflow > 0 {
		out = append(out, OperationCount{Operation: outcomeOverflowName, Outcome: outcomeOverflowName, Count: overflow})
	}
	slices.SortFunc(out, func(a, b OperationCount) int {
		return cmp.Or(cmp.Compare(a.Operation, b.Operation), cmp.Compare(a.Outcome, b.Outcome))
	})
	return out
}

// Describe implements prometheus.Collector.
func (*OutcomeRecorder) Describe(ch chan<- *prometheus.Desc) {
	ch <- operationsDesc
}

// Collect implements prometheus.Collector from the same atomic counters read by Snapshot.
func (r *OutcomeRecorder) Collect(ch chan<- prometheus.Metric) {
	for _, entry := range r.Snapshot() {
		metric, err := prometheus.NewConstMetric(operationsDesc, prometheus.CounterValue, float64(entry.Count), entry.Operation, entry.Outcome)
		if err != nil {
			continue
		}
		ch <- metric
	}
}
