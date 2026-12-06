// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/pkg/terminaltext"
)

func (a *App) renderInspectorPane(s *Screen, x, y, w, h int) {
	if h < 3 || w < 16 {
		return
	}
	borderStyle := DefaultStyle().WithFG(ColorGray)
	if a.focus == FocusInspector {
		borderStyle = DefaultStyle().WithFG(ColorHiCyan)
	}
	s.FillRect(x, y+1, w, h-1, ' ', DefaultStyle())
	s.DrawHLine(x, y, w, '─', borderStyle)

	var tabs []string
	var title string
	switch a.view {
	case ViewFlows:
		tabs = []string{"Overview", "Network & Rule", "DNS & Evidence", "L7"}
		title = "Flow " + a.inspFlowID
	case ViewL7:
		tabs = []string{"Request", "Response", "Timings & Plugins", "WS / gRPC"}
		title = "L7 " + a.inspL7ID
	case ViewDNS:
		tabs = []string{"Query Details"}
		title = "DNS Inspector"
	}

	right := x + w
	cx := x + 1
	if a.inspLocal {
		title += " (stream)"
	}
	cx += s.PutString(cx, y, min(28, w/3), " "+title+" ", DefaultStyle().WithFG(ColorHiWhite).WithBold())
	for i, t := range tabs {
		st := DefaultStyle().WithFG(ColorGray)
		if i == a.inspTab%len(tabs) {
			st = DefaultStyle().WithBG(ColorCyan).WithFG(ColorBlack).WithBold()
		}
		if cx+DisplayWidth(t)+3 > right {
			break
		}
		cx += s.PutString(cx, y, right-cx, " "+t+" ", st)
		cx++
	}

	lines := a.buildInspectorLines(w - 2)
	contentH := h - 1
	a.lastInspLines = len(lines)
	a.lastInspRows = contentH
	maxScroll := max(0, len(lines)-contentH)
	a.inspScroll = min(a.inspScroll, maxScroll)

	for i := range contentH {
		idx := a.inspScroll + i
		if idx >= len(lines) {
			break
		}
		ln := lines[idx]
		s.PutTruncated(x+1, y+1+i, w-2, ln.text, ln.style)
	}
}

type styledLine struct {
	text  string
	style Style
}

func (a *App) buildInspectorLines(width int) []styledLine {
	if a.inspLoading {
		return []styledLine{{text: "Loading details...", style: DefaultStyle().WithFG(ColorYellow)}}
	}
	if a.inspErr != "" {
		return []styledLine{{text: "Error: " + a.inspErr, style: DefaultStyle().WithFG(ColorHiRed)}}
	}
	switch a.view {
	case ViewFlows:
		return a.buildFlowInspectorLines()
	case ViewL7:
		return a.buildL7InspectorLines(width)
	case ViewDNS:
		return a.buildDNSInspectorLines()
	}
	return nil
}

