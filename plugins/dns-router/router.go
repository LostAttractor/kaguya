// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package dnsrouter implements request/response DNS routing and upstream
// transports as an optional kaguya plugin. Responses are never cached here.
package dnsrouter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LostAttractor/kaguya/common/assets"
	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/component/routing"
	"github.com/LostAttractor/kaguya/config"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
	"github.com/LostAttractor/kaguya/pkg/dnswire"
	outboundcommon "github.com/LostAttractor/kaguya/pkg/outbound/common"
	"github.com/LostAttractor/kaguya/pkg/outbound/happyeyeballs"
	"github.com/LostAttractor/kaguya/pkg/proxylink"
	policy "github.com/LostAttractor/kaguya/plugins/dns-router/policy"
	"github.com/LostAttractor/kaguya/plugins/dns-router/transport"
	dns "github.com/miekg/dns"
)

var Plugin = plugin.Definition{Configure: Configure}

// Report is the JSON-serializable status snapshot returned by (*Router).Report.
type Report struct {
	Upstreams       []string `json:"upstreams,omitempty"`
	IPVersionPrefer int      `json:"ipversion_prefer,omitzero"`
	RequestRules    int      `json:"request_rules"`
	ResponseRules   int      `json:"response_rules"`
}

type Router struct {
	policy          *policy.Dns
	prefer          uint16
	ipVersionPrefer int
	requestRules    int
	responseRules   int
	interfaces      plugin.InterfaceScope
	metrics         *routerMetrics
	outcomes        *plugin.OutcomeRecorder
	upstreamNames   []string
	tlsKeyLog       plugin.TLSKeyLogService
}

func parseSettings(spec plugin.Spec) (policy.Config, uint16, error) {
	conf := policy.Config{}
	var upstreams []string
	if err := plugin.DecodeSettingsFields(spec.Config, map[string]any{
		"ipversion_prefer": &conf.IPVersionPrefer,
		"upstream":         &upstreams,
		"routing": func(section *config_parser.Section) error {
			return plugin.DecodeSettingsFields(section, map[string]any{
				"request": func(section *config_parser.Section) error {
					return decodeRoutingSettings(section, &conf.Routing.Request.Rules, &conf.Routing.Request.Fallback)
				},
				"response": func(section *config_parser.Section) error {
					return decodeRoutingSettings(section, &conf.Routing.Response.Rules, &conf.Routing.Response.Fallback)
				},
			})
		},
	}); err != nil {
		return conf, 0, err
	}
	for _, value := range upstreams {
		conf.Upstream = append(conf.Upstream, config.KeyableString(value))
	}
	if conf.Routing.Request.Fallback == nil {
		conf.Routing.Request.Fallback = &config_parser.Function{Name: "asis"}
	}
	if conf.Routing.Response.Fallback == nil {
		conf.Routing.Response.Fallback = &config_parser.Function{Name: "accept"}
	}
	var prefer uint16
	switch conf.IPVersionPrefer {
	case 0:
	case 4:
		prefer = dns.TypeA
	case 6:
		prefer = dns.TypeAAAA
	default:
		return conf, 0, errors.New("ipversion_prefer must be 0, 4 or 6")
	}
	for _, upstream := range conf.Upstream {
		name, link := proxylink.SplitTag(string(upstream))
		if name == "" {
			return conf, 0, errors.New("DNS upstream requires a tag")
		}
		raw, err := url.Parse(link)
		if err != nil {
			return conf, 0, fmt.Errorf("upstream %q: invalid URL", name)
		}
		if _, _, _, _, err := policy.ParseRawUpstream(raw); err != nil {
			return conf, 0, fmt.Errorf("upstream %q: invalid transport, host or port", name)
		}
	}
	return conf, prefer, policy.Validate(&conf)
}

func decodeRoutingSettings(section *config_parser.Section, rules *[]*config_parser.RoutingRule, fallback **config_parser.Function) error {
	return plugin.DecodeSettingsFields(section, map[string]any{
		"_": rules,
		"fallback": func(param *config_parser.Param) error {
			function, err := config.ParseFunctionParam(param)
			if err != nil {
				return err
			}
			*fallback = function
			return nil
		},
	})
}

