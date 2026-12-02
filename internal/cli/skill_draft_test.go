// Test creating a draft skill with library add skill and project add skill, and that check and build refuse the
// draft until it is complete.

package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/test/terminalfixture"
)

// draftSkill is the SKILL.md frontmatter add skill writes for fix-bug with a playbook type.
const draftSkill = "---\nname: fix-bug\ndescription: 'Fix a reported bug: prove it with a regression test.'\nmetadata:\n  trailguide-skill-type: playbook\n---\n\n<!-- trailguide:draft -->\n"

func TestLibraryAddSkill_CreatesADraftThatCheckRefusesUntilComplete(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "init"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	// Without --overview, the skill gets no overview page, and the report doesn't mention one.
	out, diagnostic, code := runCLI(t, binary, directory, "library", "add", "skill", "no-page", "--description", "Do one thing. Use when it's needed.")
	if _, err := os.Stat(filepath.Join(directory, "skills", "src", "skills", "no-page", "overview.md")); code != 0 || !os.IsNotExist(err) || strings.Contains(out, "overview.md") {
		t.Fatalf("exit %d, overview.md %v without --overview:\n%s%s", code, err, out, diagnostic)
	}
	if err := os.RemoveAll(filepath.Join(directory, "skills", "src", "skills", "no-page")); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "library", "add", "skill", "fix-bug", "--description", "Fix a reported bug: prove it with a regression test.", "--type", "playbook", "--overview")
	if code != 0 || !strings.Contains(out, "Then write overview.md") || !strings.Contains(out, "Skill draft created.") || !strings.Contains(out, "The skill is available: projects install it only when they name it. To require or recommend it,\nadd skills/fix-bug to skills.required or skills.recommended in .trailguide/library.yaml.\nAfter writing the steps, run:") || !strings.Contains(out, "run:\n  trailguide library build\n  trailguide library check\n") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	file := filepath.Join(directory, "skills", "src", "skills", "fix-bug", "SKILL.md")
	data, err := os.ReadFile(file)
	if err != nil || !strings.HasPrefix(string(data), draftSkill) {
		t.Fatalf("SKILL.md %v:\n%s", err, data)
	}
	// The starter overview page fails check first, until the author writes it or deletes it.
	overview := filepath.Join(directory, "skills", "src", "skills", "fix-bug", "overview.md")
	out, diagnostic, code = runCLI(t, binary, directory, "library", "check")
	if code != 1 || !strings.Contains(diagnostic, "skills/src/skills/fix-bug/overview.md: it's still the starter page") {
		t.Fatalf("exit %d with the starter overview page:\n%s%s", code, out, diagnostic)
	}
	if err := os.WriteFile(overview, []byte("---\ntagline: Fix a bug and prove it stays fixed.\n---\n\nFix the bug, then prove it with a regression test.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "library", "check")
	if code != 1 || !strings.Contains(diagnostic, "skills/src/skills/fix-bug/SKILL.md: complete the draft and remove its trailguide:draft marker") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "<!-- trailguide:draft -->\n", "", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "library", "check")
	if code != 1 || !strings.Contains(diagnostic, "skills/dist/fix-bug/ isn't what skills/src/skills/fix-bug/ builds") {
		t.Fatalf("exit %d with a stale build:\n%s%s", code, out, diagnostic)
	}
	if out, diagnostic, code = runCLI(t, binary, directory, "library", "build"); code != 0 || !strings.Contains(out, "Built 1 skill") {
		t.Fatalf("exit %d building:\n%s%s", code, out, diagnostic)
	}
	// A development build doesn't raise minTrailguideVersion, so check asks for it before the page can be released.
	out, diagnostic, code = runCLI(t, binary, directory, "library", "check")
	if code != 1 || !strings.Contains(diagnostic, "skills/src/ has overview pages, which releases of trailguide before 0.14.0 would ship in the built skills, but minTrailguideVersion in .trailguide/library.yaml isn't set.") {
		t.Fatalf("exit %d with an overview page and no minimum:\n%s%s", code, out, diagnostic)
	}
	manifest := filepath.Join(directory, ".trailguide", "library.yaml")
	config, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append([]byte("minTrailguideVersion: 0.14.0\n"), config...), 0600); err != nil {
		t.Fatal(err)
	}
	if out, diagnostic, code = runCLI(t, binary, directory, "library", "check"); code != 0 {
		t.Fatalf("exit %d after completing the draft:\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "library", "add", "skill", "fix-bug", "--description", "Again.")
	if code == 0 || !strings.Contains(diagnostic, "already exists") {
		t.Fatalf("exit %d overwriting a skill:\n%s%s", code, out, diagnostic)
	}
}

// TestAddSkill_RefusesInvalidInputsBeforePrompting exits 2 without writing or prompting, in a library and a project.
func TestAddSkill_RefusesInvalidInputsBeforePrompting(t *testing.T) {
	binary := buildCLI(t)
	for _, scope := range []string{"library", "project"} {
		directory := t.TempDir()
		if out, diagnostic, code := runCLI(t, binary, directory, scope, "init"); code != 0 {
			t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
		}
		before := projectFileContents(t, directory)
		for _, test := range []struct {
			args    []string
			message string
		}{
			{[]string{"Fix_Bug"}, `skill name "Fix_Bug": a skill name uses 1 to 64 lowercase letters, digits, and hyphens`},
			{[]string{"fix-bug", "--description", strings.Repeat("a", 1025)}, "--description: the description is 1025 characters; use at most 1024"},
			{[]string{"fix-bug", "--type", "design"}, `--type: the type is "design"; use playbook or review, or leave it out`},
			{[]string{"fix-bug", "--reason", "Ours."}, "--reason"},
			{nil, "missing skill name"},
			{[]string{"fix-bug", "--non-interactive"}, "--description is required"},
		} {
			// A pseudo-terminal makes every command interactive, so a prompt would show in the transcript.
			verb := map[string]string{"library": "add", "project": "create"}[scope]
			result, err := terminalfixture.Run(context.Background(), binary, directory, append([]string{scope, verb, "skill"}, test.args...), nil)
			if err != nil {
				t.Fatal(err, result)
			}
			if result.ExitCode != 2 || !strings.Contains(result.Transcript, test.message) || strings.Contains(result.Transcript, "Description (") {
				t.Errorf("%s %v: exit %d, transcript:\n%s\nwant %q", scope, test.args, result.ExitCode, result.Transcript, test.message)
			}
		}
		if after := projectFileContents(t, directory); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: a refused skill changed files", scope)
		}
	}
}

