// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/LostAttractor/kaguya/api"
)

func appendFilterSlice[T any](inc, exc *[]T, neg bool, v T) {
	dst := inc
	if neg {
		dst = exc
	}
	*dst = append(slices.Clip(*dst), v)
}

// ParseQuickFilter parses a Hubble/mitmproxy-inspired interactive filter bar
// string into an api.FlowFilter (preserving base window/expr/toggles).
//
// Supported tokens (prefix '!' to negate):
//
//	verdict:proxy      v:direct         !verdict:block
//	domain:github.com  d:example.com    !domain:apple.com
//	outbound:proxy     out:direct       !out:direct
//	node:hk-01         n:jp             !node:hk-01
//	proto:tcp          protocol:udp     l7:h2
//	datapath:mitm      path:kernel
//	country:US         cc:CN            asn:13335
//	src:192.168.1.5    dst:1.1.1.1      port:443        dport:443
//	mac:aa:bb:cc:...   proc:curl        pname:firefox
//	active             mitm
//
// Bare terms become search terms (or excluded search terms when prefixed with '!').
func ParseQuickFilter(raw string, base api.FlowFilter) api.FlowFilter {
	f := base
	var ex api.FlowFilterExclude
	if f.Exclude != nil {
		ex = *f.Exclude
	}

	addSearch := func(term string, neg bool) {
		if neg {
			if ex.Search == "" {
				ex.Search = term
			} else {
				ex.SearchTerms = append(slices.Clip(ex.SearchTerms), term)
			}
			return
		}
		if f.Search == "" {
			f.Search = term
		} else {
			f.SearchTerms = append(slices.Clip(f.SearchTerms), term)
		}
	}

	for token := range strings.FieldsSeq(raw) {
		neg := false
		if rest, ok := strings.CutPrefix(token, "!"); ok && rest != "" {
			neg = true
			token = rest
		}
		if key, val, hasColon := strings.Cut(token, ":"); hasColon && val != "" {
			switch strings.ToLower(key) {
			case "dir", "direction":
				appendFilterSlice(&f.Directions, &ex.Directions, neg, strings.ToLower(val))
			case "in", "in-if", "in_if", "ingress", "ingress-interface", "ingress_interface":
				appendFilterSlice(&f.IngressInterfaces, &ex.IngressInterfaces, neg, val)
			case "bport", "port-if", "port_if", "bridge-port", "bridge_port":
				appendFilterSlice(&f.BridgePorts, &ex.BridgePorts, neg, val)
			case "egress", "out-if", "out_if", "outif", "egress-interface", "egress_interface":
				appendFilterSlice(&f.EgressInterfaces, &ex.EgressInterfaces, neg, val)
			case "v", "verdict":
				appendFilterSlice(&f.Verdicts, &ex.Verdicts, neg, val)
			case "path", "datapath":
				appendFilterSlice(&f.Datapaths, &ex.Datapaths, neg, val)
			case "p", "proto", "protocol":
				appendFilterSlice(&f.Protocols, &ex.Protocols, neg, val)
			case "l7":
				appendFilterSlice(&f.L7Protocols, &ex.L7Protocols, neg, val)
			case "out", "outbound":
				appendFilterSlice(&f.Outbounds, &ex.Outbounds, neg, val)
			case "n", "node":
				appendFilterSlice(&f.Nodes, &ex.Nodes, neg, val)
			case "cc", "country":
				appendFilterSlice(&f.Countries, &ex.Countries, neg, strings.ToUpper(val))
			case "asn":
				numStr := strings.TrimPrefix(strings.ToUpper(val), "AS")
				if n, err := strconv.ParseUint(numStr, 10, 32); err == nil {
					appendFilterSlice(&f.ASNs, &ex.ASNs, neg, uint32(n))
				} else {
					addSearch(token, neg)
				}
			case "d", "domain", "host", "sni":
				appendFilterSlice(&f.Domains, &ex.Domains, neg, val)
			case "src", "sip", "from":
				appendFilterSlice(&f.SourceIPs, &ex.SourceIPs, neg, val)
			case "dst", "dip", "to":
				appendFilterSlice(&f.DestIPs, &ex.DestIPs, neg, val)
			case "port":
				if n, err := strconv.Atoi(val); err == nil && n > 0 && n <= 65535 {
					appendFilterSlice(&f.Ports, &ex.Ports, neg, n)
				} else {
					addSearch(token, neg)
				}
			case "dport", "to-port":
				if n, err := strconv.Atoi(val); err == nil && n > 0 && n <= 65535 {
					appendFilterSlice(&f.DestPorts, &ex.DestPorts, neg, n)
				} else {
					addSearch(token, neg)
				}
			case "mac":
				appendFilterSlice(&f.MACs, &ex.MACs, neg, val)
			case "proc", "pname", "process":
				appendFilterSlice(&f.Processes, &ex.Processes, neg, val)
			case "close", "close_reason":
				appendFilterSlice(&f.CloseReasons, &ex.CloseReasons, neg, val)
			default:
				addSearch(token, neg)
			}
			continue
		}

		switch strings.ToLower(token) {
		case "inbound", "outbound":
			appendFilterSlice(&f.Directions, &ex.Directions, neg, strings.ToLower(token))
		case "active":
			if !neg {
				f.ActiveOnly = true
			}
		case "mitm":
			if neg {
				ex.MITMOnly = true
			} else {
				f.MITMOnly = true
			}
		case "error", "err":
			if neg {
				ex.HasError = new(true)
			} else {
				f.HasError = new(true)
			}
		case "keylog":
			if neg {
				ex.HasKeylog = new(true)
			} else {
				f.HasKeylog = new(true)
			}
		default:
			addSearch(token, neg)
		}
	}

	if !ex.IsZero() {
		f.Exclude = &ex
	} else {
		f.Exclude = nil
	}
	return f
}

