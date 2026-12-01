// Check how a library's configuration splits into library.yaml and what a project reads.

package rules_test

import (
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
)

// TestSplitLibraryConfiguration_MovesWhatTheLibraryPublishes moves the library section, the sources it curates from
// or forks from, and their forks to library.yaml, at the release that splits it as minTrailguideVersion, notes the
// levels schema 3 drops, and leaves the project's settings and the sources it selects from in the configuration, with
// their comments, at configuration schema version 3 and that release as its minTrailguideVersion too.
func TestSplitLibraryConfiguration_MovesWhatTheLibraryPublishes(t *testing.T) {
	input := `schemaVersion: 2
minTrailguideVersion: 0.9.0
# Install skills for Claude.
skillTargets: [claude]
sources:
  # Fabrica's rules, which this repository follows.
  fabrica:
    repository: https://github.com/fabricahq/public-library.git
    ref: latest-release
    rules:
      include: [techs/go/*]
    skills:
      forks:
        skills/build:
          as: skills/build
          reason: We build differently.
  pstack:
    repository: https://github.com/acme/pstack.git
    ref: main
  helper:
    repository: https://github.com/acme/helper.git
    ref: main
library:
  schemaVersion: 2
  name: acme
  license:
    spdxExpression: MIT
    file: LICENSE.md
    notices: [.trailguide/assets/NOTICE.md]
  skills:
    required: [skills/ship]
    recommended: [pstack:skills/tdd]
    offered: [skills/review, helper:skills/help]
    dependencies: [skills/format, pstack:skills/grill]
`
	split, err := rules.SplitLibraryConfiguration([]byte(input), "0.11.0")
	if err != nil {
		t.Fatal(err)
	}
	want := `schemaVersion: 3
minTrailguideVersion: 0.11.0
name: acme
license:
  spdxExpression: MIT
  file: LICENSE.md
  notices: [rules/assets/NOTICE.md]
sources:
  fabrica:
    repository: https://github.com/fabricahq/public-library.git
    ref: latest-release
  helper:
    repository: https://github.com/acme/helper.git
    ref: main
  pstack:
    repository: https://github.com/acme/pstack.git
    ref: main
skills:
  required:
    - skills/ship
  recommended:
    - pstack:skills/tdd
  forks:
    skills/build:
      from: fabrica:skills/build
      reason: We build differently.
`
	if string(split.Library) != want {
		t.Errorf("library.yaml:\n%s\nwant\n%s", split.Library, want)
	}
	config := `schemaVersion: 3
minTrailguideVersion: 0.11.0
sources:
  # Fabrica's rules, which this repository follows.
  fabrica:
    repository: https://github.com/fabricahq/public-library.git
    ref: latest-release
skills:
  # Install skills for Claude.
  installFor: [claude-code]
rules:
  include:
    - fabrica:techs/go/*
`
	if string(split.Configuration) != config {
		t.Errorf("config.yaml:\n%s\nwant\n%s", split.Configuration, config)
	}
	if len(split.Notes) != 3 || !strings.Contains(split.Notes[0], "library.skills.offered listed helper:skills/help") || !strings.Contains(split.Notes[1], "library.skills.dependencies listed skills/format") || !strings.HasSuffix(split.Notes[2], "so its minTrailguideVersion is now 0.11.0") {
		t.Errorf("notes = %q; want the offered curated skill, the own dependency, and the raised minimum", split.Notes)
	}
}

// TestSplitLibraryConfiguration_MovesAliasesAndDropsAnEmptyConfiguration moves the aliases a library section of
// schema 3 gives in its level entries to skills.aliases, except the alias of an offered curated skill, which it drops
// with the skill and notes, and leaves no configuration when nothing a project reads is left in it.
func TestSplitLibraryConfiguration_MovesAliasesAndDropsAnEmptyConfiguration(t *testing.T) {
	input := "schemaVersion: 2\nsources:\n  pstack: {repository: https://github.com/acme/pstack.git}\nlibrary:\n  schemaVersion: 3\n  name: acme\n  skills:\n    recommended: [{id: pstack:skills/build, alias: acme-build}, skills/fix]\n    offered: [{id: pstack:skills/grill, alias: acme-grill}]\n"
	split, err := rules.SplitLibraryConfiguration([]byte(input), "")
	if err != nil {
		t.Fatal(err)
	}
	want := "schemaVersion: 3\nname: acme\nsources:\n  pstack:\n    repository: https://github.com/acme/pstack.git\nskills:\n  recommended:\n    - pstack:skills/build\n    - skills/fix\n  aliases:\n    pstack:skills/build: acme-build\n"
	if string(split.Library) != want || split.Configuration != nil || len(split.Notes) != 1 || !strings.HasSuffix(split.Notes[0], "and give it back its alias, acme-grill, in skills.aliases") {
		t.Fatalf("got library.yaml:\n%s\nconfig.yaml: %q, notes %q", split.Library, split.Configuration, split.Notes)
	}
}