func Configure(spec plugin.Spec) (plugin.Configured, error) {
	conf, prefer, err := parseSettings(spec)
	if err != nil {
		return plugin.Configured{}, err
	}
	return plugin.WithResources(plugin.ResourceOptions{
		Config: conf,
		Prepare: func(ctx context.Context, services plugin.ResourceServices) (plugin.Prepared, error) {
			expanded, err := expandRules(ctx, conf, services.BaseDir)
			if err != nil {
				return plugin.Prepared{}, err
			}
			// Geodata contents enter the reuse identity as a digest of the expanded
			// rules; the host retains only the parsed configuration for comparison.
			digest := sha256.New()
			for _, rules := range [][]*config_parser.RoutingRule{expanded.Routing.Request.Rules, expanded.Routing.Response.Rules} {
				for _, rule := range rules {
					digest.Write([]byte(rule.String(false, true, true) + "\n"))
				}
				digest.Write([]byte{0})
			}
			return plugin.Prepared{
				Key:  hex.EncodeToString(digest.Sum(nil)),
				Plan: dnsPlan(),
				Build: func(_ context.Context, services plugin.RuntimeServices) (*plugin.Instance, error) {
					return buildRouter(expanded, prefer, services)
				},
			}, nil
		},
	}), nil
}

func expandRules(ctx context.Context, conf policy.Config, baseDir string) (policy.Config, error) {
	reader := routing.NewDatReaderOptimizer(ctx, assets.NewLocationFinder([]string{baseDir}))
	var err error
	conf.Routing.Request.Rules, err = routing.ApplyRulesOptimizers(conf.Routing.Request.Rules, &routing.AliasOptimizer{}, reader, &routing.MergeAndSortRulesOptimizer{}, &routing.DeduplicateParamsOptimizer{})
	if err != nil {
		return conf, err
	}
	conf.Routing.Response.Rules, err = routing.ApplyRulesOptimizers(conf.Routing.Response.Rules, reader, &routing.MergeAndSortRulesOptimizer{}, &routing.DeduplicateParamsOptimizer{})
	return conf, err
}

func buildRouter(conf policy.Config, prefer uint16, services plugin.RuntimeServices) (*plugin.Instance, error) {
	var interfaces plugin.InterfaceScope
	if services.Interfaces != nil {
		interfaces = services.Interfaces.NewScope()
	}
	r := &Router{
		prefer:          prefer,
		ipVersionPrefer: conf.IPVersionPrefer,
		requestRules:    len(conf.Routing.Request.Rules),
		responseRules:   len(conf.Routing.Response.Rules),
		interfaces:      interfaces,
		metrics:         newRouterMetrics(),
		outcomes:        services.Outcomes,
		tlsKeyLog:       services.TLSKeyLog,
	}
	p, err := policy.New(&conf, conf.Routing.Request.Rules, conf.Routing.Response.Rules, &policy.NewOption{InterfaceManager: r.interfaces})
	if err != nil {
		return nil, errors.Join(err, r.Close())
	}
	if err := p.CheckUpstreamsFormat(); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	r.policy = p
	for _, upstream := range conf.Upstream {
		name, _ := proxylink.SplitTag(string(upstream))
		r.upstreamNames = append(r.upstreamNames, name)
	}
	return &plugin.Instance{
		DNS:         r.HandleDNS,
		DNSResolver: r.ResolveDNS,
		ExplainDNS:  r.ExplainDNS,
		Report:      r.Report,
		Health:      r.Health,
		Metrics:     r.metrics,
		Close:       r.Close,
		State:       r,
	}, nil
}

func (r *Router) Report() any {
	return Report{
		Upstreams:       slices.Clone(r.upstreamNames),
		IPVersionPrefer: r.ipVersionPrefer,
		RequestRules:    r.requestRules,
		ResponseRules:   r.responseRules,
	}
}

func (r *Router) Health() plugin.HealthStatus {
	return plugin.Healthy()
}

func (r *Router) Close() error {
	if r.interfaces != nil {
		return r.interfaces.Close()
	}
	return nil
}

func dnsPlan() plugin.Plan { return plugin.Plan{DNS: []plugin.DNSScope{{}}} }

func (r *Router) keyLogWriter(upstream *policy.Upstream) io.Writer {
	if r.tlsKeyLog == nil {
		return nil
	}
	switch upstream.Scheme {
	case policy.UpstreamScheme_TLS, policy.UpstreamScheme_HTTPS, policy.UpstreamScheme_H3, policy.UpstreamScheme_QUIC:
		return outboundcommon.KeyLogWriterForHost(r.tlsKeyLog.KeyLogWriter("dns_upstream"), upstream.Hostname)
	}
	return nil
}

