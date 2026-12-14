// Copyright 2026 Outreach Corporation. Licensed under the Apache License 2.0.

// Description: Usage text for `devbase yq` and `devbase tomlq`.

package yq

import (
	"fmt"
	"strings"
)

const (
	// YAMLSummary describes `devbase yq` in one clause, with no final
	// period. The command list shows it as is, and the -h/--help text
	// adds the period.
	YAMLSummary = "Evaluate a jq-compatible filter against YAML (or JSON) input"

	// TOMLSummary describes `devbase tomlq` in the same way as YAMLSummary.
	TOMLSummary = "Evaluate a jq-compatible filter against TOML input"
)

// flagHelp documents one flag in the usage text.
type flagHelp struct {
	// spelling is the flag as the user types it, including any argument
	// names (e.g. "--arg NAME VALUE").
	spelling    string
	description string
	// yamlOnly marks a flag that only applies to YAML output, so
	// `devbase tomlq` leaves it out (see validateTOML).
	yamlOnly bool
}

// flagHelps lists every implemented flag, in the order the usage text
// shows them. Recognized-but-deferred flags (see deferredFlags) are
// omitted on purpose: they only produce an error.
var flagHelps = []flagHelp{ //nolint:gochecknoglobals // Why: read-only lookup table.
	{spelling: "-r, --raw-output", description: "print strings without quotes"},
	{spelling: "-y, --yaml-output", description: "print YAML instead of JSON", yamlOnly: true},
	{
		spelling:    "-Y, --yaml-roundtrip",
		description: "print YAML and keep the comments and layout of unchanged input (implies -y)",
		yamlOnly:    true,
	},
	{spelling: "-c, --compact-output", description: "print JSON on one line"},
	{spelling: "-s, --slurp", description: "run the filter once on an array of all input documents"},
	{spelling: "-i, --in-place", description: "write the result back to each file", yamlOnly: true},
	{spelling: "-S, --sort-keys", description: "sort object keys instead of keeping the input order"},
	{spelling: "-a, --ascii-output", description: "escape non-ASCII characters in JSON strings"},
	{spelling: "--indentless-lists", description: "do not indent YAML list items", yamlOnly: true},
	{spelling: "--arg NAME VALUE", description: "set $NAME to the string VALUE"},
	{spelling: "--argjson NAME JSON", description: "set $NAME to the parsed JSON value"},
	{spelling: "--slurpfile NAME FILE", description: "set $NAME to an array of all documents in FILE"},
	{spelling: "-V, --version", description: "print the version and exit"},
	{spelling: "-h, --help", description: "print this help and exit"},
}

// usageText returns the -h/--help text for the command described by in.
func usageText(in inputFormat) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: devbase %s [flags] <filter> [file...]\n\n", in.name)
	fmt.Fprintf(&b, "%s.", in.summary)
	if in.note != "" {
		fmt.Fprintf(&b, " %s", in.note)
	}
	b.WriteString("\n\nThe filter uses jq syntax. With no file, the input is read from stdin.\n\nFlags:\n")
	for _, f := range flagHelps {
		if f.yamlOnly && !in.yamlFlags {
			continue
		}
		fmt.Fprintf(&b, "  %-24s %s\n", f.spelling, f.description)
	}
	return b.String()
}
