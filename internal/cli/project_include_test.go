// Exercise add skill and add rule through the compiled CLI: installing a source's rules, adding a source for a
// repository the project doesn't have, refusing what sync can't install, and the forms earlier releases used.

package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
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
	config := string(f.read(t, "config.yaml"))
	out, diagnostic, code = f.run(t, "add", "rule", "team:practices/testing/verify")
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
		}
	}
	out, diagnostic, code := runCLIWithEnvironment(t, f.binary, directory, f.fixture.Environment, "--json", "add", "rule", repository+":techs/go/errors")
	if code != 0 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	if !result.OK || !result.Value.Initialized || !reflect.DeepEqual(result.Value.AddedSources, map[string]string{"rules": "latest-release"}) || !reflect.DeepEqual(result.Value.Included, []string{"rules:techs/go/errors"}) {
		t.Fatalf("%+v", result)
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
		{[]string{"project", "add", "rule", "elsewhere:techs/go/errors"}, "names no source of the project (team)", 1},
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