func (r *Router) ResolveDNS(ctx context.Context, request *plugin.DNSExchange, servers []string) (_ *plugin.DNSResponse, err error) {
	defer func(parent context.Context, started time.Time) {
		r.metrics.request(parent, "resolver", false, err, started)
		outcome := "success"
		if err != nil {
			outcome = "error"
		}
		r.outcomes.Record("resolver", outcome)
	}(ctx, time.Now())
	tr := request.Trace()
	tr.SetRule("explicit_resolver")
	if tr.Enabled() {
		tr.SetAttr("servers", strings.Join(servers, ","))
	}
	resp, err := plugin.RaceDNSServers(ctx, request, servers, func(ctx context.Context, query *plugin.DNSExchange, server string) (*plugin.DNSResponse, error) {
		if !strings.Contains(server, "://") {
			server = "udp://" + server
		}
		raw, err := url.Parse(server)
		if err != nil {
			return nil, err
		}
		upstream, err := policy.NewUpstream(ctx, raw)
		if err != nil {
			return nil, err
		}
		return r.exchange(ctx, query, upstream, "explicit", "explicit")
	})
	if err != nil {
		tr.SetOutcome("error")
		tr.SetReason("resolver_failed")
	} else {
		tr.SetOutcome("resolved")
		tr.SetReason("explicit_server")
		if resp != nil {
			if resp.Origin != "" {
				tr.SetAttr("upstream", resp.Origin)
			}
			if resp.Outbound != "" {
				tr.SetAttr("outbound", resp.Outbound)
			}
		}
	}
	return resp, err
}

func (r *Router) HandleDNS(ctx context.Context, request *plugin.DNSExchange, next plugin.DNSHandler) (response *plugin.DNSResponse, err error) {
	bypass := false
	defer func(started time.Time) { r.metrics.request(ctx, "middleware", bypass, err, started) }(time.Now())
	// An earlier plugin's explicit server assignment takes precedence over
	// general upstream policy, but still uses the ordinary routed dial service.
	if !request.Replayable() || request.ServerAssigned {
		bypass = true
		r.outcomes.Record("request", "bypass")
		reason := "not_replayable"
		if request.ServerAssigned {
			reason = "server_assigned"
		}
		tr := request.Trace()
		tr.SetOutcome("bypass")
		tr.SetReason(reason)
		return next(ctx, request)
	}
	query := request.MessageCopy()
	q := query.Question[0]
	if r.prefer == 0 || q.Qtype == r.prefer || q.Qtype != dns.TypeA && q.Qtype != dns.TypeAAAA {
		return r.resolve(ctx, request, next, "query")
	}
	preferred := request.Fork()
	query.Question[0].Qtype = r.prefer
	preferred.DNSPacket = plugin.DNSMessage(query)
	probeCtx, cancelProbe := context.WithTimeout(ctx, partialBudget(ctx))
	defer cancelProbe()
	var probe *plugin.DNSResponse
	var probeErr error
	var wg sync.WaitGroup
	wg.Go(func() { probe, probeErr = r.resolve(probeCtx, preferred, next, "probe") })
	response, err = r.resolve(ctx, request, next, "query")
	if err != nil {
		cancelProbe()
	}
	wg.Wait()
	message := responseMessage(preferred, probe)
	respMsg := responseMessage(request, response)
	if err == nil && probeErr == nil && message != nil && !message.Truncated && message.Rcode == dns.RcodeSuccess &&
		respMsg != nil && respMsg.Rcode == dns.RcodeSuccess &&
		(len(respMsg.Answer) > 0 || !slices.ContainsFunc(respMsg.Ns, func(rr dns.RR) bool { return rr.Header().Rrtype == dns.TypeSOA })) {
		for _, rr := range message.Answer {
			if rr.Header().Rrtype == r.prefer {
				family := "ipv6"
				if q.Qtype == dns.TypeA {
					family = "ipv4"
				}
				if r.metrics != nil {
					r.metrics.suppressions.WithLabelValues(family).Inc()
				}
				r.outcomes.Record("family_suppression", family)
				tr := request.Trace()
				tr.SetOutcome("suppressed")
				tr.SetReason("preferred_family_available")
				tr.SetAttr("suppressed_family", family)
				tr.Event("dns_family_suppressed", plugin.TraceAttr{Key: "family", Value: family})
				return emptyResponse(request), nil
			}
		}
	}
	return response, err
}

