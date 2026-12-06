// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/LostAttractor/kaguya/pkg/membuffer"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	logrus "github.com/sirupsen/logrus"
)

func TestInstanceCapabilitiesAndValidation(t *testing.T) {
	noopHTTP := func(ctx context.Context, ex *HTTPExchange, next HTTPHandler) (*HTTPResponse, error) {
		return next(ctx, ex)
	}
	noopDNS := func(ctx context.Context, ex *DNSExchange, next DNSHandler) (*DNSResponse, error) {
		return next(ctx, ex)
	}
	httpPlan := Plan{HTTP: []HTTPScope{{Scope: Scope{{Host: "example.com"}}}}}
	dnsPlan := Plan{DNS: []DNSScope{{}}}

	inst := &Instance{
		HTTP:        noopHTTP,
		DNS:         noopDNS,
		Worker:      func(context.Context) error { return nil },
		Actions:     func(context.Context, ActionRequest) (ActionResult, error) { return ActionResult{}, nil },
		Report:      func() any { return nil },
		Health:      func() HealthStatus { return Healthy() },
		ExplainHTTP: func(context.Context, HTTPExplainRequest) HTTPExplanation { return HTTPExplanation{} },
		State:       "my-state",
	}
	wantCaps := []string{"actions", "dns", "explain_http", "health", "http", "report", "worker"}
	if got := inst.Capabilities(); !slices.Equal(got, wantCaps) {
		t.Fatalf("Capabilities = %v, want %v", got, wantCaps)
	}
	if state, ok := InstanceState[string](inst); !ok || state != "my-state" {
		t.Fatalf("InstanceState = %q, %v", state, ok)
	}
	if _, ok := InstanceState[int](inst); ok {
		t.Fatal("InstanceState matched wrong type")
	}

	bound := &Instance{BindHTTP: func(Flow) HTTPMiddleware { return noopHTTP }}
	if !slices.Equal(bound.Capabilities(), []string{"http"}) || bound.HTTPMiddlewareFor(Flow{Host: "example.com"}) == nil {
		t.Fatal("BindHTTP middleware lookup failed")
	}

	for _, tc := range []struct {
		name    string
		inst    *Instance
		plan    Plan
		wantErr bool
	}{
		{"valid full", inst, MergePlans(httpPlan, dnsPlan), false},
		{"valid BindHTTP", bound, httpPlan, false},
		{"both HTTP and BindHTTP", &Instance{HTTP: noopHTTP, BindHTTP: func(Flow) HTTPMiddleware { return noopHTTP }}, Plan{}, true},
		{"Plan.HTTP without HTTP", &Instance{}, httpPlan, true},
		{"Plan.DNS without DNS", &Instance{}, dnsPlan, true},
	} {
		if err := tc.inst.Validate(tc.plan); (err != nil) != tc.wantErr {
			t.Fatalf("%s: Validate err = %v, wantErr=%v", tc.name, err, tc.wantErr)
		}
	}
}

func TestConfiguredConstructorsAndIDs(t *testing.T) {
	build := func(context.Context, RuntimeServices) (*Instance, error) { return &Instance{}, nil }
	prepare := func(context.Context, ResourceServices) (Prepared, error) { return Prepared{Build: build}, nil }

	for _, tc := range []struct {
		name    string
		cfg     Configured
		wantErr bool
	}{
		{"zero", Configured{}, true},
		{"static nil build", Static(StaticOptions{}), true},
		{"resource nil prepare", WithResources(ResourceOptions{}), true},
		{"static valid", Static(StaticOptions{Build: build}), false},
		{"resource valid", WithResources(ResourceOptions{Prepare: prepare}), false},
	} {
		if err := tc.cfg.Validate(); (err != nil) != tc.wantErr {
			t.Fatalf("%s: Validate err = %v, wantErr=%v", tc.name, err, tc.wantErr)
		}
	}

	for _, reserved := range []string{"state", "mitm-test", "kaguya-mitm-test"} {
		if ValidID(reserved) || !ValidInternalID(reserved) {
			t.Fatalf("reserved ID %q: ValidID=%v ValidInternalID=%v", reserved, ValidID(reserved), ValidInternalID(reserved))
		}
	}
	if !ValidID("my_plugin-1") {
		t.Fatal("ValidID rejected valid ID")
	}
}