func (a *App) buildFlowInspectorLines() []styledLine {
	var f api.FlowRecord
	if a.inspFlow != nil {
		f = a.inspFlow.Flow
	} else if sel, ok := a.selectedFlow(); ok {
		f = sel
	} else {
		return []styledLine{{text: "No flow selected.", style: DefaultStyle().WithFG(ColorGray)}}
	}

	kv := func(k, v string, st Style) styledLine {
		return styledLine{text: fmt.Sprintf("%-16s %s", k+":", v), style: st}
	}
	sec := func(title string) styledLine {
		return styledLine{text: "── " + title + " ──", style: DefaultStyle().WithFG(ColorHiCyan).WithBold()}
	}
	plain := DefaultStyle()
	dim := DefaultStyle().WithFG(ColorGray)

	switch a.inspTab % 4 {
	case 0: // Overview
		dirSuffix := ""
		if f.Direction != "" {
			dirSuffix = " · " + f.Direction
		}
		out := []styledLine{
			kv("Flow ID", fmt.Sprintf("%s (state=%s · %s · %s%s)", f.ID, f.State, f.Protocol, f.Datapath, dirSuffix), plain),
			kv("Source", fmt.Sprintf("%s:%d (%s)", f.SourceIP, f.SourcePort, cmp.Or(f.Hostname, f.MAC, "-")), plain),
			kv("Destination", fmt.Sprintf("%s:%d  domain=%s  sni=%s", f.DestIP, f.DestPort, cmp.Or(f.Domain, "-"), cmp.Or(f.SNI, "-")), plain.WithFG(ColorHiWhite)),
			kv("Verdict", fmt.Sprintf("%s · outbound=%s · node=%s", f.Verdict, cmp.Or(f.Outbound, "-"), cmp.Or(f.NodeName, "-")), plain.WithFG(ColorCyan)),
			kv("Traffic", fmt.Sprintf("↑%s (%s/s)  ↓%s (%s/s)  dur=%s", fmtBytes(f.UploadBytes), fmtBytes(f.UploadRateBPS), fmtBytes(f.DownloadBytes), fmtBytes(f.DownloadRateBPS), fmtDurMS(f.DurationMS)), plain),
		}
		if iface := formatFlowIfacePath(f); iface != "" {
			out = append(out, kv("Interfaces", iface, plain.WithFG(ColorCyan)))
		}
		if f.NATDestIP != "" {
			natDst := f.NATDestIP
			if f.NATDestPort > 0 {
				natDst = fmt.Sprintf("%s:%d", natDst, f.NATDestPort)
			}
			out = append(out, kv("DNAT Original", fmt.Sprintf("%s → %s:%d", natDst, f.DestIP, f.DestPort), plain.WithFG(ColorYellow)))
		}
		if f.ProcessName != "" || f.PID > 0 {
			out = append(out, kv("Process", fmt.Sprintf("%s (pid %d)", cmp.Or(f.ProcessName, "-"), f.PID), plain))
		}
		if f.DestGeo != nil && f.DestGeo.CountryCode != "" {
			out = append(out, kv("Destination Geo", fmt.Sprintf("%s %s · AS%d %s", f.DestGeo.CountryCode, f.DestGeo.City, f.DestGeo.ASN, f.DestGeo.ASOrg), plain))
		}
		if f.MITM || f.L7Count > 0 || f.ALPN != "" || f.TLSVersion != "" {
			tlsPart := ""
			if f.TLSVersion != "" {
				tlsPart = " · tls=" + f.TLSVersion
				if f.TLSCipher != "" {
					tlsPart += "/" + f.TLSCipher
				}
			}
			out = append(out, kv("TLS / L7", fmt.Sprintf("mitm=%v · alpn=%s · l7=%s (%d)%s", f.MITM, cmp.Or(f.ALPN, "-"), cmp.Or(f.L7Protocol, "-"), f.L7Count, tlsPart), plain.WithFG(ColorMagenta)))
		}
		if f.DNSMS > 0 || f.DialMS > 0 || f.TTFBMS > 0 {
			out = append(out, kv("Latencies", fmt.Sprintf("dns=%.1fms · dial=%.1fms · ttfb=%.1fms", f.DNSMS, f.DialMS, f.TTFBMS), plain.WithFG(ColorCyan)))
		}
		if a.inspFlow != nil && a.inspFlow.Keylog != nil && a.inspFlow.Keylog.Available {
			kl := a.inspFlow.Keylog
			out = append(out, kv("TLS Keylog", fmt.Sprintf("%d handshake(s) · legs=%s", kl.HandshakeCount, strings.Join(kl.Legs, ",")), plain.WithFG(ColorYellow)))
		}
		if f.CloseReason != "" {
			out = append(out, kv("Close Reason", f.CloseReason, dim))
		}
		if f.Error != "" {
			out = append(out, kv("Error", f.Error, DefaultStyle().WithFG(ColorHiRed).WithBold()))
		}
		out = append(out, styledLine{text: "Tip: [e] live Explain · [H] inspect this host · [[ / ]] switch tabs · [v] split", style: dim})
		return out

	case 1: // Network & Rule
		var out []styledLine
		if f.Rule != nil && f.Rule.Expression != "" {
			out = append(out, sec("Captured Rule"))
			out = append(out, kv("Expression", f.Rule.Expression, plain.WithFG(ColorHiWhite)))
			out = append(out, kv("Policy / Gen", fmt.Sprintf("%s (gen %d, id=%s)", cmp.Or(f.Rule.Policy, "-"), f.Rule.Generation, cmp.Or(f.Rule.RuleID, "-")), plain))
		}
		if a.inspFlow != nil && a.inspFlow.Network != nil {
			n := a.inspFlow.Network
			out = append(out, sec("Network Context"))
			if n.Direction != "" {
				out = append(out, kv("Direction", n.Direction, plain.WithFG(ColorCyan)))
			}
			out = append(out, kv("Interface", fmt.Sprintf("%s (ifindex %d) / phys %s (%d)", cmp.Or(n.InInterface, "-"), n.IfIndex, cmp.Or(n.PhysInInterface, "-"), n.PhysInIf), plain))
			if n.BridgePort != "" || n.BridgePortIfIndex > 0 {
				bp := fmt.Sprintf("%s (ifindex %d)", cmp.Or(n.BridgePort, "-"), n.BridgePortIfIndex)
				if n.BridgeVLAN > 0 {
					bp += fmt.Sprintf(" · vlan %d", n.BridgeVLAN)
				}
				out = append(out, kv("Bridge Port", bp, plain))
			}
			if n.EgressInterface != "" || n.EgressIfIndex > 0 {
				out = append(out, kv("Egress Interface", fmt.Sprintf("%s (ifindex %d)", cmp.Or(n.EgressInterface, "-"), n.EgressIfIndex), plain))
			}
			if n.NATDestIP != "" {
				natDst := n.NATDestIP
				if n.NATDestPort > 0 {
					natDst = fmt.Sprintf("%s:%d", natDst, n.NATDestPort)
				}
				out = append(out, kv("DNAT Original", natDst, plain.WithFG(ColorYellow)))
			}
			out = append(out, kv("Mark / DSCP", fmt.Sprintf("0x%x / %d · IPv%d · origin=%s", n.Mark, n.DSCP, n.IPVersion, cmp.Or(n.Origin, "-")), plain))
			if n.DialTarget != "" {
				out = append(out, kv("Dial Target", n.DialTarget, plain))
			}
			if n.OriginalOutbound != "" {
				fo := n.OriginalOutbound
				if n.Failover {
					fo += " (failover)"
				}
				out = append(out, kv("Orig Outbound", fo, plain.WithFG(ColorYellow)))
			}
		}
		if a.inspExplain != nil {
			out = append(out, sec("Live Routing Explain"))
			if a.inspExplain.Drifted {
				out = append(out, styledLine{text: "⚠ Config drifted since flow capture", style: DefaultStyle().WithFG(ColorYellow).WithBold()})
			}
			if a.inspExplain.Explain != nil {
				d := a.inspExplain.Explain.Current.Decision
				out = append(out, kv("Live Verdict", fmt.Sprintf("%s → %s (complete=%v)", d.Verdict, cmp.Or(d.Outbound, "-"), d.Complete), plain.WithFG(ColorGreen)))
			}
			for _, step := range a.inspExplain.L7PluginSteps {
				out = append(out, styledLine{text: fmt.Sprintf("  plugin %s (%s): %s (%.1fms) %s", step.InstanceID, step.Type, step.Action, step.DurationMS, cmp.Or(step.RewrittenURL, step.Error)), style: plain})
			}
		} else {
			out = append(out, styledLine{text: "Press 'e' to run live routing Explain against current rules.", style: dim})
		}
		return out

	case 2: // DNS & Evidence
		var out []styledLine
		if a.inspFlow == nil {
			return []styledLine{{text: "Loading correlated DNS...", style: dim}}
		}
		out = append(out, sec(fmt.Sprintf("Correlated DNS (%d)", len(a.inspFlow.DNSQueries))))
		for _, q := range a.inspFlow.DNSQueries {
			out = append(out, styledLine{
				text:  fmt.Sprintf("%s %-5s %-8s %s → %s (%.1fms via %s)", q.Timestamp.Format("15:04:05"), q.QType, q.RCode, q.QName, strings.Join(q.AnswerIPs, ","), q.DurationMS, cmp.Or(q.Upstream, q.Protocol)),
				style: plain,
			})
		}
		if len(a.inspFlow.DomainEvidence) > 0 {
			out = append(out, sec(fmt.Sprintf("Domain Registry Evidence (%d)", len(a.inspFlow.DomainEvidence))))
			for _, ev := range a.inspFlow.DomainEvidence {
				st := "active"
				if ev.Stale {
					st = "stale"
				}
				out = append(out, styledLine{
					text:  fmt.Sprintf("  %-30s %-16s ttl=%ds (%s) [%s]", ev.Domain, ev.IP, ev.TTLSeconds, st, strings.Join(ev.Sources, ",")),
					style: plain,
				})
			}
		}
		return out

	default: // L7 exchanges for flow
		if a.inspFlow == nil {
			return []styledLine{{text: "Loading L7 exchanges...", style: dim}}
		}
		if len(a.inspFlow.L7Exchanges) == 0 {
			return []styledLine{{text: "No L7 exchanges captured for this flow. Press 'H' to inspect this host.", style: dim}}
		}
		out := []styledLine{sec(fmt.Sprintf("L7 Exchanges (%d)", len(a.inspFlow.L7Exchanges)))}
		for _, ex := range a.inspFlow.L7Exchanges {
			out = append(out, styledLine{
				text:  fmt.Sprintf("%s %-6s %3d %-7s %s%s  %s (%.1fms)", ex.StartedAt.Format("15:04:05"), ex.Method, ex.Status, ex.Protocol, ex.Host, ex.Path, fmtBytesCompact(uint64(max(0, ex.ResponseBytes))), ex.DurationMS),
				style: plain,
			})
		}
		return out
	}
}

