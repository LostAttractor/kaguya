// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/LostAttractor/kaguya/api"
	apiclient "github.com/LostAttractor/kaguya/api/client"
	"github.com/LostAttractor/kaguya/client/tui"
	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/LostAttractor/kaguya/pkg/terminaltext"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func newObserveInspectCommand(connection *Connection, raw *bool, colorMode *string) *cobra.Command {
	runInspect := func(progress string, fn func(*cobra.Command, *apiclient.Client) (*api.InspectStatus, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), *colorMode)
			if err != nil {
				return err
			}
			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()
			status, err := WithProgress(cmd, progress, func() (*api.InspectStatus, error) {
				return fn(cmd, remote)
			})
			if err != nil {
				return connection.wrapError(err)
			}
			if *raw {
				return WriteJSON(cmd.OutOrStdout(), status)
			}
			return printInspectStatus(cmd.OutOrStdout(), status, theme)
		}
	}
	runStatus := runInspect("Fetching L7 inspect status...", func(cmd *cobra.Command, remote *apiclient.Client) (*api.InspectStatus, error) {
		return remote.InspectStatus(cmd.Context())
	})

	root := &cobra.Command{
		Use:          "inspect",
		Short:        "Manage dynamic MITM L7 inspection and query captured exchanges.",
		Example:      "  observe inspect status\n  observe inspect enable --host '*.example.com' --capture-body\n  observe inspect enable --plugin surge\n  observe inspect list --host example.com\n  observe inspect show l7-1 --body",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runStatus,
	}

	statusCmd := &cobra.Command{
		Use:          "status",
		Short:        "Show current MITM L7 inspect configuration and buffer budget.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runStatus,
	}

	var hosts, addHosts, removeHosts, pluginIDs []string
	var ports []int
	var captureBody, noRedact bool
	var maxBodyBytes int64
	enableCmd := &cobra.Command{
		Use:          "enable",
		Short:        "Enable or update dynamic MITM L7 inspection without reloading.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: runInspect("Updating L7 inspect settings...", func(cmd *cobra.Command, remote *apiclient.Client) (*api.InspectStatus, error) {
			cfg := api.InspectUpdateRequest{
				Enabled: new(true), Hosts: hosts, AddHosts: addHosts, RemoveHosts: removeHosts, Ports: ports,
			}
			if cmd.Flags().Changed("host") {
				cfg.Plugins = []string{}
			}
			if cmd.Flags().Changed("plugin") {
				cfg.Plugins = nil
				for _, rawID := range pluginIDs {
					if id := strings.TrimSpace(rawID); id != "" && !slices.Contains(cfg.Plugins, id) {
						cfg.Plugins = append(cfg.Plugins, id)
					}
				}
				if len(cfg.Plugins) == 0 {
					return nil, fmt.Errorf("--plugin requires at least one plugin instance ID")
				}
				if !cmd.Flags().Changed("host") && !cmd.Flags().Changed("add-host") {
					cfg.Hosts = []string{}
				}
			}
			if cmd.Flags().Changed("capture-body") {
				cfg.CaptureBody = &captureBody
			}
			if cmd.Flags().Changed("max-body-bytes") {
				cfg.MaxBodyBytes = &maxBodyBytes
			}
			if cmd.Flags().Changed("no-redact-headers") {
				cfg.RedactHeaders = new(!noRedact)
			}
			return remote.UpdateInspect(cmd.Context(), cfg)
		}),
	}
	enableCmd.Flags().StringSliceVar(&hosts, "host", nil, "Replace host rules (globs, IPs, '!exclude', optional ':port')")
	enableCmd.Flags().StringSliceVar(&addHosts, "add-host", nil, "Incrementally add host rule(s) without replacing existing rules")
	enableCmd.Flags().StringSliceVar(&removeHosts, "remove-host", nil, "Incrementally remove host rule(s)")
	enableCmd.Flags().StringSliceVar(&pluginIDs, "plugin", nil, "Enable inspect for the declared HTTP scopes of plugin instance ID(s)")
	enableCmd.Flags().IntSliceVar(&ports, "ports", nil, "Default ports when a host rule omits :port")
	enableCmd.Flags().BoolVar(&captureBody, "capture-body", false, "Capture request/response bodies within budget")
	enableCmd.Flags().Int64Var(&maxBodyBytes, "max-body-bytes", 0, "Per-message body capture cap in bytes (max 4 MiB)")
	enableCmd.Flags().BoolVar(&noRedact, "no-redact-headers", false, "Disable redaction of sensitive headers (Authorization, Cookie, etc.)")

	clearCmd := &cobra.Command{
		Use:          "clear",
		Short:        "Clear all captured L7 exchanges and bodies from memory.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: runInspect("Clearing captured L7 exchanges...", func(cmd *cobra.Command, remote *apiclient.Client) (*api.InspectStatus, error) {
			return remote.ClearL7(cmd.Context())
		}),
	}

	disableCmd := &cobra.Command{
		Use:          "disable",
		Short:        "Disable dynamic MITM L7 inspection.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: runInspect("Disabling L7 inspect...", func(cmd *cobra.Command, remote *apiclient.Client) (*api.InspectStatus, error) {
			return remote.UpdateInspect(cmd.Context(), api.InspectUpdateRequest{Enabled: new(false)})
		}),
	}

	listCmd := newObserveL7QueryCommand("list", []string{"l7"}, connection, raw, colorMode)

	var showBody bool
	showCmd := &cobra.Command{
		Use:          "show EXCHANGE-ID",
		Short:        "Show headers, timings, plugin mutations, and optional bodies for an L7 exchange.",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), *colorMode)
			if err != nil {
				return err
			}
			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()
			detail, err := WithProgress(cmd, "Fetching L7 exchange "+args[0]+"...", func() (*api.L7ExchangeDetail, error) {
				return remote.L7Exchange(cmd.Context(), args[0])
			})
			if err != nil {
				return connection.wrapError(err)
			}
			var body *api.L7BodyResponse
			if showBody {
				body, err = remote.L7Body(cmd.Context(), args[0])
				if err != nil {
					return connection.wrapError(err)
				}
			}
			if *raw {
				if body != nil {
					return WriteJSON(cmd.OutOrStdout(), struct {
						Detail *api.L7ExchangeDetail `json:"detail"`
						Body   *api.L7BodyResponse   `json:"body"`
					}{Detail: detail, Body: body})
				}
				return WriteJSON(cmd.OutOrStdout(), detail)
			}
			return printL7Detail(cmd.OutOrStdout(), detail, body, theme)
		},
	}
	showCmd.Flags().BoolVar(&showBody, "body", false, "Also fetch and display captured request/response bodies")

	root.AddCommand(statusCmd, enableCmd, disableCmd, clearCmd, listCmd, showCmd)
	return root
}