// ParseL7QuickFilter parses interactive quick filter tokens for the L7 view.
func ParseL7QuickFilter(raw string, base api.L7Filter) (api.L7Filter, error) {
	f := base
	f.Hosts = slices.Clip(f.Hosts)
	f.Methods = slices.Clip(f.Methods)
	f.Protocols = slices.Clip(f.Protocols)
	f.Outbounds = slices.Clip(f.Outbounds)
	f.Plugins = slices.Clip(f.Plugins)
	var searchParts []string
	var statusTokens []string
	if f.Search != "" {
		searchParts = append(searchParts, f.Search)
	}
	for token := range strings.FieldsSeq(raw) {
		key, val, ok := strings.Cut(token, ":")
		if ok && (strings.EqualFold(key, "s") || strings.EqualFold(key, "status")) {
			statusTokens = append(statusTokens, strings.Split(val, ",")...)
			continue
		}
		if ok && val != "" {
			switch strings.ToLower(key) {
			case "h", "host", "d", "domain":
				f.Hosts = append(f.Hosts, val)
			case "m", "method":
				f.Methods = append(f.Methods, strings.ToUpper(val))
			case "p", "proto", "protocol", "l7":
				f.Protocols = append(f.Protocols, strings.ToLower(val))
			case "out", "outbound":
				f.Outbounds = append(f.Outbounds, val)
			case "plugin", "plugins":
				for part := range strings.SplitSeq(val, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						f.Plugins = append(f.Plugins, trimmed)
					}
				}
			default:
				searchParts = append(searchParts, token)
			}
			continue
		}
		if strings.EqualFold(token, "mutated") {
			f.MutatedOnly = true
			continue
		}
		searchParts = append(searchParts, token)
	}
	if err := ApplyL7StatusExprs(&f, statusTokens); err != nil {
		return base, err
	}
	f.Search = strings.Join(searchParts, " ")
	return f, nil
}

