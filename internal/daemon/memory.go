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

	"github.com/LostAttractor/kaguya/component/mitm"
	"github.com/LostAttractor/kaguya/control"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
	"github.com/LostAttractor/kaguya/pkg/outbound/netproxy"
	log "github.com/sirupsen/logrus"
)

const (
	minAutoGoMemoryLimit    int64 = 32 << 20
	lowMemoryHostThreshold  int64 = 1 << 30 // 1 GiB host RAM threshold for automatic limiting
	cgroupMemoryMaxSentinel int64 = 1 << 50

	cgroupNonGoReserveBytes  int64 = 24 << 20 // binary text, shared libs, page cache, BPF overhead
	meminfoNonGoReserveBytes int64 = 32 << 20 // OS/kernel + sibling router services
	quickJSCGOReserveBytes   int64 = 16 << 20 // QuickJS native C heap reserve

	minScaledMITMBufferBytes     int64 = 4 << 20
	defaultDatagramBudgetBytes   int64 = 8 << 20
	minScaledDatagramBudgetBytes int64 = 1 << 20
	defaultObserveL7BodyBytes    int64 = 16 << 20
	minScaledObserveL7BodyBytes  int64 = 1 << 20
	defaultObserveL7Exchanges    int   = 2048
	minScaledObserveL7Exchanges  int   = 128
	defaultObserveDNSRecords     int   = 4096
	minScaledObserveDNSRecords   int   = 512
)

// memoryBudgets holds coordinated runtime memory ceilings derived from the
// active Go memory limit (whether auto-detected or operator-supplied via
// GOMEMLIMIT). Zero fields mean "use subsystem defaults".
type memoryBudgets struct {
	GoLimit         int64
	MITMBufferLimit int64
	DatagramLimit   int64
	Observe         control.ObserveMemoryBudgets
}

var (
	memoryProfileMu          sync.Mutex
	autoMemoryLimitApplied   int64 // 0 when no automatic debug.SetMemoryLimit is active
	activeMemoryBudgets      memoryBudgets
	datagramMemoryLimitToken *membuffer.Limit
	datagramMemoryLimitBytes int64
)

// configureMemoryProfile refreshes the Go soft memory limit and coordinated
// subsystem budgets on startup and reload. Explicit GOMEMLIMIT or external
// debug.SetMemoryLimit overrides are never clobbered, while their effective
// ceiling is still used to size default subsystem budgets safely.
func configureMemoryProfile() memoryBudgets {
	memoryProfileMu.Lock()
	defer memoryProfileMu.Unlock()

	totalBytes, source := detectMemoryConstraint("/proc/self/cgroup", "/sys/fs/cgroup", "/proc/meminfo")
	autoLimit := computeSoftMemoryLimit(totalBytes, source, hasCGOQuickJSRuntime)

	envSet := strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != ""
	current := debug.SetMemoryLimit(-1)
	externallyManaged := envSet || (current != math.MaxInt64 && current != autoMemoryLimitApplied)

	var effectiveGoLimit int64
	if externallyManaged {
		if current > 0 && current < math.MaxInt64 {
			effectiveGoLimit = current
		}
		autoMemoryLimitApplied = 0
	} else {
		if autoLimit > 0 {
			if autoMemoryLimitApplied != autoLimit {
				debug.SetMemoryLimit(autoLimit)
				autoMemoryLimitApplied = autoLimit
				log.WithFields(log.Fields{
					"limit_bytes": autoLimit,
					"total_bytes": totalBytes,
					"source":      source,
					"quickjs_cgo": hasCGOQuickJSRuntime,
				}).Info("Configured automatic Go memory limit")
			}
			effectiveGoLimit = autoLimit
		} else if autoMemoryLimitApplied != 0 {
			debug.SetMemoryLimit(math.MaxInt64)
			autoMemoryLimitApplied = 0
			log.Info("Cleared automatic Go memory limit after constraint removal")
		}
	}

	budgets := deriveSubsystemBudgets(effectiveGoLimit)
	activeMemoryBudgets = budgets
	applyDatagramBudgetLocked(budgets.DatagramLimit)
	return budgets
}

func currentMemoryBudgets() memoryBudgets {
	memoryProfileMu.Lock()
	defer memoryProfileMu.Unlock()
	return activeMemoryBudgets
}

func effectiveMITMBufferMemoryLimit(configured int64, budgets memoryBudgets) int64 {
	if configured > 0 {
		return configured
	}
	return budgets.MITMBufferLimit
}