func newObserveL7QueryCommand(use string, aliases []string, connection *Connection, raw *bool, colorMode *string) *cobra.Command {
	var l7Hosts, l7Methods, l7Protocols, l7Outbounds, l7Statuses, l7Plugins []string
	var l7FlowID uint64
	var l7Mutated, follow, reconnect bool
	var l7Search, output string
	var l7Limit int
	var timeRange observeTimeFlags
	cmd := &cobra.Command{
		Use:          use,
		Aliases:      aliases,
		Short:        "Query or stream captured L7 HTTP, WebSocket, and gRPC exchanges.",
		Example:      "  observe l7 --window 15m --host example.com\n  observe l7 -f --status 4xx --method POST\n  observe l7 --plugin surge --mutated -o dict",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			theme, err := clitable.NewTheme(cmd.OutOrStdout(), *colorMode)
			if err != nil {
				return err
			}
			if l7Limit < 0 {
				return fmt.Errorf("--limit must not be negative")
			}
			outMode, err := resolveObserveOutput(output, *raw, false, follow)
			if err != nil {
				return err
			}
			window, since, until, err := timeRange.parse("")
			if err != nil {
				return err
			}
			filter := api.L7Filter{
				FlowID:      l7FlowID,
				Hosts:       l7Hosts,
				Methods:     l7Methods,
				Protocols:   l7Protocols,
				Outbounds:   l7Outbounds,
				Plugins:     l7Plugins,
				MutatedOnly: l7Mutated,
				Search:      l7Search,
				Window:      window,
				Since:       since,
				Until:       until,
			}
			if err := tui.ApplyL7StatusExprs(&filter, l7Statuses); err != nil {
				return err
			}

			remote, err := connection.Open()
			if err != nil {
				return err
			}
			defer remote.Close()

			if follow {
				return connection.wrapError(followObserveMetadata(cmd, remote, api.ObserveStreamRequest{
					Channels: []string{"l7"}, L7Filter: &filter, Window: window,
				}, reconnect, outMode, theme))
			}

			resp, err := WithProgress(cmd, "Querying L7 exchanges...", func() (*api.L7QueryResponse, error) {
				return remote.QueryL7(cmd.Context(), api.L7QueryRequest{
					Filter: filter,
					Limit:  l7Limit,
				})
			})
			if err != nil {
				return connection.wrapError(err)
			}
			switch outMode {
			case "json":
				return WriteJSON(cmd.OutOrStdout(), resp)
			case "jsonl":
				for _, ex := range resp.Exchanges {
					if err := writeJSONLItem(cmd.OutOrStdout(), ex); err != nil {
						return err
					}
				}
				return nil
			case "dict":
				return printL7Dict(cmd.OutOrStdout(), resp, theme)
			default:
				return printL7Table(cmd.OutOrStdout(), resp, theme)
			}
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Stream live L7 exchange events via SSE")
	cmd.Flags().StringVarP(&output, "output", "o", "auto", "Output format: compact, table, dict, json, or jsonl")
	cmd.Flags().BoolVar(&reconnect, "reconnect", true, "Automatically reconnect --follow stream on transient errors")
	cmd.Flags().Uint64Var(&l7FlowID, "flow-id", 0, "Filter by parent L3/L4 flow ID")
	cmd.Flags().StringSliceVar(&l7Hosts, "host", nil, "Filter by host")
	cmd.Flags().StringSliceVar(&l7Methods, "method", nil, "Filter by HTTP method")
	cmd.Flags().StringSliceVar(&l7Statuses, "status", nil, "Filter by HTTP status code or class (e.g. 200, 4xx, 400-599)")
	cmd.Flags().StringSliceVar(&l7Protocols, "protocol", nil, "Filter by L7 protocol (http, h2, h3, websocket, grpc)")
	cmd.Flags().StringSliceVar(&l7Outbounds, "outbound", nil, "Filter by upstream outbound name")
	cmd.Flags().StringSliceVar(&l7Plugins, "plugin", nil, "Filter by plugin instance ID")
	cmd.Flags().StringVar(&l7Search, "search", "", "Substring search across host, path, URL, and error")
	cmd.Flags().BoolVar(&l7Mutated, "mutated", false, "Show only exchanges mutated by plugins")
	timeRange.bind(cmd.Flags(), "", "Rolling time window: 1m, 15m, 1h, 24h, or all")
	cmd.Flags().IntVar(&l7Limit, "limit", 50, "Maximum exchanges to return")
	return cmd
}

func printInspectStatus(w io.Writer, status *api.InspectStatus, theme clitable.Theme) error {
	state := theme.Dim("disabled")
	if status.Active {
		state = theme.OK("active")
	} else if status.Config.Enabled {
		if status.MITMEnabled {
			state = theme.Warn("enabled (no capture scope)")
		} else {
			state = theme.Warn("enabled (MITM disabled)")
		}
	}
	redact := "true"
	if status.Config.RedactHeaders != nil {
		redact = strconv.FormatBool(*status.Config.RedactHeaders)
	}
	pairs := [][2]string{
		{"Status", state},
		{"MITM enabled", strconv.FormatBool(status.MITMEnabled)},
		{"Hosts", cmp.Or(terminaltext.Compact(strings.Join(status.Config.Hosts, ", ")), "-")},
		{"Plugins", cmp.Or(terminaltext.Compact(strings.Join(status.Config.Plugins, ", ")), "-")},
		{"Capture body", strconv.FormatBool(status.Config.CaptureBody)},
		{"Max body bytes", formatBytes(uint64(max(0, status.Config.MaxBodyBytes)))},
		{"Redact headers", redact},
		{"Captured", fmt.Sprintf("%d (dropped %d)", status.CapturedCount, status.DroppedCount)},
		{"Budget", fmt.Sprintf("%s / %s", formatBytes(uint64(max(0, status.BudgetUsed))), formatBytes(uint64(max(0, status.BudgetLimit))))},
	}
	_, err := fmt.Fprintln(w, theme.KV(pairs))
	return err
}

func formatL7Status(status int, outcome string, theme clitable.Theme) string {
	s := strconv.Itoa(status)
	if status == 0 {
		s = cmp.Or(terminaltext.Compact(outcome), "-")
	}
	switch {
	case status >= 500 || outcome == "error":
		return theme.Error(s)
	case status >= 400:
		return theme.Warn(s)
	case status >= 300:
		return theme.Accent(s)
	case status >= 200:
		return theme.OK(s)
	default:
		return s
	}
}

func formatCompactPlugins(plugins []string, mutated, local bool) string {
	var parts []string
	for _, name := range plugins {
		if clean := terminaltext.Compact(name); clean != "" {
			parts = append(parts, clean)
		}
	}
	switch {
	case len(parts) > 0 && mutated:
		return strings.Join(parts, ",") + "*"
	case len(parts) > 0 && local:
		return strings.Join(parts, ",") + "(local)"
	case len(parts) > 0:
		return strings.Join(parts, ",")
	case local:
		return "local"
	case mutated:
		return "mutated"
	default:
		return "-"
	}
}

func formatTraceAttributes(attrs map[string]string) string {
	if len(attrs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(attrs))
	for _, key := range slices.Sorted(maps.Keys(attrs)) {
		parts = append(parts, fmt.Sprintf("%s=%s", terminaltext.Compact(key), terminaltext.Compact(attrs[key])))
	}
	return strings.Join(parts, ", ")
}

type cliPluginStep struct {
	InstanceID, Kind, Action, Outcome, Rule, Reason, Error string
	DurationMS                                             float64
	Extras                                                 []string
	Attributes                                             map[string]string
	HeaderDiffs                                            []api.L7HeaderDiff
	Events                                                 []api.PluginTraceEvent
}

func writePluginTraceStep(out *strings.Builder, s cliPluginStep) {
	var extras []string
	if s.Outcome != "" {
		extras = append(extras, "outcome="+terminaltext.Compact(s.Outcome))
	}
	if s.Rule != "" {
		extras = append(extras, "rule="+terminaltext.Compact(s.Rule))
	}
	extras = append(extras, s.Extras...)
	if s.Error != "" {
		extras = append(extras, "err="+terminaltext.Compact(s.Error))
	}
	fmt.Fprintf(out, "  %s [%s] %s (%.1fms)", terminaltext.Compact(s.InstanceID), terminaltext.Compact(s.Kind), terminaltext.Compact(s.Action), s.DurationMS)
	if len(extras) > 0 {
		fmt.Fprintf(out, " %s", strings.Join(extras, " "))
	}
	out.WriteByte('\n')
	if s.Reason != "" {
		fmt.Fprintf(out, "    reason: %s\n", terminaltext.Compact(s.Reason))
	}
	if attrStr := formatTraceAttributes(s.Attributes); attrStr != "" {
		fmt.Fprintf(out, "    attrs: %s\n", attrStr)
	}
	for _, diff := range s.HeaderDiffs {
		fmt.Fprintf(out, "    %s %s header: %s\n", terminaltext.Compact(diff.Side), terminaltext.Compact(diff.Action), terminaltext.Compact(diff.Name))
	}
	for _, ev := range s.Events {
		fmt.Fprintf(out, "    event +%.1fms %s", ev.OffsetMS, terminaltext.Compact(ev.Name))
		if attrStr := formatTraceAttributes(ev.Attributes); attrStr != "" {
			fmt.Fprintf(out, " (%s)", attrStr)
		}
		out.WriteByte('\n')
	}
}

func printL7Table(w io.Writer, resp *api.L7QueryResponse, theme clitable.Theme) error {
	if len(resp.Exchanges) == 0 {
		_, err := fmt.Fprintln(w, theme.Dim("No captured L7 exchanges."))
		return err
	}
	rows := make([]table.Row, 0, len(resp.Exchanges))
	for _, ex := range resp.Exchanges {
		pluginsCell := formatCompactPlugins(ex.Plugins, ex.PluginMutated, ex.LocalResponse)
		if pluginsCell == "-" {
			pluginsCell = theme.Dim("-")
		} else if ex.PluginMutated || ex.LocalResponse {
			pluginsCell = theme.Accent(pluginsCell)
		}
		rows = append(rows, table.Row{
			terminaltext.Compact(ex.ID),
			ex.StartedAt.Format("15:04:05"),
			terminaltext.Compact(ex.Method),
			formatL7Status(ex.Status, ex.Outcome, theme),
			terminaltext.Compact(ex.Protocol),
			terminaltext.Compact(ex.Host + ex.Path),
			pluginsCell,
			fmt.Sprintf("%.1fms", ex.DurationMS),
			formatBytes(uint64(max(0, ex.ResponseBytes))),
		})
	}
	_, err := fmt.Fprintln(w, theme.Table(table.Row{"ID", "TIME", "METHOD", "STATUS", "PROTO", "TARGET", "PLUGINS", "DUR", "SIZE"}, rows))
	return err
}

func printL7Dict(w io.Writer, resp *api.L7QueryResponse, theme clitable.Theme) error {
	if len(resp.Exchanges) == 0 {
		_, err := fmt.Fprintln(w, theme.Dim("No captured L7 exchanges."))
		return err
	}
	for i, ex := range resp.Exchanges {
		if i > 0 {
			if _, err := fmt.Fprintln(w, theme.Dim(strings.Repeat("─", 48))); err != nil {
				return err
			}
		}
		pairs := [][2]string{
			{"ID", terminaltext.Compact(ex.ID)},
			{"TIME", ex.StartedAt.Format("15:04:05.000")},
			{"REQUEST", fmt.Sprintf("%s %s (%s)", terminaltext.Compact(ex.Method), terminaltext.Compact(ex.URL), terminaltext.Compact(ex.Protocol))},
			{"STATUS", fmt.Sprintf("%s (%s)", formatL7Status(ex.Status, ex.Outcome, theme), terminaltext.Compact(ex.Outcome))},
			{"SIZE", fmt.Sprintf("req=%s resp=%s (%.1fms)", formatBytes(uint64(max(0, ex.RequestBytes))), formatBytes(uint64(max(0, ex.ResponseBytes))), ex.DurationMS)},
		}
		if len(ex.Plugins) > 0 || ex.PluginMutated || ex.LocalResponse {
			pairs = append(pairs, [2]string{"PLUGINS", formatCompactPlugins(ex.Plugins, ex.PluginMutated, ex.LocalResponse)})
		}
		if ex.ContentType != "" {
			pairs = append(pairs, [2]string{"CONTENT_TYPE", terminaltext.Compact(ex.ContentType)})
		}
		if _, err := fmt.Fprintln(w, theme.KV(pairs)); err != nil {
			return err
		}
	}
	return nil
}

func printL7Detail(w io.Writer, detail *api.L7ExchangeDetail, body *api.L7BodyResponse, theme clitable.Theme) error {
	var out strings.Builder
	ex := detail.Exchange
	fmt.Fprintf(&out, "%s\n", theme.Section("L7 Exchange "+terminaltext.Compact(ex.ID)))
	pairs := [][2]string{
		{"Request", fmt.Sprintf("%s %s (%s)", terminaltext.Compact(ex.Method), terminaltext.Compact(ex.URL), terminaltext.Compact(ex.Protocol))},
		{"Status", fmt.Sprintf("%d (%s)", ex.Status, terminaltext.Compact(ex.Outcome))},
		{"Duration", fmt.Sprintf("%.1fms", ex.DurationMS)},
		{"Flow ID", strconv.FormatUint(ex.FlowID, 10)},
	}
	if len(ex.Plugins) > 0 || ex.PluginMutated || ex.LocalResponse {
		pairs = append(pairs, [2]string{"Plugins", formatCompactPlugins(ex.Plugins, ex.PluginMutated, ex.LocalResponse)})
	}
	if ex.TLSClientRandom != "" {
		pairs = append(pairs, [2]string{"TLS ClientRandom", terminaltext.Compact(ex.TLSClientRandom)})
	}
	if ex.Error != "" {
		pairs = append(pairs, [2]string{"Error", terminaltext.Compact(ex.Error)})
	}
	fmt.Fprintln(&out, theme.KV(pairs))
	t := detail.Timings
	if t.TLSMS > 0 || t.PluginReqMS > 0 || t.DialMS > 0 || t.TTFBMS > 0 || t.PluginRespMS > 0 || t.TransferMS > 0 {
		fmt.Fprintf(&out, "\n%s\n", theme.Section("Timings"))
		fmt.Fprintf(&out, "  tls=%.1fms  plugin_req=%.1fms  dial=%.1fms  ttfb=%.1fms  plugin_resp=%.1fms  transfer=%.1fms\n",
			t.TLSMS, t.PluginReqMS, t.DialMS, t.TTFBMS, t.PluginRespMS, t.TransferMS)
	}
	if len(detail.PluginSteps) > 0 {
		fmt.Fprintf(&out, "\n%s\n", theme.Section("Plugin Mutations"))
		for _, step := range detail.PluginSteps {
			var extras []string
			if step.MatchedScope != "" {
				extras = append(extras, "scope="+terminaltext.Compact(step.MatchedScope))
			}
			if step.LocalStatus > 0 {
				extras = append(extras, fmt.Sprintf("status=%d", step.LocalStatus))
			}
			if step.BodyAction != "" && step.BodyAction != "none" {
				extras = append(extras, "body="+terminaltext.Compact(step.BodyAction))
			}
			if step.RewrittenURL != "" {
				extras = append(extras, terminaltext.Compact(step.RewrittenURL))
			}
			writePluginTraceStep(&out, cliPluginStep{
				InstanceID: step.InstanceID, Kind: step.Type, Action: step.Action, DurationMS: step.DurationMS,
				Outcome: step.Outcome, Rule: step.Rule, Reason: step.Reason, Error: step.Error,
				Extras: extras, Attributes: step.Attributes, HeaderDiffs: step.HeaderChanges, Events: step.Events,
			})
		}
	}
	writeHeaders := func(title string, headers []api.L7Header) {
		if len(headers) == 0 {
			return
		}
		fmt.Fprintf(&out, "\n%s\n", theme.Section(title))
		for _, h := range headers {
			fmt.Fprintf(&out, "  %s: %s\n", terminaltext.Compact(h.Name), terminaltext.Compact(h.Value))
		}
	}
	writeHeaders("Request Headers", detail.RequestHeaders)
	writeHeaders("Response Headers", detail.ResponseHeaders)
	writeHeaders("Response Trailers", detail.ResponseTrailers)
	if detail.GRPC != nil {
		g := detail.GRPC
		fmt.Fprintf(&out, "\n%s\n", theme.Section("gRPC"))
		fmt.Fprintf(&out, "  %s/%s  status=%s  req_frames=%d  resp_frames=%d\n",
			terminaltext.Compact(g.Service), terminaltext.Compact(g.Method), terminaltext.Compact(g.Status), g.RequestFrames, g.ResponseFrames)
		if g.Message != "" {
			fmt.Fprintf(&out, "  message: %s\n", terminaltext.Compact(g.Message))
		}
	}
	if len(detail.WSFrames) > 0 || detail.WSRxFrames > 0 || detail.WSTxFrames > 0 {
		fmt.Fprintf(&out, "\n%s (tx=%d/%s rx=%d/%s)\n", theme.Section("WebSocket Frames"),
			detail.WSTxFrames, formatBytes(detail.WSTxBytes), detail.WSRxFrames, formatBytes(detail.WSRxBytes))
		for _, fr := range detail.WSFrames {
			fmt.Fprintf(&out, "  #%d %s %-6s %dB  %s\n", fr.Seq, terminaltext.Compact(strings.ToUpper(fr.Direction)), terminaltext.Compact(fr.Opcode), fr.PayloadLen, terminaltext.Compact(fr.Preview))
		}
	}
	if body != nil {
		writeBody := func(title string, payload *api.L7BodyPayload, detailTruncated bool, detailOmitted string) {
			if payload == nil {
				return
			}
			meta := fmt.Sprintf("%s, %d/%d B", terminaltext.Compact(payload.Encoding), payload.CapturedBytes, payload.RawBytes)
			if payload.ContentEncoding != "" {
				enc := terminaltext.Compact(payload.ContentEncoding)
				if payload.Decoded {
					enc += " decoded"
				}
				meta += ", " + enc
			}
			if payload.Truncated || detailTruncated {
				meta += ", truncated"
			}
			if reason := cmp.Or(payload.OmittedReason, detailOmitted); reason != "" {
				meta += ", omitted=" + terminaltext.Compact(reason)
			}
			fmt.Fprintf(&out, "\n%s (%s)\n%s\n", theme.Section(title), meta, terminaltext.Plain(payload.Data))
		}
		writeBody("Request Body", body.Request, detail.RequestBodyTruncated, detail.RequestBodyOmitted)
		writeBody("Response Body", body.Response, detail.ResponseBodyTruncated, detail.ResponseBodyOmitted)
	}
	_, err := io.WriteString(w, out.String())
	return err
}
