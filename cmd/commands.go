package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/polesen/datacow/internal/core/render"
)

func newCommandsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "commands",
		Short: "Discover datacow commands for scripts and agents",
		Long: "Inspect the command tree without reading help text. `commands list`\n" +
			"prints every command path, its one-line summary, and its flags,\n" +
			"generated from the registered commands.",
		Args: rootArgs,
		RunE: parentHelp,
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List every command path with its summary and flags",
		Long: "List every datacow command except help and completion, sorted by\n" +
			"command path, with the flags each command accepts. This is the\n" +
			"machine-readable discovery surface for scripts and agents.",
		Args: noArgs,
		RunE: runCommandsList,
	}
	list.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")

	cmd.AddCommand(list)
	return cmd
}

type commandEntry struct {
	Command string        `json:"command"`
	Short   string        `json:"short"`
	Flags   []commandFlag `json:"flags"`
}

// commandFlag describes one flag a command accepts. Default is omitted
// for the zero-value default strings "", "false", "0", and "[]".
type commandFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Usage     string `json:"usage"`
	Default   string `json:"default,omitempty"`
}

func runCommandsList(cmd *cobra.Command, _ []string) error {
	output, _ := cmd.Flags().GetString("output") // error only if flag unregistered or wrong type, impossible here

	format, err := resolveFormat(output, stdoutIsTerminal())
	if err != nil {
		return err
	}

	entries := collectCommands(cmd.Root())
	out := cmd.OutOrStdout()
	switch format {
	case render.FormatTable:
		writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		if _, err := fmt.Fprintln(writer, "command\tshort"); err != nil {
			return err
		}
		for _, entry := range entries {
			if _, err := fmt.Fprintf(writer, "%s\t%s\n", entry.Command, entry.Short); err != nil {
				return err
			}
		}
		return writer.Flush()
	case render.FormatJSON, render.FormatJSONL:
		encoder := json.NewEncoder(out)
		encoder.SetEscapeHTML(false)
		if format == render.FormatJSON {
			encoder.SetIndent("", "  ")
			return encoder.Encode(entries)
		}
		for _, entry := range entries {
			if err := encoder.Encode(entry); err != nil {
				return err
			}
		}
		return nil
	default:
		return usageErrorf("unknown output format %q (use table, json, or jsonl)", string(format))
	}
}

// collectCommands returns one entry per visible command under root,
// sorted by command path. Help, completion, and hidden commands are
// skipped with their subtrees.
func collectCommands(root *cobra.Command) []commandEntry {
	entries := make([]commandEntry, 0)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Name() == "help" || sub.Name() == "completion" || sub.Hidden {
				continue
			}
			entries = append(entries, commandEntry{
				Command: sub.CommandPath(),
				Short:   sub.Short,
				Flags:   commandFlags(sub),
			})
			walk(sub)
		}
	}
	walk(root)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Command < entries[j].Command })
	return entries
}

// commandFlags merges a command's local flags (which include its own
// persistent flags) with the persistent flags it inherits, deduped by name.
func commandFlags(cmd *cobra.Command) []commandFlag {
	flags := make([]commandFlag, 0)
	seen := make(map[string]bool)
	add := func(set *pflag.FlagSet) {
		if set == nil {
			return
		}
		set.VisitAll(func(flag *pflag.Flag) {
			if seen[flag.Name] {
				return
			}
			seen[flag.Name] = true
			entry := commandFlag{
				Name:      flag.Name,
				Shorthand: flag.Shorthand,
				Type:      flag.Value.Type(),
				Usage:     flag.Usage,
			}
			switch flag.DefValue {
			case "", "false", "0", "[]":
			default:
				entry.Default = flag.DefValue
			}
			flags = append(flags, entry)
		})
	}
	add(cmd.LocalFlags())
	add(cmd.InheritedFlags())
	return flags
}
