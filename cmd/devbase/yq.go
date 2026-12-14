// Copyright 2026 Outreach Corporation. Licensed under the Apache License 2.0.

// Description: yq CLI subcommand.

package main

import (
	"context"

	"github.com/getoutreach/devbase/v2/internal/yq"
	"github.com/urfave/cli/v3"
)

// newYqCommand returns the "yq" command: a jq-compatible query engine
// over YAML (or JSON) input, replacing shell/yq.sh's gojq/python-yq
// subprocess wrapper.
//
// SkipFlagParsing is required because --arg, --argjson and --slurpfile
// each take two argv tokens, which no cli/v3 Flag type supports (see the
// design plan's "Flag parsing decision"). The command parses its own
// argv in internal/yq.Main instead.
//
// The built-in -h/--help handling of cli/v3 is not used either. It reads
// the help flag from the parsed flags, so it never runs when flag
// parsing is skipped. Enabling flag parsing would make cli/v3 reject the
// undeclared two-token flags. Declaring them only for display and
// calling cli.ShowSubcommandHelp would still need internal/yq to detect
// -h, would duplicate its flag table, and would print "--arg string"
// instead of the real "--arg NAME VALUE" form. internal/yq therefore
// prints its own usage text.
func newYqCommand() *cli.Command {
	return &cli.Command{
		Name:            "yq",
		Usage:           yq.YAMLSummary,
		ArgsUsage:       "<filter> [file...]",
		SkipFlagParsing: true,
		HideHelp:        true,
		Action:          runYq,
	}
}

// runYq is the Action for the "yq" subcommand. c.Args().Slice() is
// every token after "yq" on the command line, entirely unparsed by
// cli/v3 (see SkipFlagParsing above).
func runYq(ctx context.Context, c *cli.Command) error {
	exitCode := yq.Main(ctx, c.Args().Slice(), c.Reader, c.Writer, c.ErrWriter)
	if exitCode != 0 {
		return cli.Exit("", exitCode)
	}
	return nil
}
