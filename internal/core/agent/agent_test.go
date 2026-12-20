package agent_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/agent"
)

func stampedHash(t *testing.T, content string) string {
	t.Helper()
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "  content-hash: \"") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "  content-hash: \""), "\"")
		}
	}
	t.Fatal("no content-hash stamp in rendered skill")
	return ""
}

func mustLoad(t *testing.T, version string) agent.Skill {
	t.Helper()
	skill, err := agent.Load(version)
	if err != nil {
		t.Fatalf("Load %s: %v", version, err)
	}
	return skill
}

func readInstalled(t *testing.T, target agent.Target) string {
	t.Helper()
	raw, err := os.ReadFile(target.Path())
	if err != nil {
		t.Fatalf("read installed: %v", err)
	}
	return string(raw)
}

func TestLoadRendersVersionAndHashRecomputes(t *testing.T) {
	skill := mustLoad(t, "9.8.7")
	if skill.Name != "datacow" {
		t.Errorf("name = %q, want datacow", skill.Name)
	}
	if skill.Description == "" {
		t.Error("description is empty")
	}
	if got := skill.Frontmatter["name"]; got != "datacow" {
		t.Errorf("frontmatter name = %v, want datacow", got)
	}
	if got, _ := skill.Frontmatter["description"].(string); got == "" {
		t.Error("frontmatter description is empty")
	}
	metadata, _ := skill.Frontmatter["metadata"].(map[string]any)
	if metadata["version"] != "9.8.7" {
		t.Errorf("metadata version = %v, want 9.8.7", metadata["version"])
	}
	hash := stampedHash(t, skill.Content)
	if len(hash) != 64 {
		t.Fatalf("content-hash = %q, want 64 hex characters", hash)
	}
	cleared := strings.Replace(skill.Content, hash, "__DATACOW_CONTENT_HASH__", 1)
	sum := sha256.Sum256([]byte(cleared))
	if got := hex.EncodeToString(sum[:]); got != hash {
		t.Errorf("recomputed hash = %q, want stamped %q", got, hash)
	}
}

func TestTargetsMapping(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "home", "tester")
	cwd := filepath.Join(string(filepath.Separator), "work", "repo")
	xdg := filepath.Join(string(filepath.Separator), "xdg")

	tests := []struct {
		harness string
		scope   agent.Scope
		want    string
	}{
		{"agents", agent.ScopeProject, filepath.Join(cwd, ".agents", "skills")},
		{"agents", agent.ScopeUser, filepath.Join(home, ".agents", "skills")},
		{"claude", agent.ScopeProject, filepath.Join(cwd, ".claude", "skills")},
		{"claude", agent.ScopeUser, filepath.Join(home, ".claude", "skills")},
		{"codex", agent.ScopeProject, filepath.Join(cwd, ".agents", "skills")},
		{"codex", agent.ScopeUser, filepath.Join(home, ".agents", "skills")},
		{"opencode", agent.ScopeProject, filepath.Join(cwd, ".opencode", "skills")},
		{"opencode", agent.ScopeUser, filepath.Join(xdg, "opencode", "skills")},
		{"cursor", agent.ScopeProject, filepath.Join(cwd, ".cursor", "skills")},
		{"cursor", agent.ScopeUser, filepath.Join(home, ".cursor", "skills")},
		{"copilot", agent.ScopeProject, filepath.Join(cwd, ".github", "skills")},
		{"copilot", agent.ScopeUser, filepath.Join(home, ".copilot", "skills")},
		{"gemini", agent.ScopeProject, filepath.Join(cwd, ".gemini", "skills")},
		{"gemini", agent.ScopeUser, filepath.Join(home, ".gemini", "skills")},
	}
	for _, tc := range tests {
		t.Run(tc.harness+"/"+string(tc.scope), func(t *testing.T) {
			targets, err := agent.Targets(tc.scope, []string{tc.harness}, home, cwd, xdg)
			if err != nil {
				t.Fatalf("Targets: %v", err)
			}
			if len(targets) != 1 {
				t.Fatalf("got %d targets, want 1", len(targets))
			}
			if targets[0].Dir != tc.want {
				t.Errorf("dir = %q, want %q", targets[0].Dir, tc.want)
			}
			wantPath := filepath.Join(tc.want, "datacow", "SKILL.md")
			if targets[0].Path() != wantPath {
				t.Errorf("path = %q, want %q", targets[0].Path(), wantPath)
			}
		})
	}
}

