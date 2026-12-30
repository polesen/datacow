// Package agent owns the embedded datacow skill: its content, the harness
// directories it installs into, and the stamps that tell a pristine copy
// from a hand-edited one. It is the one source of truth for skill content,
// targets, and status, shared by the CLI and the MCP server.
package agent

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/polesen/datacow/internal/core/config"
)

const (
	skillFileName  = "SKILL.md"
	schemaFileName = "config.schema.json"
)

const (
	versionToken = "__DATACOW_VERSION__"
	hashToken    = "__DATACOW_CONTENT_HASH__"
)

//go:embed skill.md
var skillTemplate string

// File is one file in the skill bundle. Name is the base file name.
type File struct {
	Name    string
	Content string
}

// Skill is the embedded skill rendered for one binary version.
type Skill struct {
	Name        string
	Description string
	// Files is the ordered bundle: SKILL.md first, config.schema.json second.
	Files []File
	// Frontmatter is the parsed frontmatter, with values verbatim.
	Frontmatter map[string]any
}

// File returns the bundle file named name.
func (s Skill) File(name string) (File, bool) {
	for _, f := range s.Files {
		if f.Name == name {
			return f, true
		}
	}
	return File{}, false
}

func versionOrDev(version string) string {
	if version == "" {
		return "dev"
	}
	return version
}

// bundleHash is the SHA-256 over the ordered bundle, framed as
// name, NUL, content, NUL per file.
func bundleHash(files []File) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = h.Write([]byte(f.Name))    // hash writes never fail
		_, _ = h.Write([]byte{0})         // frame separator
		_, _ = h.Write([]byte(f.Content)) // hash writes never fail
		_, _ = h.Write([]byte{0})         // frame separator
	}
	return hex.EncodeToString(h.Sum(nil))
}

// render renders the bundle for version. The content hash stamped into
// SKILL.md is the bundle hash computed over SKILL.md with the hash token
// still present, so an installed bundle can be verified by clearing the
// hash value and hashing again.
func render(version string) []File {
	rendered := strings.ReplaceAll(skillTemplate, versionToken, versionOrDev(version))
	files := []File{
		{Name: skillFileName, Content: rendered},
		{Name: schemaFileName, Content: string(config.SchemaJSON())},
	}
	files[0].Content = strings.ReplaceAll(rendered, hashToken, bundleHash(files))
	return files
}

// Load renders the skill for version and validates its frontmatter.
func Load(version string) (Skill, error) {
	files := render(version)
	content := files[0].Content
	frontmatter, err := parseFrontmatter(content)
	if err != nil {
		return Skill{}, err
	}
	name, _ := frontmatter["name"].(string)
	if name != "datacow" {
		return Skill{}, fmt.Errorf("skill frontmatter name is %q, want %q", name, "datacow")
	}
	description, _ := frontmatter["description"].(string)
	if strings.TrimSpace(description) == "" {
		return Skill{}, fmt.Errorf("skill frontmatter description is empty")
	}
	return Skill{
		Name:        name,
		Description: description,
		Files:       files,
		Frontmatter: frontmatter,
	}, nil
}

func parseFrontmatter(content string) (map[string]any, error) {
	lines := strings.Split(content, "\n")
	if lines[0] != "---" {
		return nil, fmt.Errorf("skill frontmatter is missing")
	}
	end := 0 // stays 0 when no closing line exists; the search starts at line 1
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			end = i
			break
		}
	}
	if end == 0 {
		return nil, fmt.Errorf("skill frontmatter is not closed")
	}
	var frontmatter map[string]any
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &frontmatter); err != nil {
		return nil, fmt.Errorf("parse skill frontmatter: %w", err)
	}
	if len(frontmatter) == 0 {
		return nil, fmt.Errorf("skill frontmatter is empty")
	}
	return frontmatter, nil
}

// Scope selects where a skill target lives: the project tree or the user
// home.
type Scope string

