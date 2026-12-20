package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/config"
)

var validHarnesses = []string{"opencode", "claude", "codex", "pi"}

var installEntryNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

var installEntrySanitizeRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func newMCPInstallCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install this MCP server into an agent tool",
		Long: "Install this MCP server into an agent tool by running that tool's own\n" +
			"mcp add command. Use --harness at least once to choose targets\n" +
			"(opencode, claude, codex, or pi). At user scope the tool writes\n" +
			"its user configuration. At project scope it writes repo files\n" +
			"for claude, opencode, and pi, and .codex/config.toml for codex,\n" +
			"because Codex has no project scope install command. Use\n" +
			"--dry-run to print the command or file snippet instead of\n" +
			"running it.\n\n" +
			"A configured datasource name with --datasource is preferred over\n" +
			"--connection-string. Project scope refuses --connection-string\n" +
			"so a secret is never written into a repo file. With --schema-only\n" +
			"the installed server serves only the schema. A datasource with\n" +
			"schema_only: true in config needs no flag.\n\n" +
			"Example:\n\n" +
			"datacow mcp install --harness claude --harness opencode --datasource sample",
		Args: noArgs,
		RunE: runMCPInstall,
	}
	cmd.Flags().StringArray("harness", nil, "agent tool to install into: opencode, claude, codex, or pi (repeatable, comma-separated allowed)")
	cmd.Flags().String("scope", "user", "install scope: user or project")
	cmd.Flags().String("name", "", "override the MCP entry name (default: datacow-<datasource>)")
	cmd.Flags().Bool("dry-run", false, "print the install command or file snippet without running or writing anything")
	cmd.Flags().String("audit-log", "", "path recorded in the installed server arguments as --audit-log")
	cmd.Flags().Bool("schema-only", false, "install the server in schema-only mode; row data is not available")
	return cmd
}

type installStep struct {
	harness     string
	argv        []string
	display     string
	filePath    string
	fileContent string
}

func runMCPInstall(cmd *cobra.Command, _ []string) error {
	harnessFlags, _ := cmd.Flags().GetStringArray("harness") // error only if flag unregistered or wrong type, impossible here
	scope, _ := cmd.Flags().GetString("scope")               // same
	nameFlag, _ := cmd.Flags().GetString("name")             // same
	dryRun, _ := cmd.Flags().GetBool("dry-run")              // same
	auditLog, _ := cmd.Flags().GetString("audit-log")        // same
	schemaOnly, _ := cmd.Flags().GetBool("schema-only")      // same
	connStr, _ := cmd.Flags().GetString("connection-string") // same
	configPath, _ := cmd.Flags().GetString("config")         // same

	harnesses, err := parseHarnesses(harnessFlags)
	if err != nil {
		return err
	}
	if scope != "user" && scope != "project" {
		return usageErrorf("unknown scope %q (use user or project)", scope)
	}
	entryName := strings.TrimSpace(nameFlag)
	if entryName != "" && !installEntryNameRe.MatchString(entryName) {
		return usageErrorf("invalid --name %q: must start with a letter or digit and contain only letters, digits, dots, underscores, and hyphens", entryName)
	}

	cfg, cfgPath, err := loadConfig(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	selected, useConnStr, err := resolveInstallTarget(cmd, cfg, connStr, scope)
	if err != nil {
		return err
	}

	if entryName == "" {
		if sanitized := sanitizeEntryName(selected); sanitized != "" {
			entryName = "datacow-" + sanitized
		} else {
			entryName = "datacow"
		}
	}

	serverArgs := []string{"mcp"}
	configArg, includeConfig, err := installConfigArg(cmd, configPath, cfgPath, scope)
	if err != nil {
		return err
	}
	if includeConfig {
		serverArgs = append(serverArgs, "--config", configArg)
	}
	if useConnStr {
		serverArgs = append(serverArgs, "--connection-string", connStr)
	} else {
		serverArgs = append(serverArgs, "--datasource", selected)
	}
	if auditLog != "" {
		absAudit, err := absoluteExpandedPath(auditLog)
		if err != nil {
			return fmt.Errorf("resolve audit-log path: %w", err)
		}
		serverArgs = append(serverArgs, "--audit-log", absAudit)
	}
	if name, nameErr := selectedDatasource(cmd); nameErr == nil && name != "" {
		if ds, ok := findDatasource(cfg, name); ok && ds.SchemaOnly {
			schemaOnly = true
		}
	}
	if schemaOnly {
		serverArgs = append(serverArgs, "--schema-only")
	}

	binary := "datacow"
	if exe, err := os.Executable(); err == nil && exe != "" {
		binary = exe
	}

	steps := make([]installStep, 0, len(harnesses))
	for _, harness := range harnesses {
		step, err := buildInstallStep(harness, scope, entryName, binary, serverArgs)
		if err != nil {
			return err
		}
		steps = append(steps, step)
	}

	return executeInstallSteps(cmd, steps, entryName, dryRun)
}

// parseHarnesses splits comma-separated --harness values, trims each piece,
// and deduplicates while keeping first-seen order.
func parseHarnesses(values []string) ([]string, error) {
	var harnesses []string
	seen := make(map[string]bool)
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			harness := strings.ToLower(strings.TrimSpace(part))
			if harness == "" {
				continue
			}
			if !validHarness(harness) {
				return nil, usageErrorf("unknown harness %q (use opencode, claude, codex, or pi)", harness)
			}
			if !seen[harness] {
				seen[harness] = true
				harnesses = append(harnesses, harness)
			}
		}
	}
	if len(harnesses) == 0 {
		return nil, usageErrorf("--harness is required (use opencode, claude, codex, or pi)")
	}
	return harnesses, nil
}

