// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package apiserver serves the daemon API over TCP and Unix sockets. It owns
// routing, request validation, and draining across reloads. Runtime operations
// are supplied through stores; this package does not import control or clients.
package apiserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	localca "github.com/LostAttractor/kaguya/component/ca"
	"github.com/LostAttractor/kaguya/internal/handoff"
	log "github.com/sirupsen/logrus"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sys/unix"
)

type activeHandler struct {
	handler http.Handler
	wg      sync.WaitGroup
}

type Server struct {
	raw            net.Listener
	held           *handoff.Listener
	binding        string
	interfaces     *interfaceListener
	listener       net.Listener
	http           *http.Server
	cancel         context.CancelFunc
	initGate       sync.Once
	planeRequests  *semaphore.Weighted
	configMu       sync.Mutex
	mu             sync.RWMutex
	active         *activeHandler
	detached       sync.WaitGroup
	tls            *apiTLSIdentity
	daemonMu       sync.RWMutex
	daemonHandler  *Handler
	observeStreams atomic.Int32
	keylogStreams  atomic.Int32
	observeExports atomic.Int32
	streamPolicy   context.Context
	revokeStreams  context.CancelFunc
	streamAdminKey string
	streamOrigins  []string
}

type tlsGenerationKey struct{}
type tlsConnectionGeneration struct {
	identity    *apiTLSIdentity
	certificate uint64
}
type tlsIdentityKey struct{}

// Listen reserves the address immediately. Requests return 503 until SetHandler.
func Listen(network, address string) (*Server, error) {
	return listen(network, address, false)
}

// ListenHeld reserves a new candidate address without serving before commit.
func ListenHeld(network, address string) (*Server, error) {
	return listen(network, address, true)
}

func listen(network, address string, hold bool) (*Server, error) {
	var listener net.Listener
	var err error
	if network == "unix" {
		listener, err = listenUnix(address)
	} else {
		// Declare TCP; Go listeners otherwise default to MPTCP.
		var config net.ListenConfig
		config.SetMultipathTCP(false)
		listener, err = config.Listen(context.Background(), network, address)
	}
	if err != nil {
		return nil, err
	}
	raw := listener
	if admin, ok := raw.(*unixAdminListener); ok {
		raw = admin.Listener
	}
	var held *handoff.Listener
	if hold {
		held = handoff.Hold(listener)
		listener = held
	}
	s := serveListener(listener, raw, network, held)
	s.binding = network + " " + address
	return s, nil
}

func FromTCPFile(file *os.File, address string) (*Server, error) {
	want, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		return nil, err
	}
	bound, err := unix.GetsockoptInt(int(file.Fd()), unix.SOL_SOCKET, unix.SO_BINDTOIFINDEX)
	if err != nil || bound != 0 {
		return nil, errors.Join(errors.New("inherited API socket has an interface binding"), err)
	}
	raw, err := net.FileListener(file)
	if err != nil {
		return nil, err
	}
	tcp, ok := raw.(*net.TCPListener)
	if !ok {
		raw.Close()
		return nil, errors.New("inherited API socket is not TCP")
	}
	got := tcp.Addr().(*net.TCPAddr)
	if got.Port != want.Port || !(got.IP.Equal(want.IP) || got.IP.IsUnspecified() && want.IP.IsUnspecified()) {
		raw.Close()
		return nil, errors.New("inherited API address differs")
	}
	held := handoff.Hold(raw)
	s := serveListener(held, raw, "tcp", held)
	s.binding = "tcp " + address
	return s, nil
}

func FromFile(file *os.File, network string) (*Server, error) {
	raw, err := net.FileListener(file)
	if err != nil {
		return nil, err
	}
	if local, ok := raw.(*net.UnixListener); ok {
		local.SetUnlinkOnClose(false)
	}
	held := handoff.Hold(raw)
	var listener net.Listener = held
	if network == "unix" {
		listener = &unixAdminListener{Listener: held, uid: uint32(os.Geteuid())}
	}
	return serveListener(listener, raw, network, held), nil
}

func (s *Server) Binding() string {
	if s.interfaces != nil {
		s.interfaces.mu.Lock()
		defer s.interfaces.mu.Unlock()
		if s.interfaces.active != nil {
			return s.interfaces.active.binding
		}
	}
	return s.binding
}
func serveListener(listener, raw net.Listener, network string, held *handoff.Listener) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{listener: listener, raw: raw, held: held, cancel: cancel}
	if network != "unix" {
		listener = newProtocolListener(listener, &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}, GetConfigForClient: s.tlsConfig})
		s.listener = listener
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	s.http = &http.Server{Handler: s, Protocols: protocols, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10}
	if network != "unix" {
		s.http.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
			return context.WithValue(ctx, tlsGenerationKey{}, new(tlsConnectionGeneration))
		}
	} else {
		s.http.ConnContext = unixConnContext
	}
	go func() {
		if err := s.http.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.WithError(err).Error("API server stopped")
		}
	}()
	return s
}