func TestProjectAddSkill_PromptsForTheDescriptionAndBuildRefusesTheDraft(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "init"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	steps := []terminalfixture.Step{{Prompt: "Description (what the skill does, then when to use it):", Answer: "   "}, {Prompt: "Description (what the skill does, then when to use it):", Answer: "Fix a reported bug: prove it with a regression test."}}
	result, err := terminalfixture.Run(context.Background(), binary, directory, []string{"project", "create", "skill", "fix-bug", "--type", "playbook"}, steps)
	if err != nil || result.ExitCode != 0 || !strings.Contains(result.Transcript, "Adding a project-only skill at: .trailguide/skills/fix-bug/") || !strings.Contains(result.Transcript, "the description is blank") {
		t.Fatal(err, result)
	}
	data, err := os.ReadFile(filepath.Join(directory, ".trailguide", "skills", "fix-bug", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(data), draftSkill) {
		t.Fatalf("SKILL.md %v:\n%s", err, data)
	}
	before := projectFileContents(t, directory)
	for _, action := range []string{"build", "sync", "check"} {
		out, diagnostic, code := runCLI(t, binary, directory, "project", action)
		if code != 1 || !strings.Contains(diagnostic, "skills/fix-bug/SKILL.md") || !strings.Contains(diagnostic, "remove its trailguide:draft marker") {
			t.Fatalf("%s: exit %d:\n%s%s", action, code, out, diagnostic)
		}
	}
	if after := projectFileContents(t, directory); !reflect.DeepEqual(before, after) {
		t.Fatal("a draft skill let build or sync write files")
	}
}

func TestProjectAddSkill_WarnsWhenASourcesSkillHasTheName(t *testing.T) {
	u, _ := newSkillForkFixture(t)
	out, diagnostic, code := u.run(t, "project", "create", "skill", "build-feature", "--description", "Build a feature our way.")
	if code != 0 || !strings.Contains(out, "The project installs team:skills/build-feature as build-feature too, so trailguide project sync and build fail with skill-name-clash") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code = u.run(t, "project", "create", "skill", "release-notes", "--description", "Write release notes.")
	if code != 0 || strings.Contains(out, "skill-name-clash") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestProjectAddSkill_DoesNotWarnAboutASkillTheProjectNowExcludes skips a source's skill that the last build installed
// but the configuration excludes, since the next build doesn't install it.
func TestProjectAddSkill_DoesNotWarnAboutASkillTheProjectNowExcludes(t *testing.T) {
	u, _ := newSkillForkFixture(t)
	u.write(t, "config.yaml", "schemaVersion: 3\nsources:\n  team:\n    repository: "+u.fixture.Repository+"\n    ref: release/1\nskills:\n  installFor: [claude-code]\n  include:\n    - team:*\n  exclude:\n    - id: team:skills/build-feature\n      reason: We write our own.\n")
	out, diagnostic, code := u.run(t, "project", "create", "skill", "build-feature", "--description", "Build a feature our way.")
	if code != 0 || strings.Contains(out, "skill-name-clash") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

func TestLibraryAddSkill_WritesTheStarterOverviewPageWhenTheLibraryRequiresPages(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "init"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	manifest := filepath.Join(directory, ".trailguide", "library.yaml")
	config, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append(config, "skills:\n  overviewPages: required\n"...), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		page bool
	}{
		{"with-page", nil, true},
		{"without-page", []string{"--overview=false"}, false},
	} {
		args := append([]string{"library", "add", "skill", tc.name, "--description", "Do one thing. Use when it's needed."}, tc.args...)
		out, diagnostic, code := runCLI(t, binary, directory, args...)
		_, err := os.Stat(filepath.Join(directory, "skills", "src", "skills", tc.name, "overview.md"))
		if code != 0 || (err == nil) != tc.page || strings.Contains(out, "Then write overview.md") != tc.page {
			t.Errorf("%s: exit %d, overview.md %v:\n%s%s", tc.name, code, err, out, diagnostic)
		}
	}
}
