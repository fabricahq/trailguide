// Test reading a version 3 configuration, whose top-level skills and rules sections name each source's entries.

package rules_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/trailguide"
)

// fullV3 is the complete example of the Configuration reference.
const fullV3 = `schemaVersion: 3
sources:
  fabrica: { repository: https://github.com/fabricahq/.trailguide.git, ref: release/4 }
  pstack:  { repository: https://github.com/example/pstack.git, ref: main }
  pocock:  { repository: https://github.com/mattpocock/skills.git, ref: main }
skills:
  installFor: [claude-code, codex]
  include:
    - fabrica:recommended
    - fabrica:skills/deploy-preview
    - fabrica:skills/review-change
    - pstack:*
  exclude:
    - id: pstack:skills/write-changelog
      reason: Release Planner writes our release notes.
  forks:
    skills/fix-bug:
      from: pocock:skills/engineering/fix-bug
      basedOn: "9f2c4e1a7b3d5f60817a2b4c6d8e0f1a3b5c7d9e"
      reason: We use our own bug workflow.
  aliases:
    fabrica:skills/review-change: fabrica-review
  uses:
    pstack:skills/architect: [pstack:skills/how]
rules:
  include: [fabrica:techs/go/*, fabrica:practices/testing/*]
  exclude:
    - id: fabrica:practices/testing/table-tests
      reason: Our test style is documented in CONTRIBUTING.md.
  pins:
    - id: fabrica:practices/testing/verify-retry-limits
      version: "1.3.0"
      reason: Waiting on the author's response.
  forks:
    techs/go/our-errors:
      from: fabrica:techs/go/wrap-errors
      basedOn: "1.0.0"
      reason: Our errors package covers this.
`

// TestParseConfiguration_Version3 reads the complete example into each source's selection, with the agents' targets.
func TestParseConfiguration_Version3(t *testing.T) {
	config, err := rules.ParseConfigurationYAML([]byte(fullV3))
	if err != nil {
		t.Fatal(err)
	}
	if config.Schema != 3 || !reflect.DeepEqual(config.InstallFor, []string{"claude-code", "codex"}) || !reflect.DeepEqual(config.SkillTargets, []string{"agents", "claude"}) {
		t.Fatalf("got schema %d, installFor %v, targets %v", config.Schema, config.InstallFor, config.SkillTargets)
	}
	sources := map[string]rules.Source{}
	for _, source := range config.Sources {
		sources[source.Name] = source
	}
	fabrica, pstack, pocock := sources["fabrica"], sources["pstack"], sources["pocock"]
	if !reflect.DeepEqual(fabrica.Skills, []string{"recommended", "skills/deploy-preview", "skills/review-change"}) || fabrica.SkillRename["skills/review-change"] != "fabrica-review" {
		t.Errorf("fabrica skills: %v, %v", fabrica.Skills, fabrica.SkillRename)
	}
	if !reflect.DeepEqual(fabrica.Rules, []string{}) || fabrica.Groups.IsEmpty() || fabrica.Pins["practices/testing/verify-retry-limits"].Reason == "" || fabrica.Exclude["practices/testing/table-tests"].Reason == "" {
		t.Errorf("fabrica rules: %+v", fabrica)
	}
	if fork := fabrica.Exclude["techs/go/wrap-errors"]; fork.ReplacedBy != "techs/go/our-errors" || fork.BasedOn == nil || fork.BasedOn.String() != "1.0.0" {
		t.Errorf("rule fork: %+v", fork)
	}
	if !reflect.DeepEqual(pstack.Skills, []string{"*"}) || pstack.SkillExclude["skills/write-changelog"].Reason == "" || !reflect.DeepEqual(pstack.SkillUses["skills/architect"], []string{"skills/how"}) {
		t.Errorf("pstack: %+v", pstack)
	}
	if fork := pocock.SkillForks["skills/engineering/fix-bug"]; fork.As != "skills/fix-bug" || fork.BasedOn.IsZero() || len(pocock.Skills) != 0 {
		t.Errorf("pocock: %+v", pocock)
	}
}