func (a *App) buildL7InspectorLines(width int) []styledLine {
	if a.inspL7 == nil {
		if ex, ok := a.selectedL7(); ok {
			return []styledLine{
				{text: fmt.Sprintf("%s %s (%s) → %d", ex.Method, ex.URL, ex.Protocol, ex.Status), style: DefaultStyle().WithFG(ColorHiWhite)},
				{text: "Loading exchange details...", style: DefaultStyle().WithFG(ColorGray)},
			}
		}
		return []styledLine{{text: "No L7 exchange selected.", style: DefaultStyle().WithFG(ColorGray)}}
	}
	d := a.inspL7
	ex := d.Exchange
	plain, dim := DefaultStyle(), DefaultStyle().WithFG(ColorGray)
	sec := func(title string) styledLine {
		return styledLine{text: "── " + title + " ──", style: DefaultStyle().WithFG(ColorHiCyan).WithBold()}
	}

	switch a.inspTab % 4 {
	case 0: // Request
		out := []styledLine{
			{text: fmt.Sprintf("%s %s %s", ex.Method, ex.URL, ex.Protocol), style: DefaultStyle().WithFG(ColorHiWhite).WithBold()},
		}
		if len(ex.Plugins) > 0 || ex.PluginMutated || ex.LocalResponse {
			out = append(out, styledLine{
				text:  "Plugins: " + formatTUIPluginTag(ex.Plugins, ex.PluginMutated, ex.LocalResponse),
				style: DefaultStyle().WithFG(ColorCyan),
			})
		}
		if ex.Error != "" && ex.Status == 0 {
			out = append(out, styledLine{text: "Error: " + ex.Error, style: DefaultStyle().WithFG(ColorHiRed).WithBold()})
		}
		if ex.TLSClientRandom != "" {
			out = append(out, styledLine{text: "TLS ClientRandom: " + ex.TLSClientRandom, style: dim})
		}
		if d.RequestHeadIncomplete {
			out = append(out, styledLine{text: "Note: full request target/headers were not retained.", style: DefaultStyle().WithFG(ColorYellow)})
		}
		out = append(out, sec(fmt.Sprintf("Request Headers (%d)", len(d.RequestHeaders))))
		for _, h := range d.RequestHeaders {
			val := h.Value
			st := plain
			if h.Redacted {
				st = DefaultStyle().WithFG(ColorYellow)
			}
			out = append(out, styledLine{text: fmt.Sprintf("  %s: %s", h.Name, val), style: st})
		}
		if a.inspBody != nil && a.inspBody.Request != nil {
			out = append(out, formatBodySectionHeader("Request Body", a.inspBody.Request, sec))
			if note := bodyNoticeText(a.inspBody.Request.Truncated, cmp.Or(a.inspBody.Request.OmittedReason, d.RequestBodyOmitted)); note != "" {
				out = append(out, styledLine{text: "  " + note, style: DefaultStyle().WithFG(ColorYellow)})
			}
			for _, line := range a.cachedL7BodyLines(width, true) {
				out = append(out, styledLine{text: line, style: plain})
			}
		} else {
			if note := bodyNoticeText(d.RequestBodyTruncated, d.RequestBodyOmitted); note != "" {
				out = append(out, styledLine{text: "  " + note, style: DefaultStyle().WithFG(ColorYellow)})
			}
			if ex.HasRequestBody {
				out = append(out, styledLine{text: "Press 'b' to load captured request/response bodies.", style: dim})
			}
		}
		return out

	case 1: // Response
		out := []styledLine{
			{text: fmt.Sprintf("%s %d (%s) · %s · %s", ex.Protocol, ex.Status, ex.Outcome, cmp.Or(ex.ContentType, "-"), fmtBytes(uint64(max(0, ex.ResponseBytes)))), style: DefaultStyle().WithFG(ColorHiWhite).WithBold()},
		}
		if ex.Error != "" {
			out = append(out, styledLine{text: "Error: " + ex.Error, style: DefaultStyle().WithFG(ColorHiRed).WithBold()})
		}
		out = append(out, sec(fmt.Sprintf("Response Headers (%d)", len(d.ResponseHeaders))))
		for _, h := range d.ResponseHeaders {
			st := plain
			if h.Redacted {
				st = DefaultStyle().WithFG(ColorYellow)
			}
			out = append(out, styledLine{text: fmt.Sprintf("  %s: %s", h.Name, h.Value), style: st})
		}
		if len(d.ResponseTrailers) > 0 {
			out = append(out, sec("Response Trailers"))
			for _, h := range d.ResponseTrailers {
				out = append(out, styledLine{text: fmt.Sprintf("  %s: %s", h.Name, h.Value), style: dim})
			}
		}
		if a.inspBody != nil && a.inspBody.Response != nil {
			out = append(out, formatBodySectionHeader("Response Body", a.inspBody.Response, sec))
			if note := bodyNoticeText(a.inspBody.Response.Truncated, cmp.Or(a.inspBody.Response.OmittedReason, d.ResponseBodyOmitted)); note != "" {
				out = append(out, styledLine{text: "  " + note, style: DefaultStyle().WithFG(ColorYellow)})
			}
			for _, line := range a.cachedL7BodyLines(width, false) {
				out = append(out, styledLine{text: line, style: plain})
			}
		} else {
			if note := bodyNoticeText(d.ResponseBodyTruncated, d.ResponseBodyOmitted); note != "" {
				out = append(out, styledLine{text: "  " + note, style: DefaultStyle().WithFG(ColorYellow)})
			}
			if ex.HasResponseBody {
				out = append(out, styledLine{text: "Press 'b' to load captured request/response bodies.", style: dim})
			}
		}
		return out

	case 2: // Timings & Plugins
		t := d.Timings
		total := max(ex.DurationMS, t.TLSMS+t.PluginReqMS+t.DialMS+t.TTFBMS+t.PluginRespMS+t.TransferMS)
		barW := max(10, min(32, width-34))
		bar := func(label string, ms float64, c Color) styledLine {
			filled := 0
			if total > 0 && ms > 0 {
				filled = max(1, int((ms/total)*float64(barW)))
			}
			return styledLine{
				text:  fmt.Sprintf("  %-14s %7.1fms  %s", label, ms, strings.Repeat("█", min(filled, barW))),
				style: DefaultStyle().WithFG(c),
			}
		}
		out := []styledLine{
			sec(fmt.Sprintf("Timing Waterfall (total %.1fms)", ex.DurationMS)),
			bar("TLS Handshake", t.TLSMS, ColorMagenta),
			bar("Plugin Req", t.PluginReqMS, ColorYellow),
			bar("Upstream Dial", t.DialMS, ColorBlue),
			bar("TTFB", t.TTFBMS, ColorCyan),
			bar("Plugin Resp", t.PluginRespMS, ColorYellow),
			bar("Transfer", t.TransferMS, ColorGreen),
		}
		if len(d.PluginSteps) > 0 {
			out = append(out, sec(fmt.Sprintf("Plugin Steps (%d)", len(d.PluginSteps))))
			for _, step := range d.PluginSteps {
				var extras []string
				if step.MatchedScope != "" {
					extras = append(extras, "scope="+step.MatchedScope)
				}
				if step.LocalStatus > 0 {
					extras = append(extras, fmt.Sprintf("status=%d", step.LocalStatus))
				}
				if step.BodyAction != "" && step.BodyAction != "none" {
					extras = append(extras, "body="+step.BodyAction)
				}
				if step.RewrittenURL != "" {
					extras = append(extras, step.RewrittenURL)
				}
				out = appendTUIPluginStep(out, tuiPluginStep{
					InstanceID: step.InstanceID, Kind: step.Type, Action: step.Action, DurationMS: step.DurationMS,
					Outcome: step.Outcome, Rule: step.Rule, Reason: step.Reason, Error: step.Error,
					Extras: extras, Highlight: step.Action != "pass",
					Attributes: step.Attributes, HeaderDiffs: step.HeaderChanges, Events: step.Events,
				})
			}
		}
		return out

	default: // WS / gRPC
		var out []styledLine
		if d.GRPC != nil {
			g := d.GRPC
			out = append(out, sec("gRPC Metadata"))
			out = append(out, styledLine{text: fmt.Sprintf("  %s/%s · status=%s · req=%d resp=%d frames", g.Service, g.Method, g.Status, g.RequestFrames, g.ResponseFrames), style: plain})
			if g.Message != "" {
				out = append(out, styledLine{text: "  message: " + g.Message, style: DefaultStyle().WithFG(ColorYellow)})
			}
		}
		if len(d.WSFrames) > 0 || d.WSRxFrames > 0 || d.WSTxFrames > 0 {
			out = append(out, sec(fmt.Sprintf("WebSocket Frames (tx=%d/%s rx=%d/%s)", d.WSTxFrames, fmtBytes(d.WSTxBytes), d.WSRxFrames, fmtBytes(d.WSRxBytes))))
			for _, fr := range d.WSFrames {
				out = append(out, styledLine{
					text:  fmt.Sprintf("  #%d %s %-6s %dB  %s", fr.Seq, strings.ToUpper(fr.Direction), fr.Opcode, fr.PayloadLen, terminaltext.Compact(fr.Preview)),
					style: plain,
				})
			}
		}
		if len(out) == 0 {
			out = append(out, styledLine{text: "Not a WebSocket or gRPC exchange.", style: dim})
		}
		return out
	}
}

