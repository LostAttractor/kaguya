// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/tui"
	"github.com/LostAttractor/kaguya/internal/testutil"
	"github.com/LostAttractor/kaguya/pkg/clitable"
)

func TestUIDefaultsToControlAndObserveUIRemoved(t *testing.T) {
	t.Parallel()
	uiCmd := NewUICommand()
	if got := uiCmd.Flags().Lookup("view").DefValue; got != "control" {
		t.Fatalf("ui default --view = %q, want control", got)
	}
	obsCmd := NewObserveCommand()
	if found, _, err := obsCmd.Find([]string{"ui"}); err == nil && found != nil && found != obsCmd {
		t.Fatalf("observe ui should be removed, found subcommand %q", found.Name())
	}
	if v, err := parseTUIView("overview", "flows"); err != nil || v != tui.ViewControl {
		t.Fatalf("parseTUIView(overview) = (%v, %v), want (ViewControl, nil)", v, err)
	}
	if v, err := parseTUIView("", "control"); err != nil || v != tui.ViewControl {
		t.Fatalf("parseTUIView('', control) = (%v, %v), want (ViewControl, nil)", v, err)
	}

	// --non-interactive rejects ui cleanly with an automation hint.
	var stderr bytes.Buffer
	uiCmd.SetErr(&stderr)
	uiCmd.SetArgs([]string{"--non-interactive"})
	if err := uiCmd.Execute(); err == nil || !strings.Contains(err.Error(), "non-interactive") {
		t.Fatalf("expected non-interactive error from ui, got %v", err)
	}

	// Persistent --non-interactive on observe rejects observe -i and observe flows -i.
	for _, args := range [][]string{
		{"-i", "--non-interactive"},
		{"flows", "-i", "--non-interactive"},
	} {
		cmd := NewObserveCommand()
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "non-interactive") {
			t.Fatalf("observe %v expected non-interactive error, got %v", args, err)
		}
	}
}

func TestRunWatchLoopPassesCancelableContextToRender(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var buf bytes.Buffer
	err := runWatchLoop(ctx, &buf, minWatchInterval, false, func(renderCtx context.Context, _ io.Writer) error {
		cancel()
		<-renderCtx.Done()
		return renderCtx.Err()
	})
	if err != nil {
		t.Fatalf("runWatchLoop returned error on cancel: %v", err)
	}
}

func TestPromptSelectFilterAndNumberAndCancel(t *testing.T) {
	t.Parallel()
	theme, _ := clitable.NewTheme(&bytes.Buffer{}, "never")
	opts := []pickerOption{
		{Value: "n1", Label: "HK 01", Detail: "healthy · 12ms", Active: true},
		{Value: "n2", Label: "JP Tokyo 02", Detail: "healthy · 45ms"},
		{Value: "n3", Label: "US West 03", Detail: "degraded · 180ms"},
	}

	// Substring filter narrowing directly to single match
	var out bytes.Buffer
	got, err := promptSelect(strings.NewReader("tokyo\n"), &out, "Nodes", opts, 0, theme)
	if err != nil || got.Value != "n2" {
		t.Fatalf("substring filter got (%+v, %v), want n2", got, err)
	}

	// Numeric choice
	out.Reset()
	got, err = promptSelect(strings.NewReader("3\n"), &out, "Nodes", opts, 0, theme)
	if err != nil || got.Value != "n3" {
		t.Fatalf("numeric choice got (%+v, %v), want n3", got, err)
	}

	// Default on Enter
	out.Reset()
	got, err = promptSelect(strings.NewReader("\n"), &out, "Nodes", opts, 0, theme)
	if err != nil || got.Value != "n1" {
		t.Fatalf("enter default got (%+v, %v), want n1", got, err)
	}

	// Cancel with 'q'
	out.Reset()
	if _, err := promptSelect(strings.NewReader("q\n"), &out, "Nodes", opts, 0, theme); err != errSelectionCanceled {
		t.Fatalf("cancel got err=%v, want errSelectionCanceled", err)
	}
}