func (s *Server) File() (*os.File, error) {
	if s == nil {
		return nil, nil
	}
	raw, ok := s.raw.(syscall.Conn)
	if !ok {
		return nil, errors.New("API listener has multiple sockets")
	}
	return handoff.DupSocket(raw, "api")
}

func (s *Server) Activate() {
	if s != nil && s.held != nil {
		s.held.Activate()
	}
}

// An inherited Unix descriptor must not unlink the serving path on rejection.
func (s *Server) SetOwnership(owned bool) {
	if s == nil {
		return
	}
	if local, ok := s.raw.(*net.UnixListener); ok {
		local.SetUnlinkOnClose(owned)
	}
}

func (s *Server) tlsConfig(hello *tls.ClientHelloInfo) (*tls.Config, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.tls == nil {
		return nil, fmt.Errorf("API HTTPS is unavailable")
	}
	generation, ok := hello.Context().Value(tlsGenerationKey{}).(*tlsConnectionGeneration)
	if !ok {
		return nil, fmt.Errorf("missing API connection context")
	}
	generation.identity = s.tls
	return s.tls.config, nil
}

func (s *Server) Addr() net.Addr { return s.listener.Addr() }

// SetLocalServices installs daemon-owned routes on the local socket. These do not
// touch a plane and remain available while its handler is drained or replaced.
// Remote requests continue to use the plane's current authorization policy.
func (s *Server) SetLocalServices(services LocalServices) {
	if s == nil {
		return
	}
	s.daemonMu.Lock()
	defer s.daemonMu.Unlock()
	if services.Operations == nil && services.Metrics == nil && !services.Pprof {
		s.daemonHandler = nil
		return
	}
	s.daemonHandler = newLocalHandler(services)
}