func TestTraceRecorderNilSafeBoundsAndRedaction(t *testing.T) {
	var nilTrace *TraceRecorder
	nilTrace.SetRule("r")
	nilTrace.SetReason("why")
	nilTrace.SetOutcome("ok")
	nilTrace.SetAttr("k", "v")
	nilTrace.Event("ev", TraceAttr{Key: "a", Value: "b"})
	if nilTrace.Enabled() || !nilTrace.Snapshot().IsZero() {
		t.Fatal("nil TraceRecorder was enabled or non-zero")
	}

	tr := NewTraceRecorder()
	if !tr.Enabled() {
		t.Fatal("active TraceRecorder reported !Enabled")
	}
	tr.SetRule("rule-1")
	tr.SetReason("ad_removed")
	tr.SetOutcome("rewritten")
	tr.SetAttr("video_id", "BV123")
	tr.SetAttr("authorization", "Bearer secret")
	tr.SetAttr("api_token", "tok123")
	tr.SetAttr("x_custom_key", "keyval")
	tr.SetAttr("jwt", "eyJ.secret.sig")
	tr.SetAttr("bearer", "tok-bearer")
	tr.SetAttr("user_session", "sess-123")
	tr.SetAttr("x_auth", "auth-val")
	tr.SetAttr("id.jwt", "dot-jwt")
	tr.SetAttr("http-bearer", "dash-bearer")
	tr.SetAttr("upstream", "https://user:pass@dns.nextdns.io/secret-id?token=abc#frag")
	tr.SetAttr("servers", "https://dns.example/secret?k=1, tls://u:p@dot.example:853?q=1#f, h3://edge.example/path, udp://1.1.1.1:53")
	tr.SetAttr("long", strings.Repeat("a", 500))
	for i := range 25 {
		tr.SetAttr("k_"+string(rune('a'+i)), "v")
	}
	tr.Event("dns_attempt",
		TraceAttr{Key: "upstream", Value: "doh://u:p@doh.example/private?auth=xyz"},
		TraceAttr{Key: "servers", Value: "https://:bad,h3://u:p@h3.example:443/sec?k=v"},
		TraceAttr{Key: "cookie", Value: "sess=1"},
	)
	for i := range 20 {
		tr.Event("step", TraceAttr{Key: "idx", Value: string(rune('0' + i))}, TraceAttr{Key: "cookie", Value: "sess=1"})
	}

	snap := tr.Snapshot()
	if snap.Rule != "rule-1" || snap.Reason != "ad_removed" || snap.Outcome != "rewritten" || snap.Attributes["video_id"] != "BV123" {
		t.Fatalf("unexpected header/normal fields: %+v", snap)
	}
	for _, sensitive := range []string{"authorization", "api_token", "x_custom_key", "jwt", "bearer", "user_session", "x_auth", "id.jwt", "http-bearer"} {
		if snap.Attributes[sensitive] != traceRedactedValue {
			t.Fatalf("attr %q not redacted: %q", sensitive, snap.Attributes[sensitive])
		}
	}
	if snap.Attributes["upstream"] != "https://dns.nextdns.io" {
		t.Fatalf("upstream not redacted: %q", snap.Attributes["upstream"])
	}
	if want := "https://dns.example,tls://dot.example:853,h3://edge.example,udp://1.1.1.1:53"; snap.Attributes["servers"] != want {
		t.Fatalf("servers = %q, want %q", snap.Attributes["servers"], want)
	}
	if len(snap.Attributes["long"]) != maxTraceValueLen || !strings.HasSuffix(snap.Attributes["long"], "...") {
		t.Fatalf("long attr not bounded: len=%d", len(snap.Attributes["long"]))
	}
	if len(snap.Attributes) != maxTraceAttrs || len(snap.Events) != maxTraceEvents {
		t.Fatalf("bounds: attrs=%d events=%d", len(snap.Attributes), len(snap.Events))
	}
	ev0 := snap.Events[0].Attributes
	if ev0["cookie"] != traceRedactedValue || ev0["upstream"] != "doh://doh.example" || ev0["servers"] != "<invalid>,h3://h3.example:443" {
		t.Fatalf("event redaction mismatch: %+v", ev0)
	}
}