func (a *App) buildDNSInspectorLines() []styledLine {
	q, ok := a.selectedDNS()
	if !ok {
		return []styledLine{{text: "No DNS query selected.", style: DefaultStyle().WithFG(ColorGray)}}
	}
	plain := DefaultStyle()
	sec := func(title string) styledLine {
		return styledLine{text: "── " + title + " ──", style: DefaultStyle().WithFG(ColorHiCyan).WithBold()}
	}
	out := []styledLine{
		{text: fmt.Sprintf("Query:     %s (%s) → %s in %.1fms", q.QName, q.QType, q.RCode, q.DurationMS), style: DefaultStyle().WithFG(ColorHiWhite).WithBold()},
		{text: fmt.Sprintf("Client:    %s (%s · %s)", cmp.Or(q.Hostname, "-"), cmp.Or(q.ClientIP, "-"), cmp.Or(q.ClientMAC, "-")), style: plain},
		{text: fmt.Sprintf("Upstream:  %s (%s) · outbound=%s · cache=%v", cmp.Or(q.Upstream, "-"), q.Protocol, cmp.Or(q.Outbound, "-"), q.CacheHit), style: plain},
	}
	if q.RuleSummary != "" {
		out = append(out, styledLine{text: "Rule:      " + q.RuleSummary, style: DefaultStyle().WithFG(ColorCyan)})
	}
	if len(q.Plugins) > 0 || q.PluginMutated {
		out = append(out, styledLine{text: "Plugins:   " + formatTUIPluginTag(q.Plugins, q.PluginMutated, false), style: DefaultStyle().WithFG(ColorCyan)})
	}
	if len(q.CNAMEs) > 0 {
		out = append(out, styledLine{text: "CNAMEs:    " + strings.Join(q.CNAMEs, " → "), style: plain})
	}
	for _, ans := range q.Answers {
		out = append(out, styledLine{text: fmt.Sprintf("  %-6s %-32s TTL=%ds", ans.Type, ans.Value, ans.TTL), style: DefaultStyle().WithFG(ColorGreen)})
	}
	if q.Error != "" {
		out = append(out, styledLine{text: "Error:     " + q.Error, style: DefaultStyle().WithFG(ColorHiRed)})
	}
	if len(q.PluginSteps) > 0 {
		out = append(out, sec(fmt.Sprintf("Plugin Steps (%d)", len(q.PluginSteps))))
		for _, step := range q.PluginSteps {
			kind := step.Stage
			if step.Type != "" && kind != "" {
				kind = step.Type + "/" + kind
			} else if step.Type != "" {
				kind = step.Type
			}
			var extras []string
			if step.Upstream != "" {
				extras = append(extras, "upstream="+step.Upstream)
			}
			out = appendTUIPluginStep(out, tuiPluginStep{
				InstanceID: step.InstanceID, Kind: kind, Action: step.Action, DurationMS: step.DurationMS,
				Outcome: step.Outcome, Rule: step.Rule, Reason: step.Reason, Error: step.Error,
				Extras: extras, Highlight: step.Action != "pass" && step.Action != "cache_miss" && step.Action != "observe",
				Attributes: step.Attributes, Events: step.Events,
			})
		}
	}
	return out
}

