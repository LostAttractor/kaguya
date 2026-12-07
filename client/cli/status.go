// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Package cli contains API-only commands shared by kaguya and kaguya-client.
package cli

import (
	"context"
	jsonv1 "encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/status"
	"github.com/LostAttractor/kaguya/client/tui"
	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/spf13/cobra"
)

func NewStatusCommand() *cobra.Command {
	var connection Connection
	var verbose, recent, raw, watch, interactive, nonInteractive bool
	var interval time.Duration
	var colorMode string
	command := &cobra.Command{
		Use:          "status",
		Short:        "Show or live-watch the status of the running kaguya daemon through its API.",
		Example:      "  status\n  status -v\n  status --recent\n  status --watch --recent\n  status --watch --json\n  status --interactive",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), colorMode)
			if err != nil {
				return err
			}
			if interactive {
				if nonInteractive || isNonInteractiveEnv() {
					return fmt.Errorf("--interactive cannot be used in non-interactive mode; use `status --json` or `status --watch --json` for automation")
				}
				return runObserveTUI(cmd, &connection, theme.Color, tui.ViewControl, api.FlowFilter{}, &observeFlowFlags{})
			}
			resolved := "never"
			if theme.Color {
				resolved = "always"
			}
			if err := status.SetColorMode(resolved); err != nil {
				return err
			}
			renderSnapshot := func(w io.Writer, snapshot *api.StatusSnapshot) error {
				if raw {
					return WriteJSON(w, snapshot, jsonv1.FormatDurationAsNano(true))
				}
				if recent {
					status.PrintRecent(w, snapshot)
				} else {
					status.Print(w, snapshot, verbose)
				}
				return nil
			}
			if watch {
				remote, err := connection.Open()
				if err != nil {
					return err
				}
				defer remote.Close()
				clearScreen := !raw && isWriterTTY(cmd.OutOrStdout()) && !nonInteractive && !isNonInteractiveEnv()
				return runWatchLoop(cmd.Context(), cmd.OutOrStdout(), interval, clearScreen, func(ctx context.Context, w io.Writer) error {
					snapshot, err := remote.Status(ctx)
					if err != nil {
						if errorsIsContextCanceled(ctx, err) {
							return err
						}
						return connection.wrapError(err)
					}
					if err := renderSnapshot(w, snapshot); err != nil {
						return err
					}
					if clearScreen {
						fmt.Fprintf(w, "\n%s\n", theme.Dim(fmt.Sprintf("Refreshing every %s · Press Ctrl+C to exit", interval)))
					}
					return nil
				})
			}
			snapshot, err := WithProgress(cmd, "Fetching status...", func() (*api.StatusSnapshot, error) {
				return connection.Status(cmd.Context())
			})
			if err != nil {
				return err
			}
			return renderSnapshot(cmd.OutOrStdout(), snapshot)
		},
	}
	connection.Bind(command.Flags())
	BindColorFlag(command, &colorMode)
	command.Flags().BoolVar(&raw, "json", false, "Print the API snapshot as JSON (NDJSON stream with --watch)")
	command.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show detailed network and path health")
	command.Flags().BoolVar(&recent, "recent", false, "Show group selections, recent connectivity and traffic")
	command.Flags().BoolVarP(&watch, "watch", "w", false, "Continuously refresh status in place (or stream JSON lines with --json)")
	command.Flags().DurationVar(&interval, "interval", defaultWatchInterval, "Refresh interval for --watch")
	command.Flags().BoolVarP(&interactive, "interactive", "i", false, "Launch the interactive Control/Overview console (`ui --view control`)")
	command.Flags().BoolVar(&nonInteractive, "non-interactive", false, "Disable interactive prompts and terminal animations for automation")
	command.MarkFlagsMutuallyExclusive("verbose", "recent", "json")
	command.MarkFlagsMutuallyExclusive("interactive", "watch")
	command.MarkFlagsMutuallyExclusive("interactive", "json")
	return command
}

func errorsIsContextCanceled(ctx context.Context, err error) bool {
	return ctx.Err() != nil && err != nil
}
