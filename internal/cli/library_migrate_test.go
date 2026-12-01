// Exercise moving a project's or a schema 2 library's content to where library schema version 3 keeps it.

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryInit_MovesAProjectsOwnRulesAndSkillsAndTheProjectStillInstallsThem(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, diagnostic, code := runCLI(t, binary, directory, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, diagnostic)
		}
		return out
	}
	run("project", "init", "--skill-targets", "claude")
	run("project", "add", "group", "techs/go", "--name", "Go", "--description", "Go.", "--when-to-read", "When writing Go.")
	run("project", "add", "skill", "fix-bug", "--description", "Fix a bug. Use when a bug is reported.", "--non-interactive")
	skill := filepath.Join(directory, ".trailguide/skills/local/fix-bug/SKILL.md")
	data, err := os.ReadFile(skill)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte(strings.Replace(string(data), "<!-- trailguide:draft -->\n", "", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	out := run("library", "init")
	for _, want := range []string{".trailguide/rules/ -> rules/", ".trailguide/skills/local/fix-bug/ -> skills/src/skills/fix-bug/"} {
		if !strings.Contains(out, want) {
			t.Errorf("library init output lacks %q:\n%s", want, out)
		}
	}
	run("library", "check")
	run("project", "build")
	run("project", "check")
	installed, err := os.ReadFile(filepath.Join(directory, ".claude/skills/fix-bug/SKILL.md"))
	if err != nil || !strings.Contains(string(installed), "edit its source in skills/src/, then run trailguide library build") {
		t.Fatalf("installed SKILL.md = %s, %v", installed, err)
	}
	if out := run("library", "migrate"); !strings.Contains(out, "already in library schema version 3") {
		t.Errorf("migrate on a schema 3 library:\n%s", out)
	}
}

func TestLibraryMigrate_DryRunChangesNothing(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "init"); code != 0 {
		t.Fatal(out, diagnostic)
	}
	// The library goes back to library schema version 2, whose manifest is config.yaml's library section, which
	// also keeps a project's skill targets.
	if err := os.Remove(filepath.Join(directory, ".trailguide/library.yaml")); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(directory, ".trailguide/config.yaml")
	if err := os.WriteFile(config, []byte("schemaVersion: 2\nskillTargets: [claude]\nsources:\n  helper: {repository: https://github.com/acme/helper.git, ref: main}\nlibrary:\n  schemaVersion: 2\n  name: acme\n  skills:\n    offered: [helper:skills/help]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(directory, ".trailguide/skills/library/a"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".trailguide/skills/library/a/SKILL.md"), []byte("---\nname: a\ndescription: Does a. Use when needed.\n---\n\nSee [the guide](../../../README.md).\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := runCLI(t, binary, directory, "library", "migrate", "--dry-run")
	for _, want := range []string{"Dry run: nothing was changed.", ".trailguide/skills/library/a/ -> skills/src/skills/a/ (1 file(s))", "Would move the library section of .trailguide/config.yaml to .trailguide/library.yaml, at library schema version 3. config.yaml keeps what the repository uses as a project.", "Review what projects get from the library now:\n  - library.skills.offered listed helper:skills/help", "skills/src/skills/a/SKILL.md: ", "Next: Run it, then move", "leaves skills/src/ for .trailguide/README.md"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("exit %d, output lacks %q:\n%s%s", code, want, out, diagnostic)
		}
	}
	if after, _ := os.ReadFile(config); !strings.Contains(string(after), "  schemaVersion: 2\n") {
		t.Error("a dry run changed config.yaml")
	}
	if _, err := os.Stat(filepath.Join(directory, ".trailguide/library.yaml")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote library.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".trailguide/skills/library/a/SKILL.md"), []byte("---\nname: a\ndescription: Does a. Use when needed.\n---\n\nDo a.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".trailguide/skills/README.md"), []byte("# Skills\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "library", "migrate")
	for _, want := range []string{"Migrated the library to library schema version 3.", "Moved the library section of .trailguide/config.yaml to .trailguide/library.yaml", "Removed files outside any rule group or skill, which library schema version 2 didn't read either:\n  .trailguide/skills/README.md", "Built 1 skill(s) into skills/dist/.", "Next: Update README.md if it describes the old folders. Once the library has a library release, record each rule whose links migrate rewrote with trailguide library change RULE_ID --bump patch."} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("exit %d, output lacks %q:\n%s%s", code, want, out, diagnostic)
		}
	}
}

// TestLibraryMigrate_RemovesAConfigurationThatHeldOnlyTheLibrary says it removed config.yaml when the library section
// was all it held, and the library still checks.
func TestLibraryMigrate_RemovesAConfigurationThatHeldOnlyTheLibrary(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	config := filepath.Join(directory, ".trailguide/config.yaml")
	if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 2\n  name: acme\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := runCLI(t, binary, directory, "library", "migrate")
	if want := "and removed config.yaml, which held nothing else a project reads."; code != 0 || !strings.Contains(out, want) {
		t.Fatalf("exit %d, output lacks %q:\n%s%s", code, want, out, diagnostic)
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Errorf("config.yaml remains: %v", err)
	}
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "check"); code != 0 {
		t.Fatalf("check after migrate: exit %d\n%s%s", code, out, diagnostic)
	}
}
