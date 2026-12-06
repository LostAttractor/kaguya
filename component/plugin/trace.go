// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

import (
	"maps"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxTraceAttrs        = 16
	maxTraceEvents       = 16
	maxTraceEventAttrs   = 8
	maxTraceKeyLen       = 64
	maxTraceValueLen     = 256
	maxTraceNameLen      = 128
	traceRedactedValue   = "[REDACTED]"
)

// TraceAttr is a single key-value annotation attached to a TraceEvent.
type TraceAttr struct {
	Key   string
	Value string
}

// TraceEvent is a bounded, timestamped sub-step emitted by a plugin during an
// observed HTTP or DNS exchange.
type TraceEvent struct {
	Name       string
	OffsetMs   float64
	Attributes map[string]string
}

// TraceSnapshot is an immutable detached copy of plugin-emitted trace metadata.
type TraceSnapshot struct {
	Rule       string
	Reason     string
	Outcome    string
	Attributes map[string]string
	Events     []TraceEvent
}

// IsZero reports whether no trace fields, attributes, or events were recorded.
func (s TraceSnapshot) IsZero() bool {
	return s.Rule == "" && s.Reason == "" && s.Outcome == "" && len(s.Attributes) == 0 && len(s.Events) == 0
}

// TraceRecorder captures bounded, automatically redacted per-exchange plugin
// attribution when live inspection is active. A nil *TraceRecorder is a safe
// zero-allocation no-op so inactive hot paths pay no allocation cost.
type TraceRecorder struct {
	started time.Time
	mu      sync.Mutex
	rule    string
	reason  string
	outcome string
	attrs   map[string]string
	events  []TraceEvent
}

// NewTraceRecorder creates an active TraceRecorder anchored at the current time.
func NewTraceRecorder() *TraceRecorder {
	return &TraceRecorder{started: time.Now()}
}

// Enabled reports whether trace recording is active for this exchange step.
func (t *TraceRecorder) Enabled() bool {
	return t != nil
}

func (t *TraceRecorder) setField(dst *string, value string, maxLen int) {
	value = boundTraceString(value, maxLen)
	t.mu.Lock()
	*dst = value
	t.mu.Unlock()
}

// SetRule records the matched rule, script, or handler name.
func (t *TraceRecorder) SetRule(rule string) {
	if t != nil {
		t.setField(&t.rule, rule, maxTraceValueLen)
	}
}

// SetReason records why the plugin matched, skipped, fell back, or aborted.
func (t *TraceRecorder) SetReason(reason string) {
	if t != nil {
		t.setField(&t.reason, reason, maxTraceValueLen)
	}
}

// SetOutcome records a short plugin-domain outcome label (e.g. "cache_hit", "ad_filtered", "skipped").
func (t *TraceRecorder) SetOutcome(outcome string) {
	if t != nil {
		t.setField(&t.outcome, outcome, maxTraceKeyLen)
	}
}

// SetAttr attaches a bounded key-value attribute. Sensitive keys are redacted
// automatically. Once the attribute limit is reached, new keys are ignored while
// updates to existing keys remain allowed.
func (t *TraceRecorder) SetAttr(key, value string) {
	if t == nil {
		return
	}
	key = boundTraceString(strings.TrimSpace(key), maxTraceKeyLen)
	if key == "" {
		return
	}
	value = sanitizeTraceValue(key, value)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.attrs == nil {
		t.attrs = make(map[string]string, 4)
	}
	if _, exists := t.attrs[key]; !exists && len(t.attrs) >= maxTraceAttrs {
		return
	}
	t.attrs[key] = value
}

// Event appends a bounded sub-step event with a relative millisecond offset.
func (t *TraceRecorder) Event(name string, attrs ...TraceAttr) {
	if t == nil {
		return
	}
	name = boundTraceString(strings.TrimSpace(name), maxTraceNameLen)
	if name == "" {
		return
	}
	offset := max(0, float64(time.Since(t.started))/float64(time.Millisecond))
	var sanitized map[string]string
	for _, attr := range attrs {
		k := boundTraceString(strings.TrimSpace(attr.Key), maxTraceKeyLen)
		if k == "" {
			continue
		}
		if sanitized == nil {
			sanitized = make(map[string]string, min(len(attrs), maxTraceEventAttrs))
		}
		if _, exists := sanitized[k]; !exists && len(sanitized) >= maxTraceEventAttrs {
			continue
		}
		sanitized[k] = sanitizeTraceValue(k, attr.Value)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.events) >= maxTraceEvents {
		return
	}
	t.events = append(t.events, TraceEvent{Name: name, OffsetMs: offset, Attributes: sanitized})
}

// Snapshot returns a detached immutable snapshot of all recorded trace data.
func (t *TraceRecorder) Snapshot() TraceSnapshot {
	if t == nil {
		return TraceSnapshot{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	snap := TraceSnapshot{Rule: t.rule, Reason: t.reason, Outcome: t.outcome}
	if len(t.attrs) > 0 {
		snap.Attributes = maps.Clone(t.attrs)
	}
	if len(t.events) > 0 {
		snap.Events = make([]TraceEvent, len(t.events))
		for i, ev := range t.events {
			snap.Events[i] = TraceEvent{Name: ev.Name, OffsetMs: ev.OffsetMs, Attributes: maps.Clone(ev.Attributes)}
		}
	}
	return snap
}

func boundTraceString(s string, maxLen int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 0 {
		return ""
	}
	if maxLen <= 3 {
		cut := maxLen
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxLen - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func sanitizeTraceValue(key, value string) string {
	lower := strings.ToLower(key)
	if isSensitiveTraceKey(lower) {
		return traceRedactedValue
	}
	switch lower {
	case "upstream":
		value = RedactDNSURL(value)
	case "servers":
		value = redactDNSURLList(value)
	}
	return boundTraceString(value, maxTraceValueLen)
}

func redactDNSURLList(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	first := true
	for part := range strings.SplitSeq(raw, ",") {
		if !first {
			b.WriteByte(',')
		}
		first = false
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			b.WriteString(RedactDNSURL(trimmed))
		} else {
			b.WriteString(part)
		}
	}
	return b.String()
}

// RedactDNSURL strips credentials, queries, fragments, and HTTP paths from DNS
// upstream URLs before exporting them in traces or observation records.
func RedactDNSURL(raw string) string {
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "<invalid>"
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "doh", "h3", "http3":
		return u.Scheme + "://" + u.Host
	default:
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		return u.String()
	}
}

func isSensitiveTraceKey(lower string) bool {
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "set-cookie",
		"password", "passwd", "secret", "token", "jwt", "bearer", "api_key", "apikey",
		"auth", "credential", "credentials", "signature", "sig", "session",
		"private_key", "access_key", "refresh_token", "access_token", "id_token":
		return true
	}
	for _, sep := range []string{"_", "-", "."} {
		if _, suffix, ok := strings.CutLast(lower, sep); ok {
			switch suffix {
			case "token", "secret", "password", "passwd", "cookie", "authorization",
				"credential", "credentials", "signature", "sig", "apikey", "key",
				"jwt", "bearer", "auth", "session":
				return true
			}
		}
	}
	return false
}