func TestTargetsDefaultsAndDedupe(t *testing.T) {
	home := "/home/tester"
	cwd := "/work/repo"
	xdg := "/xdg"

	targets, err := agent.Targets(agent.ScopeProject, nil, home, cwd, xdg)
	if err != nil {
		t.Fatalf("Targets defaults: %v", err)
	}
	wantDefaults := []string{
		filepath.Join(cwd, ".agents", "skills"),
		filepath.Join(cwd, ".claude", "skills"),
	}
	if len(targets) != len(wantDefaults) {
		t.Fatalf("defaults = %v, want %v", targets, wantDefaults)
	}
	for i, want := range wantDefaults {
		if targets[i].Dir != want {
			t.Errorf("defaults[%d] = %q, want %q", i, targets[i].Dir, want)
		}
	}

	deduped, err := agent.Targets(agent.ScopeProject, []string{"agents", "codex", "agents"}, home, cwd, xdg)
	if err != nil {
		t.Fatalf("Targets dedupe: %v", err)
	}
	if len(deduped) != 1 || deduped[0].Dir != filepath.Join(cwd, ".agents", "skills") {
		t.Errorf("deduped = %v, want the one agents directory", deduped)
	}
}

func TestTargetsUnknownHarnessAndScope(t *testing.T) {
	_, err := agent.Targets(agent.ScopeProject, []string{"nope"}, "/home/tester", "/work/repo", "/xdg")
	if err == nil {
		t.Fatal("unknown harness should fail")
	}
	for _, want := range []string{"nope", "agents", "claude", "opencode"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("unknown harness error %q does not mention %q", err.Error(), want)
		}
	}

	_, err = agent.Targets(agent.Scope("bogus"), nil, "/home/tester", "/work/repo", "/xdg")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown scope error = %v, want bogus named", err)
	}
}

func testTarget(root string) agent.Target {
	return agent.Target{Harness: "agents", Dir: filepath.Join(root, ".agents", "skills")}
}

func writeSkillFile(t *testing.T, target agent.Target, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target.Path()), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(target.Path(), []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}

func TestCheckAndInstallLifecycle(t *testing.T) {
	root := t.TempDir()
	target := testTarget(root)
	other := agent.Target{Harness: "claude", Dir: filepath.Join(root, ".claude", "skills")}

	skill := mustLoad(t, "1.2.3")

	status, stampedVersion, err := agent.Check(target, "1.2.3")
	if err != nil {
		t.Fatalf("Check missing: %v", err)
	}
	if status != agent.StatusMissing || stampedVersion != "" {
		t.Fatalf("missing check = %q/%q, want missing with no version", status, stampedVersion)
	}

	results, err := agent.Install([]agent.Target{target, other}, skill.Content, "1.2.3", false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(results) != 2 || !results[0].Wrote || !results[1].Wrote {
		t.Fatalf("install results = %+v, want both written", results)
	}
	for _, tg := range []agent.Target{target, other} {
		if got := readInstalled(t, tg); got != skill.Content {
			t.Errorf("installed bytes at %s differ from rendered skill", tg.Path())
		}
		if info, err := os.Stat(tg.Path()); err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("installed mode at %s = %v, want 0644", tg.Path(), info)
		}
		status, stampedVersion, err := agent.Check(tg, "1.2.3")
		if err != nil || status != agent.StatusCurrent || stampedVersion != "1.2.3" {
			t.Errorf("current check at %s = %q/%q (%v), want current 1.2.3", tg.Path(), status, stampedVersion, err)
		}
	}

	before := readInstalled(t, target)
	results, err = agent.Install([]agent.Target{target}, skill.Content, "1.2.3", false)
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if len(results) != 1 || results[0].Wrote || results[0].Status != agent.StatusCurrent {
		t.Fatalf("reinstall results = %+v, want one current no-op", results)
	}
	if after := readInstalled(t, target); after != before {
		t.Error("reinstall changed the installed bytes")
	}
}

func TestCheckOutdatedAndInstallUpdates(t *testing.T) {
	root := t.TempDir()
	target := testTarget(root)

	oldSkill := mustLoad(t, "0.0.1")
	writeSkillFile(t, target, oldSkill.Content)

	status, stampedVersion, err := agent.Check(target, "0.0.2")
	if err != nil {
		t.Fatalf("Check outdated: %v", err)
	}
	if status != agent.StatusOutdated || stampedVersion != "0.0.1" {
		t.Fatalf("outdated check = %q/%q, want outdated 0.0.1", status, stampedVersion)
	}

	newSkill := mustLoad(t, "0.0.2")
	results, err := agent.Install([]agent.Target{target}, newSkill.Content, "0.0.2", false)
	if err != nil {
		t.Fatalf("Install update: %v", err)
	}
	if len(results) != 1 || !results[0].Wrote || results[0].Status != agent.StatusOutdated {
		t.Fatalf("update results = %+v, want one wrote outdated", results)
	}
	if got := readInstalled(t, target); got != newSkill.Content {
		t.Error("updated bytes differ from the new rendered skill")
	}
}

