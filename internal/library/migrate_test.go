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

// forkedTDD is the commit of pstack whose tdd skill the schema 2 library forked.
const forkedTDD = "8105a34c1f2e3d4b5a69788796a5b4c3d2e1f0a9"

// schemaTwoConfig is the configuration of a library of library schema version 2 that recommends its own fix-bug
// skill, forks pstack's tdd skill, offers its own tdd and helper's help skill, and lists a dependency.
const schemaTwoConfig = `schemaVersion: 2
minTrailguideVersion: 1.2.3
sources:
  pstack:
    repository: https://github.com/acme/pstack.git
    ref: main
    skills:
      forks:
        skills/tdd:
          as: skills/tdd
          basedOn: "` + forkedTDD + `"
          reason: We test first.
  helper:
    repository: https://github.com/acme/helper.git
    ref: main
library:
  schemaVersion: 2
  name: acme
  # The skills it publishes.
  skills:
    recommended: [skills/fix-bug]
    offered: [skills/tdd, helper:skills/help]
`

// schemaTwoLibrary returns the options of a library of library schema version 2, with schemaTwoConfig, a group, a
// rule that links to a shared asset two ways, and two skills in their origin folders, one of which links to the
// other and, unless fixed, to the rule.
func schemaTwoLibrary(t *testing.T, fixed bool) Options {
	t.Helper()
	options := Options{Directory: t.TempDir(), ToolVersion: "1.2.3"}
	ruleLink := " and [the rule](../../../rules/techs/go/errors.md)"
	if fixed {
		ruleLink = ""
	}
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/config.yaml":                        schemaTwoConfig,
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
	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "helper:skills/help") || !result.ConfigRemoved {
		t.Errorf("notes = %q, config removed = %v; want the offered curated skill noted, and config.yaml removed", result.Notes, result.ConfigRemoved)
	}
	for _, unwritten := range []string{"rules", ".trailguide/library.yaml"} {
		if _, err := os.Stat(filepath.Join(options.Directory, unwritten)); !os.IsNotExist(err) {
			t.Errorf("a dry run wrote %s: %v", unwritten, err)
		}
	}
	if _, err := os.Stat(filepath.Join(options.Directory, ".trailguide/config.yaml")); err != nil {
		t.Errorf("a dry run removed config.yaml: %v", err)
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
	want := `schemaVersion: 3
minTrailguideVersion: 1.2.3
name: acme
sources:
  helper:
    repository: https://github.com/acme/helper.git
    ref: main
  pstack:
    repository: https://github.com/acme/pstack.git
    ref: main
# The skills it publishes.
skills:
  recommended:
    - skills/fix-bug
  forks:
    skills/tdd:
      from: pstack:skills/tdd
      basedOn: "` + forkedTDD + `"
      reason: We test first.
`
	if file := read(".trailguide/library.yaml"); file != want {
		t.Errorf("library.yaml:\n%s\nwant\n%s", file, want)
	}
	if _, err := os.Stat(filepath.Join(options.Directory, ".trailguide/config.yaml")); !os.IsNotExist(err) {
		t.Errorf("config.yaml, which held only the library, remains: %v", err)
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
	for _, unwritten := range []string{".trailguide/library.yaml", "README.md", "skills"} {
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
	if failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "library init wrote .trailguide/library.yaml, then couldn't move the project's own rules and skills: skills/src/ doesn't build. Finish the move by hand") {
		t.Fatalf("got %v", err)
	}
}

// TestMigrate_FinishesASplitAnInterruptedRunLeft splits the configuration and removes the nested folders when a run
// stopped after it moved the content and wrote library.yaml, and moves only the manifest of a library section of
// schema 3, whose content is at the root already.
func TestMigrate_FinishesASplitAnInterruptedRunLeft(t *testing.T) {
	ctx := context.Background()
	options := schemaTwoLibrary(t, true)
	if _, err := Migrate(ctx, options, false); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/config.yaml":                schemaTwoConfig,
		".trailguide/skills/pstack/tdd/SKILL.md": "---\nname: tdd\ndescription: Test first. Use when writing code.\n---\n\nWrite the test first.\n",
	})
	result, err := Migrate(ctx, options, false)
	if err != nil || result.Already || len(result.Moves) != 0 || !result.ConfigRemoved || !result.Resumed || !slices.Equal(result.Removed, []string{".trailguide/skills/"}) {
		t.Fatalf("got %+v, %v; want the split finished without moves, removing .trailguide/skills/", result, err)
	}
	for _, gone := range []string{".trailguide/config.yaml", ".trailguide/skills"} {
		if _, err := os.Stat(filepath.Join(options.Directory, gone)); !os.IsNotExist(err) {
			t.Errorf("%s remains: %v", gone, err)
		}
	}
	if _, err := Check(ctx, options); err != nil {
		t.Fatal(err)
	}
	library, err := os.ReadFile(filepath.Join(options.Directory, ".trailguide/library.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(options.Directory, ".trailguide/library.yaml")); err != nil {
		t.Fatal(err)
	}
	section := "schemaVersion: 2\nsources:\n  pstack: {repository: https://github.com/acme/pstack.git, ref: main}\n  team: {repository: https://github.com/acme/team.git, ref: main, rules: {include: [techs/go/*]}}\nlibrary:\n  schemaVersion: 3\n  name: acme\n  skills:\n    recommended: [skills/fix-bug, {id: pstack:skills/build, alias: acme-build}]\n"
	writeFiles(t, options.Directory, map[string]string{".trailguide/config.yaml": section})
	result, err = Migrate(ctx, options, false)
	if err != nil || len(result.Moves) != 0 || result.ConfigRemoved {
		t.Fatalf("got %+v, %v; want only the manifest moved, and config.yaml kept for the team source", result, err)
	}
	moved, err := os.ReadFile(filepath.Join(options.Directory, ".trailguide/library.yaml"))
	if err != nil || !strings.Contains(string(moved), "  aliases:\n    pstack:skills/build: acme-build\n") || strings.Contains(string(moved), "team") {
		t.Fatalf("library.yaml:\n%s\n%v\nwas:\n%s", moved, err, library)
	}
	config, err := os.ReadFile(filepath.Join(options.Directory, ".trailguide/config.yaml"))
	if err != nil || strings.Contains(string(config), "library") || strings.Contains(string(config), "pstack") || !strings.Contains(string(config), "team") {
		t.Fatalf("config.yaml:\n%s\n%v", config, err)
	}
}

