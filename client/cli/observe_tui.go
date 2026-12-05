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

// NewUICommand builds the top-level interactive Moon console command (`ui`)
// aligned across kaguya, kaguya-client, and `observe ui`.
func NewUICommand() *cobra.Command {
	var connection Connection
	colorMode := "auto"
	cmd := newObserveTUICommand(&connection, &colorMode)
	connection.Bind(cmd.Flags())
	cmd.Flags().StringVar(&colorMode, "color", "auto", "Color output: auto, always, or never")
	return cmd
}

func newObserveTUICommand(connection *Connection, colorMode *string) *cobra.Command {
	var flowFlags observeFlowFlags
	var viewName string
	cmd := &cobra.Command{
		Use:          "ui",
		Aliases:      []string{"tui", "live", "top", "console"},
		Short:        "Launch the interactive Moon terminal console (Flows, L7, DNS, Stats, Topology, Control).",
		Example:      "  ui\n  observe ui --view l7\n  observe ui --view topology\n  observe ui --view control\n  observe ui --verdict proxy --window 15m",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), *colorMode)
			if err != nil {
				return err
			}
			view, err := parseTUIView(viewName)
			if err != nil {
				return err
			}
			filter, err := flowFlags.toFilter()
			if err != nil {
				return err
			}
			return runObserveTUI(cmd, connection, theme.Color, view, filter, &flowFlags)
		},
	}
	flowFlags.bindFilters(cmd.Flags(), 50)
	cmd.Flags().StringVar(&viewName, "view", "flows", "Initial workspace tab: flows, l7, dns, stats, topology, or control")
	return cmd
}

func parseTUIView(raw string) (tui.ViewMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "flows", "flow":
		return tui.ViewFlows, nil
	case "l7", "http":
		return tui.ViewL7, nil
	case "dns":
		return tui.ViewDNS, nil
	case "stats", "stat":
		return tui.ViewStats, nil
	case "topology", "topo":
		return tui.ViewTopology, nil
	case "control", "ctrl", "status", "selectors":
		return tui.ViewControl, nil
	default:
		return tui.ViewFlows, fmt.Errorf("invalid --view %q (expected flows, l7, dns, stats, topology, or control)", raw)
	}
}

func runObserveTUI(cmd *cobra.Command, connection *Connection, color bool, view tui.ViewMode, filter api.FlowFilter, flags *observeFlowFlags) error {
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