type tuiPluginStep struct {
	InstanceID, Kind, Action, Outcome, Rule, Reason, Error string
	DurationMS                                             float64
	Highlight                                              bool
	Extras                                                 []string
	Attributes                                             map[string]string
	HeaderDiffs                                            []api.L7HeaderDiff
	Events                                                 []api.PluginTraceEvent
}

func appendTUIPluginStep(out []styledLine, s tuiPluginStep) []styledLine {
	dim := DefaultStyle().WithFG(ColorGray)
	var extras []string
	if s.Outcome != "" {
		extras = append(extras, "outcome="+s.Outcome)
	}
	if s.Rule != "" {
		extras = append(extras, "rule="+s.Rule)
	}
	extras = append(extras, s.Extras...)
	if s.Error != "" {
		extras = append(extras, "err="+s.Error)
	}
	line := fmt.Sprintf("  %s [%s] %s (%.1fms)", s.InstanceID, s.Kind, s.Action, s.DurationMS)
	if len(extras) > 0 {
		line += " " + strings.Join(extras, " ")
	}
	st := DefaultStyle()
	if s.Error != "" || s.Action == "error" || s.Action == "abort" {
		st = st.WithFG(ColorHiRed)
	} else if s.Highlight {
		st = st.WithFG(ColorCyan)
	}
	out = append(out, styledLine{text: line, style: st})
	if s.Reason != "" {
		out = append(out, styledLine{text: "    reason: " + s.Reason, style: dim})
	}
	if attrStr := formatTUITraceAttrs(s.Attributes); attrStr != "" {
		out = append(out, styledLine{text: "    attrs: " + attrStr, style: dim})
	}
	for _, diff := range s.HeaderDiffs {
		out = append(out, styledLine{text: fmt.Sprintf("    %s %s header: %s", diff.Side, diff.Action, diff.Name), style: dim})
	}
	for _, ev := range s.Events {
		evLine := fmt.Sprintf("    event +%.1fms %s", ev.OffsetMS, ev.Name)
		if attrStr := formatTUITraceAttrs(ev.Attributes); attrStr != "" {
			evLine += " (" + attrStr + ")"
		}
		out = append(out, styledLine{text: evLine, style: DefaultStyle().WithFG(ColorYellow)})
	}
	return out
}

