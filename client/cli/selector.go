// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/api"
	"github.com/LostAttractor/kaguya/client/status"
	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/LostAttractor/kaguya/pkg/terminaltext"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func pickSelectorGroup(cmd *cobra.Command, selectors []api.SelectorState, theme clitable.Theme) (api.SelectorState, error) {
	if len(selectors) == 0 {
		return api.SelectorState{}, errors.New("no active selector groups")
	}
	options := make([]pickerOption, len(selectors))
	for i, g := range selectors {
		cur := g.NodeID
		if idx := slices.IndexFunc(g.Nodes, func(n api.SelectorNode) bool { return n.ID == g.NodeID }); idx != -1 && g.Nodes[idx].Name != "" {
			cur = g.Nodes[idx].Name
		}
		detail := fmt.Sprintf("selected: %s (%d candidates)", cur, len(g.Nodes))
		if g.Overridden {
			detail += " [override]"
		}
		options[i] = pickerOption{
			Value:  g.Name,
			Label:  g.Name,
			Detail: detail,
			Active: g.Overridden,
		}
	}
	chosen, err := promptSelect(cmd.InOrStdin(), cmd.OutOrStdout(), "Choose Selector Group", options, 0, theme)
	if err != nil {
		return api.SelectorState{}, err
	}
	idx := slices.IndexFunc(selectors, func(g api.SelectorState) bool { return g.Name == chosen.Value })
	return selectors[idx], nil
}

func pickSelectorNode(cmd *cobra.Command, group api.SelectorState, theme clitable.Theme) (string, error) {
	if len(group.Nodes) == 0 {
		return "", fmt.Errorf("selector %q has no candidate nodes", group.Name)
	}
	options := make([]pickerOption, len(group.Nodes))
	defaultIdx := 0
	for i, node := range group.Nodes {
		label := node.Name
		if label == "" {
			label = node.ID
		}
		parts := []string{string(node.Health)}
		if node.LatencyMS != nil {
			parts = append(parts, fmt.Sprintf("%.0fms", *node.LatencyMS))
		}
		if node.ID == group.DefaultNodeID {
			parts = append(parts, "default")
		}
		active := node.ID == group.NodeID
		if active {
			defaultIdx = i
		}
		options[i] = pickerOption{
			Value:  node.ID,
			Label:  label,
			Detail: strings.Join(parts, " · "),
			Active: active,
		}
	}
	chosen, err := promptSelect(cmd.InOrStdin(), cmd.OutOrStdout(), "Select Node for "+group.Name, options, defaultIdx, theme)
	if err != nil {
		return "", err
	}
	return chosen.Value, nil
}

