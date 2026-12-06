// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package plugintest provides lightweight, daemon-free helpers for unit-testing
// Kaguya plugins, including in-memory storage, budgeted HTTP/DNS exchanges, and
// captured TraceSnapshot assertions.
package plugintest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
	dns "github.com/miekg/dns"
	"github.com/prometheus/client_golang/prometheus"
	logrus "github.com/sirupsen/logrus"
)

const (
	defaultBudgetBytes  = 16 << 20
	maxStorageValueSize = 8 << 20
)

func silentLogger() *logrus.Entry {
	l := logrus.New()
	l.SetOutput(io.Discard)
	return logrus.NewEntry(l).WithField("plugin_instance", "test")
}

// MemoryStorage is a concurrency-safe in-memory plugin.Storage matching host
// key validation, 8 MiB value limit, and fs.ErrNotExist / fs.ErrInvalid rules.
type MemoryStorage struct {
	mu     sync.RWMutex
	values map[string][]byte
}

// NewMemoryStorage creates an empty in-memory plugin.Storage.
func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{values: make(map[string][]byte)}
}

func checkStorageOp(ctx context.Context, key string) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if !validStorageKey(key) {
		return fs.ErrInvalid
	}
	return nil
}

func (s *MemoryStorage) Get(ctx context.Context, key string) ([]byte, error) {
	if err := checkStorageOp(ctx, key); err != nil {
		return nil, err
	}
	s.mu.RLock()
	val, ok := s.values[key]
	s.mu.RUnlock()
	if !ok {
		return nil, fs.ErrNotExist
	}
	return bytes.Clone(val), nil
}

func (s *MemoryStorage) Put(ctx context.Context, key string, value []byte) error {
	if err := checkStorageOp(ctx, key); err != nil {
		return err
	}
	if len(value) > maxStorageValueSize {
		return fs.ErrInvalid
	}
	s.mu.Lock()
	if s.values == nil {
		s.values = make(map[string][]byte)
	}
	s.values[key] = bytes.Clone(value)
	s.mu.Unlock()
	return nil
}

func (s *MemoryStorage) Delete(ctx context.Context, key string) error {
	if err := checkStorageOp(ctx, key); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.values, key)
	s.mu.Unlock()
	return nil
}