func TestStatusWatchJSONAndNonInteractiveGuard(t *testing.T) {
	t.Setenv("KAGUYA_API_KEY", "watch-secret")
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, api.StatusSnapshot{
			Schema:  api.StatusSchemaVersion,
			Version: "test",
			Stats:   api.PathStats{ActiveConnections: int64(n)},
		}, jsonv1.FormatDurationAsNano(true))
	}))
	defer srv.Close()
	t.Setenv("KAGUYA_API_CA", testutil.TLSFile(t, srv))

	ctx, cancel := context.WithTimeout(t.Context(), 350*time.Millisecond)
	defer cancel()
	cmd := NewStatusCommand()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--api", srv.URL, "--watch", "--interval", "250ms", "--json", "--non-interactive"})
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatalf("status --watch --json failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 NDJSON frames, got %d (%q)", len(lines), stdout.String())
	}
	var snap api.StatusSnapshot
	if err := json.Unmarshal([]byte(lines[0]), &snap, jsonv1.FormatDurationAsNano(true)); err != nil || snap.Version != "test" {
		t.Fatalf("invalid first JSON frame: %v %+v", err, snap)
	}

	// Guard: --interactive + --non-interactive rejected
	cmd2 := NewStatusCommand()
	cmd2.SetArgs([]string{"--interactive", "--non-interactive"})
	if err := cmd2.Execute(); err == nil || !strings.Contains(err.Error(), "non-interactive") {
		t.Fatalf("expected error for --interactive --non-interactive, got %v", err)
	}
}

func TestSelectorInteractiveAndNonInteractiveAutomation(t *testing.T) {
	t.Setenv("KAGUYA_API_KEY", "selector-secret")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CI", "")
	t.Setenv("KAGUYA_NON_INTERACTIVE", "")
	var selectedGroup, selectedNode string
	lat := 25.0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/selectors":
			_ = json.MarshalWrite(w, api.SelectorsResponse{
				Selectors: []api.SelectorState{{
					Name:          "proxy",
					NodeID:        "n1",
					DefaultNodeID: "n1",
					Nodes: []api.SelectorNode{
						{ID: "n1", Name: "HK 01", Health: api.NodeHealthHealthy, LatencyMS: &lat},
						{ID: "n2", Name: "JP 02", Health: api.NodeHealthHealthy, LatencyMS: &lat},
					},
				}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/selectors/proxy":
			var body struct {
				NodeID string `json:"node_id"`
			}
			_ = json.UnmarshalRead(r.Body, &body)
			selectedGroup = "proxy"
			selectedNode = body.NodeID
			_ = json.MarshalWrite(w, api.SelectorState{
				Name:       "proxy",
				NodeID:     body.NodeID,
				Overridden: true,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("KAGUYA_API_CA", testutil.TLSFile(t, srv))

	// Non-interactive `selector set` with missing args fails immediately.
	cmdFail := NewSelectorCommand()
	cmdFail.SetArgs([]string{"--api", srv.URL, "set", "--non-interactive"})
	if err := cmdFail.Execute(); err == nil || !strings.Contains(err.Error(), "requires GROUP and NODE") {
		t.Fatalf("expected non-interactive missing-args error, got %v", err)
	}

	// Interactive `selector -i` chooses group 1 then filters node "JP".
	cmdInt := NewSelectorCommand()
	var out bytes.Buffer
	cmdInt.SetIn(strings.NewReader("1\nJP\n"))
	cmdInt.SetOut(&out)
	cmdInt.SetErr(&bytes.Buffer{})
	cmdInt.SetArgs([]string{"--api", srv.URL, "-i", "--color", "never"})
	if err := cmdInt.Execute(); err != nil {
		t.Fatalf("selector -i failed: %v", err)
	}
	if selectedGroup != "proxy" || selectedNode != "n2" {
		t.Fatalf("selected (%q, %q), want (proxy, n2)", selectedGroup, selectedNode)
	}
}