// NewSelectorCommand manages daemon-owned choices over the same API as the UI.
func NewSelectorCommand() *cobra.Command {
	var connection Connection
	var raw, watch, interactive, nonInteractive bool
	var interval time.Duration
	var colorMode string

	printSelectors := func(w io.Writer, response *api.SelectorsResponse, groupFilter string, theme clitable.Theme) error {
		if groupFilter != "" {
			index := slices.IndexFunc(response.Selectors, func(group api.SelectorState) bool { return group.Name == groupFilter })
			if index == -1 {
				return fmt.Errorf("selector %q not found", groupFilter)
			}
			return printSelector(w, response.Selectors[index], raw, theme)
		}
		if raw {
			return WriteJSON(w, response)
		}
		if len(response.Selectors) == 0 {
			_, err := fmt.Fprintln(w, "No active selector groups.")
			return err
		}
		for i, group := range response.Selectors {
			if i > 0 {
				if _, err := fmt.Fprintln(w); err != nil {
					return err
				}
			}
			if err := printSelector(w, group, false, theme); err != nil {
				return err
			}
		}
		return nil
	}

	command := &cobra.Command{
		Use:          "selector [GROUP]",
		Short:        "List, live-watch, or interactively choose selector candidates.",
		Example:      "  selector\n  selector proxy\n  selector --watch\n  selector --interactive\n  selector set proxy \"HK 01\"\n  selector set\n  selector reset proxy",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), colorMode)
			if err != nil {
				return err
			}
			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()

			groupFilter := ""
			if len(args) != 0 {
				groupFilter = args[0]
			}
			if interactive {
				if nonInteractive || isNonInteractiveEnv() || raw {
					return fmt.Errorf("--interactive cannot be used in non-interactive or --json mode; use `selector set GROUP NODE` for automation")
				}
				response, err := WithProgress(cmd, "Fetching selectors...", func() (*api.SelectorsResponse, error) {
					return remote.Selectors(cmd.Context())
				})
				if err != nil {
					return connection.wrapError(err)
				}
				var group api.SelectorState
				if groupFilter != "" {
					idx := slices.IndexFunc(response.Selectors, func(g api.SelectorState) bool { return g.Name == groupFilter })
					if idx == -1 {
						return fmt.Errorf("selector %q not found", groupFilter)
					}
					group = response.Selectors[idx]
				} else {
					group, err = pickSelectorGroup(cmd, response.Selectors, theme)
					if err != nil {
						if errors.Is(err, errSelectionCanceled) {
							return nil
						}
						return err
					}
				}
				nodeID, err := pickSelectorNode(cmd, group, theme)
				if err != nil {
					if errors.Is(err, errSelectionCanceled) {
						return nil
					}
					return err
				}
				state, err := WithProgress(cmd, "Selecting node...", func() (*api.SelectorState, error) {
					return remote.SelectNode(cmd.Context(), group.Name, nodeID)
				})
				if err != nil {
					return connection.wrapError(err)
				}
				return printSelector(cmd.OutOrStdout(), *state, false, theme)
			}

			if watch {
				clearScreen := !raw && isWriterTTY(cmd.OutOrStdout()) && !nonInteractive && !isNonInteractiveEnv()
				return runWatchLoop(cmd.Context(), cmd.OutOrStdout(), interval, clearScreen, func(ctx context.Context, w io.Writer) error {
					response, err := remote.Selectors(ctx)
					if err != nil {
						if errorsIsContextCanceled(ctx, err) {
							return err
						}
						return connection.wrapError(err)
					}
					if err := printSelectors(w, response, groupFilter, theme); err != nil {
						return err
					}
					if clearScreen {
						fmt.Fprintf(w, "\n%s\n", theme.Dim(fmt.Sprintf("Refreshing every %s · Press Ctrl+C to exit", interval)))
					}
					return nil
				})
			}

			response, err := WithProgress(cmd, "Fetching selectors...", func() (*api.SelectorsResponse, error) {
				return remote.Selectors(cmd.Context())
			})
			if err != nil {
				return connection.wrapError(err)
			}
			return printSelectors(cmd.OutOrStdout(), response, groupFilter, theme)
		},
	}
	connection.Bind(command.PersistentFlags())
	command.PersistentFlags().BoolVar(&raw, "json", false, "Print the API response as JSON")
	command.PersistentFlags().BoolVar(&nonInteractive, "non-interactive", false, "Disable interactive prompts and terminal animations for automation")
	bindPersistentColorFlag(command, &colorMode)
	command.Flags().BoolVarP(&watch, "watch", "w", false, "Continuously refresh selectors and node health (or stream JSON lines with --json)")
	command.Flags().DurationVar(&interval, "interval", defaultWatchInterval, "Refresh interval for --watch")
	command.Flags().BoolVarP(&interactive, "interactive", "i", false, "Interactively pick a selector group and node")
	command.MarkFlagsMutuallyExclusive("interactive", "watch")

	set := &cobra.Command{
		Use:          "set [GROUP] [NODE]",
		Short:        "Save a choice by exact node name/ID, or pick interactively when arguments are omitted on a TTY.",
		Example:      "  selector set proxy \"HK 01\"\n  selector set proxy node-id-1\n  selector set proxy\n  selector set",
		Args:         cobra.MaximumNArgs(2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), colorMode)
			if err != nil {
				return err
			}
			if len(args) < 2 && !isInteractiveSession(cmd, nonInteractive) {
				return fmt.Errorf("selector set requires GROUP and NODE arguments in non-interactive mode (usage: selector set GROUP NODE)")
			}
			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()
			spinner := startProgress(cmd, "Fetching selectors...")
			response, err := remote.Selectors(cmd.Context())
			spinner.Stop()
			if err != nil {
				return connection.wrapError(err)
			}

			var group api.SelectorState
			if len(args) >= 1 {
				index := slices.IndexFunc(response.Selectors, func(g api.SelectorState) bool { return g.Name == args[0] })
				if index == -1 {
					return fmt.Errorf("selector %q not found", args[0])
				}
				group = response.Selectors[index]
			} else {
				group, err = pickSelectorGroup(cmd, response.Selectors, theme)
				if err != nil {
					if errors.Is(err, errSelectionCanceled) {
						return nil
					}
					return err
				}
			}

			var id string
			if len(args) == 2 {
				nodes := group.Nodes
				if i := slices.IndexFunc(nodes, func(node api.SelectorNode) bool { return node.ID == args[1] }); i != -1 {
					id = nodes[i].ID
				} else {
					var matches []string
					for _, node := range nodes {
						if node.Name == args[1] {
							matches = append(matches, node.ID)
						}
					}
					switch len(matches) {
					case 1:
						id = matches[0]
					case 0:
					default:
						return fmt.Errorf("node name %q is ambiguous in selector %q (matching IDs: %s); specify a node ID", args[1], group.Name, terminaltext.Compact(strings.Join(matches, ", ")))
					}
				}
				if id == "" {
					return fmt.Errorf("node %q not found in selector %q", args[1], group.Name)
				}
			} else {
				id, err = pickSelectorNode(cmd, group, theme)
				if err != nil {
					if errors.Is(err, errSelectionCanceled) {
						return nil
					}
					return err
				}
			}

			state, err := WithProgress(cmd, "Selecting node...", func() (*api.SelectorState, error) {
				return remote.SelectNode(cmd.Context(), group.Name, id)
			})
			if err != nil {
				return connection.wrapError(err)
			}
			return printSelector(cmd.OutOrStdout(), *state, raw, theme)
		},
	}
	reset := &cobra.Command{
		Use:          "reset [GROUP]",
		Short:        "Clear a saved choice and restore the configured default (interactive picker if GROUP omitted on a TTY).",
		Example:      "  selector reset proxy\n  selector reset",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), colorMode)
			if err != nil {
				return err
			}
			if len(args) == 0 && !isInteractiveSession(cmd, nonInteractive) {
				return fmt.Errorf("selector reset requires a GROUP argument in non-interactive mode (usage: selector reset GROUP)")
			}
			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()
			groupName := ""
			if len(args) == 1 {
				groupName = args[0]
			} else {
				response, err := WithProgress(cmd, "Fetching selectors...", func() (*api.SelectorsResponse, error) {
					return remote.Selectors(cmd.Context())
				})
				if err != nil {
					return connection.wrapError(err)
				}
				group, err := pickSelectorGroup(cmd, response.Selectors, theme)
				if err != nil {
					if errors.Is(err, errSelectionCanceled) {
						return nil
					}
					return err
				}
				groupName = group.Name
			}
			state, err := WithProgress(cmd, "Resetting selector...", func() (*api.SelectorState, error) {
				return remote.ResetSelector(cmd.Context(), groupName)
			})
			if err != nil {
				return connection.wrapError(err)
			}
			return printSelector(cmd.OutOrStdout(), *state, raw, theme)
		},
	}
	command.AddCommand(set, reset)
	return command
}