// TestParseConfiguration_Version3Problems reports each problem at the version 3 field it comes from.
func TestParseConfiguration_Version3Problems(t *testing.T) {
	base := "schemaVersion: 3\nsources:\n  fabrica: {repository: https://github.com/fabricahq/public-library.git, ref: release/4}\n"
	tests := map[string]struct{ text, location, problem string }{
		"a source with its own rules":     {"schemaVersion: 3\nsources:\n  fabrica: {repository: https://example.com/a.git, ref: main, rules: {include: [techs/go/*]}}\n", "sources.fabrica.rules", "names only its repository, ref, and optional path"},
		"skillTargets":                    {base + "skillTargets: [claude]\n", "skillTargets", "skills.installFor"},
		"a library section":               {base + "library: {name: x}\n", "library", "library.yaml"},
		"an unknown agent":                {base + "skills: {installFor: [claude]}\n", "skills.installFor[0]", "claude-code"},
		"an ID without a source":          {base + "skills: {include: [skills/review]}\n", "skills.include[0]", "by its source and ID"},
		"an unknown source":               {base + "skills: {include: [team:skills/review]}\n", "skills.include[0]", "sources are fabrica"},
		"a skill included twice":          {base + "skills: {include: [fabrica:skills/a, fabrica:skills/a]}\n", "skills.include[1]", "more than once"},
		"rename":                          {base + "skills: {rename: {fabrica:skills/a: b}}\n", "skills.rename", "skills.aliases"},
		"a bad alias":                     {base + "skills: {include: [fabrica:skills/a], aliases: {fabrica:skills/a: Bad}}\n", "skills.aliases.fabrica:skills/a", "name grammar"},
		"a fork without from":             {base + "skills: {forks: {skills/a: {reason: Ours.}}}\n", "skills.forks.skills/a.from", "fabrica:skills/fix-bug"},
		"a fork with a bad key":           {base + "skills: {forks: {a: {from: fabrica:skills/a, reason: Ours.}}}\n", "skills.forks.a", ""},
		"two forks of one skill":          {base + "skills: {forks: {skills/a: {from: fabrica:skills/x, reason: A.}, skills/b: {from: fabrica:skills/x, reason: B.}}}\n", "skills.forks.skills/b.from", "already forks"},
		"uses across sources":             {"schemaVersion: 3\nsources:\n  a: {repository: https://example.com/a.git, ref: main}\n  b: {repository: https://example.com/b.git, ref: main}\nskills: {include: ['a:*'], uses: {a:skills/x: [b:skills/y]}}\n", "skills.uses.a:skills/x[0]", "its own source"},
		"an exclusion with replacedBy":    {base + "rules: {include: [fabrica:techs/go/*], exclude: [{id: fabrica:techs/go/a, reason: R., replacedBy: techs/go/b}]}\n", "rules.exclude[0].replacedBy", "rules.forks"},
		"a rule fork without a reason":    {base + "rules: {include: [fabrica:techs/go/*], forks: {techs/go/b: {from: fabrica:techs/go/a}}}\n", "rules.forks.techs/go/b.reason", ""},
		"a pin without rules":             {base + "rules: {pins: [{id: fabrica:techs/go/a, version: \"1.0.0\", reason: R.}]}\n", "rules", "include"},
		"an excluded and forked skill":    {base + "skills: {include: [fabrica:*], exclude: [{id: fabrica:skills/a, reason: R.}], forks: {skills/b: {from: fabrica:skills/a, reason: R.}}}\n", "skills.forks.skills/b", "also excludes"},
		"two forks of one rule":           {base + "rules: {include: [fabrica:techs/go/*], forks: {techs/go/b: {from: fabrica:techs/go/a, reason: B.}, techs/go/c: {from: fabrica:techs/go/a, reason: C.}}}\n", "rules.forks.techs/go/c.from", "already forks"},
		"an excluded and forked rule":     {base + "rules: {include: [fabrica:techs/go/*], exclude: [{id: fabrica:techs/go/a, reason: R.}], forks: {techs/go/b: {from: fabrica:techs/go/a, reason: R.}}}\n", "rules.forks.techs/go/b.from", "either excluded or forked"},
		"a version 3 shape at version 2":  {"schemaVersion: 2\nsources: {}\nskills: {installFor: [codex]}\n", "schemaVersion", "set schemaVersion: 3"},
		"a pin with a bad version":        {base + "rules: {include: [fabrica:techs/go/*], pins: [{id: fabrica:techs/go/a, version: 1, reason: R.}]}\n", "rules.pins.fabrica:techs/go/a.version", "in quotes"},
		"a path with a release ref":       {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: release/2, path: pstack}\n", "sources.pstack.ref", "branch, tag, or commit"},
		"a path with latest-release":      {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: latest-release, path: pstack}\n", "sources.pstack.ref", "branch, tag, or commit"},
		"an absolute path":                {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: /pstack}\n", "sources.pstack.path", "relative to its root"},
		"a path with a trailing slash":    {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: pstack/}\n", "sources.pstack.path", "trailing slash"},
		"a path with dot segments":        {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: a/../pstack}\n", "sources.pstack.path", ". and .. segments"},
		"an empty path":                   {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: \"\"}\n", "sources.pstack.path", "nonempty"},
		"a path without a ref":            {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, path: pstack}\n", "sources.pstack.ref", "needs a ref"},
		"a path with a backslash":         {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: 'a\\b'}\n", "sources.pstack.path", "backslashes"},
		"a path with a colon":             {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: 'a:b'}\n", "sources.pstack.path", "colons"},
		"a path with a control character": {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: \"a\\tb\"}\n", "sources.pstack.path", "control characters"},
		"a path 33 folders deep":          {"schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: " + strings.Repeat("a/", 32) + "a}\n", "sources.pstack.path", "at most 32 folders deep"},
		"one folder declared twice":       {"schemaVersion: 3\nsources:\n  a: {repository: https://example.com/p.git, ref: main, path: pstack}\n  b: {repository: https://example.com/p.git, ref: dev, path: pstack}\n", "sources.b", "each folder of a repository with one source"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := rules.ParseConfigurationYAML([]byte(test.text))
			var validation errs.ValidationError
			if !errors.As(err, &validation) || validation.ValidationLocation() != test.location || !strings.Contains(validation.ValidationProblem(), test.problem) {
				t.Fatalf("got %v; want %s: ...%s...", err, test.location, test.problem)
			}
		})
	}
}

