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
// their comments.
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
	split, err := rules.SplitLibraryConfiguration([]byte(input), "0.10.0")
	if err != nil {
		t.Fatal(err)
	}
	want := `schemaVersion: 3
minTrailguideVersion: 0.10.0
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
	config := `schemaVersion: 2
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
`
	if string(split.Configuration) != config {
		t.Errorf("config.yaml:\n%s\nwant\n%s", split.Configuration, config)
	}
	if len(split.Notes) != 2 || !strings.Contains(split.Notes[0], "library.skills.offered listed helper:skills/help") || !strings.Contains(split.Notes[1], "library.skills.dependencies listed skills/format") {
		t.Errorf("notes = %q; want the offered curated skill and the own dependency", split.Notes)
	}
}

// TestSplitLibraryConfiguration_MovesAliasesAndDropsAnEmptyConfiguration moves the aliases a library section of
// schema 3 gives in its level entries to skills.aliases, and leaves no configuration when nothing a project reads is
// left in it.
func TestSplitLibraryConfiguration_MovesAliasesAndDropsAnEmptyConfiguration(t *testing.T) {
	input := "schemaVersion: 2\nsources:\n  pstack: {repository: https://github.com/acme/pstack.git}\nlibrary:\n  schemaVersion: 3\n  name: acme\n  skills:\n    recommended: [{id: pstack:skills/build, alias: acme-build}, skills/fix]\n"
	split, err := rules.SplitLibraryConfiguration([]byte(input), "")
	if err != nil {
		t.Fatal(err)
	}
	want := "schemaVersion: 3\nname: acme\nsources:\n  pstack:\n    repository: https://github.com/acme/pstack.git\nskills:\n  recommended:\n    - pstack:skills/build\n    - skills/fix\n  aliases:\n    pstack:skills/build: acme-build\n"
	if string(split.Library) != want || split.Configuration != nil || len(split.Notes) != 0 {
		t.Fatalf("got library.yaml:\n%s\nconfig.yaml: %q, notes %q", split.Library, split.Configuration, split.Notes)
	}
}

// TestSplitLibraryConfiguration_RefusesAConfigurationWithoutALibraryOfSchemaTwoOrThree fails without a library
// section, and for a version whose manifest isn't one.
func TestSplitLibraryConfiguration_RefusesAConfigurationWithoutALibraryOfSchemaTwoOrThree(t *testing.T) {
	for name, input := range map[string]string{
		"no library section":   "schemaVersion: 2\nsources: {}\n",
		"schema version 4":     "schemaVersion: 2\nsources: {}\nlibrary: {schemaVersion: 4, name: acme}\n",
		"an undeclared source": "schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 2\n  name: acme\n  skills: {recommended: [pstack:skills/build]}\n",
	} {
		if split, err := rules.SplitLibraryConfiguration([]byte(input), ""); err == nil {
			t.Errorf("%s: got %+v; want an error", name, split)
		}
	}
}
