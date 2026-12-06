// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LostAttractor/kaguya/pkg/membuffer"
	logrus "github.com/sirupsen/logrus"
)

type Delivery uint8

const (
	DeliveryDefault Delivery = iota
	DeliveryStreaming
)

// HTTPExchange belongs to one synchronous HTTP middleware invocation.
// Background work must copy required data instead of retaining the exchange,
// request, body, or response.
type HTTPExchange struct {
	Request      *HTTPRequest
	Client       *http.Client
	Flow         Flow
	ConnectionID string
	RequestID    string
	MatchedScope string

	logger *logrus.Entry
	trace  *TraceRecorder
}

// WithStep returns a shallow copy of e bound to one plugin step's matched scope,
// pre-scoped logger, and optional trace recorder, sharing Request/Client/Flow.
func (e *HTTPExchange) WithStep(matchedScope string, logger *logrus.Entry, trace *TraceRecorder) *HTTPExchange {
	if e == nil {
		return nil
	}
	next := new(*e)
	next.MatchedScope = matchedScope
	if logger != nil {
		next.logger = logger
	}
	next.trace = trace
	return next
}

// Logger returns a non-nil logger entry bound with plugin_instance (when set
// by the host) plus connection_id and request_id attached lazily on call.
func (e *HTTPExchange) Logger() *logrus.Entry {
	var entry *logrus.Entry
	if e != nil {
		entry = e.logger
	}
	if entry == nil {
		entry = logrus.NewEntry(logrus.StandardLogger())
	}
	if e == nil {
		return entry
	}
	var fields logrus.Fields
	for _, kv := range [2][2]string{{"connection_id", e.ConnectionID}, {"request_id", e.RequestID}} {
		if kv[1] != "" {
			if _, ok := entry.Data[kv[0]]; !ok {
				if fields == nil {
					fields = make(logrus.Fields, 2)
				}
				fields[kv[0]] = kv[1]
			}
		}
	}
	if len(fields) != 0 {
		return entry.WithFields(fields)
	}
	return entry
}

// Trace returns the per-step TraceRecorder, or nil (a safe zero-alloc no-op)
// when live inspection is inactive.
func (e *HTTPExchange) Trace() *TraceRecorder {
	if e == nil {
		return nil
	}
	return e.trace
}

// Tracing reports whether live trace recording is active for this step.
func (e *HTTPExchange) Tracing() bool {
	return e != nil && e.trace.Enabled()
}

// ClientID returns a stable client identifier preferring verified SourceMAC,
// falling back to unmapped Flow.Source IP, then Request.Head.RemoteAddr IP/host.
func (e *HTTPExchange) ClientID() string {
	if e == nil {
		return ""
	}
	if id := clientIDFromAddr(e.Flow.SourceMAC, e.Flow.Source); id != "" {
		return id
	}
	if e.Request != nil && e.Request.Head != nil && e.Request.Head.RemoteAddr != "" {
		remote := strings.TrimSpace(e.Request.Head.RemoteAddr)
		if host, _, err := net.SplitHostPort(remote); err == nil {
			remote = host
		}
		if addr, err := netip.ParseAddr(remote); err == nil {
			return addr.Unmap().String()
		}
		return remote
	}
	return ""
}

func clientIDFromAddr(mac [6]byte, source netip.AddrPort) string {
	if mac != [6]byte{} {
		return net.HardwareAddr(mac[:]).String()
	}
	if source.IsValid() {
		return source.Addr().Unmap().String()
	}
	return ""
}

// SetRequestContext updates the underlying request's context in place while
// preserving HTTPRequest.Head pointer identity and body ownership invariants.
func (e *HTTPExchange) SetRequestContext(ctx context.Context) {
	if e == nil || e.Request == nil {
		return
	}
	e.Request.WithContext(ctx)
}

