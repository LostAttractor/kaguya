// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package pluginhost

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

type stubStorage struct{ id int }

func (*stubStorage) Get(context.Context, string) ([]byte, error) { return nil, fs.ErrNotExist }
func (*stubStorage) Put(context.Context, string, []byte) error   { return nil }
func (*stubStorage) Delete(context.Context, string) error        { return nil }

func staticTestConfig(t *testing.T, typ, id string, opts plugin.StaticOptions) *Configuration {
	t.Helper()
	def := plugin.Definition{Configure: func(plugin.Spec) (plugin.Configured, error) { return plugin.Static(opts), nil }}
	cfg, err := Configure(map[string]plugin.Definition{typ: def}, []plugin.Spec{{ID: id, Type: typ}})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestBuildInstancesPreservesInjectedStorageAndChecksTLSKeyLogReuse(t *testing.T) {
	var seenStorage []plugin.Storage
	var seenKeyLog []plugin.TLSKeyLogService
	cfg := staticTestConfig(t, "fixture", "a", plugin.StaticOptions{
		Build: func(_ context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
			seenStorage = append(seenStorage, services.Storage)
			seenKeyLog = append(seenKeyLog, services.TLSKeyLog)
			return &plugin.Instance{}, nil
		},
	})
	store1, store2 := &stubStorage{id: 1}, &stubStorage{id: 2}
	kl1 := plugin.NewTLSKeyLogFunc(func(string) io.Writer { return nil })
	kl2 := plugin.NewTLSKeyLogFunc(func(string) io.Writer { return nil })
	baseDir := t.TempDir()

	prepare := func(store plugin.Storage, kl plugin.TLSKeyLogService, prev *Instance) *Instance {
		t.Helper()
		var prevSlice []*Instance
		if prev != nil {
			prevSlice = []*Instance{prev}
		}
		built, err := cfg.Prepare(t.Context(), plugin.ResourceServices{}, plugin.RuntimeServices{
			BaseDir: baseDir, Storage: store, TLSKeyLog: kl,
		}, prevSlice)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = built[0].Release() })
		return built[0].Instance
	}

	first := prepare(store1, kl1, nil)
	if seenStorage[0] != store1 || seenKeyLog[0] != kl1 {
		t.Fatalf("injected services overwritten: storage=%v keylog=%v", seenStorage[0], seenKeyLog[0])
	}
	if reused := prepare(store1, kl1, first); reused != first {
		t.Fatal("identical Storage + TLSKeyLog rebuilt instance")
	}
	changedKL := prepare(store1, kl2, first)
	if changedKL == first {
		t.Fatal("changed TLSKeyLog reused old instance")
	}
	if changedStore := prepare(store2, kl2, changedKL); changedStore == changedKL {
		t.Fatal("changed Storage reused old instance")
	}
}

func TestBuildInstancesValidatesCapabilitiesAgainstPlan(t *testing.T) {
	closed := false
	cfg := staticTestConfig(t, "fixture", "a", plugin.StaticOptions{
		Plan: plugin.Plan{HTTP: []plugin.HTTPScope{{Scope: plugin.Scope{{Host: "example.com"}}}}},
		Build: func(context.Context, plugin.RuntimeServices) (*plugin.Instance, error) {
			return &plugin.Instance{Close: func() error { closed = true; return nil }}, nil
		},
	})
	if _, err := cfg.Prepare(t.Context(), plugin.ResourceServices{}, plugin.RuntimeServices{}, nil); err == nil {
		t.Fatal("BuildInstances accepted Plan.HTTP without HTTP handler")
	}
	if !closed {
		t.Fatal("BuildInstances did not close invalid instance")
	}
}