func TestOutcomeRecorderSingleSourceOfTruth(t *testing.T) {
	var nilRec *OutcomeRecorder
	nilRec.Record("op", "ok")
	if len(nilRec.Snapshot()) != 0 {
		t.Fatal("nil OutcomeRecorder returned counts")
	}

	rec := NewOutcomeRecorder()
	rec.Record("player", "ad_filtered")
	rec.Record("player", "ad_filtered")
	rec.Record("player", "skipped")
	rec.Record("danmaku", "cache_hit")

	want := []OperationCount{
		{Operation: "danmaku", Outcome: "cache_hit", Count: 1},
		{Operation: "player", Outcome: "ad_filtered", Count: 2},
		{Operation: "player", Outcome: "skipped", Count: 1},
	}
	if got := rec.Snapshot(); !slices.Equal(got, want) {
		t.Fatalf("Snapshot = %+v, want %+v", got, want)
	}

	reg := prometheus.NewRegistry()
	wrapped := prometheus.WrapRegistererWithPrefix("kaguya_plugin_", prometheus.WrapRegistererWith(prometheus.Labels{
		"plugin_type": "test", "plugin_instance": "inst",
	}, reg))
	if err := wrapped.Register(rec); err != nil {
		t.Fatal(err)
	}
	fams, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var found *dto.MetricFamily
	for _, f := range fams {
		if f.GetName() == "kaguya_plugin_operations_total" {
			found = f
		}
	}
	if found == nil || len(found.GetMetric()) != 3 {
		t.Fatalf("unexpected gathered families: %+v", fams)
	}
}

func TestOutcomeRecorderReservedOverflowPair(t *testing.T) {
	rec := &OutcomeRecorder{limit: 1}
	rec.Record("_overflow", "_overflow")
	rec.Record("player", "ok")
	rec.Record("another", "ok")
	want := []OperationCount{
		{Operation: "_overflow", Outcome: "_overflow", Count: 2},
		{Operation: "player", Outcome: "ok", Count: 1},
	}
	if got := rec.Snapshot(); !slices.Equal(got, want) {
		t.Fatalf("Snapshot = %+v, want %+v", got, want)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(rec)
	if _, err := reg.Gather(); err != nil {
		t.Fatal(err)
	}
}

func TestBoundTraceStringUTF8AndOutcomeCollect(t *testing.T) {
	longChinese := strings.Repeat("中文测试", 10) // 120 bytes > 64
	invalidUTF8 := "op-\xff\xfe-" + strings.Repeat("字", 25)
	for _, raw := range []string{longChinese, invalidUTF8} {
		got := boundTraceString(raw, maxTraceKeyLen)
		if !utf8.ValidString(got) || len(got) > maxTraceKeyLen || !strings.HasSuffix(got, "...") {
			t.Fatalf("boundTraceString(%q) = %q (len=%d valid=%v)", raw, got, len(got), utf8.ValidString(got))
		}
	}
	if got := boundTraceString("你好", 2); !utf8.ValidString(got) || len(got) > 2 {
		t.Fatalf("boundTraceString short multibyte = %q", got)
	}

	rec := NewOutcomeRecorder()
	rec.Record(longChinese, invalidUTF8)
	rec.Record("ok", "pass")

	reg := prometheus.NewRegistry()
	if err := reg.Register(rec); err != nil {
		t.Fatal(err)
	}
	fams, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather failed: %v", err)
	}
	if len(fams) != 1 || len(fams[0].GetMetric()) != 2 {
		t.Fatalf("unexpected gathered families: %+v", fams)
	}
	for _, entry := range rec.Snapshot() {
		if !utf8.ValidString(entry.Operation) || !utf8.ValidString(entry.Outcome) {
			t.Fatalf("non-UTF8 outcome entry: %+v", entry)
		}
	}
}