func formatTUIPluginTag(plugins []string, mutated, local bool) string {
	switch {
	case len(plugins) > 0 && mutated:
		return strings.Join(plugins, ",") + "*"
	case len(plugins) > 0 && local:
		return strings.Join(plugins, ",") + " (local)"
	case len(plugins) > 0:
		return strings.Join(plugins, ",")
	case local:
		return "local"
	case mutated:
		return "mutated"
	default:
		return "-"
	}
}

func formatTUITraceAttrs(attrs map[string]string) string {
	if len(attrs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(attrs))
	for _, key := range slices.Sorted(maps.Keys(attrs)) {
		parts = append(parts, key+"="+attrs[key])
	}
	return strings.Join(parts, ", ")
}

const maxTUIBodyPreviewBytes = 256 << 10

type l7BodyRenderCache struct {
	id        string
	body      *api.L7BodyResponse
	width     int
	reqLines  []string
	respLines []string
}

func formatBodySectionHeader(title string, p *api.L7BodyPayload, sec func(string) styledLine) styledLine {
	meta := fmt.Sprintf("%s, %d/%d B", p.Encoding, p.CapturedBytes, p.RawBytes)
	if p.ContentEncoding != "" {
		if p.Decoded {
			meta += ", " + p.ContentEncoding + " decoded"
		} else {
			meta += ", " + p.ContentEncoding
		}
	}
	return sec(fmt.Sprintf("%s (%s)", title, meta))
}