// Respond constructs a managed local HTTPResponse with cloned headers and a budgeted body copy.
func (e *HTTPExchange) Respond(status int, header http.Header, body []byte) (*HTTPResponse, error) {
	var reader io.ReadCloser = http.NoBody
	if len(body) > 0 {
		var budget *membuffer.Budget
		if e != nil && e.Request != nil {
			budget = e.Request.Body().Budget()
		}
		view, err := membuffer.Copy(body, budget)
		if err != nil {
			return nil, err
		}
		defer view.Close()
		reader = view.Open()
	}
	status = cmp.Or(status, http.StatusOK)
	hdr := header.Clone()
	if hdr == nil {
		hdr = make(http.Header)
	}
	proto, major, minor := "HTTP/1.1", 1, 1
	if e != nil && e.Request != nil && e.Request.Head != nil && e.Request.Head.Proto != "" {
		proto, major, minor = e.Request.Head.Proto, e.Request.Head.ProtoMajor, e.Request.Head.ProtoMinor
	}
	statusLine := strconv.Itoa(status)
	if text := http.StatusText(status); text != "" {
		statusLine = fmt.Sprintf("%d %s", status, text)
	}
	if hdr.Get("Content-Length") == "" && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified {
		hdr.Set("Content-Length", strconv.Itoa(len(body)))
	}
	return e.NewResponse(&http.Response{
		Status:        statusLine,
		StatusCode:    status,
		Proto:         proto,
		ProtoMajor:    major,
		ProtoMinor:    minor,
		Header:        hdr,
		Body:          reader,
		ContentLength: int64(len(body)),
	}), nil
}

func (e *HTTPExchange) NewResponse(raw *http.Response) *HTTPResponse {
	var budget *membuffer.Budget
	var head *http.Request
	var observeSnapshot func(time.Duration)
	if e != nil && e.Request != nil {
		budget = e.Request.body.budget
		head = e.Request.Head
		observeSnapshot = e.Request.body.observeSnapshot
	}
	r := NewHTTPResponse(raw, budget)
	r.Head.Request = head
	r.body.observeSnapshot = observeSnapshot
	return r
}

type HTTPRequest struct {
	Head *http.Request
	head *http.Request
	body Body
}

type HTTPResponse struct {
	Head                *http.Response
	head                http.Response
	body                Body
	delivery            Delivery
	upstreamTrailer     *http.Header
	lastUpstreamTrailer http.Header
	trailerOverride     bool
}

// HTTPRequestOptions configures host-owned budget, read deadline, and timing hooks
// when constructing a managed HTTPRequest.
type HTTPRequestOptions struct {
	Budget          *membuffer.Budget
	SetReadDeadline func(time.Time) error
	OnSnapshot      func(time.Duration)
}

// NewHostHTTPRequest constructs a managed HTTPRequest and returns a host-only
// forward function that seals the request and extracts the wire *http.Request.
func NewHostHTTPRequest(raw *http.Request, opts HTTPRequestOptions) (*HTTPRequest, func() (*http.Request, error)) {
	head := new(http.Request)
	*head = *raw
	head.Body, head.GetBody = nil, nil
	r := &HTTPRequest{Head: head, head: head}
	r.body = Body{
		reader:          ownBody(raw.Body),
		budget:          opts.Budget,
		request:         r,
		setReadDeadline: opts.SetReadDeadline,
		observeSnapshot: opts.OnSnapshot,
	}
	return r, r.forward
}

// NewHTTPRequest constructs a managed HTTPRequest for tests or standalone callers.
func NewHTTPRequest(raw *http.Request, budget *membuffer.Budget) *HTTPRequest {
	r, _ := NewHostHTTPRequest(raw, HTTPRequestOptions{Budget: budget})
	return r
}

// NewHTTPResponse constructs a managed HTTPResponse owning raw.Body.
func NewHTTPResponse(raw *http.Response, budget *membuffer.Budget) *HTTPResponse {
	reader := raw.Body
	raw.Body = nil
	// The transport retains raw to publish its trailers when the body reaches EOF.
	r := &HTTPResponse{head: *raw, upstreamTrailer: &raw.Trailer, lastUpstreamTrailer: raw.Trailer}
	r.Head = &r.head
	r.body = Body{reader: ownBody(reader), budget: budget, response: r}
	return r
}

func (r *HTTPRequest) Body() *Body         { return &r.body }
func (r *HTTPResponse) Body() *Body        { return &r.body }
func (r *HTTPResponse) Close() error       { return r.body.Close() }
func (r *HTTPResponse) Delivery() Delivery { return r.delivery }

// WithContext updates the request's context in place while preserving Head
// identity and body ownership invariants.
func (r *HTTPRequest) WithContext(ctx context.Context) {
	if r == nil || r.Head == nil || ctx == nil {
		return
	}
	updated := r.Head.WithContext(ctx)
	*r.Head = *updated
	r.Head.Body, r.Head.GetBody = nil, nil
}

// SetReadDeadline bounds reads from the intercepted request body when supported
// by the host. Returns nil when unsupported (e.g., tests).
func (r *HTTPRequest) SetReadDeadline(t time.Time) error {
	if r == nil || r.body.setReadDeadline == nil {
		return nil
	}
	return r.body.setReadDeadline(t)
}