const (
	ScopeProject Scope = "project"
	ScopeUser    Scope = "user"
)

// Target is one skills root for one harness. Dir is the root, for
// example <cwd>/.agents/skills, and the skill installs under it.
type Target struct {
	Harness string
	Dir     string
}

// Path returns the SKILL.md path for the target.
func (t Target) Path() string {
	return t.FilePath(skillFileName)
}

// FilePath returns the path of bundle file name for the target.
func (t Target) FilePath(name string) string {
	return filepath.Join(t.Dir, "datacow", name)
}

// defaultHarnesses are the harnesses skill install and check use when no
// harness is named.
var defaultHarnesses = []string{"agents", "claude"}

// knownHarnesses lists every harness Targets accepts.
var knownHarnesses = []string{"agents", "claude", "codex", "opencode", "cursor", "copilot", "gemini"}

// Targets resolves harnesses to skills roots for scope. An empty harness
// list means the default harnesses. Duplicate roots are returned once, in
// first-seen order.
func Targets(scope Scope, harness []string, homeDir, cwd, xdgConfigHome string) ([]Target, error) {
	names := harness
	if len(names) == 0 {
		names = defaultHarnesses
	}
	if scope != ScopeProject && scope != ScopeUser {
		return nil, fmt.Errorf("unknown scope %q (use user or project)", scope)
	}
	seen := make(map[string]bool)
	var targets []Target
	for _, name := range names {
		dir, err := harnessDir(scope, name, homeDir, cwd, xdgConfigHome)
		if err != nil {
			return nil, err
		}
		key, err := filepath.Abs(filepath.Clean(dir))
		if err != nil {
			return nil, fmt.Errorf("resolve skills directory %q: %w", dir, err)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		targets = append(targets, Target{Harness: name, Dir: key})
	}
	return targets, nil
}

func harnessDir(scope Scope, harness, homeDir, cwd, xdgConfigHome string) (string, error) {
	var suffix []string
	switch harness {
	case "agents", "codex":
		suffix = []string{".agents", "skills"}
	case "claude":
		suffix = []string{".claude", "skills"}
	case "cursor":
		suffix = []string{".cursor", "skills"}
	case "gemini":
		suffix = []string{".gemini", "skills"}
	case "opencode":
		if scope == ScopeProject {
			suffix = []string{".opencode", "skills"}
			break
		}
		configHome := xdgConfigHome
		if configHome == "" {
			if homeDir == "" {
				return "", fmt.Errorf("user scope requires a home directory")
			}
			configHome = filepath.Join(homeDir, ".config")
		}
		return filepath.Join(configHome, "opencode", "skills"), nil
	case "copilot":
		if scope == ScopeProject {
			suffix = []string{".github", "skills"}
		} else {
			suffix = []string{".copilot", "skills"}
		}
	default:
		return "", fmt.Errorf("unknown harness %q (valid harnesses: %s)", harness, strings.Join(knownHarnesses, ", "))
	}
	if scope == ScopeProject {
		if cwd == "" {
			return "", fmt.Errorf("project scope requires a working directory")
		}
		return filepath.Join(append([]string{cwd}, suffix...)...), nil
	}
	if homeDir == "" {
		return "", fmt.Errorf("user scope requires a home directory")
	}
	return filepath.Join(append([]string{homeDir}, suffix...)...), nil
}

// Status classifies an installed skill copy against the binary version.
type Status string

const (
	StatusMissing  Status = "missing"
	StatusCurrent  Status = "current"
	StatusOutdated Status = "outdated"
	StatusModified Status = "modified"
	StatusForeign  Status = "foreign"
)

var (
	versionStampRe = regexp.MustCompile(`(?m)^  version: "([^"]*)"$`)
	hashStampRe    = regexp.MustCompile(`(?m)^  content-hash: "([^"]*)"$`)
	hashValueRe    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Check reports the status of the target's SKILL.md against version and
// returns the stamped version when one is present.
func Check(t Target, version string) (Status, string, error) {
	version = versionOrDev(version)
	path := t.Path()
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return StatusMissing, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", path, err)
	}
	text := string(content)
	versionMatch := versionStampRe.FindStringSubmatch(text)
	hashMatch := hashStampRe.FindStringSubmatch(text)
	stampedVersion := ""
	if versionMatch != nil {
		stampedVersion = versionMatch[1]
	}
	if versionMatch == nil || hashMatch == nil || !hashValueRe.MatchString(hashMatch[1]) {
		return StatusForeign, stampedVersion, nil
	}
	schemaPath := t.FilePath(schemaFileName)
	schemaContent, err := os.ReadFile(schemaPath)
	if errors.Is(err, os.ErrNotExist) {
		return StatusOutdated, stampedVersion, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", schemaPath, err)
	}
	cleared := hashStampRe.ReplaceAllString(text, `  content-hash: "`+hashToken+`"`)
	bundle := []File{
		{Name: skillFileName, Content: cleared},
		{Name: schemaFileName, Content: string(schemaContent)},
	}
	if bundleHash(bundle) != hashMatch[1] {
		return StatusModified, stampedVersion, nil
	}
	if stampedVersion != version {
		return StatusOutdated, stampedVersion, nil
	}
	return StatusCurrent, stampedVersion, nil
}

// Result is the outcome of installing to one target.
type Result struct {
	Target           Target
	Status           Status
	InstalledVersion string
	Wrote            bool
}

// Plan reports the status of every target and the error Install would
// return before writing anything, without writing. Modified and foreign
// copies refuse unless force is set, matching Install.
func Plan(targets []Target, version string, force bool) ([]Result, error) {
	results := make([]Result, 0, len(targets))
	var refused []string
	var problems []string
	for _, target := range targets {
		result := Result{Target: target}
		status, installedVersion, err := Check(target, version)
		result.Status, result.InstalledVersion = status, installedVersion
		if err != nil {
			problems = append(problems, err.Error())
		} else if (status == StatusModified || status == StatusForeign) && !force {
			refused = append(refused, target.Path())
		}
		results = append(results, result)
	}
	return results, joinFailures(refused, problems)
}

// Install plans every target first, then writes files to each target
// that is not current. When the plan refuses any target or cannot read
// one, nothing is written, so the targets never end up half updated.
// A current target is left untouched.
func Install(targets []Target, files []File, version string, force bool) ([]Result, error) {
	results, err := Plan(targets, version, force)
	if err != nil {
		return results, err
	}
	var problems []string
	for i := range results {
		if results[i].Status == StatusCurrent {
			continue
		}
		wrote := true
		for _, file := range files {
			if err := writeFile(results[i].Target, file); err != nil {
				problems = append(problems, fmt.Sprintf("write %s: %v", results[i].Target.FilePath(file.Name), err))
				wrote = false
			}
		}
		if wrote {
			results[i].Wrote = true
		}
	}
	if len(problems) > 0 {
		return results, errors.New(strings.Join(problems, "; "))
	}
	return results, nil
}

func joinFailures(refused, problems []string) error {
	var failures []string
	if len(refused) > 0 {
		failures = append(failures, fmt.Sprintf("refusing to overwrite modified or foreign skill at %s; rerun with --force to overwrite", strings.Join(refused, ", ")))
	}
	failures = append(failures, problems...)
	if len(failures) == 0 {
		return nil
	}
	return errors.New(strings.Join(failures, "; "))
}

func writeFile(t Target, file File) error {
	path := t.FilePath(file.Name)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+file.Name+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // already renamed away on success
	if _, err := tmp.WriteString(file.Content); err != nil {
		_ = tmp.Close() // best effort; the write error is the failure to report
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close() // best effort; the chmod error is the failure to report
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