func TestRedactDNSURL(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"https://user:pass@dns.example/secret-path?token=abc#frag", "https://dns.example"},
		{"doh://u:p@doh.example:443/dns-query?k=1", "doh://doh.example:443"},
		{"h3://edge.example/path?a=b", "h3://edge.example"},
		{"quic://dns.example:853?token=secret#frag", "quic://dns.example:853"},
		{"tls://user:pass@dot.example:853?auth=1#sec", "tls://dot.example:853"},
		{"tls://user:pass@bad host", "<invalid>"},
		{"https://:bad", "<invalid>"},
		{"1.1.1.1:53", "1.1.1.1:53"},
	} {
		if got := RedactDNSURL(tc.raw); got != tc.want {
			t.Errorf("RedactDNSURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestHTTPExchangeHelpersAndBodyReplaceBytesAndCheckpoint(t *testing.T) {
	budget := membuffer.NewBudget(4096)
	rawReq := httptest.NewRequest(http.MethodPost, "https://example.com/api", strings.NewReader("hello"))
	rawReq.RemoteAddr = "198.51.100.7:12345"
	managedReq := NewHTTPRequest(rawReq, budget)
	ex := &HTTPExchange{
		Request:      managedReq,
		Flow:         Flow{Host: "example.com", Port: 443, Source: netip.MustParseAddrPort("[::ffff:192.0.2.10]:5555")},
		ConnectionID: "c1",
		RequestID:    "r2",
	}
	if ex.ClientID() != "192.0.2.10" {
		t.Fatalf("ClientID IP = %q", ex.ClientID())
	}
	ex.Flow.SourceMAC = [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x05}
	if ex.ClientID() != "02:00:00:00:00:05" {
		t.Fatalf("ClientID MAC = %q", ex.ClientID())
	}
	if got := (&HTTPExchange{Request: managedReq}).ClientID(); got != "198.51.100.7" {
		t.Fatalf("ClientID RemoteAddr = %q", got)
	}

	type ctxKey struct{}
	ex.SetRequestContext(context.WithValue(ex.Request.Head.Context(), ctxKey{}, "v"))
	if ex.Request.Head.Context().Value(ctxKey{}) != "v" {
		t.Fatal("SetRequestContext did not update context")
	}

	// WithStep isolates logger/trace/scope per step and lazily binds connection/request IDs.
	logger := logrus.NewEntry(logrus.StandardLogger()).WithField("plugin_instance", "p1")
	stepEx := ex.WithStep("*.example.com", logger, NewTraceRecorder())
	stepLog := stepEx.Logger()
	if !stepEx.Tracing() || ex.Tracing() || stepEx.MatchedScope != "*.example.com" ||
		stepLog.Data["plugin_instance"] != "p1" || stepLog.Data["connection_id"] != "c1" || stepLog.Data["request_id"] != "r2" {
		t.Fatalf("WithStep binding failed: data=%+v", stepLog.Data)
	}
	if _, leaked := logger.Data["connection_id"]; leaked {
		t.Fatalf("Logger mutated base logger: %+v", logger.Data)
	}

	// Respond constructs a valid local managed response.
	local, err := ex.Respond(http.StatusAccepted, http.Header{"X-Test": {"1"}}, []byte("ok"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	wire, _, err := TakeHTTPResponse(local)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(wire.Body)
	_ = wire.Body.Close()
	if wire.StatusCode != http.StatusAccepted || string(data) != "ok" || wire.Header.Get("X-Test") != "1" {
		t.Fatalf("Respond wire = %d %q %v", wire.StatusCode, data, wire.Header)
	}

	// ReplaceBytes and Checkpoint/Restore.
	origResp := ex.NewResponse(&http.Response{
		StatusCode:    http.StatusOK,
		Header:        http.Header{"Content-Encoding": {"gzip"}, "Etag": {`"v1"`}},
		Body:          io.NopCloser(strings.NewReader("original-bytes")),
		ContentLength: 14,
	})
	defer origResp.Close()
	if err := origResp.SetDelivery(DeliveryStreaming); err != nil {
		t.Fatal(err)
	}
	beforeSeq, beforeAction := origResp.Body().Mutation()
	cp, err := origResp.Checkpoint(t.Context(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if err := origResp.Body().ReplaceBytes([]byte("mutated")); err != nil {
		t.Fatal(err)
	}
	if origResp.Head.Header.Get("Content-Encoding") != "" || origResp.Delivery() != DeliveryDefault {
		t.Fatal("ReplaceBytes did not clear metadata or reset delivery")
	}
	if seq, kind := origResp.Body().Mutation(); seq != beforeSeq+1 || kind != "replaced" {
		t.Fatalf("Mutation after ReplaceBytes = (%d, %q)", seq, kind)
	}
	if err := cp.Restore(origResp); err != nil {
		t.Fatal(err)
	}
	if seq, kind := origResp.Body().Mutation(); seq != beforeSeq || kind != beforeAction ||
		origResp.Head.Header.Get("Content-Encoding") != "gzip" || origResp.Head.Header.Get("Etag") != `"v1"` || origResp.Delivery() != DeliveryStreaming {
		t.Fatalf("Restore did not revert state: seq=%d kind=%q hdr=%v delivery=%v", seq, kind, origResp.Head.Header, origResp.Delivery())
	}
	restoredWire, mode, err := TakeHTTPResponse(origResp)
	if err != nil || mode != DeliveryStreaming {
		t.Fatalf("TakeHTTPResponse: mode=%v err=%v", mode, err)
	}
	restoredBody, _ := io.ReadAll(restoredWire.Body)
	_ = restoredWire.Body.Close()
	cp.Close()
	if !bytes.Equal(restoredBody, []byte("original-bytes")) || budget.Status().Used != 0 {
		t.Fatalf("restored=%q budget=%+v", restoredBody, budget.Status())
	}
}

func TestHTTPRespondBodyBudget(t *testing.T) {
	budget := membuffer.NewBudget(4)
	ex := &HTTPExchange{Request: NewHTTPRequest(httptest.NewRequest(http.MethodGet, "https://example.com/", nil), budget)}
	if resp, err := ex.Respond(http.StatusOK, nil, []byte("large")); resp != nil || !errors.Is(err, membuffer.ErrBudgetExhausted) {
		t.Fatalf("response = %v, error = %v, want budget rejection", resp, err)
	}
	payload := []byte("body")
	resp, err := ex.Respond(http.StatusOK, http.Header{"Etag": {`"body"`}}, payload)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Close()
	if got := budget.Status().Used; got != int64(len(payload)) {
		t.Fatalf("budget used = %d, want %d", got, len(payload))
	}
	clear(payload)
	wire, _, err := TakeHTTPResponse(resp)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(wire.Body)
	if err != nil || string(data) != "body" || wire.Header.Get("Etag") != `"body"` {
		t.Fatalf("body = %q, headers = %v, error = %v", data, wire.Header, err)
	}
	if err := wire.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if got := budget.Status().Used; got != 0 {
		t.Fatalf("budget held after delivery: %d", got)
	}
}

func TestHTTPErrorMessageAndIsolatedHTTPClient(t *testing.T) {
	he := &HTTPError{Status: http.StatusForbidden, Message: "blocked by policy", Err: errors.New("internal secret")}
	if he.Error() != "blocked by policy" || !errors.Is(he, he.Err) {
		t.Fatalf("HTTPError = %q unwrap=%v", he.Error(), he.Unwrap())
	}

	jar, _ := cookiejar.New(nil)
	base := &http.Client{Transport: plainTransport{}, Jar: jar, Timeout: 7 * time.Second}
	iso := (RuntimeServices{HTTPClient: base}).IsolatedHTTPClient()
	if iso == base || iso.Transport != base.Transport || iso.Timeout != 7*time.Second || iso.Jar != nil || base.Jar == nil {
		t.Fatalf("IsolatedHTTPClient did not isolate properly: %+v", iso)
	}
	if err := iso.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect = %v, want ErrUseLastResponse", err)
	}
}
