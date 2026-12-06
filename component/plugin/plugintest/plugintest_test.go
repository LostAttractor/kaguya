// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugintest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	dns "github.com/miekg/dns"
)

func TestMemoryStorageContracts(t *testing.T) {
	store, ctx := NewMemoryStorage(), t.Context()
	if _, err := store.Get(ctx, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing Get err = %v, want fs.ErrNotExist", err)
	}
	if err := store.Put(ctx, "../bad", []byte("x")); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("invalid key Put err = %v, want fs.ErrInvalid", err)
	}
	if err := store.Put(ctx, "state.json", []byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "state.json")
	if err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("Get = %q, %v", got, err)
	}
	got[0] = 'X' // Mutating returned slice must not affect stored value.
	if again, err := store.Get(ctx, "state.json"); err != nil || string(again) != `{"ok":true}` {
		t.Fatalf("storage aliased caller slice: %q (%v)", again, err)
	}
	for range 2 {
		if err := store.Delete(ctx, "state.json"); err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
	}
}

func TestRunHTTPAndRunDNSCaptureTraceAndResponse(t *testing.T) {
	services := NewServices(t)
	inst := &plugin.Instance{
		HTTP: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			ex.Trace().SetRule("rewrite-body")
			ex.Trace().SetOutcome("rewritten")
			ex.Trace().SetAttr("client", ex.ClientID())
			ex.Trace().Event("before_upstream")
			resp, err := next(ctx, ex)
			if err != nil {
				return nil, err
			}
			if err := resp.Body().ReplaceBytes([]byte("rewritten")); err != nil {
				_ = resp.Close()
				return nil, err
			}
			services.Outcomes.Record("http", "rewritten")
			return resp, nil
		},
		DNS: func(ctx context.Context, ex *plugin.DNSExchange, next plugin.DNSHandler) (*plugin.DNSResponse, error) {
			ex.Trace().SetRule("dns-pass")
			ex.Trace().SetReason("no_match")
			return next(ctx, ex)
		},
	}

	ex := NewHTTPExchange(httptest.NewRequest(http.MethodGet, "https://api.example.test/v1", strings.NewReader("")), services.BodyMemory)
	httpRes, err := RunHTTP(t.Context(), inst, ex, func(_ context.Context, ex *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
		return ex.Respond(http.StatusOK, http.Header{"Content-Type": {"text/plain"}}, []byte("original"))
	})
	if err != nil || httpRes.StatusCode != http.StatusOK || string(httpRes.Body) != "rewritten" ||
		httpRes.Trace.Rule != "rewrite-body" || httpRes.Trace.Outcome != "rewritten" || len(httpRes.Trace.Events) != 1 ||
		services.BodyMemory.Status().Used != 0 {
		t.Fatalf("HTTPResult=%+v err=%v budget=%+v", httpRes, err, services.BodyMemory.Status())
	}

	dnsRes, err := RunDNS(t.Context(), inst, NewDNSExchange("example.test", dns.TypeA), nil)
	if err != nil || dnsRes.Message == nil || dnsRes.Trace.Rule != "dns-pass" || dnsRes.Trace.Reason != "no_match" {
		t.Fatalf("DNSResult=%+v err=%v", dnsRes, err)
	}
}

func TestRunHTTPCapturesStreamingBodyTraceEvents(t *testing.T) {
	services := NewServices(t)
	inst := &plugin.Instance{
		HTTP: func(ctx context.Context, ex *plugin.HTTPExchange, next plugin.HTTPHandler) (*plugin.HTTPResponse, error) {
			resp, err := next(ctx, ex)
			if err != nil {
				return nil, err
			}
			trace := ex.Trace()
			if _, err := resp.Body().Observe(1024, func([]byte) {
				trace.SetAttr("observed_len", "6")
				trace.Event("body_observed")
			}); err != nil {
				_ = resp.Close()
				return nil, err
			}
			if err := resp.Body().Transform(func(src io.ReadCloser) (io.ReadCloser, error) {
				return &traceTransformReader{src: src, trace: trace}, nil
			}); err != nil {
				_ = resp.Close()
				return nil, err
			}
			return resp, nil
		},
	}

	ex := NewHTTPExchange(httptest.NewRequest(http.MethodGet, "https://stream.example.test/data", http.NoBody), services.BodyMemory)
	res, err := RunHTTP(t.Context(), inst, ex, func(_ context.Context, ex *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
		return ex.Respond(http.StatusOK, nil, []byte("stream"))
	})
	if err != nil || string(res.Body) != "STREAM" || res.Trace.Outcome != "transformed" ||
		res.Trace.Attributes["observed_len"] != "6" || len(res.Trace.Events) != 2 {
		t.Fatalf("streaming result=%+v err=%v", res, err)
	}
}

type traceTransformReader struct {
	src   io.ReadCloser
	trace *plugin.TraceRecorder
	done  bool
}

func (r *traceTransformReader) Read(p []byte) (int, error) {
	n, err := r.src.Read(p)
	if n > 0 {
		copy(p[:n], bytes.ToUpper(p[:n]))
	}
	if err == io.EOF && !r.done {
		r.done = true
		r.trace.SetOutcome("transformed")
		r.trace.Event("stream_eof")
	}
	return n, err
}

func (r *traceTransformReader) Close() error { return r.src.Close() }
