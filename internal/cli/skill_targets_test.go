// Verify project init writes, keeps, and replaces the configuration's skill targets, and sync installs a source's
// skills into them.

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/test/gitfixture"
)

func TestInitSetsSkillTargets(t *testing.T) {
	binary := buildCLI(t)
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, "skills:\n  installFor: [claude-code, codex]\n"},
		{"one target", []string{"--install-for", "claude-code"}, "skills:\n  installFor: [claude-code]\n"},
		{"none", []string{"--install-for", "none"}, "skills:\n  installFor: []\n"},
		{"agents sharing a folder", []string{"--install-for", "cursor,opencode", "--install-for", "claude-code"}, "skills:\n  installFor: [cursor, opencode, claude-code]\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			if out, diagnostic, code := runCLI(t, binary, directory, append([]string{"project", "init"}, test.args...)...); code != 0 {
				t.Fatal(code, out, diagnostic)
			}
			data, err := os.ReadFile(filepath.Join(directory, ".trailguide/config.yaml"))
			if err != nil || string(data) != "schemaVersion: 3\nsources: {}\n"+test.want {
				t.Fatalf("config.yaml:\n%s %v", data, err)
			}
		})
	}
}

func TestInitReplacesSkillTargetsOnlyWhenAsked(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	config := filepath.Join(directory, ".trailguide/config.yaml")
	for _, step := range []struct {
		args []string
		want string
	}{
		{nil, "installFor: [claude-code, codex]"},
		{[]string{"--install-for", "codex"}, "installFor: [codex]"},
		{nil, "installFor: [codex]"},
		{[]string{"--install-for", "codex"}, "installFor: [codex]"},
		{[]string{"--install-for", "none"}, "installFor: []"},
	} {
		if out, diagnostic, code := runCLI(t, binary, directory, append([]string{"project", "init"}, step.args...)...); code != 0 {
			t.Fatal(code, out, diagnostic)
		}
		data, err := os.ReadFile(config)
		if err != nil || !strings.Contains(string(data), step.want+"\n") {
			t.Fatalf("after init %v, config.yaml:\n%s %v", step.args, data, err)
		}
	}
}

func TestInitRejectsInvalidSkillTargets(t *testing.T) {
	binary := buildCLI(t)
	for name, test := range map[string]struct {
		args []string
		text string
	}{
		"unknown":          {[]string{"--install-for", "claude"}, `--install-for "claude" names no agent Trail Guide knows; use claude-code, codex, copilot, cursor, gemini-cli, opencode, or none`},
		"empty":            {[]string{"--install-for", ""}, `--install-for needs an agent, or none; use claude-code, codex, copilot, cursor, gemini-cli, opencode`},
		"none and agent":   {[]string{"--install-for", "none,codex"}, "--install-for none can't be combined with an agent"},
		"repeated":         {[]string{"--install-for", "codex", "--install-for", "codex"}, "--install-for codex is given more than once"},
		"earlier releases": {[]string{"--skill-targets", "claude"}, "--skill-targets is now --install-for, which names agents: claude is claude-code"},
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			out, diagnostic, code := runCLI(t, binary, directory, append([]string{"project", "init"}, test.args...)...)
			if code != 2 || !strings.Contains(diagnostic, test.text) {
				t.Fatal(code, out, diagnostic)
			}
			if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
				t.Fatal("rejected init wrote files", entries, err)
			}
		})
	}
}

