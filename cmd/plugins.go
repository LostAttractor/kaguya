// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cmd

import (
	"github.com/LostAttractor/kaguya/client/cli"
	"github.com/LostAttractor/kaguya/client/plugincli"
	"github.com/LostAttractor/kaguya/component/plugin"
	"github.com/spf13/cobra"
)

func newPluginsCommand(definitions map[string]plugin.Definition, services plugincli.Services) *cobra.Command {
	commands := make(map[string]plugincli.CommandBuilder, len(definitions))
	for name, definition := range definitions {
		commands[name] = definition.Commands
	}
	command := cli.NewPluginsCommandWithServices(commands, services)
	command.Example = "  kaguya plugins status\n  kaguya plugins status -v\n  kaguya plugins status --instance <name>\n  kaguya plugins <type> status"
	return command
}
