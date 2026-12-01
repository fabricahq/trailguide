// Test removing a source, and every entry naming it, from a version 3 configuration.

package rules_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
)

// TestRemoveConfigurationSource_RemovesEveryEntryNamingIt removes the source and each skills and rules entry that
// names it, keeps the other source's entries and comments, and drops the fields and sections it empties.
func TestRemoveConfigurationSource_RemovesEveryEntryNamingIt(t *testing.T) {
	input := `schemaVersion: 3
# Where rules and skills come from.
sources:
  lib:
    repository: https://example.com/lib.git
    ref: release/1
  team: # Our team's library.
    repository: https://example.com/team.git
    ref: main
skills:
  installFor: [claude-code]
  include: [lib:recommended, team:skills/plan]
  exclude:
    - id: lib:skills/tidy
      reason: Not here.
  forks:
    skills/review:
      from: lib:skills/review
      reason: Our steps.
  aliases:
    lib:skills/plan: lib-plan
  uses:
    lib:skills/plan: [lib:skills/tdd]
rules:
  include:
    - lib:practices/testing/*
  pins:
    - id: lib:practices/testing/red-first
      version: "1.0.0"
      reason: Waiting.
  forks:
    techs/go/our-errors:
      from: lib:techs/go/errors
      basedOn: "1.0.0"
      reason: Our wording.
`
	output, removal, err := rules.RemoveConfigurationSource([]byte(input), "lib")
	if err != nil {
		t.Fatal(err)
	}
	want := `schemaVersion: 3
# Where rules and skills come from.
sources:
  team: # Our team's library.
    repository: https://example.com/team.git
    ref: main
skills:
  installFor: [claude-code]
  include: ['team:skills/plan']
`
	if string(output) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", output, want)
	}
	wantRemoval := rules.SourceRemoval{
		Entries: []rules.RemovedEntry{
			{"skills.include", "lib:recommended"}, {"skills.exclude", "lib:skills/tidy"}, {"skills.forks", "skills/review"},
			{"skills.aliases", "lib:skills/plan"}, {"skills.uses", "lib:skills/plan"}, {"rules.include", "lib:practices/testing/*"},
			{"rules.pins", "lib:practices/testing/red-first"}, {"rules.forks", "techs/go/our-errors"},
		},
		SkillForks: []string{"skills/review"},
		RuleForks:  []string{"techs/go/our-errors"},
	}
	if !reflect.DeepEqual(removal, wantRemoval) {
		t.Fatalf("%#v", removal)
	}
	output, removal, err = rules.RemoveConfigurationSource(output, "team")
	if err != nil || string(output) != "schemaVersion: 3\n# Where rules and skills come from.\nsources: {}\nskills:\n  installFor: [claude-code]\n" || len(removal.Entries) != 1 {
		t.Fatalf("%s %#v %v", output, removal, err)
	}
}

// TestRemoveConfigurationSource_KeepsFieldsItDidntEmpty keeps an empty installFor and its comment, and a section that
// the removal didn't touch.
func TestRemoveConfigurationSource_KeepsFieldsItDidntEmpty(t *testing.T) {
	input := "schemaVersion: 3\nsources:\n  lib:\n    repository: https://example.com/lib.git\n    ref: main\nskills:\n  installFor: [] # Choose agents later.\n  exclude: []\nrules:\n  include:\n    - lib:techs/go/*\n"
	output, _, err := rules.RemoveConfigurationSource([]byte(input), "lib")
	if err != nil || string(output) != "schemaVersion: 3\nsources: {}\nskills:\n  installFor: [] # Choose agents later.\n  exclude: []\n" {
		t.Fatalf("%s %v", output, err)
	}
}

// TestRemoveConfigurationSource_RefusesAnUnknownSourceOrVersion2 refuses a source the configuration lacks and a
// version 2 configuration.
func TestRemoveConfigurationSource_RefusesAnUnknownSourceOrVersion2(t *testing.T) {
	if _, _, err := rules.RemoveConfigurationSource([]byte("schemaVersion: 3\nsources: {}\n"), "lib"); err == nil || !strings.Contains(err.Error(), "sources.lib") {
		t.Fatal(err)
	}
	v2 := "schemaVersion: 2\nsources:\n  lib:\n    repository: https://example.com/lib.git\n    ref: main\n"
	if _, _, err := rules.RemoveConfigurationSource([]byte(v2), "lib"); err == nil || !strings.Contains(err.Error(), "project migrate") {
		t.Fatal(err)
	}
}