func validHarness(harness string) bool {
	for _, valid := range validHarnesses {
		if harness == valid {
			return true
		}
	}
	return false
}

// resolveInstallTarget picks the connection the installed server will use. A
// connection string is accepted only at user scope, because a project entry
// lives in a repo file that may be committed. It returns the selected
// datasource name, or useConnStr when the entry carries the connection string.
func resolveInstallTarget(cmd *cobra.Command, cfg *config.Config, connStr, scope string) (selected string, useConnStr bool, err error) {
	if connStr != "" {
		if scope == "project" {
			return "", false, usageErrorf("--connection-string cannot be used at project scope because it would write a secret into a repo file; configure a datasource and pass --datasource")
		}
		return "", true, nil
	}
	name, err := selectedDatasource(cmd)
	if err != nil {
		return "", false, err
	}
	if name != "" {
		if _, ok := findDatasource(cfg, name); !ok {
			return "", false, unknownObjectError(unknownDatasourceError(cfg, name))
		}
		return name, false, nil
	}
	switch len(cfg.Datasources) {
	case 0:
		return "", false, usageErrorf("no connection: pass --connection-string or configure a datasource")
	case 1:
		return cfg.Datasources[0].Name, false, nil
	default:
		return "", false, usageErrorf("multiple datasources configured; pass --datasource or set DATACOW_DATASOURCE (%s)", datasourceNames(cfg))
	}
}

// installConfigArg decides whether the installed server needs an explicit
// --config argument. An explicit --config flag always wins. A config found by
// searching the default paths is passed along too, except a project
// datacow.yaml at project scope, where the installed server run from the repo
// would find it by searching the same paths.
func installConfigArg(cmd *cobra.Command, configFlag, cfgPath, scope string) (string, bool, error) {
	if cmd.Flags().Changed("config") && configFlag != "" {
		arg, err := absoluteExpandedPath(configFlag)
		if err != nil {
			return "", false, fmt.Errorf("resolve config path: %w", err)
		}
		return arg, true, nil
	}
	if cfgPath == "" {
		return "", false, nil
	}
	arg, err := absoluteExpandedPath(cfgPath)
	if err != nil {
		return "", false, fmt.Errorf("resolve config path: %w", err)
	}
	if scope == "project" {
		if cwd, err := os.Getwd(); err == nil && arg == filepath.Join(cwd, "datacow.yaml") {
			return "", false, nil
		}
	}
	return arg, true, nil
}

