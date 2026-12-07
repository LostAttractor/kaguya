// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LostAttractor/kaguya/component/mitm"
)

func TestComputeSoftMemoryLimit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		total     int64
		source    string
		quickjs   bool
		wantMin   int64
		wantMax   int64
		wantExact int64
	}{
		{name: "cgroup 256MiB nodejs", total: 256 << 20, source: "cgroup", quickjs: false, wantExact: (256 << 20) * 80 / 100},
		{name: "cgroup 128MiB nodejs", total: 128 << 20, source: "cgroup", quickjs: false, wantExact: (128 << 20) * 80 / 100},
		{name: "cgroup 128MiB quickjs reserves extra CGO headroom", total: 128 << 20, source: "cgroup", quickjs: true, wantExact: (128 << 20) - (40 << 20)},
		{name: "cgroup 64MiB nodejs keeps 24MiB reserve", total: 64 << 20, source: "cgroup", quickjs: false, wantExact: 40 << 20},
		{name: "cgroup 64MiB quickjs keeps 40MiB reserve", total: 64 << 20, source: "cgroup", quickjs: true, wantExact: 24 << 20},
		{name: "host 256MiB nodejs", total: 256 << 20, source: "meminfo", quickjs: false, wantExact: (256 << 20) * 55 / 100},
		{name: "host 1GiB nodejs", total: 1 << 30, source: "meminfo", quickjs: false, wantExact: (1 << 30) * 55 / 100},
		{name: "tiny host 32MiB stays below total", total: 32 << 20, source: "meminfo", quickjs: false, wantMin: 1, wantMax: 20 << 20},
		{name: "tiny cgroup 12MiB stays below total", total: 12 << 20, source: "cgroup", quickjs: false, wantMin: 1, wantMax: (12 << 20) - 1},
		{name: "zero unconstrained", total: 0, source: "", quickjs: false, wantExact: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := computeSoftMemoryLimit(tc.total, tc.source, tc.quickjs)
			if tc.wantExact != 0 || tc.total == 0 {
				if got != tc.wantExact {
					t.Fatalf("computeSoftMemoryLimit(%d, %q, %v) = %d, want %d", tc.total, tc.source, tc.quickjs, got, tc.wantExact)
				}
			} else if got < tc.wantMin || got > tc.wantMax {
				t.Fatalf("computeSoftMemoryLimit(%d, %q, %v) = %d, want in [%d, %d]", tc.total, tc.source, tc.quickjs, got, tc.wantMin, tc.wantMax)
			}
			if tc.total > 0 && got >= tc.total {
				t.Fatalf("soft limit %d must remain strictly below total %d", got, tc.total)
			}
		})
	}
}

