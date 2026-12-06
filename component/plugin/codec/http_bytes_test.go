// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package codec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/pkg/membuffer"
)

func TestEncodeAndDecodeHTTPBytes(t *testing.T) {
	budget := membuffer.NewBudget(32 << 20)
	c, err := New(t.Context(), budget, Limits{Wire: 1 << 20, Decoded: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(strings.Repeat("kaguya-plugin-codec-roundtrip-", 128))
	for _, enc := range []string{"", "identity", "gzip", "br"} {
		t.Run("enc="+enc, func(t *testing.T) {
			encoded, err := c.EncodeHTTPBytes(payload, enc)
			if err != nil {
				t.Fatalf("EncodeHTTPBytes(%q): %v", enc, err)
			}
			raw := bytes.Clone(encoded.Bytes())
			encoded.Close()

			decoded, err := c.DecodeHTTPBytes(raw, enc)
			if err != nil {
				t.Fatalf("DecodeHTTPBytes(%q): %v", enc, err)
			}
			got := bytes.Clone(decoded.Bytes())
			decoded.Close()
			if !bytes.Equal(got, payload) {
				t.Fatalf("roundtrip mismatch for %q", enc)
			}
			if budget.Status().Used != 0 {
				t.Fatalf("budget leaked for %q: %+v", enc, budget.Status())
			}
		})
	}
	if _, err := c.EncodeHTTPBytes(payload, "zstd"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported encode err = %v, want ErrUnsupported", err)
	}
}

func TestGRPCTransformReportsBypassReason(t *testing.T) {
	budget := membuffer.NewBudget(1 << 20)
	c, err := New(t.Context(), budget, Limits{Wire: 1024, Decoded: 1024})
	if err != nil {
		t.Fatal(err)
	}
	// Build one valid gRPC frame.
	var frame bytes.Buffer
	var hdr [5]byte
	payload := []byte("hello-grpc")
	binary.BigEndian.PutUint32(hdr[1:], uint32(len(payload)))
	frame.Write(hdr[:])
	frame.Write(payload)

	var gotReason string
	var gotErr error
	rewriteErr := errors.New("boom")
	stream, err := c.GRPCTransform(
		io.NopCloser(bytes.NewReader(frame.Bytes())),
		"identity",
		"",
		func(*Message) (*membuffer.View, error) { return nil, rewriteErr },
		GRPCTransformOptions{
			OnBypass: func(reason string, err error) {
				gotReason = reason
				gotErr = err
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(stream)
	_ = stream.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, frame.Bytes()) {
		t.Fatal("bypass did not pass original frame through")
	}
	if gotReason != "rewrite_error" || !errors.Is(gotErr, rewriteErr) {
		t.Fatalf("OnBypass = (%q, %v), want (rewrite_error, boom)", gotReason, gotErr)
	}
	if budget.Status().Used != 0 {
		t.Fatalf("budget leaked: %+v", budget.Status())
	}
}