// TestParseConfiguration_SourcePaths reads a source's path, and lets one repository supply several sources, one for
// each folder, beside a source of the whole repository.
func TestParseConfiguration_SourcePaths(t *testing.T) {
	config, err := rules.ParseConfigurationYAML([]byte("schemaVersion: 3\nsources:\n  plugins: {repository: https://github.com/cursor/plugins.git, ref: main}\n  pstack: {repository: https://github.com/cursor/plugins.git, ref: main, path: pstack}\n  other: {repository: https://github.com/cursor/plugins.git, ref: v1.0.0, path: plugins/other}\nskills: {include: [pstack:skills/architect, 'other:*']}\n"))
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, source := range config.Sources {
		paths[source.Name] = source.Path
	}
	if want := map[string]string{"plugins": "", "pstack": "pstack", "other": "plugins/other"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	if _, err := rules.ParseConfigurationYAML([]byte("schemaVersion: 2\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: pstack}\n")); err == nil {
		t.Fatal("a version 2 configuration accepted a source path")
	}
	deep := strings.Repeat("a/", 31) + "a"
	if _, err := rules.ParseConfigurationYAML([]byte("schemaVersion: 3\nsources:\n  pstack: {repository: https://example.com/p.git, ref: main, path: " + deep + "}\n")); err != nil {
		t.Fatalf("a path 32 folders deep: %v", err)
	}
	ref, err := rules.ParseGitRef("main", "ref")
	if err != nil {
		t.Fatal(err)
	}
	v2 := []byte("schemaVersion: 2\nsources: {}\n")
	if _, err := rules.AppendConfigurationSource(v2, "pstack", rules.Source{Repository: "https://example.com/p.git", Ref: ref, Path: "pstack"}); err == nil || !strings.Contains(err.Error(), "--path") {
		t.Fatalf("a version 2 configuration took a source with a path: %v", err)
	}
}

// fullV2 is fullV3 as version 2 wrote it.
const fullV2 = `schemaVersion: 2
skillTargets: [claude, agents] # where skills install
sources:
  fabrica:
    repository: https://github.com/fabricahq/.trailguide.git
    ref: release/4
    skills:
      include: [recommended, skills/deploy-preview, skills/review-change]
      rename:
        skills/review-change: fabrica-review
    rules:
      include: [techs/go/*, practices/testing/*]
      exclude:
        - id: practices/testing/table-tests
          reason: Our test style is documented in CONTRIBUTING.md.
        # Our own errors rule.
        - id: techs/go/wrap-errors
          reason: Our errors package covers this.
          replacedBy: techs/go/our-errors
          basedOn: "1.0.0"
      pins:
        - id: practices/testing/verify-retry-limits
          version: "1.3.0"
          reason: Waiting on the author's response.
  pocock:
    repository: https://github.com/mattpocock/skills.git
    ref: main
    skills:
      forks:
        skills/engineering/fix-bug:
          as: skills/fix-bug
          reason: We use our own bug workflow.
          basedOn: "9f2c4e1a7b3d5f60817a2b4c6d8e0f1a3b5c7d9e"
  pstack:
    repository: https://github.com/example/pstack.git
    ref: main
    skills:
      include: ["*"]
      exclude:
        - id: skills/write-changelog
          reason: Release Planner writes our release notes.
      uses:
        skills/architect: [skills/how]
`

// TestMigrateConfiguration moves a version 2 configuration to version 3, which configures the same project, keeps
// comments, and lists skills before rules.
func TestMigrateConfiguration(t *testing.T) {
	out, err := rules.MigrateConfiguration([]byte(fullV2))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"schemaVersion: 3\n", "installFor: [claude-code, codex] # where skills install", "- fabrica:recommended", "- pstack:*", "fabrica:skills/review-change: fabrica-review", "pstack:skills/architect:\n      - pstack:skills/how", "skills/fix-bug:\n      from: pocock:skills/engineering/fix-bug", "# Our own errors rule.\n    techs/go/our-errors:\n      from: fabrica:techs/go/wrap-errors\n      basedOn: \"1.0.0\""} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Index(text, "\nskills:") > strings.Index(text, "\nrules:") {
		t.Errorf("rules before skills:\n%s", text)
	}
	if _, err := rules.MigrateConfiguration(out); err == nil {
		t.Error("migrating a version 3 configuration succeeded")
	}
	if _, err := rules.MigrateConfiguration([]byte("schemaVersion: 2\nsources: {}\nlibrary: {schemaVersion: 2, name: x}\n")); err == nil || !strings.Contains(err.Error(), "library migrate") {
		t.Errorf("a library's configuration: %v", err)
	}
}