func applyDatagramBudgetLocked(limit int64) {
	if limit == datagramMemoryLimitBytes {
		return
	}
	prev := datagramMemoryLimitToken
	if limit > 0 {
		datagramMemoryLimitToken = netproxy.DatagramMemory.UseLimit(limit)
		datagramMemoryLimitBytes = limit
	} else {
		datagramMemoryLimitToken = nil
		datagramMemoryLimitBytes = 0
	}
	if prev != nil {
		prev.Close()
	}
}

func releaseMemoryProfileHandles() {
	memoryProfileMu.Lock()
	defer memoryProfileMu.Unlock()
	applyDatagramBudgetLocked(0)
}

func detectMemoryConstraint(procCgroupPath, cgroupRoot, meminfoPath string) (int64, string) {
	cgroupLimit := readCgroupMemoryLimit(procCgroupPath, cgroupRoot)
	hostRAM := readMemTotalBytes(meminfoPath)

	switch {
	case cgroupLimit > 0 && hostRAM > 0:
		if cgroupLimit < hostRAM {
			return cgroupLimit, "cgroup"
		}
		if hostRAM <= lowMemoryHostThreshold {
			return hostRAM, "meminfo"
		}
		if cgroupLimit == hostRAM {
			return cgroupLimit, "cgroup"
		}
		// Nominal cgroup quota exceeds physical RAM on a large host: leave unconstrained.
		return 0, ""
	case cgroupLimit > 0:
		return cgroupLimit, "cgroup"
	case hostRAM > 0 && hostRAM <= lowMemoryHostThreshold:
		return hostRAM, "meminfo"
	default:
		return 0, ""
	}
}

func computeSoftMemoryLimit(totalBytes int64, source string, hasQuickJSCGO bool) int64 {
	if totalBytes <= 0 || source == "" {
		return 0
	}
	var ratioPct, nonGoReserve, tinyPct int64
	if source == "cgroup" {
		ratioPct = 80
		nonGoReserve = cgroupNonGoReserveBytes
		tinyPct = 65
	} else {
		ratioPct = 55
		nonGoReserve = meminfoNonGoReserveBytes
		tinyPct = 50
	}
	if hasQuickJSCGO {
		nonGoReserve += quickJSCGOReserveBytes
	}

	target := totalBytes * ratioPct / 100
	if totalBytes > nonGoReserve {
		target = min(target, totalBytes-nonGoReserve)
	} else {
		target = min(target, totalBytes*tinyPct/100)
	}
	// Keep a sensible floor only when totalBytes has enough headroom for non-Go overhead + floor.
	floor := min(minAutoGoMemoryLimit, totalBytes*75/100)
	if target < floor && totalBytes > nonGoReserve+floor {
		target = floor
	}
	return max(target, 1)
}

func deriveSubsystemBudgets(effectiveGoLimit int64) memoryBudgets {
	if effectiveGoLimit <= 0 {
		return memoryBudgets{}
	}
	b := memoryBudgets{GoLimit: effectiveGoLimit}

	mitmCap := min(mitm.DefaultBufferMemoryLimit, max(minScaledMITMBufferBytes, effectiveGoLimit/4))
	if mitmCap < mitm.DefaultBufferMemoryLimit {
		b.MITMBufferLimit = mitmCap
	}

	if effectiveGoLimit < 128<<20 {
		dgCap := min(defaultDatagramBudgetBytes, max(minScaledDatagramBudgetBytes, effectiveGoLimit/16))
		if dgCap < defaultDatagramBudgetBytes {
			b.DatagramLimit = dgCap
		}
	}

	if effectiveGoLimit < 256<<20 {
		l7Body := min(defaultObserveL7BodyBytes, max(minScaledObserveL7BodyBytes, effectiveGoLimit/16))
		l7Exchanges := min(defaultObserveL7Exchanges, max(minScaledObserveL7Exchanges, int(effectiveGoLimit/(128<<10))))
		dnsRecords := min(defaultObserveDNSRecords, max(minScaledObserveDNSRecords, int(effectiveGoLimit/(64<<10))))
		b.Observe = control.ObserveMemoryBudgets{
			L7MaxExchanges:  l7Exchanges,
			L7MaxBodyBudget: l7Body,
			DNSMaxRecords:   dnsRecords,
		}
	}

	return b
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
		line := strings.TrimSpace(scanner.Text())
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