// ApplyL7StatusExprs parses one or more HTTP status expressions ("200", "4xx",
// "400-599") into filter with union semantics. Because the server ANDs Statuses
// with StatusMin/StatusMax, mixed exact+range or multi-range selections expand
// into deduplicated Statuses with StatusMin=StatusMax=0, while a single range
// uses StatusMin/StatusMax compactly.
func ApplyL7StatusExprs(filter *api.L7Filter, exprs []string) error {
	if len(exprs) == 0 {
		return nil
	}
	type statusRange struct{ lo, hi int }
	var ranges []statusRange
	var exacts []int
	for _, raw := range exprs {
		minS, maxS, exact := ParseStatusExpr(raw)
		switch {
		case exact > 0:
			exacts = append(exacts, exact)
		case minS > 0 && maxS > 0:
			ranges = append(ranges, statusRange{lo: minS, hi: maxS})
		default:
			return fmt.Errorf("invalid --status %q (expected 200, 4xx, or 400-599)", raw)
		}
	}
	if len(exacts) == 0 && len(ranges) == 1 && len(filter.Statuses) == 0 && filter.StatusMin == 0 && filter.StatusMax == 0 {
		filter.StatusMin = ranges[0].lo
		filter.StatusMax = ranges[0].hi
		return nil
	}
	seen := make(map[int]struct{}, len(filter.Statuses)+len(exacts)+len(ranges)*100)
	for _, s := range filter.Statuses {
		seen[s] = struct{}{}
	}
	if filter.StatusMin > 0 && filter.StatusMax >= filter.StatusMin {
		for code := filter.StatusMin; code <= filter.StatusMax; code++ {
			seen[code] = struct{}{}
		}
	}
	for _, s := range exacts {
		seen[s] = struct{}{}
	}
	for _, r := range ranges {
		for code := r.lo; code <= r.hi; code++ {
			seen[code] = struct{}{}
		}
	}
	filter.StatusMin = 0
	filter.StatusMax = 0
	codes := make([]int, 0, len(seen))
	for code := range seen {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	filter.Statuses = codes
	return nil
}

// ParseDNSQuickFilter parses interactive quick filter tokens for the DNS view.
func ParseDNSQuickFilter(raw string, base api.DNSFilter) api.DNSFilter {
	f := base
	f.Plugins = slices.Clip(f.Plugins)
	var searchParts []string
	if f.Search != "" {
		searchParts = append(searchParts, f.Search)
	}
	for token := range strings.FieldsSeq(raw) {
		if key, val, ok := strings.Cut(token, ":"); ok && val != "" {
			switch strings.ToLower(key) {
			case "q", "qname", "d", "domain":
				f.QName = val
			case "t", "qtype", "type":
				f.QType = strings.ToUpper(val)
			case "r", "rcode":
				f.RCode = strings.ToUpper(val)
			case "ip":
				f.IP = val
			case "mac":
				f.MAC = val
			case "up", "upstream":
				f.Upstream = val
			case "p", "proto", "protocol":
				f.Protocol = strings.ToLower(val)
			case "out", "outbound":
				f.Outbound = val
			case "plugin", "plugins":
				for part := range strings.SplitSeq(val, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						f.Plugins = append(f.Plugins, trimmed)
					}
				}
			default:
				searchParts = append(searchParts, token)
			}
			continue
		}
		if strings.EqualFold(token, "mutated") {
			f.MutatedOnly = true
			continue
		}
		searchParts = append(searchParts, token)
	}
	f.Search = strings.Join(searchParts, " ")
	return f
}

// ParseStatusExpr parses "200", "4xx", "400-599" into (min, max, exact).
func ParseStatusExpr(raw string) (minCode, maxCode, exact int) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, 0, 0
	}
	if len(s) == 3 && s[1] == 'x' && s[2] == 'x' && s[0] >= '1' && s[0] <= '5' {
		base := int(s[0]-'0') * 100
		return base, base + 99, 0
	}
	if lo, hi, ok := strings.Cut(s, "-"); ok {
		a, errA := strconv.Atoi(strings.TrimSpace(lo))
		b, errB := strconv.Atoi(strings.TrimSpace(hi))
		if errA == nil && errB == nil && a >= 100 && b <= 599 && a <= b {
			return a, b, 0
		}
		return 0, 0, 0
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 100 && n <= 599 {
		return 0, 0, n
	}
	return 0, 0, 0
}
