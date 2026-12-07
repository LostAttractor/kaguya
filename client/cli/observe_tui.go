// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"fmt"
	"strings"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/tui"
	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/spf13/cobra"
)

// NewUICommand builds the unified top-level interactive console command (`ui`).
// It defaults to the lightweight Control/Overview workspace (status, selectors,
// clients, plugins, route explain) without activating the Observe pipeline
// until the user selects an observability view (`--view flows|l7|dns|stats|topology`
// or keys 1-5 inside the console).
func NewUICommand() *cobra.Command {
	var connection Connection
	var flowFlags observeFlowFlags
	var viewName string
	var nonInteractive bool
	colorMode := "auto"
	cmd := &cobra.Command{
		Use:          "ui",
		Aliases:      []string{"tui", "live", "top", "console"},
		Short:        "Launch the unified interactive console (defaults to lightweight Control/Overview; loads Observe on demand).",
		Example:      "  ui\n  ui --view stats\n  ui --view flows --verdict proxy\n  ui --view topology\n  ui --view l7\n  ui --view dns",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if nonInteractive || isNonInteractiveEnv() {
				return fmt.Errorf("interactive terminal UI is disabled in non-interactive mode; use `status --json`, `selector --json`, or `observe flows --json` for automation")
			}
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), colorMode)
			if err != nil {
				return err
			}
			view, err := parseTUIView(viewName, "control")
			if err != nil {
				return err
			}
			filter, err := flowFlags.toFilter()
			if err != nil {
				return err
			}
			return runObserveTUI(cmd, &connection, theme.Color, view, filter, &flowFlags)
		},
	}
	connection.Bind(cmd.Flags())
	BindColorFlag(cmd, &colorMode)
	cmd.Flags().BoolVar(&nonInteractive, "non-interactive", false, "Fail fast instead of attempting to open an interactive terminal UI")
	flowFlags.bindFilters(cmd.Flags(), 50)
	cmd.Flags().StringVar(&viewName, "view", "control", "Initial workspace tab: control (overview), flows, l7, dns, stats, or topology")
	return cmd
}

func parseTUIView(raw, defaultView string) (tui.ViewMode, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		v = defaultView
	}
	switch v {
	case "flows", "flow":
		return tui.ViewFlows, nil
	case "l7", "http":
		return tui.ViewL7, nil
	case "dns":
		return tui.ViewDNS, nil
	case "stats", "stat":
		return tui.ViewStats, nil
	case "topology", "topo":
		return tui.ViewTopology, nil
	case "control", "ctrl", "overview", "status", "selectors":
		return tui.ViewControl, nil
	default:
		return tui.ViewControl, fmt.Errorf("invalid --view %q (expected control, flows, l7, dns, stats, or topology)", raw)
	}
}

func runObserveTUI(cmd *cobra.Command, connection *Connection, color bool, view tui.ViewMode, filter api.FlowFilter, flags *observeFlowFlags) error {
	if isNonInteractiveEnv() {
		return fmt.Errorf("interactive terminal UI is disabled in non-interactive mode; use `status --json`, `selector --json`, or `observe flows --json` for automation")
	}
	remote, err := connection.Open()
	if err != nil {
		return err
	}
	defer remote.Close()

	ctx, stopSig := withInterruptContext(cmd.Context())
	defer stopSig()

	cfg := tui.Config{
		Endpoint:    connection.endpoint,
		InitialView: view,
		FlowFilter:  filter,
		Window:      filter.Window,
		SortBy:      flags.sortBy,
		Order:       flags.order,
		Color:       color,
	}
	if cmd.Flags().Changed("limit") {
		cfg.FlowQueryLimit = flags.limit
	}
	return connection.wrapError(tui.Run(ctx, cmd.InOrStdin(), cmd.OutOrStdout(), tui.ClientBackend{Client: remote}, cfg))
}