func (r *HTTPResponse) SetDelivery(delivery Delivery) error {
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		return err
	}
	if delivery != DeliveryDefault && delivery != DeliveryStreaming {
		return errors.New("plugin: invalid response delivery")
	}
	r.delivery = delivery
	return nil
}

// SetTrailers explicitly overrides the response trailers, replacing or clearing
// any trailers that the upstream body would otherwise populate at EOF.
func (r *HTTPResponse) SetTrailers(trailers http.Header) error {
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		return err
	}
	r.Head.Trailer = nil
	if len(trailers) != 0 {
		r.Head.Trailer = trailers.Clone()
	}
	if r.Head.Header != nil {
		r.Head.Header.Del("Trailer")
		maps.DeleteFunc(r.Head.Header, func(name string, _ []string) bool {
			return strings.HasPrefix(name, http.TrailerPrefix)
		})
	}
	r.trailerOverride = true
	return nil
}

// ResponseCheckpoint captures a response's body, headers, trailers, status, and
// delivery policy so a plugin can safely restore it if post-replacement
// validation fails. Always call Close when done.
type ResponseCheckpoint struct {
	raw             *membuffer.View
	head            http.Response
	delivery        Delivery
	trailerOverride bool
	bodyMutationSeq uint64
	bodyMutation    string
}

func cloneResponseHead(h http.Response) http.Response {
	h.Body = nil
	h.Header = h.Header.Clone()
	h.Trailer = h.Trailer.Clone()
	h.TransferEncoding = slices.Clone(h.TransferEncoding)
	return h
}

// Checkpoint snapshots r's body (up to limit) and metadata into a restorable
// ResponseCheckpoint. Call Close on the returned checkpoint when no longer needed.
func (r *HTTPResponse) Checkpoint(ctx context.Context, limit int64) (*ResponseCheckpoint, error) {
	if r == nil {
		return nil, errors.New("plugin: nil response")
	}
	raw, err := r.Body().Snapshot(ctx, limit)
	if err != nil {
		raw.Close()
		return nil, err
	}
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		raw.Close()
		return nil, err
	}
	return &ResponseCheckpoint{
		raw:             raw,
		head:            cloneResponseHead(*r.Head),
		delivery:        r.delivery,
		trailerOverride: r.trailerOverride,
		bodyMutationSeq: r.body.mutationSeq,
		bodyMutation:    r.body.mutation,
	}, nil
}

// Restore reverts r to the exact body bytes, headers, trailers, status, and
// delivery mode captured in c.
func (c *ResponseCheckpoint) Restore(r *HTTPResponse) error {
	if c == nil || c.raw == nil {
		return errors.New("plugin: checkpoint is closed or nil")
	}
	if r == nil {
		return errors.New("plugin: nil response")
	}
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		return err
	}
	next := c.raw.Open()
	if r.body.reader != nil {
		_ = r.body.reader.Close()
	}
	r.body.reader = ownBody(next)
	*r.Head = cloneResponseHead(c.head)
	r.delivery = c.delivery
	r.trailerOverride = c.trailerOverride
	r.body.mutationSeq = c.bodyMutationSeq
	r.body.mutation = c.bodyMutation
	return nil
}

// Close releases the checkpoint's budgeted body view reference.
func (c *ResponseCheckpoint) Close() {
	if c != nil && c.raw != nil {
		c.raw.Close()
		c.raw = nil
	}
}

func (r *HTTPResponse) followsUpstreamTrailers() bool {
	// A plugin can replace Head.Trailer with a different map before upstream EOF.
	return !r.trailerOverride && reflect.ValueOf(r.Head.Trailer).UnsafePointer() == reflect.ValueOf(r.lastUpstreamTrailer).UnsafePointer()
}

func (r *HTTPResponse) syncUpstreamTrailers() {
	if r.followsUpstreamTrailers() {
		r.lastUpstreamTrailer = *r.upstreamTrailer
		r.Head.Trailer = r.lastUpstreamTrailer
	}
}

// BindRequest associates the business request with a managed response before
// the host hands the response to another plugin or the downstream client.
func (r *HTTPResponse) BindRequest(request *http.Request) error {
	if !r.hasManagedHead() {
		return errors.New("plugin: invalid managed response Head")
	}
	r.Head.Request = request
	return nil
}

func (r *HTTPResponse) hasManagedHead() bool {
	return r.body.response == r && r.Head == &r.head
}