// TestMigrateConfiguration_KeepsCommentsOnTheKeysItDrops moves the comments on a source's skills and rules keys, and on
// their fields' keys, which version 3 doesn't have, to the first entry moved from them.
func TestMigrateConfiguration_KeepsCommentsOnTheKeysItDrops(t *testing.T) {
	input := `schemaVersion: 2
sources:
  team:
    repository: https://example.com/team.git
    ref: release/4
    # The team's Go rules.
    rules:
      include: [techs/go/*] # every Go rule
      # Ours differ.
      exclude:
        - id: techs/go/b
          reason: Not here.
    # Skills for reviews.
    skills:
      include: [recommended]
`
	out, err := rules.MigrateConfiguration([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"# Skills for reviews.\n    - team:recommended", "# The team's Go rules.\n    # every Go rule\n    - team:techs/go/*", "# Ours differ.\n    - id: team:techs/go/b"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

// TestEditConfigurationVersion3 adds a source, its fork, pins, exclusions, and a rule fork to a version 3
// configuration, naming each entry as source:id in the top-level sections, then sets basedOn and removes them.
func TestEditConfigurationVersion3(t *testing.T) {
	out, err := rules.SetConfigurationInstallFor([]byte(rules.NewConfiguration), []string{"claude-code", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	ref, _ := rules.ParseGitRef("release/4", "ref")
	groups := rules.GroupSelection{Pattern: "", Groups: []string{"techs/go"}}
	out, err = rules.AppendConfigurationSource(out, "team", rules.Source{Repository: "https://example.com/team.git", Ref: ref, Groups: groups, Rules: []string{"practices/testing/a"}, Skills: []string{"recommended"}, SkillUses: map[string][]string{"skills/plan": {"skills/tdd"}}})
	if err != nil {
		t.Fatal(err)
	}
	version, _ := trailguide.ParseRuleVersion("1.0.0", "version")
	commit, _ := rules.ParseGitRef("9f2c4e1a7b3d5f60817a2b4c6d8e0f1a3b5c7d9e", "commit")
	out, err = rules.EditConfigurationSource(out, "team", rules.SourceEdit{
		Pins:       map[string]rules.Pin{"techs/go/a": {Version: version, Reason: "Waiting."}},
		Exclude:    map[string]rules.Exclusion{"techs/go/b": {Reason: "Not here."}, "techs/go/c": {Reason: "Ours.", ReplacedBy: "techs/go/our-c", BasedOn: &version}},
		SkillForks: map[string]rules.SkillFork{"skills/build": {As: "skills/build", Reason: "We build with make.", BasedOn: commit}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `schemaVersion: 3
sources:
  team:
    repository: https://example.com/team.git
    ref: release/4
skills:
  installFor: [claude-code, codex]
  include:
    - team:recommended
  forks:
    skills/build:
      from: team:skills/build
      basedOn: "9f2c4e1a7b3d5f60817a2b4c6d8e0f1a3b5c7d9e"
      reason: We build with make.
  uses:
    team:skills/plan:
      - team:skills/tdd
rules:
  include:
    - team:techs/go/*
    - team:practices/testing/a
  exclude:
    - id: team:techs/go/b
      reason: Not here.
  pins:
    - id: team:techs/go/a
      version: "1.0.0"
      reason: Waiting.
  forks:
    techs/go/our-c:
      from: team:techs/go/c
      basedOn: "1.0.0"
      reason: Ours.
`
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	later, _ := trailguide.ParseRuleVersion("1.1.0", "version")
	newer, _ := rules.ParseGitRef("0123456789abcdef0123456789abcdef01234567", "commit")
	out, err = rules.EditConfigurationSource(out, "team", rules.SourceEdit{Unpin: []string{"techs/go/a"}, BasedOn: map[string]trailguide.RuleVersion{"techs/go/c": later}, SkillForkBasedOn: map[string]rules.GitRef{"skills/build": newer}})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`basedOn: "1.1.0"`, `basedOn: "0123456789abcdef0123456789abcdef01234567"`} {
		if !strings.Contains(string(out), text) {
			t.Errorf("missing %q:\n%s", text, out)
		}
	}
	if strings.Contains(string(out), "pins:") {
		t.Errorf("the pin is still there:\n%s", out)
	}
	if _, err := rules.EditConfigurationSource(out, "team", rules.SourceEdit{SkillForks: map[string]rules.SkillFork{"skills/build": {As: "skills/build2", Reason: "Again."}}}); err == nil || !strings.Contains(err.Error(), "skills.forks.skills/build:") {
		t.Errorf("forking a forked skill: %v", err)
	}
}

// TestMigrateConfiguration_KeepsCommentsInsideForks keeps the comments on a fork's basedOn and reason, and moves those
// on the fields version 3 drops, as, id, and replacedBy, onto the fork's from.
func TestMigrateConfiguration_KeepsCommentsInsideForks(t *testing.T) {
	input := `schemaVersion: 2
sources:
  team:
    repository: https://example.com/team.git
    ref: release/4
    rules:
      include: [techs/go/*]
      exclude:
        - id: techs/go/a
          # Ours since the outage.
          replacedBy: techs/go/ours
          # The copy we started from.
          basedOn: "1.0.0"
          reason: Ours.
    skills:
      forks:
        skills/fix:
          as: skills/our-fix # renamed for clarity
          # Why we forked.
          reason: Ours.
`
	out, err := rules.MigrateConfiguration([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"# Ours since the outage.\n      from: team:techs/go/a", "# The copy we started from.\n      basedOn:", "# renamed for clarity\n      from: team:skills/fix", "# Why we forked.\n      reason: Ours."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

// TestMigrateConfiguration_RefusesTwoForksOfOneRuleOrSkill: version 3 keys each fork by the project's own rule or
// skill, so two version 2 entries that name the same one fail at the second, in version 2's terms.
func TestMigrateConfiguration_RefusesTwoForksOfOneRuleOrSkill(t *testing.T) {
	tests := map[string]struct{ input, location string }{
		"rules":  {"schemaVersion: 2\nsources:\n  a: {repository: https://example.com/a.git, ref: main, rules: {include: [techs/go/*], exclude: [{id: techs/go/x, reason: R., replacedBy: techs/go/ours}, {id: techs/go/y, reason: R., replacedBy: techs/go/ours}]}}\n", "sources.a.rules.exclude[1].replacedBy"},
		"skills": {"schemaVersion: 2\nsources:\n  a: {repository: https://example.com/a.git, ref: main, skills: {forks: {skills/x: {as: skills/ours, reason: R.}}}}\n  b: {repository: https://example.com/b.git, ref: main, skills: {forks: {skills/y: {as: skills/ours, reason: R.}}}}\n", "sources.b.skills.forks.skills/y.as"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := rules.MigrateConfiguration([]byte(test.input))
			var validation errs.ValidationError
			if !errors.As(err, &validation) || validation.ValidationLocation() != test.location || !strings.Contains(validation.ValidationProblem(), "another") {
				t.Fatalf("got %v; want a problem at %s", err, test.location)
			}
		})
	}
}
