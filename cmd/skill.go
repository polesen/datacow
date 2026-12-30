package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/agent"
)

func newSkillCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install and inspect the datacow agent skill",
		Long: "Manage the agent skill embedded in this binary. `skill show` prints\n" +
			"the skill, `skill install` copies it into agent harness directories,\n" +
			"and `skill check` reports whether an installed copy still matches\n" +
			"this binary. Update an installed copy by rerunning install after\n" +
			"upgrading datacow.",
		Args: rootArgs,
		RunE: parentHelp,
	}

	show := &cobra.Command{
		Use:   "show",
		Short: "Print the embedded datacow skill",
		Long: "Print the datacow skill exactly as this binary renders it, stamped\n" +
			"with the binary version and a content hash. The output is the\n" +
			"SKILL.md that install writes.",
		Args: noArgs,
		RunE: runSkillShow,
	}

	install := &cobra.Command{
		Use:   "install",
		Short: "Install the datacow skill into agent harness directories",
		Long: "Copy the embedded skill (SKILL.md and config.schema.json) into the\n" +
			"harness skills directories and print one line per target (naming\n" +
			"SKILL.md). The defaults are scope project and the agents\n" +
			"and claude harnesses. Files are copies, never symlinks. Current\n" +
			"copies are left untouched, outdated copies are updated in place,\n" +
			"and modified or foreign copies are refused unless --force is set.\n" +
			"Every target is checked before anything is written, so one refused\n" +
			"target leaves the rest untouched. --dry-run prints the plan and\n" +
			"writes nothing. Rerun install after upgrading datacow to update\n" +
			"the skill.",
		Args: noArgs,
		RunE: runSkillInstall,
	}
	addSkillTargetFlags(install)
	install.Flags().Bool("force", false, "overwrite modified or foreign copies")
	install.Flags().Bool("dry-run", false, "print the plan without writing anything")

	check := &cobra.Command{
		Use:   "check",
		Short: "Report whether installed skill copies match this binary",
		Long: "Print one status line per target: current copies match this binary,\n" +
			"outdated copies carry an older stamp, and modified or foreign\n" +
			"copies do not match their stamp (or have none). Exits 0 only when\n" +
			"every target is current.",
		Args: noArgs,
		RunE: runSkillCheck,
	}
	addSkillTargetFlags(check)

	cmd.AddCommand(show, install, check)
	return cmd
}

func addSkillTargetFlags(cmd *cobra.Command) {
	cmd.Flags().String("scope", "project", "install scope: project or user")
	cmd.Flags().StringArray("harness", nil, "agent harness to target (repeatable; default: agents and claude)")
}

func runSkillShow(cmd *cobra.Command, _ []string) error {
	skill, err := agent.Load(version)
	if err != nil {
		return fmt.Errorf("load skill: %w", err)
	}
	file, ok := skill.File("SKILL.md")
	if !ok {
		return fmt.Errorf("load skill: SKILL.md missing from bundle")
	}
	_, err = io.WriteString(cmd.OutOrStdout(), file.Content)
	return err
}

func runSkillInstall(cmd *cobra.Command, _ []string) error {
	targets, err := skillTargets(cmd)
	if err != nil {
		return err
	}
	skill, err := agent.Load(version)
	if err != nil {
		return fmt.Errorf("load skill: %w", err)
	}
	force, _ := cmd.Flags().GetBool("force")    // error only if flag unregistered or wrong type, impossible here
	dryRun, _ := cmd.Flags().GetBool("dry-run") // same

	if dryRun {
		results, err := agent.Plan(targets, version, force)
		r := &reportWriter{w: cmd.OutOrStdout()}
		for _, result := range results {
			switch {
			case result.Status == agent.StatusCurrent:
				r.printf("current %s (version %s)\n", result.Target.Path(), result.InstalledVersion)
			case result.Status == agent.StatusOutdated:
				r.printf("would update %s (version %s -> %s)\n", result.Target.Path(), result.InstalledVersion, version)
			case (result.Status == agent.StatusModified || result.Status == agent.StatusForeign) && !force:
				r.printf("refused %s (%s)\n", result.Target.Path(), result.Status)
			default:
				r.printf("would install %s\n", result.Target.Path())
			}
		}
		if err != nil {
			return err
		}
		return r.err
	}

	results, err := agent.Install(targets, skill.Files, version, force)
	r := &reportWriter{w: cmd.OutOrStdout()}
	for _, result := range results {
		switch {
		case result.Status == agent.StatusCurrent:
			r.printf("current %s (version %s)\n", result.Target.Path(), result.InstalledVersion)
		case result.Wrote && result.Status == agent.StatusOutdated:
			r.printf("updated %s (version %s -> %s)\n", result.Target.Path(), result.InstalledVersion, version)
		case result.Wrote:
			r.printf("installed %s\n", result.Target.Path())
		}
	}
	if err != nil {
		return err
	}
	return r.err
}

func runSkillCheck(cmd *cobra.Command, _ []string) error {
	targets, err := skillTargets(cmd)
	if err != nil {
		return err
	}
	r := &reportWriter{w: cmd.OutOrStdout()}
	notCurrent := 0
	for _, target := range targets {
		status, installedVersion, err := agent.Check(target, version)
		if err != nil {
			return err
		}
		switch status {
		case agent.StatusCurrent:
			r.printf("current %s (version %s)\n", target.Path(), installedVersion)
		case agent.StatusMissing:
			r.printf("missing %s\n", target.Path())
		case agent.StatusOutdated:
			r.printf("outdated %s (installed %s, binary %s)\n", target.Path(), installedVersion, version)
		case agent.StatusModified:
			r.printf("modified %s\n", target.Path())
		case agent.StatusForeign:
			r.printf("foreign %s\n", target.Path())
		}
		if status != agent.StatusCurrent {
			notCurrent++
		}
	}
	if notCurrent > 0 {
		return fmt.Errorf("skill check: %d target(s) not current", notCurrent)
	}
	return r.err
}

func skillTargets(cmd *cobra.Command) ([]agent.Target, error) {
	scopeValue, _ := cmd.Flags().GetString("scope")         // error only if flag unregistered or wrong type, impossible here
	harnessFlag, _ := cmd.Flags().GetStringArray("harness") // same
	harness := make([]string, 0, len(harnessFlag))
	for _, value := range harnessFlag {
		for _, name := range strings.Split(value, ",") {
			if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
				harness = append(harness, name)
			}
		}
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("home directory: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("working directory: %w", err)
	}
	targets, err := agent.Targets(agent.Scope(strings.TrimSpace(scopeValue)), harness, homeDir, cwd, os.Getenv("XDG_CONFIG_HOME"))
	if err != nil {
		return nil, usageErrorf("%v", err)
	}
	return targets, nil
}