func (r *HTTPRequest) forward() (*http.Request, error) {
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		return nil, err
	}
	r.body.sealed = true
	wire := new(http.Request)
	*wire = *r.Head
	wire.Body = r.body.reader
	return wire, nil
}

// TakeHTTPResponse seals r and returns the normalized wire *http.Response and
// delivery mode for host transmission.
func TakeHTTPResponse(r *HTTPResponse) (*http.Response, Delivery, error) {
	if r == nil {
		return nil, DeliveryDefault, errors.New("plugin: nil response")
	}
	if r.body.response != r {
		return nil, DeliveryDefault, errors.New("plugin: response requires managed ownership")
	}
	r.body.mu.Lock()
	defer r.body.mu.Unlock()
	if err := r.body.editable(); err != nil {
		return nil, DeliveryDefault, err
	}
	if r.Head.Header == nil || r.body.reader == nil {
		return nil, DeliveryDefault, errors.New("plugin: response requires headers and body")
	}
	r.body.sealed = true
	wire := new(http.Response)
	*wire = *r.Head
	wire.Body = r.body.reader
	if wire.StatusCode == http.StatusSwitchingProtocols {
		return wire, r.delivery, nil
	}
	head := wire.Request != nil && wire.Request.Method == http.MethodHead
	if head || wire.StatusCode < 200 || wire.StatusCode == http.StatusNoContent || wire.StatusCode == http.StatusResetContent || wire.StatusCode == http.StatusNotModified {
		_ = wire.Body.Close()
		r.body.reader, wire.Body = http.NoBody, http.NoBody
		wire.TransferEncoding, wire.Trailer = nil, nil
		wire.Header.Del("Transfer-Encoding")
		wire.Header.Del("Trailer")
		maps.DeleteFunc(wire.Header, func(name string, _ []string) bool {
			return strings.HasPrefix(name, http.TrailerPrefix)
		})
		if wire.StatusCode == http.StatusResetContent {
			wire.ContentLength = 0
			wire.Header.Set("Content-Length", "0")
		} else if wire.StatusCode < 200 || wire.StatusCode == http.StatusNoContent {
			wire.ContentLength = 0
			wire.Header.Del("Content-Length")
		} else if wire.StatusCode != http.StatusNotModified {
			// HEAD describes the corresponding representation's length. A 304 keeps
			// its header as is: HTTP/1 transports report ContentLength 0 for it.
			if wire.ContentLength < 0 {
				wire.Header.Del("Content-Length")
			} else {
				wire.Header.Set("Content-Length", strconv.FormatInt(wire.ContentLength, 10))
			}
		}
	} else if r.followsUpstreamTrailers() {
		wire.Body = &responseTrailerBody{ReadCloser: wire.Body, upstreamTrailer: r.upstreamTrailer, wire: wire}
	}
	return wire, r.delivery, nil
}

type responseTrailerBody struct {
	io.ReadCloser
	upstreamTrailer *http.Header
	wire            *http.Response
}

func (b *responseTrailerBody) Read(dst []byte) (int, error) {
	n, err := b.ReadCloser.Read(dst)
	if err == io.EOF {
		b.wire.Trailer = *b.upstreamTrailer
	}
	return n, err
}

type ownedBody struct {
	io.ReadCloser
	close func() error
}

func ownBody(reader io.ReadCloser) io.ReadCloser {
	if reader == nil || reader == http.NoBody {
		return reader
	}
	b := &ownedBody{ReadCloser: reader, close: sync.OnceValue(reader.Close)}
	if writer, ok := reader.(io.Writer); ok {
		return &ownedReadWriteBody{ownedBody: b, Writer: writer}
	}
	return b
}

func (b *ownedBody) Close() error              { return b.close() }
func (b *ownedBody) Snapshot() *membuffer.View { return membuffer.Snapshot(b.ReadCloser) }
func (b *ownedBody) TryReadEOF() (bool, error) {
	if reader, ok := b.ReadCloser.(interface{ TryReadEOF() (bool, error) }); ok {
		return reader.TryReadEOF()
	}
	if view := membuffer.Snapshot(b.ReadCloser); view != nil {
		defer view.Close()
		return len(view.Bytes()) == 0, nil
	}
	return false, nil
}

type ownedReadWriteBody struct {
	*ownedBody
	io.Writer
}

func (b *ownedReadWriteBody) CloseWrite() error {
	if writer, ok := b.ReadCloser.(interface{ CloseWrite() error }); ok {
		return writer.CloseWrite()
	}
	return errors.ErrUnsupported
}