func printSelector(w io.Writer, group api.SelectorState, raw bool, theme clitable.Theme) error {
	if raw {
		return WriteJSON(w, group)
	}
	var output strings.Builder
	title := terminaltext.Compact(group.Name)
	if group.Overridden {
		title += " (overridden)"
	}
	fmt.Fprintln(&output, theme.Section(title))
	if saved := group.SavedSelection; saved != nil {
		fmt.Fprintf(&output, "Saved: %s (%s)\n", terminaltext.Compact(saved.Name), terminaltext.Compact(saved.Status))
		if saved.Status != "matched" {
			fmt.Fprintln(&output, theme.Warn("Using the startup choice temporarily; the saved choice is retained."))
		}
	}
	showLatency := slices.ContainsFunc(group.Nodes, func(node api.SelectorNode) bool { return node.LatencyMS != nil })
	header := table.Row{"", "ID", "NAME", "STATE"}
	if showLatency {
		header = append(header, "LATENCY")
	}
	rows := make([]table.Row, 0, len(group.Nodes))
	for _, node := range group.Nodes {
		selected := node.ID == group.NodeID
		marker := ""
		if selected {
			marker = theme.Highlight("*")
		}
		id := terminaltext.Compact(node.ID)
		name := terminaltext.Compact(node.Name)
		if selected {
			id = theme.Highlight(id)
			name = theme.Highlight(name)
		}
		stateCell := selectorStateCell(node, node.ID == group.DefaultNodeID, theme)
		row := table.Row{marker, id, name, stateCell}
		if showLatency {
			latency := "-"
			if node.LatencyMS != nil {
				latency = fmt.Sprintf("%.0fms", *node.LatencyMS)
			}
			row = append(row, latency)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		fmt.Fprintln(&output, theme.Dim("No candidate nodes."))
	} else {
		fmt.Fprintln(&output, theme.Table(header, rows))
	}
	_, err := io.WriteString(w, output.String())
	return err
}

func selectorStateCell(node api.SelectorNode, isDefault bool, theme clitable.Theme) any {
	label := status.NodeHealthLabel(node.Health)
	var notes []string
	if node.Checking {
		notes = append(notes, "checking")
	}
	if isDefault {
		notes = append(notes, "default")
	}
	colorFn := func(v string) string {
		switch node.Health {
		case api.NodeHealthHealthy:
			return theme.OK(v)
		case api.NodeHealthUnhealthy:
			return theme.Error(v)
		default:
			return theme.Warn(v)
		}
	}
	if len(notes) == 0 {
		return colorFn(label)
	}
	return clitable.WithParen(label, strings.Join(notes, ", ")).Decorate(colorFn)
}