// TestSplitLibraryConfiguration_ExcludesAForkedSkillTheRepositoryStillSelects keeps the repository from installing a
// skill the library forked from a source it still selects skills from, by excluding it where the fork was.
func TestSplitLibraryConfiguration_ExcludesAForkedSkillTheRepositoryStillSelects(t *testing.T) {
	input := "schemaVersion: 2\nsources:\n  pstack:\n    repository: https://github.com/acme/pstack.git\n    ref: main\n    skills:\n      include: [\"*\"]\n      forks:\n        skills/build: {as: skills/build, reason: Ours.}\nlibrary:\n  schemaVersion: 2\n  name: acme\n"
	split, err := rules.SplitLibraryConfiguration([]byte(input), "")
	if err != nil {
		t.Fatal(err)
	}
	want := "schemaVersion: 3\nsources:\n  pstack:\n    repository: https://github.com/acme/pstack.git\n    ref: main\nskills:\n  include:\n    - pstack:*\n  exclude:\n    - id: pstack:skills/build\n      reason: Ours.\n"
	if string(split.Configuration) != want {
		t.Errorf("config.yaml:\n%s\nwant\n%s", split.Configuration, want)
	}
	if len(split.Notes) != 1 || !strings.Contains(split.Notes[0], "config.yaml now excludes pstack:skills/build in skills.exclude") {
		t.Errorf("notes = %q; want one for the exclusion", split.Notes)
	}
}

// TestSplitLibraryConfiguration_NotesTheCuratedSkillsTheRepositoryStopsInstalling notes each curated skill the
// library requires, which the repository installed as a project in schema 2, unless its configuration still includes
// it from its source.
func TestSplitLibraryConfiguration_NotesTheCuratedSkillsTheRepositoryStopsInstalling(t *testing.T) {
	input := "schemaVersion: 2\nsources:\n  pstack: {repository: https://github.com/acme/pstack.git, ref: main}\n  kept:\n    repository: https://github.com/acme/kept.git\n    ref: main\n    skills: {include: [skills/fix]}\nlibrary:\n  schemaVersion: 2\n  name: acme\n  skills:\n    required: [pstack:skills/build, kept:skills/fix]\n"
	split, err := rules.SplitLibraryConfiguration([]byte(input), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(split.Notes) != 1 || !strings.Contains(split.Notes[0], "this repository installed pstack:skills/build because the library requires it") {
		t.Fatalf("notes = %q; want one for pstack:skills/build only", split.Notes)
	}
}

// TestSplitLibraryConfiguration_RefusesAConfigurationWithoutALibraryOfSchemaTwoOrThree fails without a library
// section, for a version whose manifest isn't one, and for a field it would drop or a configuration that doesn't
// validate.
func TestSplitLibraryConfiguration_RefusesAConfigurationWithoutALibraryOfSchemaTwoOrThree(t *testing.T) {
	for name, input := range map[string]string{
		"no library section":             "schemaVersion: 2\nsources: {}\n",
		"schema version 4":               "schemaVersion: 2\nsources: {}\nlibrary: {schemaVersion: 4, name: acme}\n",
		"an undeclared source":           "schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 2\n  name: acme\n  skills: {recommended: [pstack:skills/build]}\n",
		"a misspelled level":             "schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 2\n  name: acme\n  skills: {recomended: [skills/build]}\n",
		"a misspelled level in schema 3": "schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 3\n  name: acme\n  skills: {recomended: [skills/build]}\n",
		"an invalid source in schema 3":  "schemaVersion: 2\nsources: {pstack: {repository: 7}}\nlibrary:\n  schemaVersion: 3\n  name: acme\n",
	} {
		if split, err := rules.SplitLibraryConfiguration([]byte(input), ""); err == nil {
			t.Errorf("%s: got %+v; want an error", name, split)
		}
	}
}
