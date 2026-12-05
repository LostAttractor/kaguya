// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
)

// buildLocalFlowDetail synthesizes a FlowDetailResponse from locally buffered
// SSE stream data when the daemon has FlowHistorySize == 0 (pure stream mode)
// or the flow has aged out of the router's ring buffer.
func buildLocalFlowDetail(flow api.FlowRecord, l7Rows []api.L7Exchange, dnsRows []api.DNSQueryRecord, allFlows []api.FlowRecord) *api.FlowDetailResponse {
	var matchedL7 []api.L7Exchange
	for _, ex := range l7Rows {
		if ex.FlowID != 0 && ex.FlowID == flow.FlowID {
			matchedL7 = append(matchedL7, ex)
			if len(matchedL7) >= 64 {
				break
			}
		}
	}

	targetDomain := strings.ToLower(strings.TrimSuffix(cmp.Or(flow.Domain, flow.SNI), "."))
	var matchedDNS []api.DNSQueryRecord
	for _, q := range dnsRows {
		if !dnsCorrelatesWithFlow(q, flow, targetDomain) {
			continue
		}
		matchedDNS = append(matchedDNS, q)
		if len(matchedDNS) >= 8 {
			break
		}
	}

	var related []api.FlowRecord
	for _, cand := range allFlows {
		if cand.ID == flow.ID {
			continue
		}
		sameClient := (flow.MAC != "" && strings.EqualFold(cand.MAC, flow.MAC)) ||
			(flow.SourceIP != "" && cand.SourceIP == flow.SourceIP)
		if !sameClient {
			continue
		}
		candDomain := strings.ToLower(strings.TrimSuffix(cmp.Or(cand.Domain, cand.SNI), "."))
		sameDest := (targetDomain != "" && candDomain == targetDomain) ||
			(flow.DestIP != "" && cand.DestIP == flow.DestIP)
		if !sameDest {
			continue
		}
		related = append(related, cand)
		if len(related) >= 8 {
			break
		}
	}

	dialTarget := flow.DialTarget
	if dialTarget == "" && len(matchedL7) > 0 && matchedL7[0].Upstream != nil {
		dialTarget = matchedL7[0].Upstream.Target
	}
	netCtx := &api.FlowNetworkContext{
		Direction:         cmp.Or(flow.Direction, "outbound"),
		InInterface:       cmp.Or(flow.IngressInterface, flow.Interface),
		IfIndex:           cmp.Or(flow.IngressIfIndex, flow.IfIndex),
		PhysInIf:          flow.PhysicalIfIndex,
		BridgePort:        flow.BridgePort,
		BridgePortIfIndex: cmp.Or(flow.BridgePortIfIndex, flow.PhysicalIfIndex),
		BridgeVLAN:        flow.BridgeVLAN,
		EgressInterface:   flow.EgressInterface,
		EgressIfIndex:     flow.EgressIfIndex,
		NATDestIP:         flow.NATDestIP,
		NATDestPort:       flow.NATDestPort,
		Mark:              flow.Mark,
		DSCP:              flow.DSCP,
		IPVersion:         flow.IPVersion,
		Origin:            flow.Origin,
		OriginalOutbound:  flow.OriginalOutbound,
		DialTarget:        dialTarget,
		Failover:          flow.OriginalOutbound != "" && flow.Outbound != "" && !strings.EqualFold(flow.OriginalOutbound, flow.Outbound),
	}

	return &api.FlowDetailResponse{
		Schema:       api.ObserveSchemaVersion,
		ObservedAt:   time.Now(),
		Flow:         flow,
		L7Exchanges:  matchedL7,
		DNSQueries:   matchedDNS,
		Network:      netCtx,
		RelatedFlows: related,
	}
}

func dnsCorrelatesWithFlow(q api.DNSQueryRecord, flow api.FlowRecord, targetDomain string) bool {
	if !flow.StartedAt.IsZero() && !q.Timestamp.IsZero() {
		if q.Timestamp.After(flow.StartedAt.Add(5 * time.Second)) {
			return false
		}
	}
	if flow.MAC != "" && q.ClientMAC != "" && !strings.EqualFold(flow.MAC, q.ClientMAC) {
		return false
	}
	if flow.SourceIP != "" && q.ClientIP != "" && flow.SourceIP != q.ClientIP {
		return false
	}
	if flow.DestIP != "" && slices.Contains(q.AnswerIPs, flow.DestIP) {
		return true
	}
	qname := strings.ToLower(strings.TrimSuffix(q.QName, "."))
	return targetDomain != "" && qname == targetDomain
}

