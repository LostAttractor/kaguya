// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
)

func (e *Engine) rewriteResponseBody(response *plugin.HTTPResponse) error {
	r := response.Head
	if r.Request == nil || r.Request.URL == nil || !responseBodyReplaceable(r.Request.Method, r.StatusCode) {
		return nil
	}
	input := urlMatchInput{raw: r.Request.URL.String()}
	return e.rewriteResponseBodyWith(response, &input, regexBudgetFor(r.Request.Context()), nil)
}

func (e *Engine) rewriteResponseBodyWith(response *plugin.HTTPResponse, urlInput *urlMatchInput, budget *regexBudget, tr *plugin.TraceRecorder) error {
	r := response.Head
	if r.Request == nil || r.Request.URL == nil || !responseBodyReplaceable(r.Request.Method, r.StatusCode) {
		return nil
	}
	rules := e.activeConnRules().respBodies
	if len(rules) == 0 {
		return nil
	}
	body, err := e.rewriteBodyWith("http-response", rules, r.Request, response.Body(), r.Header, r.ContentLength, urlInput, budget, tr)
	defer body.Close()
	if body != nil {
		return response.Body().Replace(body)
	}
	return err
}

func (e *Engine) rewriteRequestBody(exchange *plugin.HTTPExchange) error {
	r := exchange.Request.Head
	input := urlMatchInput{raw: r.URL.String()}
	return e.rewriteRequestBodyWith(exchange, &input, regexBudgetFor(r.Context()))
}

func (e *Engine) rewriteRequestBodyWith(exchange *plugin.HTTPExchange, urlInput *urlMatchInput, budget *regexBudget) error {
	rules := e.activeConnRules().reqBodies
	if len(rules) == 0 {
		return nil
	}
	r := exchange.Request.Head
	body, err := e.rewriteBodyWith("http-request", rules, r, exchange.Request.Body(), r.Header, r.ContentLength, urlInput, budget, exchange.Trace())
	defer body.Close()
	if body != nil {
		return exchange.Request.Body().Replace(body)
	}
	return err
}