// SetHandler waits for all requests using the previous handler to finish.
// Passing nil drains the control plane before the daemon closes it, preserving
// the TLS identity and pending certificate challenges until Configure or Close.
func (s *Server) SetHandler(handler http.Handler) {
	if s == nil {
		return
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.mu.Lock()
	prev := s.active
	if prev != nil {
		s.active = nil
	}
	s.mu.Unlock()
	if prev != nil {
		prev.wg.Wait()
	}
	if handler != nil {
		next := &activeHandler{handler: handler}
		s.mu.Lock()
		s.active = next
		s.updateStreamPolicy(handler, false)
		s.mu.Unlock()
	}
}

// Embedded handlers expose the same stream authorization policy through the Web wrapper.
func (h *Handler) observePolicy() (string, []string) {
	if !h.options.MoonEnabled || h.options.Observe == nil {
		return "", nil
	}
	return h.options.AdminKey, h.options.WebOrigins
}

func (s *Server) updateStreamPolicy(handler http.Handler, identityChanged bool) {
	policy, ok := handler.(interface{ observePolicy() (string, []string) })
	var key string
	var origins []string
	if ok {
		key, origins = policy.observePolicy()
	}
	if s.streamPolicy != nil && !identityChanged && key == s.streamAdminKey && slices.Equal(origins, s.streamOrigins) {
		return
	}
	if s.revokeStreams != nil {
		s.revokeStreams()
	}
	s.streamPolicy, s.revokeStreams = context.WithCancel(context.Background())
	s.streamAdminKey, s.streamOrigins = key, slices.Clone(origins)
}

// Pause drains plane requests without discarding the handler or its TLS state.
// Local operation routes remain available. Canceling the wait reopens admission.
func (s *Server) Pause(ctx context.Context) (resume func(), err error) {
	gate := s.requestGate()
	if err := gate.Acquire(ctx, math.MaxInt64); err != nil {
		return nil, context.Cause(ctx)
	}
	return func() { gate.Release(math.MaxInt64) }, nil
}

func (s *Server) requestGate() *semaphore.Weighted {
	s.initGate.Do(func() { s.planeRequests = semaphore.NewWeighted(math.MaxInt64) })
	return s.planeRequests
}

// Configure publishes one handler for HTTP and HTTPS after draining prior
// requests. A nil authority disables HTTPS; changing its identity retires old TLS
// connections so a previous CA handshake cannot authenticate new CA metadata.
// directory owns persistent API leaves, partitioned by CA and connected IP.
func (s *Server) Configure(handler http.Handler, authority *localca.Authority, directory string) {
	if s == nil {
		return
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.mu.Lock()
	prev := s.active
	if prev != nil {
		s.active = nil
	}
	s.mu.Unlock()
	if prev != nil {
		prev.wg.Wait()
	}
	var next *activeHandler
	if handler != nil {
		next = &activeHandler{handler: handler}
	}
	s.mu.Lock()
	s.active = next
	oldTLS := s.tls
	if authority == nil {
		s.tls.retire()
		s.tls = nil
	} else if s.tls == nil || s.tls.authority.Fingerprint() != authority.Fingerprint() || s.tls.directory != directory {
		s.tls.retire()
		s.tls = newAPITLSIdentity(authority, directory)
	}
	s.updateStreamPolicy(handler, oldTLS != s.tls)
	s.mu.Unlock()
}

func (s *Server) serveMonitoringLocked(unlock func(), handler any, w http.ResponseWriter, r *http.Request) bool {
	monitoring, ok := handler.(interface {
		PrepareMonitoring(http.ResponseWriter, *http.Request) (http.Handler, bool)
	})
	if !ok {
		return false
	}
	target, matched := monitoring.PrepareMonitoring(w, r)
	if !matched {
		return false
	}
	if target != nil {
		s.detached.Add(1)
		defer s.detached.Done()
	}
	unlock()
	if target != nil {
		target.ServeHTTP(w, r)
	}
	return true
}

func (s *Server) serveStreamLocked(unlock func(), handler any, w http.ResponseWriter, r *http.Request) bool {
	streaming, ok := handler.(interface {
		PrepareStream(http.ResponseWriter, *http.Request) (http.Handler, bool)
	})
	if !ok {
		return false
	}
	target, matched := streaming.PrepareStream(w, r)
	if !matched {
		return false
	}
	if target != nil {
		s.detached.Add(1)
		defer s.detached.Done()
	}
	if target != nil && !localAPISocket(r) && s.streamPolicy != nil {
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(s.streamPolicy, cancel)
		defer stop()
		defer cancel()
		r = r.WithContext(ctx)
	}
	unlock()
	if target != nil {
		ctx := context.WithValue(r.Context(), streamCounterKey{}, &s.observeStreams)
		ctx = context.WithValue(ctx, keylogStreamCounterKey{}, &s.keylogStreams)
		ctx = context.WithValue(ctx, exportCounterKey{}, &s.observeExports)
		target.ServeHTTP(w, r.WithContext(ctx))
	}
	return true
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if localAPISocket(r) && localServicePath(r.URL.Path) {
		s.daemonMu.RLock()
		daemonHandler := s.daemonHandler
		if daemonHandler != nil {
			if s.serveMonitoringLocked(s.daemonMu.RUnlock, daemonHandler, w, r) {
				return
			}
			s.detached.Add(1)
			s.daemonMu.RUnlock()
			defer s.detached.Done()
			daemonHandler.ServeHTTP(w, r)
			return
		}
		s.daemonMu.RUnlock()
	}
	gate := s.requestGate()
	if !gate.TryAcquire(1) {
		unavailable(w)
		return
	}
	s.mu.RLock()
	release := func() {
		s.mu.RUnlock()
		gate.Release(1)
	}
	if r.TLS != nil {
		generation, ok := r.Context().Value(tlsGenerationKey{}).(*tlsConnectionGeneration)
		if !ok || s.tls == nil || generation.identity != s.tls {
			release()
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Connection", "close")
			http.Error(w, "API configuration changed; start a new connection", http.StatusServiceUnavailable)
			return
		}
	}
	active := s.active
	var currentHandler http.Handler
	if active != nil {
		currentHandler = active.handler
	}
	if s.serveMonitoringLocked(release, currentHandler, w, r) {
		return
	}
	if s.serveStreamLocked(release, currentHandler, w, r) {
		return
	}
	if active == nil {
		release()
		unavailable(w)
		return
	}
	active.wg.Add(1)
	tlsIdentity := s.tls
	// Release s.mu before running REST I/O so reloads waiting to swap handlers
	// cannot head-of-line block TLS handshakes, monitoring, or stream auth.
	s.mu.RUnlock()
	defer func() {
		active.wg.Done()
		gate.Release(1)
	}()
	currentHandler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tlsIdentityKey{}, tlsIdentity)))
}

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"error":"API is starting or reloading"}`))
}

// Stop closes ingress and cancels requests. Close joins their state mutations
// before the owner releases the control plane.
func (s *Server) Stop() {
	if s == nil {
		return
	}
	// Interrupt requests before joining them. A handler may be waiting for
	// cancellation or blocked reading/writing its connection while holding mu.
	s.cancel()
	_ = s.http.Close()
	// Also close when Serve has not yet registered the listener. UnixListener
	// owns unlinking, so repeated Close cannot unlink a replacement daemon's socket.
	_ = s.listener.Close()
}

func (s *Server) Close() {
	if s == nil {
		return
	}
	s.Stop()
	s.Configure(nil, nil, "")
	s.SetLocalServices(LocalServices{})
	s.detached.Wait()
}
