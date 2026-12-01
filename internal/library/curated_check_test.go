// Check what library check requires of the curated skills a library of library schema version 3 publishes: those
// its levels list, those its own skills use, and the aliases it gives them.

package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
)

// curatedLibrary is the library.yaml of a library that declares pstack, recommends its build skill, and adds the
// skills fields given.
func curatedLibrary(skillFields string) []byte {
	return []byte("schemaVersion: 3\nname: acme\nsources:\n  pstack: {repository: https://github.com/acme/pstack.git, ref: main}\nskills:\n  recommended: [pstack:skills/build]\n" + skillFields)
}

// ownSkills returns the library's own skills by ID, each named after its ID, using the skills uses gives it.
func ownSkills(uses map[string]string) map[string]skills.Skill[[]byte] {
	found := map[string]skills.Skill[[]byte]{}
	for id, used := range uses {
		name := strings.TrimPrefix(id, "skills/")
		text := "---\nname: " + name + "\ndescription: Do it. Use when asked.\n"
		if used != "" {
			text += "metadata:\n  trailguide-skills-used: |\n    " + used + "\n"
		}
		found[id] = skills.Skill[[]byte]{Name: name, Files: map[string][]byte{skills.File: []byte(text + "---\n# " + name + "\n")}}
	}
	return found
}

// pstackReader reads a pstack with build, which uses tdd, tdd, and grill, each installing under its folder's name,
// and records the IDs it was asked for.
func pstackReader(asked *[]string) CuratedReader {
	known := map[string]CuratedSkill{"skills/build": {Name: "build", Uses: []string{"skills/tdd"}}, "skills/tdd": {Name: "tdd"}, "skills/grill": {Name: "grill"}}
	return func(_ context.Context, name string, _ rules.CuratedSource, ids []string) (map[string]CuratedSkill, string, error) {
		*asked = append(*asked, ids...)
		result := map[string]CuratedSkill{}
		for id, skill := range known {
			result[id] = skill
		}
		return result, "main", nil
	}
}

func TestRequireCuratedSkills_ChecksTheCuratedSkillsTheLibrarysSkillsUse(t *testing.T) {
	ctx := context.Background()
	var asked []string
	called, err := requireCuratedSkills(ctx, curatedLibrary(""), ownSkills(map[string]string{"skills/fix": "pstack:skills/grill"}), nil, pstackReader(&asked))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{"skills/build", "skills/grill"}) || !called["pstack:skills/tdd"] {
		t.Fatalf("asked for %q, called %v; want the listed and the used curated skills read, and build's tdd called", asked, called)
	}
	_, err = requireCuratedSkills(ctx, curatedLibrary(""), ownSkills(map[string]string{"skills/fix": "pstack:skills/missing"}), nil, pstackReader(&asked))
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Location != "skills/fix/SKILL.md: trailguide-skills-used" || !strings.HasPrefix(validation.Problem, "skills/fix names pstack:skills/missing in trailguide-skills-used, which pstack doesn't have at main") {
		t.Fatalf("got %v; want the used skill pstack lacks reported at the skill that uses it", err)
	}
	_, err = requireCuratedSkills(ctx, curatedLibrary(""), ownSkills(map[string]string{"skills/grill": "pstack:skills/grill"}), nil, pstackReader(&asked))
	if !errors.As(err, &validation) || !strings.Contains(validation.Problem, "projects would install skills/grill and pstack:skills/grill both as grill") {
		t.Fatalf("got %v; want the used curated skill's name clash reported", err)
	}
}

func TestRequireCuratedSkills_RequiresEachAliasToNameASkillTheLibraryPublishes(t *testing.T) {
	ctx := context.Background()
	var asked []string
	// An alias can rename a listed skill, one the library's skills use, and one a listed skill uses.
	aliases := "  aliases:\n    pstack:skills/build: acme-build\n    pstack:skills/grill: acme-grill\n    pstack:skills/tdd: acme-tdd\n"
	if _, err := requireCuratedSkills(ctx, curatedLibrary(aliases), ownSkills(map[string]string{"skills/fix": "pstack:skills/grill", "skills/grill": ""}), nil, pstackReader(&asked)); err != nil {
		t.Fatalf("an alias of each published curated skill, one of which frees the name grill: %v", err)
	}
	_, err := requireCuratedSkills(ctx, curatedLibrary("  aliases:\n    pstack:skills/grill: acme-grill\n"), ownSkills(map[string]string{"skills/fix": ""}), nil, pstackReader(&asked))
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Location != ".trailguide/library.yaml: skills.aliases.pstack:skills/grill" || !strings.Contains(validation.Problem, "the library doesn't publish it") {
		t.Fatalf("got %v; want the alias of a skill the library doesn't publish reported", err)
	}
}

func TestLibraryLevels_AddsTheCuratedSkillsTheLibrarysSkillsUse(t *testing.T) {
	declaration, err := rules.ParseLibraryFile(curatedLibrary(""), libraryFilePath)
	if err != nil {
		t.Fatal(err)
	}
	found := ownSkills(map[string]string{"skills/fix": "pstack:skills/grill", "skills/plan": "pstack:skills/grill", "skills/ship": "pstack:skills/build", "skills/own": "skills/fix", "skills/other": "other:skills/x"})
	levels, usedBy := libraryLevels(declaration, found)
	if !slices.Equal(levels.Dependencies, []string{"pstack:skills/grill"}) || !slices.Equal(usedBy["pstack:skills/grill"], []string{"skills/fix", "skills/plan"}) || len(usedBy) != 1 {
		t.Fatalf("dependencies %q, used by %v; want only the unlisted skill of a declared source", levels.Dependencies, usedBy)
	}
	if levels.Level("pstack:skills/grill") != skills.LevelDependency || levels.Level("skills/fix") != skills.LevelAvailable || levels.Level("pstack:skills/build") != skills.LevelRecommended {
		t.Fatalf("levels %+v", levels)
	}
}