func TestSync_InstallsTheSkillsOfAnAddedSource(t *testing.T) {
	binary := buildCLI(t)
	f, err := gitfixture.New(context.Background(), map[string][]byte{"tools/review/SKILL.md": []byte("---\nname: review\ndescription: Review a change.\n---\n# Review\n")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	for _, test := range []struct {
		targets, warning string
		added            []string
	}{
		{"claude-code", "", []string{"../.claude/skills/review/SKILL.md", "SKILLS.md", "vendor/tools/tools/review/SKILL.md"}},
		{"none", "The project has no skill targets, so no copy of its 1 skill(s) was installed.", []string{"SKILLS.md", "vendor/tools/tools/review/SKILL.md"}},
	} {
		t.Run(test.targets, func(t *testing.T) {
			directory := t.TempDir()
			for _, args := range [][]string{{"project", "init", "--install-for", test.targets}, {"project", "add", "source", "tools", "--repository", f.Repository, "--ref", "v1.0.0", "--skills", "*", "--non-interactive"}} {
				if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
					t.Fatal(args, code, out, diagnostic)
				}
			}
			out, diagnostic, code := runCLIWithEnvironment(t, binary, directory, f.Environment, "project", "sync", "--json")
			var result struct {
				OK    bool
				Value struct{ Added, Warnings []string }
			}
			if code != 0 || json.Unmarshal([]byte(out), &result) != nil || !result.OK {
				t.Fatal(code, out, diagnostic)
			}
			for _, name := range test.added {
				if !slices.Contains(result.Value.Added, name) {
					t.Errorf("added %v lacks %s", result.Value.Added, name)
				}
			}
			if test.warning == "" && len(result.Value.Warnings) != 0 || test.warning != "" && (len(result.Value.Warnings) != 1 || !strings.HasPrefix(result.Value.Warnings[0], test.warning)) {
				t.Errorf("warnings = %v", result.Value.Warnings)
			}
			_, err := os.Stat(filepath.Join(directory, ".claude/skills/review/SKILL.md"))
			if installed := err == nil; installed != (test.targets == "claude-code") {
				t.Errorf("installed copy exists: %v", installed)
			}
		})
	}
}

func TestCheckNamesAnEditedInstalledSkillAndItsRepair(t *testing.T) {
	binary := buildCLI(t)
	f, err := gitfixture.New(context.Background(), map[string][]byte{"tools/review/SKILL.md": []byte("---\nname: review\ndescription: Review a change.\n---\n# Review\n")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	directory := t.TempDir()
	for _, args := range [][]string{{"project", "init", "--install-for", "claude-code"}, {"project", "add", "source", "tools", "--repository", f.Repository, "--ref", "v1.0.0", "--skills", "*", "--non-interactive"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
			t.Fatal(args, code, out, diagnostic)
		}
	}
	if out, diagnostic, code := runCLIWithEnvironment(t, binary, directory, f.Environment, "project", "sync"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	installed := filepath.Join(directory, ".claude/skills/review/SKILL.md")
	if err := os.WriteFile(installed, []byte("# Edited by hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := runCLI(t, binary, directory, "project", "check", "--json")
	var result struct {
		OK    bool
		Value projectCheckResult
		Error responseError
	}
	if code != 1 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil || result.OK || result.Error.Kind != "out-of-date" || len(result.Value.Problems) != 1 {
		t.Fatal(code, out, diagnostic)
	}
	problem := result.Value.Problems[0]
	if problem.Kind != "modified-skill" || problem.Path != "../.claude/skills/review" || problem.Skill != "tools:tools/review" || problem.Message != "Installed skill tools:tools/review differs from its source; don't edit installed copies, since build replaces them" || repairCommand(t, problem) != "trailguide project build" {
		t.Fatalf("problem = %+v", problem)
	}
	human, diagnostic, code := runCLI(t, binary, directory, "project", "check")
	if want := "  " + problem.Message + ": ../.claude/skills/review\n    Next: trailguide project build\n"; code != 1 || diagnostic != "" || !strings.Contains(human, want) {
		t.Fatalf("human output:\n%s\nwant\n%s", human, want)
	}
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "build"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	if data, err := os.ReadFile(installed); err != nil || !strings.Contains(string(data), "# Review") {
		t.Fatalf("build didn't reinstall the skill: %s %v", data, err)
	}
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "check"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
}

func TestBuildReportsInvalidFrontmatterYAMLAtItsLine(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "init"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	skill := filepath.Join(directory, ".trailguide/skills/fix-bug/SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: fix-bug\ndescription: Fix a bug: reproduce it first.\n---\n# Fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const problem = "invalid YAML at line 3, column 23: mapping values are not allowed in this context; quote a value that contains a colon followed by a space"
	out, diagnostic, code := runCLI(t, binary, directory, "project", "build")
	if code != 1 || !strings.Contains(diagnostic, problem) || !strings.Contains(diagnostic, "Location: skills/fix-bug/SKILL.md") {
		t.Fatal(code, out, diagnostic)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "build", "--json")
	var result struct {
		OK    bool
		Error responseError
	}
	if code != 1 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil || result.OK || result.Error.Kind != "validation" || result.Error.Location != "skills/fix-bug/SKILL.md" || !strings.Contains(result.Error.Message, problem) {
		t.Fatal(code, out, diagnostic)
	}
}

func TestBuildReportsAnInvalidSkillTypeAtTheSkill(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "init"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	skill := filepath.Join(directory, ".trailguide/skills/fix-bug/SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: fix-bug\nmetadata:\n  trailguide-skill-type: workflow\n---\n# Fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"build", "check"} {
		out, diagnostic, code := runCLI(t, binary, directory, "project", command, "--json")
		var result struct {
			OK    bool
			Error responseError
		}
		if code != 1 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil || result.OK || result.Error.Kind != "validation" || result.Error.Location != "skills/fix-bug/SKILL.md" || !strings.Contains(result.Error.Message, `trailguide-skill-type is "workflow"; use playbook or review, or leave it out`) {
			t.Fatal(command, code, out, diagnostic)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, ".claude/skills/fix-bug")); err == nil {
		t.Fatal("build installed an invalid skill")
	}
}

func TestSync_NamesTheSkillAndTheUsedSkillItCannotFind(t *testing.T) {
	binary := buildCLI(t)
	f, err := gitfixture.New(context.Background(), map[string][]byte{"skills/architect/SKILL.md": []byte("---\nname: architect\nmetadata:\n  trailguide-skills-used: |\n    skills/how\n---\n# Architect\n")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	directory := t.TempDir()
	for _, args := range [][]string{{"project", "init", "--install-for", "claude-code"}, {"project", "add", "source", "pstack", "--repository", f.Repository, "--ref", "v1.0.0", "--skills", "skills/architect", "--non-interactive"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
			t.Fatal(args, code, out, diagnostic)
		}
	}
	problem := "skills/architect uses skills/how, which isn't a skill in commit " + f.FirstCommit + ": skills/architect names it in trailguide-skills-used."
	out, diagnostic, code := runCLIWithEnvironment(t, binary, directory, f.Environment, "project", "sync", "--json")
	var result struct {
		OK    bool
		Error responseError
	}
	if code != 1 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil || result.OK || result.Error.Kind != "validation" || result.Error.Location != "skills" || !strings.Contains(result.Error.Message, problem) {
		t.Fatal(code, out, diagnostic)
	}
	out, diagnostic, code = runCLIWithEnvironment(t, binary, directory, f.Environment, "project", "sync")
	if code != 1 || !strings.Contains(diagnostic, "Error: source pstack: skills: "+problem) {
		t.Fatal(code, out, diagnostic)
	}
	if _, err := os.Stat(filepath.Join(directory, ".claude")); err == nil {
		t.Fatal("failed sync installed skills")
	}
}