// buildExplainRequestFromFlow constructs a POST /api/diagnostics/explain payload
// from a locally buffered FlowRecord so Explain still works when the flow is no
// longer stored on the router (e.g. FlowHistorySize == 0).
func buildExplainRequestFromFlow(flow api.FlowRecord, l7Rows []api.L7Exchange) api.ExplainRequest {
	dctx := api.DiagnosticContext{
		Origin:   flow.Origin,
		SourceIP: flow.SourceIP,
		MAC:      flow.MAC,
	}
	if flow.SourcePort > 0 {
		dctx.SourcePort = new(flow.SourcePort)
	}
	if flow.IfIndex > 0 {
		dctx.IfIndex = new(flow.IfIndex)
	} else if flow.Interface != "" {
		dctx.Interface = flow.Interface
	}
	if flow.PhysicalIfIndex > 0 {
		dctx.PhysicalIfIndex = new(flow.PhysicalIfIndex)
	}
	if flow.ProcessName != "" && (flow.Origin == "" || strings.EqualFold(flow.Origin, "local") || strings.EqualFold(flow.Origin, "daemon")) {
		dctx.ProcessName = new(flow.ProcessName)
	}
	if flow.DSCP > 0 {
		dctx.DSCP = new(flow.DSCP)
	}
	if flow.Rule != nil && flow.Rule.Policy != "" {
		dctx.Policy = flow.Rule.Policy
	}

	var latestL7 *api.L7Exchange
	if flow.FlowID != 0 {
		for i := range l7Rows {
			if l7Rows[i].FlowID == flow.FlowID {
				latestL7 = &l7Rows[i]
				break
			}
		}
	}

	dflow := api.DiagnosticFlow{
		Protocol: flow.Protocol,
		Destination: api.DiagnosticTarget{
			IP:     flow.DestIP,
			Domain: flow.Domain,
			Port:   flow.DestPort,
		},
	}
	sni := flow.SNI
	if sni == "" && latestL7 != nil && latestL7.SNI != "" {
		sni = latestL7.SNI
	}
	if sni != "" {
		dflow.SNI = new(sni)
	}
	if latestL7 != nil && latestL7.URL != "" {
		if u, err := url.Parse(latestL7.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil {
			dflow.HTTP = &api.DiagnosticHTTP{
				URL:    u.String(),
				Method: latestL7.Method,
				Host:   latestL7.Host,
			}
		}
	}

	return api.ExplainRequest{
		Kind:    "flow",
		Context: dctx,
		Flow:    dflow,
		Detail:  "predicates",
	}
}

// effectiveStats returns the current stats response enriched with locally
// buffered closed flows and DNS queries when the daemon is running in pure
// streaming mode (CompletedThrough != nil) or has no retained DNS history.
func (a *App) effectiveStats() *api.ObserveStatsResponse {
	if a.stats == nil {
		return nil
	}
	if a.effectiveStatsCache != nil {
		return a.effectiveStatsCache
	}
	base := *a.stats
	needFlowMerge := base.CompletedThrough != nil
	needDNSMerge := (base.DNS == nil || base.DNS.Queries == 0) && len(a.dns.rows) > 0
	if !needFlowMerge && !needDNSMerge {
		a.effectiveStatsCache = a.stats
		return a.stats
	}

	if needFlowMerge {
		cutoff := *base.CompletedThrough
		var extras []api.FlowRecord
		for _, f := range a.flows {
			if f.State == "active" {
				continue
			}
			if f.CompletionSeq == 0 || f.CompletionSeq > cutoff {
				extras = append(extras, f)
			}
		}
		if len(extras) > 0 {
			mergeExtraFlowsIntoStats(&base, extras)
		}
	}

	if needDNSMerge {
		base.DNS = summarizeLocalDNS(a.dns.rows)
		if base.DNS != nil {
			base.Summary.DNSQueries = base.DNS.Queries
			base.Summary.DNSErrors = base.DNS.Errors
			base.Summary.DNSCacheHits = base.DNS.CacheHits
		}
	}

	a.effectiveStatsCache = &base
	return a.effectiveStatsCache
}

func mergeExtraFlowsIntoStats(st *api.ObserveStatsResponse, extras []api.FlowRecord) {
	domains := indexTopEntries(st.TopDomains)
	outbounds := indexTopEntries(st.TopOutbounds)
	nodes := indexTopEntries(st.TopNodes)
	devices := indexTopEntries(st.TopDevices)
	processes := indexTopEntries(st.TopProcesses)
	rules := indexTopEntries(st.TopRules)
	geoMap := make(map[string]api.ObserveGeoStat, len(st.Geo))
	for _, g := range st.Geo {
		geoMap[g.CountryCode] = g
	}

	for _, f := range extras {
		st.Summary.TotalFlows++
		switch f.Verdict {
		case "direct":
			st.Summary.DirectFlows++
		case "proxy":
			st.Summary.ProxyFlows++
		case "block":
			st.Summary.BlockedFlows++
		case "mitm":
			st.Summary.MITMFlows++
		}
		if f.MITM && f.Verdict != "mitm" {
			st.Summary.MITMFlows++
		}
		if f.Error != "" || f.CloseReason == "error" || f.CloseReason == "rst" {
			st.Summary.ErrorFlows++
		}
		if f.Direction == "inbound" {
			st.Summary.InboundFlows++
			st.Summary.InboundUploadBytes += f.UploadBytes
			st.Summary.InboundDownloadBytes += f.DownloadBytes
		}
		st.Summary.UploadBytes += f.UploadBytes
		st.Summary.DownloadBytes += f.DownloadBytes

		if dom := cmp.Or(f.Domain, f.SNI, f.DestIP); dom != "" {
			addTopEntry(domains, dom, dom, f)
		}
		if out := cmp.Or(f.Outbound, f.Verdict); out != "" {
			addTopEntry(outbounds, out, out, f)
		}
		if f.NodeName != "" {
			addTopEntry(nodes, cmp.Or(f.NodeID, f.NodeName), f.NodeName, f)
		}
		if devKey := cmp.Or(f.MAC, f.SourceIP); devKey != "" {
			addTopEntry(devices, devKey, cmp.Or(f.Hostname, f.SourceIP, f.MAC), f)
		}
		if f.ProcessName != "" {
			addTopEntry(processes, f.ProcessName, f.ProcessName, f)
		}
		if f.Rule != nil && f.Rule.Expression != "" {
			addTopEntry(rules, f.Rule.Expression, f.Rule.Expression, f)
		}
		if f.DestGeo != nil && f.DestGeo.CountryCode != "" {
			cc := f.DestGeo.CountryCode
			g := geoMap[cc]
			g.CountryCode = cc
			g.CountryName = cmp.Or(g.CountryName, f.DestGeo.CountryName, cc)
			g.Flows++
			g.UploadBytes += f.UploadBytes
			g.DownloadBytes += f.DownloadBytes
			geoMap[cc] = g
		}
	}

	st.TopDomains = sortTopEntries(domains, 10)
	st.TopOutbounds = sortTopEntries(outbounds, 10)
	st.TopNodes = sortTopEntries(nodes, 10)
	st.TopDevices = sortTopEntries(devices, 10)
	st.TopProcesses = sortTopEntries(processes, 10)
	st.TopRules = sortTopEntries(rules, 10)
	st.Geo = make([]api.ObserveGeoStat, 0, len(geoMap))
	for _, g := range geoMap {
		st.Geo = append(st.Geo, g)
	}
	slices.SortFunc(st.Geo, func(x, y api.ObserveGeoStat) int {
		if c := cmp.Compare(y.UploadBytes+y.DownloadBytes, x.UploadBytes+x.DownloadBytes); c != 0 {
			return c
		}
		return cmp.Compare(y.Flows, x.Flows)
	})
	st.Summary.ActiveDevices = max(st.Summary.ActiveDevices, len(devices))
	st.Summary.Countries = max(st.Summary.Countries, len(geoMap))
}

func indexTopEntries(entries []api.ObserveTopEntry) map[string]api.ObserveTopEntry {
	out := make(map[string]api.ObserveTopEntry, len(entries))
	for _, e := range entries {
		out[cmp.Or(e.Key, e.Label)] = e
	}
	return out
}

func addTopEntry(m map[string]api.ObserveTopEntry, key, label string, f api.FlowRecord) {
	e := m[key]
	e.Key = key
	e.Label = cmp.Or(e.Label, label)
	e.Flows++
	e.UploadBytes += f.UploadBytes
	e.DownloadBytes += f.DownloadBytes
	m[key] = e
}

func sortTopEntries(m map[string]api.ObserveTopEntry, limit int) []api.ObserveTopEntry {
	out := make([]api.ObserveTopEntry, 0, len(m))
	for _, e := range m {
		out = append(out, e)
	}
	slices.SortFunc(out, func(x, y api.ObserveTopEntry) int {
		if c := cmp.Compare(y.UploadBytes+y.DownloadBytes, x.UploadBytes+x.DownloadBytes); c != 0 {
			return c
		}
		if c := cmp.Compare(y.Flows, x.Flows); c != 0 {
			return c
		}
		return strings.Compare(x.Label, y.Label)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func summarizeLocalDNS(rows []api.DNSQueryRecord) *api.ObserveDNSSummary {
	if len(rows) == 0 {
		return nil
	}
	sum := &api.ObserveDNSSummary{
		Queries:    uint64(len(rows)),
		ByRCode:    make(map[string]uint64),
		ByUpstream: make(map[string]uint64),
	}
	latencies := make([]float64, 0, len(rows))
	var totalMS float64
	for _, q := range rows {
		if q.CacheHit {
			sum.CacheHits++
		}
		if q.Error != "" || (q.RCode != "" && !strings.EqualFold(q.RCode, "NOERROR")) {
			sum.Errors++
		}
		if q.RCode != "" {
			sum.ByRCode[q.RCode]++
		}
		if up := cmp.Or(q.Upstream, q.Protocol); up != "" {
			sum.ByUpstream[up]++
		}
		if q.DurationMS >= 0 {
			totalMS += q.DurationMS
			latencies = append(latencies, q.DurationMS)
		}
	}
	if len(latencies) > 0 {
		sum.AvgMS = totalMS / float64(len(latencies))
		slices.Sort(latencies)
		idx := int(float64(len(latencies)-1) * 0.95)
		sum.P95MS = latencies[idx]
	}
	return sum
}