func TestDetectMemoryConstraintIntersectsCgroupAndHostRAM(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cgRoot := filepath.Join(dir, "cgroup")
	if err := os.MkdirAll(filepath.Join(cgRoot, "app.slice"), 0o755); err != nil {
		t.Fatal(err)
	}
	procCgroup := filepath.Join(dir, "proc_cgroup")
	if err := os.WriteFile(procCgroup, []byte("0::/app.slice\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	meminfo := filepath.Join(dir, "meminfo")

	// 1. cgroup limit (2 GiB) > constrained host RAM (512 MiB) -> host RAM wins.
	if err := os.WriteFile(filepath.Join(cgRoot, "app.slice", "memory.max"), []byte("2147483648\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meminfo, []byte("MemTotal:         524288 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	total, src := detectMemoryConstraint(procCgroup, cgRoot, meminfo)
	if total != 512<<20 || src != "meminfo" {
		t.Fatalf("cgroup>lowHost = (%d, %q), want (%d, meminfo)", total, src, 512<<20)
	}

	// 2. cgroup limit (256 MiB) < host RAM (2 GiB) -> cgroup limit wins.
	if err := os.WriteFile(filepath.Join(cgRoot, "app.slice", "memory.max"), []byte("268435456\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meminfo, []byte("MemTotal:        2097152 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	total, src = detectMemoryConstraint(procCgroup, cgRoot, meminfo)
	if total != 256<<20 || src != "cgroup" {
		t.Fatalf("cgroup<host = (%d, %q), want (%d, cgroup)", total, src, 256<<20)
	}

	// 3. cgroup limit (4 GiB) > large host RAM (2 GiB) -> unconstrained.
	if err := os.WriteFile(filepath.Join(cgRoot, "app.slice", "memory.max"), []byte("4294967296\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	total, src = detectMemoryConstraint(procCgroup, cgRoot, meminfo)
	if total != 0 || src != "" {
		t.Fatalf("cgroup>largeHost = (%d, %q), want (0, '')", total, src)
	}

	// 4. No cgroup limit + 1 GiB host RAM -> meminfo constrained.
	if err := os.WriteFile(filepath.Join(cgRoot, "app.slice", "memory.max"), []byte("max\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meminfo, []byte("MemTotal:        1048576 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	total, src = detectMemoryConstraint(procCgroup, cgRoot, meminfo)
	if total != 1<<30 || src != "meminfo" {
		t.Fatalf("1GiB host = (%d, %q), want (%d, meminfo)", total, src, 1<<30)
	}
}

func TestDeriveSubsystemBudgetsAndExplicitOverride(t *testing.T) {
	t.Parallel()

	// Unconstrained -> all zero (subsystem defaults untouched).
	if got := deriveSubsystemBudgets(0); got != (memoryBudgets{}) {
		t.Fatalf("unconstrained budgets = %+v, want zero", got)
	}

	// Tight 64 MiB Go limit -> all subsystems scale proportionally below defaults.
	tight := deriveSubsystemBudgets(64 << 20)
	if tight.MITMBufferLimit != 16<<20 {
		t.Fatalf("64MiB MITMBufferLimit = %d, want %d", tight.MITMBufferLimit, 16<<20)
	}
	if tight.DatagramLimit != 4<<20 {
		t.Fatalf("64MiB DatagramLimit = %d, want %d", tight.DatagramLimit, 4<<20)
	}
	if tight.Observe.L7MaxBodyBudget != 4<<20 || tight.Observe.L7MaxExchanges != 512 || tight.Observe.DNSMaxRecords != 1024 {
		t.Fatalf("64MiB Observe budgets = %+v, want (512, 4MiB, 1024)", tight.Observe)
	}

	// Explicit config override always wins over derived MITM budget.
	if got := effectiveMITMBufferMemoryLimit(128<<20, tight); got != 128<<20 {
		t.Fatalf("explicit mitm limit = %d, want %d", got, 128<<20)
	}
	if got := effectiveMITMBufferMemoryLimit(0, tight); got != tight.MITMBufferLimit {
		t.Fatalf("default mitm limit = %d, want %d", got, tight.MITMBufferLimit)
	}

	// Large Go limit (>= 1 GiB) -> MITM stays at DefaultBufferMemoryLimit (zero = default).
	large := deriveSubsystemBudgets(2 << 30)
	if large.MITMBufferLimit != 0 || large.DatagramLimit != 0 || large.Observe.L7MaxBodyBudget != 0 {
		t.Fatalf("2GiB Go limit should leave defaults untouched (MITM default=%d), got %+v", mitm.DefaultBufferMemoryLimit, large)
	}
}

func TestReadCgroupMemoryLimitHierarchy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cgRoot := filepath.Join(dir, "cgroup")
	if err := os.MkdirAll(filepath.Join(cgRoot, "system.slice", "kaguya.service"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "system.slice", "memory.max"), []byte("536870912\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "system.slice", "kaguya.service", "memory.max"), []byte("max\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "system.slice", "kaguya.service", "memory.high"), []byte("268435456\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	procCgroup := filepath.Join(dir, "proc_cgroup")
	if err := os.WriteFile(procCgroup, []byte("0::/system.slice/kaguya.service\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := readCgroupMemoryLimit(procCgroup, cgRoot)
	if got != 256<<20 {
		t.Fatalf("readCgroupMemoryLimit = %d, want %d", got, 256<<20)
	}
}

func TestReadCgroupV1MemoryLimitHierarchy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cgRoot := filepath.Join(dir, "cgroup")
	if err := os.MkdirAll(filepath.Join(cgRoot, "memory", "docker", "abc123"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "memory", "memory.limit_in_bytes"), []byte("9223372036854771712\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "memory", "docker", "abc123", "memory.limit_in_bytes"), []byte("134217728\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	procCgroup := filepath.Join(dir, "proc_cgroup")
	if err := os.WriteFile(procCgroup, []byte("4:memory:/docker/abc123\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := readCgroupMemoryLimit(procCgroup, cgRoot)
	if got != 128<<20 {
		t.Fatalf("readCgroupMemoryLimit(v1) = %d, want %d", got, 128<<20)
	}
}

func TestReadMemTotalBytes(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "meminfo")
	if err := os.WriteFile(p, []byte("MemTotal:         262144 kB\nMemFree:          100000 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readMemTotalBytes(p); got != 256<<20 {
		t.Fatalf("readMemTotalBytes = %d, want %d", got, 256<<20)
	}
}
