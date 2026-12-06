// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package pluginhost

import (
	"cmp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	StageHTTP        = "http"
	StageDNS         = "dns"
	StageDNSCache    = "dns_cache"
	StageDNSObserver = "dns_observer"
	StageDNSResolver = "dns_resolver"
	StageAction      = "action"
)

const (
	OutcomePass          = "pass"
	OutcomeRewrite       = "rewrite"
	OutcomeLocalResponse = "local_response"
	OutcomeAbort         = "abort"
	OutcomeError         = "error"
	OutcomeHit           = "hit"
	OutcomeMiss          = "miss"
	OutcomeOK            = "ok"
)

var (
	invocationsDesc = prometheus.NewDesc(
		"invocations_total",
		"Total plugin invocations by stage and outcome.",
		[]string{"stage", "outcome"},
		nil,
	)
	workerUpDesc = prometheus.NewDesc(
		"worker_up",
		"Whether the plugin instance background worker is currently running (1 = running, 0 = otherwise).",
		nil,
		nil,
	)
)

type statKey struct {
	stage   string
	outcome string
}

// Stats holds host-owned atomic invocation counters, active concurrency, and
// duration observations for a single plugin instance. Both Prometheus metrics
// and api.PluginInstanceStats project from the same underlying atomics.
type Stats struct {
	mu          sync.RWMutex
	invocations map[statKey]*atomic.Uint64
	duration    *prometheus.HistogramVec
	workerUp    func() float64

	active       atomic.Int64
	httpDurNanos atomic.Int64
	httpDurCount atomic.Uint64
	dnsDurNanos  atomic.Int64
	dnsDurCount  atomic.Uint64
}

// NewStats creates a host-owned Stats collector bound to workerUp.
func NewStats(workerUp func() float64) *Stats {
	return &Stats{
		invocations: make(map[statKey]*atomic.Uint64, 8),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "duration_seconds",
			Help:    "Wall-clock duration of plugin invocations by stage.",
			Buckets: prometheus.DefBuckets,
		}, []string{"stage"}),
		workerUp: workerUp,
	}
}

// Begin increments the in-flight invocation count for this instance.
func (s *Stats) Begin() {
	if s != nil {
		s.active.Add(1)
	}
}

// End decrements the in-flight invocation count for this instance.
func (s *Stats) End() {
	if s != nil {
		s.active.Add(-1)
	}
}

// Record adds one completed invocation for (stage, outcome) and observes its duration.
func (s *Stats) Record(stage, outcome string, d time.Duration) {
	if s == nil || stage == "" || outcome == "" {
		return
	}
	d = max(0, d)
	s.counter(stage, outcome).Add(1)
	s.duration.WithLabelValues(stage).Observe(d.Seconds())
	switch stage {
	case StageHTTP:
		s.httpDurNanos.Add(d.Nanoseconds())
		s.httpDurCount.Add(1)
	case StageDNS, StageDNSCache, StageDNSObserver, StageDNSResolver:
		s.dnsDurNanos.Add(d.Nanoseconds())
		s.dnsDurCount.Add(1)
	}
}

func (s *Stats) counter(stage, outcome string) *atomic.Uint64 {
	key := statKey{stage: stage, outcome: outcome}
	s.mu.RLock()
	c := s.invocations[key]
	s.mu.RUnlock()
	if c != nil {
		return c
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.invocations == nil {
		s.invocations = make(map[statKey]*atomic.Uint64, 8)
	}
	if existing := s.invocations[key]; existing != nil {
		return existing
	}
	c = new(atomic.Uint64)
	s.invocations[key] = c
	return c
}

// Snapshot projects an api.PluginInstanceStats directly from s's atomic counters.
func (s *Stats) Snapshot() api.PluginInstanceStats {
	if s == nil {
		return api.PluginInstanceStats{}
	}
	var out api.PluginInstanceStats
	s.mu.RLock()
	for key, counter := range s.invocations {
		n := counter.Load()
		if n == 0 {
			continue
		}
		switch key.stage {
		case StageHTTP:
			out.HTTPInvocations += n
			switch key.outcome {
			case OutcomeRewrite, OutcomeLocalResponse, OutcomeAbort:
				out.HTTPMutations += n
			case OutcomeError:
				out.HTTPErrors += n
			}
		case StageDNS, StageDNSCache, StageDNSObserver, StageDNSResolver:
			out.DNSInvocations += n
			switch key.outcome {
			case OutcomeRewrite, OutcomeLocalResponse, OutcomeHit:
				out.DNSMutations += n
			case OutcomeError:
				out.DNSErrors += n
			}
		case StageAction:
			out.ActionCalls += n
			if key.outcome == OutcomeError {
				out.ActionErrors += n
			}
		}
	}
	s.mu.RUnlock()

	if count := s.httpDurCount.Load(); count > 0 {
		out.HTTPAvgMS = float64(s.httpDurNanos.Load()) / float64(count) / float64(time.Millisecond)
	}
	if count := s.dnsDurCount.Load(); count > 0 {
		out.DNSAvgMS = float64(s.dnsDurNanos.Load()) / float64(count) / float64(time.Millisecond)
	}
	out.Active = s.active.Load()
	return out
}

// Describe implements prometheus.Collector.
func (s *Stats) Describe(ch chan<- *prometheus.Desc) {
	ch <- invocationsDesc
	ch <- workerUpDesc
	s.duration.Describe(ch)
}

// Collect implements prometheus.Collector from the same atomic counters read by Snapshot.
func (s *Stats) Collect(ch chan<- prometheus.Metric) {
	type item struct {
		key   statKey
		value uint64
	}
	s.mu.RLock()
	items := make([]item, 0, len(s.invocations))
	for key, counter := range s.invocations {
		if val := counter.Load(); val > 0 {
			items = append(items, item{key: key, value: val})
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(items, func(a, b item) int {
		return cmp.Or(cmp.Compare(a.key.stage, b.key.stage), cmp.Compare(a.key.outcome, b.key.outcome))
	})
	for _, entry := range items {
		ch <- prometheus.MustNewConstMetric(invocationsDesc, prometheus.CounterValue, float64(entry.value), entry.key.stage, entry.key.outcome)
	}
	up := 0.0
	if s.workerUp != nil {
		up = s.workerUp()
	}
	ch <- prometheus.MustNewConstMetric(workerUpDesc, prometheus.GaugeValue, up)
	s.duration.Collect(ch)
}