func TestWorkerFailureAndPanicHealthAndMetrics(t *testing.T) {
	for _, tc := range []struct {
		name      string
		worker    func(context.Context) error
		wantInErr string
	}{
		{"error", func(context.Context) error { return errors.New("db down") }, "db down"},
		{"panic", func(context.Context) error { panic("kaboom") }, "panic: kaboom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst := Adopt("w", "fixture", &plugin.Instance{
				Worker: tc.worker,
				Health: func() plugin.HealthStatus { return plugin.Healthy() },
			}, plugin.Plan{})
			defer inst.Release()

			if st, _ := inst.WorkerStatus(); st != WorkerPending {
				t.Fatalf("initial worker state = %q, want pending", st)
			}
			_, release, err := inst.Activate(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			<-inst.done

			st, errText := inst.WorkerStatus()
			if st != WorkerFailed || !strings.Contains(errText, tc.wantInErr) {
				t.Fatalf("worker status = (%q, %q), want failed containing %q", st, errText, tc.wantInErr)
			}
			if h := inst.Health(); h.State != plugin.HealthFailed || !strings.Contains(h.Reason, tc.wantInErr) {
				t.Fatalf("Health = %+v", h)
			}
		})
	}
}

func TestStatsAndOutcomesSingleSourceOfTruthMetrics(t *testing.T) {
	customCounter := prometheus.NewCounter(prometheus.CounterOpts{Name: "custom_events_total", Help: "Custom domain events."})
	var outcomes *plugin.OutcomeRecorder
	cfg := staticTestConfig(t, "demo", "main", plugin.StaticOptions{
		Build: func(_ context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
			outcomes = services.Outcomes
			return &plugin.Instance{
				Metrics: customCounter,
				Health:  func() plugin.HealthStatus { return plugin.Degraded("warming up") },
			}, nil
		},
	})
	built, err := cfg.Prepare(t.Context(), plugin.ResourceServices{}, plugin.RuntimeServices{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	inst := built[0].Instance
	defer inst.Release()

	inst.Stats.Begin()
	inst.Stats.Record(StageHTTP, OutcomeRewrite, 10*time.Millisecond)
	inst.Stats.Record(StageHTTP, OutcomePass, 2*time.Millisecond)
	inst.Stats.Record(StageHTTP, OutcomeError, 3*time.Millisecond)
	inst.Stats.Record(StageDNSCache, OutcomeHit, 1*time.Millisecond)
	inst.Stats.Record(StageDNSObserver, OutcomeOK, 3*time.Millisecond)
	inst.Stats.Record(StageDNSObserver, OutcomeError, 5*time.Millisecond)
	inst.Stats.Record(StageAction, OutcomeOK, 5*time.Millisecond)
	outcomes.Record("ad_filter", "blocked")
	outcomes.Record("ad_filter", "blocked")
	customCounter.Inc()

	snap := inst.StatsSnapshot()
	if snap.HTTPInvocations != 3 || snap.HTTPMutations != 1 || snap.HTTPErrors != 1 || snap.Active != 1 ||
		snap.HTTPAvgMS < 4.9 || snap.HTTPAvgMS > 5.1 || snap.DNSInvocations != 3 || snap.DNSMutations != 1 ||
		snap.DNSErrors != 1 || snap.DNSAvgMS < 2.9 || snap.DNSAvgMS > 3.1 || snap.ActionCalls != 1 {
		t.Fatalf("stats mismatch: %+v", snap)
	}
	inst.Stats.End()
	if inst.StatsSnapshot().Active != 0 {
		t.Fatal("Active count did not decrement")
	}
	if ops := inst.Operations(); len(ops) != 1 || ops[0].Operation != "ad_filter" || ops[0].Outcome != "blocked" || ops[0].Count != 2 {
		t.Fatalf("Operations = %+v", ops)
	}
	if h := inst.Health(); h.State != plugin.HealthDegraded || h.Reason != "warming up" {
		t.Fatalf("Health = %+v", h)
	}

	fams, err := inst.Metrics.Gather()
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]*dto.MetricFamily, len(fams))
	for _, fam := range fams {
		byName[fam.GetName()] = fam
	}
	for _, expected := range []string{
		"kaguya_plugin_invocations_total",
		"kaguya_plugin_duration_seconds",
		"kaguya_plugin_worker_up",
		"kaguya_plugin_operations_total",
		"kaguya_plugin_custom_events_total",
	} {
		if byName[expected] == nil {
			t.Fatalf("missing Prometheus family %q", expected)
		}
	}
}