// TestMigrate_KeepsNestedContentAnInterruptedRunDidntMove fails, and removes nothing, when a run that stopped after it
// wrote library.yaml left nested content that differs from what it moved, such as a skill edited since.
func TestMigrate_KeepsNestedContentAnInterruptedRunDidntMove(t *testing.T) {
	ctx := context.Background()
	options := schemaTwoLibrary(t, true)
	if _, err := Migrate(ctx, options, false); err != nil {
		t.Fatal(err)
	}
	edited := "---\nname: tdd\ndescription: Test first. Use when writing code.\n---\n\nWrite the failing test first.\n"
	writeFiles(t, options.Directory, map[string]string{".trailguide/config.yaml": schemaTwoConfig, ".trailguide/skills/pstack/tdd/SKILL.md": edited})
	for _, dryRun := range []bool{true, false} {
		result, err := Migrate(ctx, options, dryRun)
		if failureCode(err) != "migrate-conflict" || !strings.Contains(err.Error(), "skills/src/skills/tdd/SKILL.md, which an earlier migration stopped after moving, doesn't match .trailguide/skills/pstack/tdd/SKILL.md") {
			t.Fatalf("dry run %v: got %+v, %v; want migrate-conflict naming the moved skill", dryRun, result, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(options.Directory, ".trailguide/skills/pstack/tdd/SKILL.md")); err != nil || string(data) != edited {
		t.Fatalf("the edited skill is %q, %v; want it kept", data, err)
	}
}

// TestMigrate_KeepsALibraryYAMLThatSaysSomethingElse fails, and changes nothing, when a library section is back beside
// a library.yaml that was edited since migrate wrote it.
func TestMigrate_KeepsALibraryYAMLThatSaysSomethingElse(t *testing.T) {
	ctx := context.Background()
	options := schemaTwoLibrary(t, true)
	if _, err := Migrate(ctx, options, false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(options.Directory, ".trailguide/library.yaml")
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(written), "\nname: ", "\nname: renamed-", 1)
	writeFiles(t, options.Directory, map[string]string{".trailguide/config.yaml": schemaTwoConfig, ".trailguide/library.yaml": edited})
	if _, err := Migrate(ctx, options, false); failureCode(err) != "migrate-conflict" || !strings.Contains(err.Error(), "already exists and says something else") {
		t.Fatalf("got %v; want migrate-conflict", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != edited {
		t.Fatalf("library.yaml is %q, %v; want the edit kept", data, err)
	}
}

// TestMigratedWorkflow_WritesTheLinesInitWrites points the check workflow at library.yaml with the lines library init
// writes in a new workflow, so a migrated library's workflow matches a new one's.
func TestMigratedWorkflow_WritesTheLinesInitWrites(t *testing.T) {
	if !strings.Contains(string(checkWorkflow), workflowVersion) {
		t.Fatalf("library init's workflow lacks the lines migrate writes:\n%s", checkWorkflow)
	}
	migrated, warnings := migratedWorkflow([]byte("run: |\n"+legacyWorkflowVersion), "0.10.0")
	if string(migrated) != "run: |\n"+workflowVersion || len(warnings) != 0 {
		t.Fatalf("got %q, warnings %q", migrated, warnings)
	}
	if migrated, warnings := migratedWorkflow(checkWorkflow, "0.10.0"); migrated != nil || len(warnings) != 0 {
		t.Fatalf("a workflow that reads library.yaml already: got %q, warnings %q", migrated, warnings)
	}
	for pin, warned := range map[string]bool{"0.8.0": true, "0.10.0": false, "0.11.0": false} {
		_, warnings := migratedWorkflow([]byte("run: |\n          version="+pin+"\n"), "0.10.0")
		if (len(warnings) == 1) != warned {
			t.Errorf("a workflow pinned to %s: warnings %q; want a warning: %v", pin, warnings, warned)
		}
	}
}
