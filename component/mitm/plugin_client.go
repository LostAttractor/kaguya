// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package mitm

import (
	"cmp"
	"net/http"
	"strconv"
	"time"

	"github.com/LostAttractor/kaguya/common/resource"
	"github.com/LostAttractor/kaguya/component/plugin"
	logrus "github.com/sirupsen/logrus"
)

func wrapPluginHTTPClient(base *http.Client, instanceID string, logger *logrus.Entry, trace *plugin.TraceRecorder) *http.Client {
	if base == nil {
		return base
	}
	rt := base.Transport
	previous, attributed := rt.(interface{ underlyingTransport() http.RoundTripper })
	if attributed {
		rt = previous.underlyingTransport()
	}
	traceEnabled := instanceID != "" && (trace.Enabled() || logger != nil && logger.Logger.IsLevelEnabled(logrus.TraceLevel))
	if !traceEnabled && !attributed {
		return base
	}
	copied := *base
	if !traceEnabled {
		copied.Transport = rt
		return &copied
	}
	rt = cmp.Or(rt, http.DefaultTransport)
	core := attributedTransport{base: rt, instanceID: instanceID, logger: logger, trace: trace}
	_, hasPolicy := rt.(plugin.PolicyTransport)
	_, hasInsecure := rt.(plugin.InsecureTransport)
	switch {
	case hasPolicy && hasInsecure:
		copied.Transport = attributedFullTransport{attributedPolicyTransport{core}}
	case hasPolicy:
		copied.Transport = attributedPolicyTransport{core}
	case hasInsecure:
		copied.Transport = attributedInsecureTransport{core}
	default:
		copied.Transport = core
	}
	return &copied
}

type attributedTransport struct {
	base       http.RoundTripper
	instanceID string
	logger     *logrus.Entry
	trace      *plugin.TraceRecorder
}

func (t attributedTransport) underlyingTransport() http.RoundTripper { return t.base }

func (t attributedTransport) do(r *http.Request, fn func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	started := time.Now()
	resp, err := fn(r)
	t.record(r, resp, err, time.Since(started))
	return resp, err
}

func (t attributedTransport) record(r *http.Request, resp *http.Response, err error, dur time.Duration) {
	var method, host string
	if r != nil {
		method = r.Method
		if r.URL != nil {
			host = r.URL.Host
		}
	}
	ms := durationMS(dur)
	if t.trace.Enabled() {
		attrs := []plugin.TraceAttr{
			{Key: "method", Value: method},
			{Key: "host", Value: host},
			{Key: "duration_ms", Value: strconv.FormatFloat(ms, 'f', 1, 64)},
		}
		if resp != nil {
			attrs = append(attrs, plugin.TraceAttr{Key: "status", Value: strconv.Itoa(resp.StatusCode)})
		}
		if err != nil {
			attrs = append(attrs, plugin.TraceAttr{Key: "error", Value: resource.RedactError(err).Error()})
		}
		t.trace.Event("aux_http", attrs...)
	}
	if t.logger != nil && t.logger.Logger.IsLevelEnabled(logrus.TraceLevel) {
		fields := logrus.Fields{"event": "plugin_aux_http", "plugin_instance": t.instanceID, "method": method, "host": host, "elapsed_ms": ms}
		if resp != nil {
			fields["status"] = resp.StatusCode
		}
		entry := t.logger.WithFields(fields)
		if err != nil {
			entry = entry.WithError(resource.RedactError(err))
		}
		entry.Trace("Plugin auxiliary HTTP request")
	}
}

func (t attributedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.do(r, t.base.RoundTrip)
}

type attributedPolicyTransport struct{ attributedTransport }
type attributedInsecureTransport struct{ attributedTransport }
type attributedFullTransport struct{ attributedPolicyTransport }

func (t attributedPolicyTransport) RoundTripPolicy(r *http.Request, policy string) (*http.Response, error) {
	return t.do(r, func(req *http.Request) (*http.Response, error) {
		return t.base.(plugin.PolicyTransport).RoundTripPolicy(req, policy)
	})
}

func (t attributedInsecureTransport) RoundTripInsecure(r *http.Request) (*http.Response, error) {
	return t.do(r, t.base.(plugin.InsecureTransport).RoundTripInsecure)
}

func (t attributedFullTransport) RoundTripInsecure(r *http.Request) (*http.Response, error) {
	return t.do(r, t.base.(plugin.InsecureTransport).RoundTripInsecure)
}

// --- Zero-allocation HTTP mutation fingerprints for inactive-inspect Stats ---

type lightReqSnap struct {
	method, scheme, urlHost, path, rawQuery, host string
	contentLength                                 int64
	headerHash, bodyRev                           uint64
}

type lightRespSnap struct {
	status              int
	contentLength       int64
	headerHash, bodyRev uint64
}

func captureLightReq(req *plugin.HTTPRequest) lightReqSnap {
	if req == nil || req.Head == nil {
		return lightReqSnap{}
	}
	h := req.Head
	rev, _ := req.Body().Mutation()
	s := lightReqSnap{method: h.Method, host: h.Host, contentLength: h.ContentLength, headerHash: hashHeader(h.Header), bodyRev: rev}
	if u := h.URL; u != nil {
		s.scheme, s.urlHost, s.path, s.rawQuery = u.Scheme, u.Host, u.Path, u.RawQuery
	}
	return s
}

func captureLightResp(resp *plugin.HTTPResponse) lightRespSnap {
	if resp == nil || resp.Head == nil {
		return lightRespSnap{}
	}
	rev, _ := resp.Body().Mutation()
	return lightRespSnap{status: resp.Head.StatusCode, contentLength: resp.Head.ContentLength, headerHash: hashHeader(resp.Head.Header), bodyRev: rev}
}

func fnv1aStr(h uint64, s string, sep byte) uint64 {
	for i := range len(s) {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return (h ^ uint64(sep)) * 1099511628211
}

// hashHeader computes an allocation-free, order-independent FNV-1a XOR hash of h.
func hashHeader(h http.Header) uint64 {
	var sum uint64
	for k, vals := range h {
		entry := fnv1aStr(14695981039346656037, k, 0xff)
		for _, v := range vals {
			entry = fnv1aStr(entry, v, 0xfe)
		}
		sum ^= entry
	}
	return sum
}
