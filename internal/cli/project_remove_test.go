// Exercise project remove source through the compiled CLI.

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestRemoveSource_RemovesTheSourceAndItsEntries removes a source with its include and fork entries, syncs its
// rules and vendor snapshot out of the project, keeps the forked rule as the project's own, and checks clean.
func TestRemoveSource_RemovesTheSourceAndItsEntries(t *testing.T) {
	f := newForkFixture(t)
	if out, diagnostic, code := f.run(t, "project", "fork", "rule", "team:techs/go/errors@1.0.0", "--reason", "Our wording.", "--non-interactive"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if out, diagnostic, code := f.run(t, "project", "build"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code := f.run(t, "project", "remove", "source", "team")
	if code != 0 || diagnostic != "" {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	for _, line := range []string{"Removed the source team.\n", "Removed team:techs/go/* from rules.include.\n", "Removed techs/go/errors from rules.forks.\n", "Your rule techs/go/errors no longer forks a rule of team; its files stay as your own.\n"} {
		if !strings.Contains(out, line) {
			t.Fatalf("output lacks %q:\n%s", line, out)
		}
	}
	if config := string(f.read(t, "config.yaml")); !strings.Contains(config, "sources: {}\n") || strings.Contains(config, "team") {
		t.Fatalf("configuration:\n%s", config)
	}
	if _, err := os.Stat(filepath.Join(f.directory, ".trailguide/vendor/team")); !os.IsNotExist(err) {
		t.Fatalf("vendor/team stays: %v", err)
	}
	if f.read(t, "rules/techs/go/errors.md") == nil || f.read(t, "generated/rules/local/techs/go/errors.md") == nil {
		t.Fatal("the forked rule didn't stay as the project's own")
	}
	if out, diagnostic, code := f.run(t, "project", "check"); code != 0 {
		t.Fatalf("check: exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestRemoveSource_RefusesAnUnknownSource names the project's sources and changes nothing.
func TestRemoveSource_RefusesAnUnknownSource(t *testing.T) {
	f := newForkFixture(t)
	config := string(f.read(t, "config.yaml"))
	out, diagnostic, code := f.run(t, "--json", "project", "remove", "source", "nowhere")
	var result struct {
		OK    bool
		Error struct{ Message string }
	}
	if code != 1 || json.Unmarshal([]byte(out), &result) != nil || result.OK || !strings.Contains(result.Error.Message, "the project has no source called nowhere; the project's sources are team") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if string(f.read(t, "config.yaml")) != config {
		t.Fatal("configuration changed")
	}
	var removed struct {
		OK    bool
		Value struct {
			Source  string
			Entries []struct{ Field, Entry string }
			Removed []string
		}
	}
	out, diagnostic, code = f.run(t, "--json", "project", "remove", "source", "team")
	if code != 0 || json.Unmarshal([]byte(out), &removed) != nil || !reflect.DeepEqual(removed.Value.Entries, []struct{ Field, Entry string }{{"rules.include", "team:techs/go/*"}}) || len(removed.Value.Removed) == 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestRemoveSource_KeepsAForkedSkillAsTheProjectsOwn removes the source of a forked skill, which stays installed
// from .trailguide/skills/, and check passes.
func TestRemoveSource_KeepsAForkedSkillAsTheProjectsOwn(t *testing.T) {
	u, _ := newSkillForkFixture(t)
	if out, diagnostic, code := u.run(t, "project", "fork", "skill", "team:skills/build-feature", "--reason", "We build with make.", "--non-interactive"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	out, diagnostic, code := u.run(t, "project", "remove", "source", "team")
	if code != 0 || !strings.Contains(out, "Your skill skills/build-feature no longer forks a skill of team; its files stay as your own.\n") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	installed, err := os.ReadFile(filepath.Join(u.directory, ".claude/skills/build-feature/SKILL.md"))
	if err != nil || !strings.Contains(string(installed), "edit .trailguide/skills/build-feature/ instead") {
		t.Fatalf("installed copy, %v:\n%s", err, installed)
	}
	if strings.Contains(string(forkFixture{u}.read(t, "config.yaml")), "team") {
		t.Fatalf("configuration:\n%s", forkFixture{u}.read(t, "config.yaml"))
	}
	if out, diagnostic, code := u.run(t, "project", "check"); code != 0 {
		t.Fatalf("check: exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestRemoveSource_RefusesWhileAnOwnSkillUsesTheSource refuses, writing nothing, while a skill of the project's own
// names one of the source's skills in trailguide-skills-used.
func TestRemoveSource_RefusesWhileAnOwnSkillUsesTheSource(t *testing.T) {
	u, _ := newSkillForkFixture(t)
	skill := "---\nname: release\ndescription: Release.\nmetadata:\n  trailguide-skills-used: |\n    team:skills/build-feature\n---\n# Release\n"
	u.write(t, "skills/release/SKILL.md", skill)
	config := string(forkFixture{u}.read(t, "config.yaml"))
	out, diagnostic, code := u.run(t, "project", "remove", "source", "team")
	if code != 1 || !strings.Contains(diagnostic, "metadata.trailguide-skills-used names team:skills/build-feature, from the source team") || !strings.Contains(diagnostic, "Location: .trailguide/skills/release/SKILL.md") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if string(forkFixture{u}.read(t, "config.yaml")) != config {
		t.Fatal("configuration changed")
	}
}

// TestRemoveSource_RestoresTheConfigurationWhenSyncFails restores config.yaml, and says so, when the sync after the
// removal refuses the project, here for a draft skill.
func TestRemoveSource_RestoresTheConfigurationWhenSyncFails(t *testing.T) {
	f := newForkFixture(t)
	if out, diagnostic, code := f.run(t, "project", "create", "skill", "release-notes", "--description", "Write release notes.", "--non-interactive"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	before := projectFileContents(t, f.directory)
	out, diagnostic, code := f.run(t, "project", "remove", "source", "team")
	if code != 1 || !strings.Contains(diagnostic, "the sync after removing the source team failed, so .trailguide/config.yaml is back as it was") || strings.Contains(diagnostic, "No files were written") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if after := projectFileContents(t, f.directory); !reflect.DeepEqual(after, before) {
		t.Fatal("the failed remove changed files")
	}
	out, _, code = f.run(t, "--json", "project", "remove", "source", "team")
	var result struct {
		OK    bool
		Error struct{ Message, Location string }
	}
	if code != 1 || json.Unmarshal([]byte(out), &result) != nil || result.OK || !strings.Contains(result.Error.Message, "is back as it was") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if after := projectFileContents(t, f.directory); !reflect.DeepEqual(after, before) {
		t.Fatal("the failed remove changed files")
	}
}

// TestRemoveSource_RefusesWhileAnOwnSkillCitesARuleOfTheSource refuses while a skill of the project's own names one
// of the source's rules in trailguide-rules-used.
func TestRemoveSource_RefusesWhileAnOwnSkillCitesARuleOfTheSource(t *testing.T) {
	f := newForkFixture(t)
	f.write(t, "skills/release/SKILL.md", "---\nname: release\ndescription: Release.\nmetadata:\n  trailguide-rules-used: |\n    team:techs/go/errors\n---\n# Release\n")
	config := string(f.read(t, "config.yaml"))
	out, diagnostic, code := f.run(t, "project", "remove", "source", "team")
	if code != 1 || !strings.Contains(diagnostic, "metadata.trailguide-rules-used names team:techs/go/errors, from the source team") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if string(f.read(t, "config.yaml")) != config {
		t.Fatal("configuration changed")
	}
}