// Optional work leaves time for the requested answer or the next transport.
func partialBudget(ctx context.Context) time.Duration {
	budget := consts.DefaultDNSRetryInterval
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	return budget
}

// Policy operates on a private, correlated view. Header-only errors borrow the
// request question for matching; accepting them still returns the original wire.
// Invalid/uncorrelated asis frames remain transparent and cannot drive policy.
func responseMessage(request *plugin.DNSExchange, response *plugin.DNSResponse) *dns.Msg {
	if response == nil {
		return nil
	}
	message := response.MessageCopy()
	query := request.MessageCopy()
	if message == nil || query == nil {
		return nil
	}
	if dnswire.ValidateResponseAllowEmptyQuestion(query, message, query.Id) != nil {
		return nil
	}
	return message
}

func emptyResponse(request *plugin.DNSExchange) *plugin.DNSResponse {
	m := new(dns.Msg).SetReply(request.MessageCopy())
	m.RecursionAvailable = true
	return &plugin.DNSResponse{DNSPacket: plugin.DNSMessage(m), ReceivedAt: time.Now(), Origin: "dns-router:reject"}
}

func (r *Router) resolve(ctx context.Context, request *plugin.DNSExchange, next plugin.DNSHandler, purpose string) (*plugin.DNSResponse, error) {
	q := request.MessageCopy().Question[0]
	index, err := r.policy.RequestSelect(q.Name, q.Qtype, request.Interface, request.OriginalDestination.Addr(), request.Source.Addr())
	if err != nil {
		return nil, err
	}
	var tr *plugin.TraceRecorder
	if purpose == "query" {
		tr = request.Trace()
	}
	recordDecision := func(stage, decision string) {
		r.metrics.decision(stage, decision, purpose)
		if purpose == "query" {
			r.outcomes.Record(stage, decision)
		}
	}
	if index == policy.DnsRequestOutboundIndex_Reject {
		recordDecision("request", "reject")
		tr.SetRule("request_policy")
		tr.SetOutcome("reject")
		tr.SetReason("request_policy_reject")
		return emptyResponse(request), nil
	}
	if index == policy.DnsRequestOutboundIndex_AsIs {
		recordDecision("request", "asis")
		tr.SetRule("request_policy:asis")
		tr.SetOutcome("asis")
		tr.SetReason("request_policy_asis")
	} else {
		recordDecision("request", "upstream")
		if tr.Enabled() {
			name := r.upstreamNames[int(index)]
			tr.SetRule("request_policy:" + name)
			tr.SetAttr("upstream", name)
		}
	}
	for range policy.MaxDnsLookupDepth {
		var response *plugin.DNSResponse
		if index == policy.DnsRequestOutboundIndex_AsIs {
			response, err = next(ctx, request)
		} else {
			var upstream *policy.Upstream
			upstream, err = r.policy.GetUpstream(ctx, index)
			if err == nil {
				response, err = r.exchange(ctx, request, upstream, r.upstreamNames[int(index)], purpose)
			}
		}
		if err != nil || response == nil {
			return response, err
		}
		message := responseMessage(request, response)
		if message == nil {
			return response, nil
		}
		selected, err := r.policy.ResponseSelect(message, index)
		if err != nil {
			return nil, err
		}
		switch selected {
		case policy.DnsResponseOutboundIndex_Accept:
			recordDecision("response", "accept")
			tr.SetOutcome("accept")
			tr.SetReason("response_policy_accept")
			if response.Outbound != "" {
				tr.SetAttr("outbound", response.Outbound)
			}
			if response.Protocol != "" {
				tr.SetAttr("protocol", response.Protocol)
			}
			return response, nil
		case policy.DnsResponseOutboundIndex_Reject:
			recordDecision("response", "reject")
			tr.SetOutcome("reject")
			tr.SetReason("response_policy_reject")
			tr.Event("dns_response_rejected")
			return emptyResponse(request), nil
		default:
			recordDecision("response", "reroute")
			index = policy.DnsRequestOutboundIndex(selected)
			if tr.Enabled() {
				nextName := "asis"
				if int(index) >= 0 && int(index) < len(r.upstreamNames) {
					nextName = r.upstreamNames[int(index)]
				}
				tr.SetAttr("upstream", nextName)
				tr.Event("dns_response_reroute", plugin.TraceAttr{Key: "upstream", Value: nextName})
			}
		}
	}
	return nil, errors.New("DNS response routing exceeded lookup depth")
}

