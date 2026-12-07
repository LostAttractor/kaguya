// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package daemon

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"github.com/LostAttractor/kaguya/control"
	log "github.com/sirupsen/logrus"
)

const (
	minAutoGoMemoryLimit    int64 = 32 << 20
	lowMemoryHostThreshold  int64 = 512 << 20
	cgroupMemoryMaxSentinel int64 = 1 << 50
)

var configureMemoryLimitOnce sync.Once

// configureMemoryLimit applies a deterministic Go soft memory limit on cgroup-
// or RAM-constrained hosts when the operator has not explicitly set GOMEMLIMIT.
func configureMemoryLimit() {
	configureMemoryLimitOnce.Do(func() {
		if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
			return
		}
		if debug.SetMemoryLimit(-1) != math.MaxInt64 {
			return
		}
		if limit, source := detectAutoMemoryLimit(); limit > 0 {
			debug.SetMemoryLimit(limit)
			log.WithFields(log.Fields{"limit_bytes": limit, "source": source}).Info("Configured automatic Go memory limit")
		}
	})
}

func detectAutoMemoryLimit() (int64, string) {
	if cgroupLimit := readCgroupMemoryLimit("/proc/self/cgroup", "/sys/fs/cgroup"); cgroupLimit > 0 {
		return computeSoftMemoryLimit(cgroupLimit, 80, 16<<20), "cgroup"
	}
	if totalRAM := readMemTotalBytes("/proc/meminfo"); totalRAM > 0 && totalRAM <= lowMemoryHostThreshold {
		return computeSoftMemoryLimit(totalRAM, 50, 16<<20), "meminfo"
	}
	return 0, ""
}

func computeSoftMemoryLimit(totalBytes int64, ratioPct int64, minHeadroom int64) int64 {
	if totalBytes <= 0 {
		return 0
	}
	byRatio := totalBytes * ratioPct / 100
	target := byRatio
	if totalBytes > minHeadroom {
		target = min(target, totalBytes-minHeadroom)
	} else {
		target = min(target, totalBytes*70/100)
	}
	// Keep a sensible floor only when totalBytes has enough headroom for it.
	floor := min(minAutoGoMemoryLimit, totalBytes*75/100)
	if target < floor && totalBytes > minHeadroom+floor {
		target = floor
	}
	return max(target, 1)
}

func readCgroupMemoryLimit(procCgroupPath, cgroupRoot string) int64 {
	var best int64
	updateBest := func(v int64) {
		if v <= 0 || v >= cgroupMemoryMaxSentinel {
			return
		}
		if best == 0 || v < best {
			best = v
		}
	}
	walkHierarchy := func(root, rel string, files ...string) {
		rel = strings.TrimPrefix(filepath.Clean(rel), "/")
		for {
			dir := root
			if rel != "" && rel != "." {
				dir = filepath.Join(root, rel)
			}
			for _, file := range files {
				updateBest(readPositiveIntFile(filepath.Join(dir, file)))
			}
			if rel == "" || rel == "." {
				break
			}
			parent := filepath.Dir(rel)
			if parent == rel {
				break
			}
			rel = parent
		}
	}

	var v1MemRel string
	f, err := os.Open(procCgroupPath)
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			// cgroup v2 unified hierarchy entry: 0::/some/slice
			if rest, ok := strings.CutPrefix(line, "0::"); ok {
				walkHierarchy(cgroupRoot, rest, "memory.max", "memory.high")
				continue
			}
			// cgroup v1 hierarchy entry: id:controllers:/some/path
			parts := strings.SplitN(line, ":", 3)
			if len(parts) == 3 && v1MemRel == "" {
				for _, ctrl := range strings.Split(parts[1], ",") {
					if ctrl == "memory" {
						v1MemRel = parts[2]
						break
					}
				}
			}
		}
	}

	if best == 0 {
		// Fallback to cgroup v1 memory hierarchy when unified v2 is unavailable.
		walkHierarchy(filepath.Join(cgroupRoot, "memory"), v1MemRel, "memory.limit_in_bytes")
	}
	return best
}

func readPositiveIntFile(path string) int64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "max" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

func readMemTotalBytes(meminfoPath string) int64 {
	f, err := os.Open(meminfoPath)
	if err != nil {
		return 0
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		rest, ok := strings.CutPrefix(line, "MemTotal:")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return 0
		}
		kb, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || kb <= 0 {
			return 0
		}
		return kb << 10
	}
	return 0
}

// releaseTransientRuntimeMemory drops startup/reload BPF ELF & BTF caches and
// returns idle heap pages to the OS promptly.
func releaseTransientRuntimeMemory() {
	control.ReleaseBPFCaches()
	debug.FreeOSMemory()
}
