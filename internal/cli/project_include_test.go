// Exercise add skill and add rule through the compiled CLI: installing a source's rules, adding a source for a
// repository the project doesn't have, refusing what sync can't install, and the forms earlier releases used.

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/test/gitfixture"
)

// TestAddRule_IncludesASourcesRuleAndSyncs adds a rule of a source the project has, reports it, installs it, and
// reports an include the list already has on the second run.
func TestAddRule_IncludesASourcesRuleAndSyncs(t *testing.T) {
	f := newForkFixture(t)
	out, diagnostic, code := f.run(t, "project", "add", "rule", "team:practices/testing/verify")
	if code != 0 || diagnostic != "" || !strings.HasPrefix(out, "Added team:practices/testing/verify to rules.include.\n") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if !strings.Contains(string(f.read(t, "config.yaml")), "    - team:techs/go/*\n    - team:practices/testing/verify\n") {
		t.Fatalf("configuration:\n%s", f.read(t, "config.yaml"))
	}
	if _, ok := f.versions(t)["practices/testing/verify"]; !ok {
		t.Fatalf("the sync didn't lock the rule: %v", f.versions(t))
	}
	// A hand-formatted configuration stays byte for byte as it was when the list already has the selector.
	f.write(t, "config.yaml", strings.Replace(string(f.read(t, "config.yaml")), "rules:\n", "rules:   # ours\n", 1))
	config := string(f.read(t, "config.yaml"))
	out, diagnostic, code = f.run(t, "add", "rule", "team:practices/testing/verify", "team:practices/testing/verify")
	if code != 0 || !strings.HasPrefix(out, "rules.include already has team:practices/testing/verify.\n") || string(f.read(t, "config.yaml")) != config {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestAddRule_AddsTheSourceForARepository initializes a repository without Trail Guide, adds a source at
// latest-release for the repository a target names, and finds that source again from its repository.
func TestAddRule_AddsTheSourceForARepository(t *testing.T) {
	f := newForkFixture(t)
	directory := t.TempDir()
	repository := f.fixture.Repository
	var result struct {
		OK    bool
		Value struct {
			Initialized     bool
			AddedSources    map[string]string
			Included        []string
			AlreadyIncluded []string
			Added, Changed  []string
		}
	}
	out, diagnostic, code := runCLIWithEnvironment(t, f.binary, directory, f.fixture.Environment, "--json", "add", "rule", repository+":techs/go/errors")
	if code != 0 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if !result.OK || !result.Value.Initialized || !reflect.DeepEqual(result.Value.AddedSources, map[string]string{"rules": "latest-release"}) || !reflect.DeepEqual(result.Value.Included, []string{"rules:techs/go/errors"}) {
		t.Fatalf("%+v", result)
	}
	// Init's files are reported with the sync's, relative to .trailguide/, and config.yaml as added.
	if !slices.Contains(result.Value.Added, "config.yaml") || !slices.Contains(result.Value.Added, "../AGENTS.md") || slices.Contains(result.Value.Changed, "config.yaml") || slices.ContainsFunc(result.Value.Added, filepath.IsAbs) {
		t.Fatalf("added %v, changed %v", result.Value.Added, result.Value.Changed)
	}
	other := forkFixture{f.updateFixture}
	other.directory = directory
	if !strings.Contains(string(other.read(t, "config.yaml")), "  rules:\n    repository: "+repository+"\n    ref: latest-release\n") {
		t.Fatalf("configuration:\n%s", other.read(t, "config.yaml"))
	}
	out, diagnostic, code = runCLIWithEnvironment(t, f.binary, directory, f.fixture.Environment, "add", "rule", repository+":techs/go/errors")
	if code != 0 || !strings.HasPrefix(out, "rules.include already has rules:techs/go/errors.\n") || strings.Contains(out, "Added the source") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestAddRule_LeavesTheConfigurationWhenSyncFails restores the configuration when the sync refuses what the
// include names.
func TestAddRule_LeavesTheConfigurationWhenSyncFails(t *testing.T) {
	f := newForkFixture(t)
	before := projectFileContents(t, f.directory)
	out, diagnostic, code := f.run(t, "project", "add", "rule", "team:techs/rust/*")
	if code == 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if after := projectFileContents(t, f.directory); !reflect.DeepEqual(before, after) {
		t.Fatalf("a failed add changed the project:\n%s", f.read(t, "config.yaml"))
	}
}

// TestAdd_PointsEarlierFormsToTheirCommands refuses, without writing, what add skill, add rule, and add
// group did in earlier releases, naming the command that does it now, and targets that name no source, with exit 1
// when the name isn't a source of the configuration.
func TestAdd_PointsEarlierFormsToTheirCommands(t *testing.T) {
	f := newForkFixture(t)
	before := projectFileContents(t, f.directory)
	for _, test := range []struct {
		args []string
		text string
		exit int
	}{
		{[]string{"project", "add", "rule", "techs/go/errors", "--from", "team@1.0.0"}, "add rule --from is now trailguide project fork rule team:techs/go/errors@1.0.0", 2},
		{[]string{"project", "add", "skill", "review", "--from", "team:skills/review"}, "add skill --from is now trailguide project fork skill team:skills/review", 2},
		{[]string{"project", "add", "rule", "techs/go/mine"}, "to write a rule of your own, run trailguide project create rule techs/go/mine", 2},
		{[]string{"add", "skill", "fix-bug"}, "to write a skill of your own, run trailguide project create skill fix-bug", 2},
		{[]string{"project", "add", "group", "techs/go"}, "trailguide project add group is now trailguide project create group", 2},
		{[]string{"project", "add", "rule", "team:"}, "expected SOURCE:SELECTOR", 2},
		{[]string{"project", "add", "rule", "techs/go/errors", "--from", "team@1.0.0", "--reason", "Ours."}, "is now trailguide project fork rule team:techs/go/errors@1.0.0", 2},
		{[]string{"project", "add", "rule", "techs/go/mine", "--title", "Mine", "--impact", "HIGH"}, "run trailguide project create rule techs/go/mine", 2},
		{[]string{"project", "add", "skill", "fix-bug", "--description", "Fix bugs.", "--non-interactive"}, "run trailguide project create skill fix-bug", 2},
		{[]string{"add", "rule", "team:techs/go/*", "--title", "Mine"}, "--title doesn't apply to add rule", 2},
		{[]string{"project", "add", "rule", "elsewhere:techs/go/errors"}, "elsewhere names no source of the project and no repository (the project's sources are team)", 1},
	} {
		out, diagnostic, code := f.run(t, test.args...)
		if code != test.exit || !strings.Contains(diagnostic, test.text) {
			t.Errorf("%v: exit %d, want %d with %q:\n%s%s", test.args, code, test.exit, test.text, out, diagnostic)
		}
	}
	if after := projectFileContents(t, f.directory); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused add changed the project")
	}
}

// TestForkRule_TakesTheVersionTheProjectHas forks the version the project's lock records when the target names
// none.
func TestForkRule_TakesTheVersionTheProjectHas(t *testing.T) {
	f := newForkFixture(t)
	out, diagnostic, code := f.run(t, "project", "fork", "rule", "team:techs/go/errors", "--reason", "Our wording.")
	if code != 0 || !strings.HasPrefix(out, "Rule forked from team 1.0.0, published in library release 1.\n") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if !strings.Contains(string(f.read(t, "config.yaml")), "      basedOn: \"1.0.0\"\n") {
		t.Fatalf("configuration:\n%s", f.read(t, "config.yaml"))
	}
}

// TestAddSkill_RefusesARepositoryWithoutReleases asks for project add source with --ref when the repository has no
// release tags, keeping init's files and naming them.
func TestAddSkill_RefusesARepositoryWithoutReleases(t *testing.T) {
	ctx := context.Background()
	fixture, err := gitfixture.New(ctx, map[string][]byte{"skills/review/SKILL.md": []byte("---\nname: review\ndescription: Review a change.\nlicense: MIT\n---\n# Review\n")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	binary, directory := buildCLI(t), t.TempDir()
	out, diagnostic, code := runCLIWithEnvironment(t, binary, directory, fixture.Environment, "add", "skill", fixture.Repository+":skills/review")
	if code != 1 || !strings.Contains(diagnostic, "has no release/<number> tags") || !strings.Contains(diagnostic, "trailguide project add source NAME --repository "+fixture.Repository+" --ref REF") || !strings.Contains(diagnostic, "trailguide project init ran first and its files stay") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if config, err := os.ReadFile(filepath.Join(directory, ".trailguide", "config.yaml")); err != nil || !strings.Contains(string(config), "sources: {}") {
		t.Fatalf("configuration %v:\n%s", err, config)
	}
}

// TestAddRule_RefusesASourceNameBeforeInitializing fails without writing when a repository without Trail Guide
// names a source, which can't exist yet.
func TestAddRule_RefusesASourceNameBeforeInitializing(t *testing.T) {
	binary, directory := buildCLI(t), t.TempDir()
	for _, target := range []string{"team:techs/go/*", "team:curated:skills/x", "https://github.com/o/r"} {
		out, diagnostic, code := runCLI(t, binary, directory, "add", "skill", target)
		if code != 1 || !strings.Contains(diagnostic, "team names no source of the project and no repository (the project has no sources yet)") && !strings.Contains(diagnostic, "names a repository but no selector") {
			t.Fatalf("%s: exit %d:\n%s%s", target, code, out, diagnostic)
		}
	}
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
		t.Fatal("a refused add wrote files", entries, err)
	}
}

// TestAddRule_RunsFromASubfolder adds from a subfolder of an initialized project in a Git repository, as other
// project commands run.
func TestAddRule_RunsFromASubfolder(t *testing.T) {
	f := newForkFixture(t)
	subfolder := filepath.Join(f.directory, "docs")
	for _, directory := range []string{filepath.Join(f.directory, ".git"), subfolder} {
		if err := os.Mkdir(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	out, diagnostic, code := runCLIWithEnvironment(t, f.binary, subfolder, f.fixture.Environment, "add", "rule", "team:practices/testing/verify")
	if code != 0 || !strings.Contains(string(f.read(t, "config.yaml")), "team:practices/testing/verify") {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
}

// TestLibraryAddSkill_PointsTheForkFormToLibraryForkSkill names library fork skill for --from, with or without the
// --reason it took.
func TestLibraryAddSkill_PointsTheForkFormToLibraryForkSkill(t *testing.T) {
	binary, directory := buildCLI(t), t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "init"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	for _, args := range [][]string{{"--from", "pocock:skills/deploy"}, {"--from", "pocock:skills/deploy", "--reason", "Ours."}} {
		out, diagnostic, code := runCLI(t, binary, directory, append([]string{"library", "add", "skill"}, args...)...)
		if code != 2 || !strings.Contains(diagnostic, "library add skill --from is now trailguide library fork skill pocock:skills/deploy") {
			t.Errorf("%v: exit %d:\n%s%s", args, code, out, diagnostic)
		}
	}
}