type requestDialer struct {
	request  *plugin.DNSExchange
	hostname string
}

func (d requestDialer) DialContext(ctx context.Context, network, target string) (net.Conn, error) {
	return d.request.DialContext(ctx, network, target, d.hostname)
}
func (d requestDialer) ListenPacket(ctx context.Context, target string) (net.PacketConn, error) {
	return d.request.ListenPacket(ctx, target, d.hostname)
}

func (r *Router) exchange(ctx context.Context, request *plugin.DNSExchange, upstream *policy.Upstream, name, purpose string) (*plugin.DNSResponse, error) {
	query := request.UpstreamQuery()
	protocols := upstream.Protocols()
	var tr *plugin.TraceRecorder
	if purpose != "probe" {
		tr = request.Trace()
	}
	// Answer cache hits without resolving a hostname upstream again: the race
	// below looks up the same preferred candidate first.
	if known := upstream.KnownAddresses(); upstream.Ip46 == nil && len(known) != 0 {
		if prepared, err := query.Prepare(ctx, upstream.Target(known[0], protocols[0])); err == nil {
			if response := prepared.Lookup(); response != nil {
				query.Finish(response)
				tr.Event("dns_upstream_cache_hit", plugin.TraceAttr{Key: "upstream", Value: name})
				return response, nil
			}
		}
	}
	response, err := happyeyeballs.Race(ctx, upstream.Addresses, func(ctx context.Context, ip netip.Addr) (*plugin.DNSResponse, error) {
		message := request.MessageCopy()
		target := netip.AddrPortFrom(ip, upstream.Port)
		var truncated *plugin.DNSResponse
		var last error
		for i, protocol := range protocols {
			operation, cancel := ctx, context.CancelFunc(func() {})
			if i+1 < len(protocols) {
				operation, cancel = context.WithTimeout(ctx, partialBudget(ctx))
			}
			// Prepare each transport after the previous one's I/O, so routing
			// changes take effect. A cached answer for its route skips the I/O.
			prepared, err := query.Prepare(operation, upstream.Target(ip, protocol))
			var response *plugin.DNSResponse
			if err == nil {
				response, err = prepared.Exchange(operation, func(ctx context.Context, prepared *plugin.DNSExchange) (*plugin.DNSResponse, error) {
					started := time.Now()
					ctx = transport.WithTLSKeyLog(ctx, r.keyLogWriter(upstream))
					message, err := transport.Exchange(ctx, upstream, requestDialer{prepared, upstream.Hostname}, target, string(protocol), message)
					r.metrics.attempt(ctx, name, upstream.TransportName(protocol), purpose, err, message != nil && message.Truncated, started)
					if err != nil {
						return nil, err
					}
					return &plugin.DNSResponse{
						DNSPacket: plugin.DNSMessage(message), ReceivedAt: time.Now(), Origin: upstream.String(),
						Protocol: prepared.UpstreamProtocol, Outbound: prepared.Outbound,
					}, nil
				})
			}
			cancel()
			if err == nil {
				msg := response.MessageCopy()
				if msg == nil || !msg.Truncated || i+1 == len(protocols) {
					return response, nil
				}
				truncated = response
				tr.Event("dns_transport_fallback",
					plugin.TraceAttr{Key: "upstream", Value: name},
					plugin.TraceAttr{Key: "protocol", Value: string(protocol)},
					plugin.TraceAttr{Key: "reason", Value: "truncated"},
				)
			} else {
				last = err
				if i+1 < len(protocols) {
					tr.Event("dns_transport_fallback",
						plugin.TraceAttr{Key: "upstream", Value: name},
						plugin.TraceAttr{Key: "protocol", Value: string(protocol)},
						plugin.TraceAttr{Key: "reason", Value: "error"},
					)
				}
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		if truncated != nil {
			return truncated, nil
		}
		return nil, last
	}, nil)
	query.Finish(response)
	if err != nil {
		return nil, fmt.Errorf("DNS exchange with %s: %w", upstream, err)
	}
	return response, nil
}