func absoluteExpandedPath(path string) (string, error) {
	expanded, err := expandHome(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(expanded)
}

// sanitizeEntryName turns a datasource name into the part after "datacow-"
// in an entry name. Runs of characters outside letters, digits, underscore,
// and hyphen collapse to one hyphen, and edge hyphens are trimmed.
func sanitizeEntryName(name string) string {
	return strings.Trim(installEntrySanitizeRe.ReplaceAllString(name, "-"), "-")
}

// buildInstallStep plans one harness install. It runs nothing and writes
// nothing. An argv step is a command to run. The Codex project step has no
// argv, because Codex has no project scope add command, and instead carries
// a TOML snippet for .codex/config.toml.
func buildInstallStep(harness, scope, entryName, binary string, serverArgs []string) (installStep, error) {
	if scope != "user" && scope != "project" {
		return installStep{}, usageErrorf("unknown scope %q (use user or project)", scope)
	}
	switch harness {
	case "opencode":
		argv := []string{"opencode", "mcp", "add"}
		if scope == "user" {
			argv = append(argv, "--global")
		}
		argv = append(argv, entryName, "--", binary)
		argv = append(argv, serverArgs...)
		return installStep{harness: harness, argv: argv, display: shellJoin(argv)}, nil
	case "claude":
		argv := []string{"claude", "mcp", "add", "--scope", scope, entryName, "--", binary}
		argv = append(argv, serverArgs...)
		return installStep{harness: harness, argv: argv, display: shellJoin(argv)}, nil
	case "codex":
		if scope == "project" {
			quoted := make([]string, len(serverArgs))
			for i, arg := range serverArgs {
				quoted[i] = fmt.Sprintf("%q", arg)
			}
			key := entryName
			if strings.Contains(key, ".") {
				key = fmt.Sprintf("%q", key)
			}
			content := fmt.Sprintf("# Added by datacow mcp install. Trust this project in Codex to load it.\n[mcp_servers.%s]\ncommand = %q\nargs = [%s]\n", key, binary, strings.Join(quoted, ", "))
			return installStep{
				harness:     harness,
				filePath:    ".codex/config.toml",
				fileContent: content,
				display:     "# .codex/config.toml\n" + content,
			}, nil
		}
		argv := []string{"codex", "mcp", "add", entryName, "--", binary}
		argv = append(argv, serverArgs...)
		return installStep{harness: harness, argv: argv, display: shellJoin(argv)}, nil
	case "pi":
		argv := []string{"pi", "mcp", "add"}
		if scope == "project" {
			argv = append(argv, "-l")
		}
		argv = append(argv, entryName, "--", binary)
		argv = append(argv, serverArgs...)
		return installStep{harness: harness, argv: argv, display: shellJoin(argv)}, nil
	default:
		return installStep{}, usageErrorf("unknown harness %q (use opencode, claude, codex, or pi)", harness)
	}
}

// shellJoin renders argv as one POSIX shell line. An argument containing any
// character outside the safe set is single-quoted.
func shellJoin(args []string) string {
	parts := make([]string, len(args))
	for i, arg := range args {
		parts[i] = shellQuote(arg)
	}
	return strings.Join(parts, " ")
}

func shellQuote(arg string) string {
	if arg != "" && !strings.ContainsFunc(arg, func(r rune) bool {
		return !shellSafeRune(r)
	}) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func shellSafeRune(r rune) bool {
	if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
		return true
	}
	return strings.ContainsRune("_@%+=:,./-", r)
}

// executeInstallSteps runs a fully built plan. Every argv step is checked for
// a missing harness binary before any step runs, so a plan that cannot run
// in full fails before it changes one tool and strands the rest.
func executeInstallSteps(cmd *cobra.Command, steps []installStep, entryName string, dryRun bool) error {
	out := cmd.OutOrStdout()
	if dryRun {
		for _, step := range steps {
			if _, err := fmt.Fprintln(out, step.display); err != nil {
				return err
			}
		}
		return nil
	}

	for _, step := range steps {
		if len(step.argv) == 0 {
			continue
		}
		if _, err := exec.LookPath(step.argv[0]); err != nil {
			return fmt.Errorf("%s not found in PATH; run the install manually: %s", step.argv[0], step.display)
		}
	}

	for _, step := range steps {
		if _, err := fmt.Fprintf(out, "+ %s\n", step.display); err != nil {
			return err
		}
		if step.filePath != "" {
			if err := writeCodexProjectStep(step, entryName); err != nil {
				return err
			}
			absPath, err := filepath.Abs(step.filePath)
			if err != nil {
				return fmt.Errorf("resolve %s path: %w", step.filePath, err)
			}
			if _, err := fmt.Fprintln(out, absPath); err != nil {
				return err
			}
			continue
		}
		run := exec.CommandContext(cmd.Context(), step.argv[0], step.argv[1:]...)
		run.Stdout = out
		run.Stderr = cmd.ErrOrStderr()
		if err := run.Run(); err != nil {
			return fmt.Errorf("run %s install: %w", step.harness, err)
		}
	}
	return nil
}

// writeCodexProjectStep appends the step snippet to .codex/config.toml,
// creating the file with mode 0600 when it does not exist yet.
func writeCodexProjectStep(step installStep, entryName string) error {
	if err := os.MkdirAll(".codex", 0o755); err != nil {
		return fmt.Errorf("create .codex directory: %w", err)
	}
	existing, err := os.ReadFile(step.filePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", step.filePath, err)
	}
	if err == nil {
		installed := regexp.MustCompile(`^\s*\[mcp_servers\.(?:` + regexp.QuoteMeta(entryName) + `|"` + regexp.QuoteMeta(entryName) + `")\]\s*$`)
		for _, line := range strings.Split(string(existing), "\n") {
			if installed.MatchString(line) {
				return usageErrorf("codex project entry %q already exists in .codex/config.toml", entryName)
			}
		}
		content := string(existing)
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		if err := os.WriteFile(step.filePath, []byte(content+step.fileContent), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", step.filePath, err)
		}
		return nil
	}
	if err := os.WriteFile(step.filePath, []byte(step.fileContent), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", step.filePath, err)
	}
	return nil
}
