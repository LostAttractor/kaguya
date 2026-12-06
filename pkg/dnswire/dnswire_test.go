// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package dnswire

import (
	"errors"
	"testing"

	dns "github.com/miekg/dns"
)

func TestUnpackAndValidate(t *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeA)
	wire, err := query.Pack()
	if err != nil {
		t.Fatal(err)
	}
	var unpacked dns.Msg
	if err := UnpackMessage(wire, &unpacked); err != nil {
		t.Fatal(err)
	}
	if err := UnpackMessage(append(wire, 0x00), &unpacked); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("expected trailing-bytes error, got %v", err)
	}
	if err := UnpackMessage(wire[:5], &unpacked); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("expected truncated error, got %v", err)
	}
	if err := CheckMessageSize(65535); err != nil {
		t.Fatal(err)
	}
	if err := CheckMessageSize(65536); err == nil {
		t.Fatal("expected size error")
	}

	reply := new(dns.Msg).SetReply(query)
	if err := ValidateResponse(query, reply, query.Id); err != nil {
		t.Fatal(err)
	}
	if err := ValidateResponse(query, reply, query.Id+1); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("expected ID mismatch, got %v", err)
	}

	neg := new(dns.Msg).SetRcode(query, dns.RcodeServerFailure)
	neg.Question = nil
	if err := ValidateResponse(query, neg, query.Id); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("expected strict empty question error, got %v", err)
	}
	if err := ValidateResponseAllowEmptyQuestion(query, neg, query.Id); err != nil {
		t.Fatal(err)
	}
	if len(neg.Question) != 1 || neg.Question[0].Name != "example.test." {
		t.Fatalf("question was not restored: %+v", neg.Question)
	}
}

func TestUnpackCompressionPointerValidation(t *testing.T) {
	// 12-byte header (QDCOUNT=1) + question name with pointer into header (offset 0x0004 < 12) + QTYPE/QCLASS.
	headerPtr := []byte{
		0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0xc0, 0x04, 0x00, 0x01, 0x00, 0x01,
	}
	var msg dns.Msg
	if err := UnpackMessage(headerPtr, &msg); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("header compression pointer (<12) = %v, want ErrBadDnsResponse", err)
	}

	// Forward pointer (offset 0x0010 >= current offset 12).
	forwardPtr := []byte{
		0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0xc0, 0x10, 0x00, 0x01, 0x00, 0x01,
	}
	if err := UnpackMessage(forwardPtr, &msg); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("forward compression pointer = %v, want ErrBadDnsResponse", err)
	}

	// Reserved label type bits 0x40 / 0x80.
	badLabel := []byte{
		0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x40, 0x00, 0x00, 0x01, 0x00, 0x01,
	}
	if err := UnpackMessage(badLabel, &msg); !errors.Is(err, ErrBadDnsResponse) {
		t.Fatalf("invalid label bits = %v, want ErrBadDnsResponse", err)
	}
}