func bodyNoticeText(truncated bool, omitted string) string {
	switch {
	case omitted != "" && truncated:
		return fmt.Sprintf("Body truncated & omitted: %s", omitted)
	case omitted != "":
		return fmt.Sprintf("Body omitted: %s", omitted)
	case truncated:
		return "Captured body was truncated to fit max_body_bytes or memory budget."
	default:
		return ""
	}
}

func (a *App) cachedL7BodyLines(width int, isRequest bool) []string {
	wrapW := max(12, width-2)
	c := &a.l7BodyCache
	if c.id != a.inspL7ID || c.body != a.inspBody || c.width != wrapW {
		c.id = a.inspL7ID
		c.body = a.inspBody
		c.width = wrapW
		c.reqLines = nil
		c.respLines = nil
		if a.inspBody != nil {
			if a.inspBody.Request != nil {
				c.reqLines = wrapBodyPreview(a.inspBody.Request.Data, wrapW)
			}
			if a.inspBody.Response != nil {
				c.respLines = wrapBodyPreview(a.inspBody.Response.Data, wrapW)
			}
		}
	}
	if isRequest {
		return c.reqLines
	}
	return c.respLines
}

func wrapBodyPreview(raw string, wrapW int) []string {
	if raw == "" {
		return nil
	}
	capped := false
	preview := raw
	if len(preview) > maxTUIBodyPreviewBytes {
		cut := maxTUIBodyPreviewBytes
		// Avoid splitting a multi-byte UTF-8 rune at the preview cap.
		for cut > 0 && (preview[cut]&0xc0) == 0x80 {
			cut--
		}
		preview = preview[:cut]
		capped = true
	}
	clean := terminaltext.Plain(preview)
	var out []string
	var cur strings.Builder
	for rawLine := range strings.SplitSeq(clean, "\n") {
		if rawLine == "" {
			out = append(out, "  ")
			continue
		}
		cur.Reset()
		cur.WriteString("  ")
		col := 0
		for _, r := range rawLine {
			rw := runeDisplayWidth(r)
			if rw == 0 {
				continue
			}
			if col > 0 && col+rw > wrapW {
				out = append(out, cur.String())
				cur.Reset()
				cur.WriteString("  ")
				col = 0
			}
			cur.WriteRune(r)
			col += rw
		}
		out = append(out, cur.String())
	}
	if capped {
		out = append(out, fmt.Sprintf("  … preview capped at %s of %s (press 'W' to export full body)", fmtBytes(maxTUIBodyPreviewBytes), fmtBytes(uint64(len(raw)))))
	}
	return out
}