func validStorageKey(key string) bool {
	if len(key) == 0 || len(key) > 128 {
		return false
	}
	for i, c := range []byte(key) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if i == 0 || c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// NewServices constructs a ready-to-use RuntimeServices wired with a temporary
// BaseDir/DataDir, a 16 MiB BodyMemory budget, MemoryStorage, silent Logger,
// OutcomeRecorder, and private Prometheus Registry.
func NewServices(t testing.TB) plugin.RuntimeServices {
	t.Helper()
	baseDir := t.TempDir()
	return plugin.RuntimeServices{
		BaseDir:    baseDir,
		DataDir:    filepath.Join(baseDir, "plugins", "test"),
		Logger:     silentLogger(),
		HTTPClient: &http.Client{},
		BodyMemory: membuffer.NewBudget(defaultBudgetBytes),
		Storage:    NewMemoryStorage(),
		Metrics:    prometheus.NewRegistry(),
		Outcomes:   plugin.NewOutcomeRecorder(),
	}
}

// NewHTTPExchange constructs a managed HTTPExchange from req with an active
// TraceRecorder and derived Flow metadata (defaulting to a 16 MiB budget).
func NewHTTPExchange(req *http.Request, budget *membuffer.Budget) *plugin.HTTPExchange {
	if req == nil {
		req, _ = http.NewRequest(http.MethodGet, "https://example.test/", http.NoBody)
	}
	if budget == nil {
		budget = membuffer.NewBudget(defaultBudgetBytes)
	}
	host := req.Host
	if host == "" && req.URL != nil {
		host = req.URL.Host
	}
	flowHost := host
	var port uint16 = 443
	if req.URL != nil && req.URL.Scheme == "http" {
		port = 80
	}
	if h, p, err := net.SplitHostPort(host); err == nil {
		flowHost = h
		if parsed, err := strconv.ParseUint(p, 10, 16); err == nil && parsed > 0 {
			port = uint16(parsed)
		}
	}
	ex := &plugin.HTTPExchange{
		Request:      plugin.NewHTTPRequest(req, budget),
		Client:       &http.Client{},
		Flow:         plugin.Flow{Host: flowHost, Port: port, SourceOrigin: plugin.SourceLocal},
		ConnectionID: "test-conn",
		RequestID:    "test-req",
	}
	return ex.WithStep(flowHost, silentLogger(), plugin.NewTraceRecorder())
}

// HTTPResult holds the sealed wire response and captured TraceSnapshot from RunHTTP.
type HTTPResult struct {
	StatusCode int
	Header     http.Header
	Trailer    http.Header
	Body       []byte
	Delivery   plugin.Delivery
	Trace      plugin.TraceSnapshot
}

// RunHTTP executes inst's HTTP middleware (HTTP or BindHTTP) against ex and
// upstream, capturing both the final HTTP response and TraceSnapshot.
func RunHTTP(ctx context.Context, inst *plugin.Instance, ex *plugin.HTTPExchange, upstream plugin.HTTPHandler) (*HTTPResult, error) {
	if ex == nil {
		return nil, errors.New("plugintest: HTTPExchange is required")
	}
	ctx = cmp.Or(ctx, context.Background())
	if !ex.Tracing() {
		ex = ex.WithStep(ex.MatchedScope, nil, plugin.NewTraceRecorder())
	}
	if upstream == nil {
		upstream = func(_ context.Context, ex *plugin.HTTPExchange) (*plugin.HTTPResponse, error) {
			return ex.Respond(http.StatusOK, nil, nil)
		}
	}
	var resp *plugin.HTTPResponse
	var err error
	if mw := inst.HTTPMiddlewareFor(ex.Flow); mw != nil {
		resp, err = mw(ctx, ex, upstream)
	} else {
		resp, err = upstream(ctx, ex)
	}
	if err != nil {
		if resp != nil {
			_ = resp.Close()
		}
		return &HTTPResult{Trace: ex.Trace().Snapshot()}, err
	}
	if resp == nil {
		return &HTTPResult{Trace: ex.Trace().Snapshot()}, errors.New("plugintest: handler returned nil response")
	}
	defer resp.Close()
	wire, delivery, err := plugin.TakeHTTPResponse(resp)
	if err != nil {
		return &HTTPResult{Trace: ex.Trace().Snapshot()}, err
	}
	body, readErr := io.ReadAll(wire.Body)
	closeErr := wire.Body.Close()
	return &HTTPResult{
		StatusCode: wire.StatusCode,
		Header:     wire.Header.Clone(),
		Trailer:    wire.Trailer.Clone(),
		Body:       body,
		Delivery:   delivery,
		Trace:      ex.Trace().Snapshot(),
	}, errors.Join(readErr, closeErr)
}

// NewDNSExchange constructs a DNSExchange for a single standard query with an active TraceRecorder.
func NewDNSExchange(qname string, qtype uint16) *plugin.DNSExchange {
	msg := new(dns.Msg).SetQuestion(dns.Fqdn(qname), qtype)
	return plugin.NewDNSExchange(plugin.DNSRequest{
		DNSPacket:           plugin.DNSMessage(msg),
		Network:             "udp",
		Source:              netip.MustParseAddrPort("127.0.0.1:53000"),
		OriginalDestination: netip.MustParseAddrPort("127.0.0.1:53"),
		Destination:         netip.MustParseAddrPort("127.0.0.1:53"),
		SourceOrigin:        plugin.SourceLocal,
	}, plugin.DNSExchangeOptions{
		Logger: silentLogger(),
		Trace:  plugin.NewTraceRecorder(),
	})
}

// DNSResult holds the DNSResponse, decoded dns.Msg copy, and captured TraceSnapshot from RunDNS.
type DNSResult struct {
	Response *plugin.DNSResponse
	Message  *dns.Msg
	Trace    plugin.TraceSnapshot
}

// RunDNS executes inst's DNS middleware against ex and upstream, capturing the response and TraceSnapshot.
func RunDNS(ctx context.Context, inst *plugin.Instance, ex *plugin.DNSExchange, upstream plugin.DNSHandler) (*DNSResult, error) {
	if ex == nil {
		return nil, errors.New("plugintest: DNSExchange is required")
	}
	ctx = cmp.Or(ctx, context.Background())
	if !ex.Tracing() {
		ex = ex.WithStep(nil, plugin.NewTraceRecorder())
	}
	if upstream == nil {
		upstream = func(_ context.Context, ex *plugin.DNSExchange) (*plugin.DNSResponse, error) {
			return &plugin.DNSResponse{
				DNSPacket: plugin.DNSMessage(new(dns.Msg).SetReply(ex.MessageCopy())),
				Origin:    "test-upstream",
			}, nil
		}
	}
	var resp *plugin.DNSResponse
	var err error
	if inst != nil && inst.DNS != nil {
		resp, err = inst.DNS(ctx, ex, upstream)
	} else {
		resp, err = upstream(ctx, ex)
	}
	res := &DNSResult{Response: resp, Trace: ex.Trace().Snapshot()}
	if resp != nil {
		res.Message = resp.MessageCopy()
	}
	return res, err
}
