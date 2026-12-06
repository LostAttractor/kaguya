// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package sniffing

import (
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStreamSnifferCloseDoesNotAbortLiveConnRead(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	s := NewStreamSniffer(server, time.Second)
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = client.Write([]byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	})
	host, err := s.SniffTcp()
	wg.Wait()
	if err != nil || host != "example.com" {
		t.Fatalf("SniffTcp = %q, %v", host, err)
	}
	// Drain buffered bytes so the next Read blocks directly on server.Read.
	buf := make([]byte, 128)
	if _, err := s.Read(buf); err != nil {
		t.Fatalf("initial Read: %v", err)
	}

	readDone := make(chan error, 1)
	go func() {
		b := make([]byte, 4)
		_, err := s.Read(b)
		readDone <- err
	}()
	time.Sleep(20 * time.Millisecond)

	// Close after sniffing completes must not block on Read or abort server.Read with deadline exceeded.
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := client.Write([]byte("next")); err != nil {
		t.Fatalf("client write: %v", err)
	}
	if err := <-readDone; err != nil {
		t.Fatalf("live Read aborted by Close: %v", err)
	}
}

func TestStreamSnifferConcurrentCloseNoPanic(t *testing.T) {
	// Post-Close SniffTls and non-net.Conn SniffTcp must not panic on nil s.buf.
	closed := NewStreamSniffer(strings.NewReader("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"), time.Second)
	if err := closed.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := closed.SniffTls(); err != ErrNotApplicable {
		t.Fatalf("closed SniffTls = %v, want ErrNotApplicable", err)
	}
	if _, err := closed.SniffTcp(); err == nil {
		t.Fatal("closed SniffTcp unexpectedly succeeded")
	}

	// Concurrent Close racing SniffTls and non-net.Conn SniffTcp.
	for range 64 {
		pr, pw := io.Pipe()
		s := NewStreamSniffer(pr, time.Second)
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _ = s.SniffTls()
		})
		wg.Go(func() {
			_, _ = s.SniffTcp()
		})
		wg.Go(func() {
			_ = s.Close()
			_ = pw.Close()
		})
		wg.Wait()
	}
}