// Rewrites share one body snapshot and budget. Failed expressions keep the
// preceding value; response overflow replays the original, request overflow fails.
func (e *Engine) rewriteBodyWith(kind string, rules []connBodyRewrite, request *http.Request, source *plugin.Body, header http.Header, length int64, urlInput *urlMatchInput, budget *regexBudget, tr *plugin.TraceRecorder) (*membuffer.View, error) {
	var matches []connBodyRewrite
	reqCtx := request.Context()
	for _, entry := range rules {
		if budget.matchInput(reqCtx, entry.rule.pattern, urlInput) {
			matches = append(matches, entry)
			e.traceRequest(request, "body_rewrite_match", "module", entry.module, "rule", entry.index, "phase", kind)
			e.metrics.match("body_rewrite")
		}
	}
	if err := reqCtx.Err(); err != nil {
		return nil, err
	}
	if err := budget.currentErr(); err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, nil
	}
	isRequest := kind == "http-request"
	recordSkip := func(reason string, metric bool) {
		if metric {
			e.metrics.skip("body_rewrite", reason)
		}
		e.traceRequest(request, "body_rewrite_skip", "reason", reason)
		tr.Event("body_rewrite_skip", plugin.TraceAttr{Key: "phase", Value: kind}, plugin.TraceAttr{Key: "reason", Value: reason})
	}
	if isRequest && (len(request.TransferEncoding) != 0 || strings.EqualFold(header.Get("Expect"), "100-continue")) {
		recordSkip("request_framing", false)
		return nil, nil
	}
	limit := e.options.MaxBodySize
	if length > limit {
		if isRequest {
			return nil, membuffer.ErrTooLarge
		}
		recordSkip("body_limit", true)
		return nil, nil
	}
	raw, err := e.snapshotHTTPBody(reqCtx, source, limit)
	if err != nil {
		replay := errors.Is(err, membuffer.ErrBudgetExhausted) || !isRequest && errors.Is(err, membuffer.ErrTooLarge)
		if reqCtx.Err() != nil {
			err, replay = reqCtx.Err(), false
		}
		if !replay {
			recordSkip("read_failed", true)
			return nil, err
		}
		recordSkip(traceErrorReason(err), true)
		e.logRequest(request, "Surge Body Rewrite skipped; forwarding original body", err)
		return nil, nil
	}
	defer raw.Close()
	release, err := e.acquire(reqCtx, "body_rewrite")
	if err != nil {
		return nil, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(reqCtx, e.options.ScriptTimeout)
	defer cancel()
	body, err := decodeBodyView(ctx, raw, strings.Join(header.Values("Content-Encoding"), ","), limit)
	if err != nil {
		if err := reqCtx.Err(); err != nil {
			return nil, err
		}
		if isRequest && errors.Is(err, membuffer.ErrTooLarge) {
			return nil, err
		}
		reason := "decode_failed"
		if errors.Is(err, membuffer.ErrTooLarge) || errors.Is(err, membuffer.ErrBudgetExhausted) || errors.Is(err, context.DeadlineExceeded) {
			reason = traceErrorReason(err)
		}
		recordSkip(reason, true)
		e.logRequest(request, "Surge Body Rewrite skipped; forwarding original body", err)
		return nil, nil
	}
	decoded := body
	defer func() {
		if body != decoded {
			body.Close()
		}
	}()
	defer decoded.Close()
	for _, match := range matches {
		tracing := e.tracing()
		var started time.Time
		if tracing {
			started = time.Now()
		}
		output, err := match.rule.Apply(ctx, body.Bytes(), limit, e.options.BodyMemory)
		if err != nil {
			reason := traceErrorReason(err)
			e.metrics.skip("body_rewrite", reason)
			if tracing {
				e.traceRequest(request, "body_rewrite_end", "module", match.module, "rule", match.index, "outcome", "failed", "reason", reason, "elapsed_ms", time.Since(started).Milliseconds())
			}
			if tr.Enabled() {
				tr.Event("body_rewrite",
					plugin.TraceAttr{Key: "module", Value: match.module},
					plugin.TraceAttr{Key: "rule", Value: strconv.Itoa(match.index)},
					plugin.TraceAttr{Key: "phase", Value: kind},
					plugin.TraceAttr{Key: "outcome", Value: "failed"},
					plugin.TraceAttr{Key: "reason", Value: reason},
				)
			}
			e.logRequest(request, fmt.Sprintf("Surge Body Rewrite module=%q rule=%d failed; keeping previous body", match.module, match.index), err)
			if budget.currentErr() != nil || ctx.Err() != nil {
				break
			}
			continue
		}
		modified := output != nil && !bytes.Equal(output.Bytes(), body.Bytes())
		if tracing {
			outcome := "unchanged"
			if modified {
				outcome = "modified"
			}
			e.traceRequest(request, "body_rewrite_end", "module", match.module, "rule", match.index, "outcome", outcome, "elapsed_ms", time.Since(started).Milliseconds())
		}
		if tr.Enabled() {
			outcome := "unchanged"
			if modified {
				outcome = "modified"
				tr.SetRule(match.module + ":body_rewrite")
				tr.SetOutcome("rewrite")
				tr.SetReason("body_rewrite")
			}
			tr.Event("body_rewrite",
				plugin.TraceAttr{Key: "module", Value: match.module},
				plugin.TraceAttr{Key: "rule", Value: strconv.Itoa(match.index)},
				plugin.TraceAttr{Key: "phase", Value: kind},
				plugin.TraceAttr{Key: "outcome", Value: outcome},
			)
		}
		if output != nil {
			if body != decoded {
				body.Close()
			}
			body = output
		}
	}
	if body == decoded || bytes.Equal(body.Bytes(), decoded.Bytes()) {
		return nil, nil
	}
	return body.Clone(), nil
}
