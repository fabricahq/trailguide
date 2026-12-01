// Check that library migrate moves a library of schema version 2 to the root and rewrites its links.

package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	migrateGroup = "name: Go\ndescription: Go rules.\nwhenToRead: When writing Go.\n"
	migrateRule  = "---\ntitle: Handle errors\nimpact: HIGH\nimpactDescription: Avoid losing failures.\nwhenToRead: When calling fallible functions.\n---\n# Handle errors\n\nReturn the error.\n"
)

// schemaTwoLibrary returns the options of an initialized library moved back to library schema version 2, with a
// group, a rule that links to a shared asset two ways, and two skills in their origin folders, one of which links
// to the other and, unless fixed, to the rule.
func schemaTwoLibrary(t *testing.T, fixed bool) Options {
	t.Helper()
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "1.2.3"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(options.Directory, ".trailguide/config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ruleLink := " and [the rule](../../../rules/techs/go/errors.md)"
	if fixed {
		ruleLink = ""
	}
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/config.yaml":                        strings.Replace(string(config), "  schemaVersion: 3\n", "  schemaVersion: 2\n", 1) + "  # The skills it publishes.\n  skills:\n    recommended: [skills/fix-bug]\n",
		".trailguide/rules/README.md":                    "# Rules\n",
		".trailguide/rules/techs/go/_group.yaml":         migrateGroup,
		".trailguide/rules/techs/go/README.md":           "# Go\n",
		".trailguide/rules/techs/go/errors.md":           strings.Replace(migrateRule, "Return the error.\n", "Return the error, as ![the diagram](../../../assets/diagram.svg) and [the copy](/assets/diagram.svg#top) show.\n", 1),
		".trailguide/assets/diagram.svg":                 "<svg/>",
		".trailguide/skills/README.md":                   "# Skills\n",
		".trailguide/skills/acme/fix-bug/SKILL.md":       "---\nname: fix-bug\ndescription: Fix a bug. Use when a bug is reported.\n---\n\nRun [the script](./scripts/run.sh) from [its folder](scripts/), then use [tdd](../../pstack/tdd/SKILL.md)" + ruleLink + ".\n",
		".trailguide/skills/acme/fix-bug/scripts/run.sh": "#!/bin/sh\n",
		".trailguide/skills/pstack/tdd/SKILL.md":         "---\nname: tdd\ndescription: Test first. Use when writing code.\n---\n\nWrite the test first.\n",
	})
	if err := os.Chmod(filepath.Join(options.Directory, ".trailguide/skills/acme/fix-bug/scripts/run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	return options
}

func TestMigrate_DryRunListsTheMovesAndTheLinksTheBuildCantKeep(t *testing.T) {
	options := schemaTwoLibrary(t, false)
	result, err := Migrate(context.Background(), options, true)
	if err != nil {
		t.Fatal(err)
	}
	moves := []string{}
	for _, move := range result.Moves {
		moves = append(moves, move.From+" -> "+move.To)
	}
	if want := []string{".trailguide/rules/ -> rules/", ".trailguide/assets/ -> rules/assets/", ".trailguide/skills/acme/fix-bug/ -> skills/src/skills/fix-bug/", ".trailguide/skills/pstack/tdd/ -> skills/src/skills/tdd/"}; !slices.Equal(moves, want) {
		t.Errorf("moves = %q, want %q", moves, want)
	}
	if want := []string{".trailguide/rules/README.md", ".trailguide/skills/README.md"}; !slices.Equal(result.Removed, want) {
		t.Errorf("removed = %q", result.Removed)
	}
	if len(result.Problems) != 1 || !strings.Contains(result.Problems[0], "skills/src/skills/fix-bug/SKILL.md") || !strings.Contains(result.Problems[0], "rules/techs/go/errors.md") {
		t.Errorf("problems = %q", result.Problems)
	}
	if _, err := os.Stat(filepath.Join(options.Directory, "rules")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote rules/: %v", err)
	}
}

func TestMigrate_MovesTheContentRewritesItsLinksAndBuildsTheSkills(t *testing.T) {
	ctx := context.Background()
	options := schemaTwoLibrary(t, true)
	result, err := Migrate(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Problems) != 0 || !slices.Equal(result.Built.Skills, []string{"skills/fix-bug", "skills/tdd"}) {
		t.Fatalf("result = %+v", result)
	}
	if want := []string{"rules/techs/go/errors.md", "skills/src/skills/fix-bug/SKILL.md"}; !slices.Equal(result.Rewritten, want) {
		t.Errorf("rewritten = %q, want %q", result.Rewritten, want)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(options.Directory, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if rule := read("rules/techs/go/errors.md"); !strings.Contains(rule, "](../../assets/diagram.svg)") || !strings.Contains(rule, "](/rules/assets/diagram.svg#top)") {
		t.Errorf("rule links:\n%s", rule)
	}
	if skill := read("skills/src/skills/fix-bug/SKILL.md"); !strings.Contains(skill, "[tdd](../tdd/SKILL.md)") || !strings.Contains(skill, "[the script](./scripts/run.sh)") || !strings.Contains(skill, "[its folder](scripts/)") {
		t.Errorf("skill links:\n%s", skill)
	}
	if info, err := os.Stat(filepath.Join(options.Directory, "skills/dist/fix-bug/scripts/run.sh")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("run.sh lost its executable bit: %v, %v", info, err)
	}
	if config := read(".trailguide/config.yaml"); !strings.Contains(config, "  schemaVersion: 3\n") || !strings.Contains(config, "# The skills it publishes.") {
		t.Errorf("config.yaml:\n%s", config)
	}
	for _, gone := range []string{".trailguide/rules", ".trailguide/assets", ".trailguide/skills"} {
		if _, err := os.Stat(filepath.Join(options.Directory, gone)); !os.IsNotExist(err) {
			t.Errorf("%s remains: %v", gone, err)
		}
	}
	if _, err := Check(ctx, options); err != nil {
		t.Fatal(err)
	}
	again, err := Migrate(ctx, options, false)
	if err != nil || !again.Already {
		t.Fatalf("a second migrate: %+v, %v", again, err)
	}
}

func TestMigrate_RefusesToOverwriteARootFolder(t *testing.T) {
	options := schemaTwoLibrary(t, true)
	writeFiles(t, options.Directory, map[string]string{"rules/notes.md": "mine\n"})
	if _, err := Migrate(context.Background(), options, false); failureCode(err) != "migrate-conflict" || !strings.Contains(err.Error(), "rules already exists") {
		t.Fatalf("got %v", err)
	}
}

func TestInitialize_RefusesToMakeALibraryWhoseContentCantMove(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		".trailguide/rules/techs/go/_group.yaml": migrateGroup,
		".trailguide/rules/techs/go/errors.md":   migrateRule,
		"rules/semgrep.yaml":                     "rules: []\n",
	})
	_, err := Initialize(context.Background(), Options{Directory: directory, ToolVersion: "1.2.3"}, "acme", nil)
	if failureCode(err) != "migrate-conflict" || !strings.Contains(err.Error(), "rules already exists") {
		t.Fatalf("got %v", err)
	}
	for _, unwritten := range []string{".trailguide/config.yaml", "README.md", "skills"} {
		if _, err := os.Stat(filepath.Join(directory, unwritten)); !os.IsNotExist(err) {
			t.Errorf("%s: got %v, want it unwritten", unwritten, err)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, ".trailguide/rules/techs/go/errors.md")); err != nil {
		t.Errorf("the project's rule moved: %v", err)
	}
}

func TestUnfinishedMove_SaysWhatInitLeftAndKeepsTheCode(t *testing.T) {
	err := unfinishedMove(failure("invalid-skill", "skills/src/ doesn't build", nil))
	if failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "library init wrote the library section, then couldn't move the project's own rules and skills: skills/src/ doesn't build. Finish the move by hand") {
		t.Fatalf("got %v", err)
	}
}
