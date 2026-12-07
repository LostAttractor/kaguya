// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadCgroupMemoryLimitWalksHierarchy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	procCgroup := filepath.Join(root, "cgroup")
	cgRoot := filepath.Join(root, "sys-cgroup")
	leaf := filepath.Join(cgRoot, "system.slice", "kaguya.service")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(procCgroup, []byte("0::/system.slice/kaguya.service\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgRoot, "system.slice", "memory.max"), []byte("268435456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leaf, "memory.max"), []byte("max\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leaf, "memory.high"), []byte("134217728\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := readCgroupMemoryLimit(procCgroup, cgRoot)
	want := int64(134217728)
	if got != want {
		t.Fatalf("readCgroupMemoryLimit() = %d, want %d", got, want)
	}
}

func TestReadCgroupMemoryLimitV1Hierarchy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	procCgroup := filepath.Join(root, "cgroup")
	cgRoot := filepath.Join(root, "sys-cgroup")
	leaf := filepath.Join(cgRoot, "memory", "docker", "abc123")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(procCgroup, []byte("4:memory:/docker/abc123\n2:cpu,cpuacct:/docker/abc123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Root memory limit is effectively unlimited; child cgroup enforces 128 MiB.
	if err := os.WriteFile(filepath.Join(cgRoot, "memory", "memory.limit_in_bytes"), []byte("9223372036854771712\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leaf, "memory.limit_in_bytes"), []byte("134217728\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := readCgroupMemoryLimit(procCgroup, cgRoot)
	want := int64(134217728)
	if got != want {
		t.Fatalf("readCgroupMemoryLimit(v1) = %d, want %d", got, want)
	}
}

func TestReadMemTotalBytes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "meminfo")
	content := "MemTotal:         262144 kB\nMemFree:           65536 kB\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readMemTotalBytes(path)
	want := int64(256 << 20)
	if got != want {
		t.Fatalf("readMemTotalBytes() = %d, want %d", got, want)
	}
}

func TestComputeSoftMemoryLimit(t *testing.T) {
	t.Parallel()
	if got := computeSoftMemoryLimit(256<<20, 80, 16<<20); got != (256<<20)*80/100 {
		t.Fatalf("256MiB @80%% = %d", got)
	}
	if got := computeSoftMemoryLimit(64<<20, 80, 16<<20); got != 48<<20 {
		t.Fatalf("64MiB headroom bound = %d, want 48MiB", got)
	}
	if got := computeSoftMemoryLimit(32<<20, 50, 16<<20); got != 16<<20 {
		t.Fatalf("32MiB @50%% = %d, want 16MiB (must leave headroom)", got)
	}
	if got := computeSoftMemoryLimit(12<<20, 80, 16<<20); got <= 0 || got >= 12<<20 {
		t.Fatalf("12MiB soft limit = %d, must be strictly between 0 and 12MiB", got)
	}
}