func TestCheckModifiedRefusesWithoutForce(t *testing.T) {
	root := t.TempDir()
	target := testTarget(root)

	skill := mustLoad(t, "1.2.3")
	modified := skill.Content + "hand edit\n"
	writeSkillFile(t, target, modified)

	status, stampedVersion, err := agent.Check(target, "1.2.3")
	if err != nil {
		t.Fatalf("Check modified: %v", err)
	}
	if status != agent.StatusModified || stampedVersion != "1.2.3" {
		t.Fatalf("modified check = %q/%q, want modified 1.2.3", status, stampedVersion)
	}

	// No target is written while one refuses, so copies never end up
	// half updated.
	other := agent.Target{Harness: "claude", Dir: filepath.Join(root, ".claude", "skills")}
	results, err := agent.Install([]agent.Target{target, other}, skill.Content, "1.2.3", false)
	if err == nil {
		t.Fatal("install should refuse the modified copy")
	}
	if !strings.Contains(err.Error(), target.Path()) {
		t.Errorf("refusal error %q does not name %s", err.Error(), target.Path())
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("refusal error %q does not say to rerun with --force", err.Error())
	}
	if len(results) != 2 || results[0].Wrote || results[1].Wrote {
		t.Fatalf("results = %+v, want no writes when one target refuses", results)
	}
	if status, _, err := agent.Check(other, "1.2.3"); err != nil || status != agent.StatusMissing {
		t.Fatalf("sibling after refusal = %q (%v), want still missing", status, err)
	}
	if got := readInstalled(t, target); got != modified {
		t.Error("refused install changed the modified file")
	}

	results, err = agent.Install([]agent.Target{target}, skill.Content, "1.2.3", true)
	if err != nil {
		t.Fatalf("force install: %v", err)
	}
	if len(results) != 1 || !results[0].Wrote {
		t.Fatalf("force results = %+v, want one wrote", results)
	}
	if got := readInstalled(t, target); got != skill.Content {
		t.Error("force install did not restore the rendered skill")
	}
}

func TestPlanNeverWrites(t *testing.T) {
	root := t.TempDir()
	target := testTarget(root)
	skill := mustLoad(t, "1.2.3")

	results, err := agent.Plan([]agent.Target{target}, "1.2.3", false)
	if err != nil {
		t.Fatalf("Plan missing: %v", err)
	}
	if len(results) != 1 || results[0].Status != agent.StatusMissing || results[0].Wrote {
		t.Fatalf("plan results = %+v, want one missing unwritten", results)
	}
	if _, err := os.Stat(target.Path()); !os.IsNotExist(err) {
		t.Fatalf("Plan created the skill file (stat err = %v)", err)
	}

	modified := skill.Content + "hand edit\n"
	writeSkillFile(t, target, modified)
	if _, err := agent.Plan([]agent.Target{target}, "1.2.3", false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("Plan modified without force = %v, want a refusal naming --force", err)
	}
	if got := readInstalled(t, target); got != modified {
		t.Error("Plan changed the modified file")
	}
	if _, err := agent.Plan([]agent.Target{target}, "1.2.3", true); err != nil {
		t.Fatalf("Plan modified with force: %v", err)
	}
	if got := readInstalled(t, target); got != modified {
		t.Error("Plan with force changed the modified file")
	}
}

func TestCheckForeignRefusesWithoutForce(t *testing.T) {
	root := t.TempDir()
	target := testTarget(root)
	foreign := "# someone else's skill\n"
	writeSkillFile(t, target, foreign)

	skill := mustLoad(t, "1.2.3")
	status, stampedVersion, err := agent.Check(target, "1.2.3")
	if err != nil {
		t.Fatalf("Check foreign: %v", err)
	}
	if status != agent.StatusForeign || stampedVersion != "" {
		t.Fatalf("foreign check = %q/%q, want foreign with no version", status, stampedVersion)
	}

	_, err = agent.Install([]agent.Target{target}, skill.Content, "1.2.3", false)
	if err == nil || !strings.Contains(err.Error(), target.Path()) {
		t.Fatalf("foreign refusal error = %v, want %s named", err, target.Path())
	}
	if got := readInstalled(t, target); got != foreign {
		t.Error("refused install changed the foreign file")
	}

	if _, err := agent.Install([]agent.Target{target}, skill.Content, "1.2.3", true); err != nil {
		t.Fatalf("force install over foreign: %v", err)
	}
	if got := readInstalled(t, target); got != skill.Content {
		t.Error("force install did not replace the foreign file")
	}
}
