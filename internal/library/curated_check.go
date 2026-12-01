// Check the skills a library curates against the repositories it curates them from, at the refs it declares.

package library

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// CuratedSkill is a skill of a source a library curates skills from: Name is the name it installs under, and Uses
// the skills of the same repository it uses, by their IDs there, which a project installs with it.
type CuratedSkill struct {
	Name string
	Uses []string
}

// CuratedReader reads the source a library curates skills from, as its manifest declares it under name: it
// resolves the source's ref, or its newest library release without one, and returns each skill of ids, and each
// skill those use, which a project installs with them, by their IDs in the repository, leaving out those the
// repository has no skill for there, and the revision's name for messages, such as main or release/3.
type CuratedReader func(ctx context.Context, name string, source rules.CuratedSource, ids []string) (map[string]CuratedSkill, string, error)

// requireCuratedSkills fails when manifest, the library's manifest, lists a curated skill, or, from library schema
// version 3 on, a skill of the library's own names one in trailguide-skills-used, that its source doesn't have at the
// ref the library declares, or that uses one the source doesn't have, or when two skills it offers projects, its own
// in authored, its skills/ folder, the curated ones it lists or its skills use, and the curated ones those use, which
// projects install with them, have the same install name, which agents find skills by. read reads each curated
// source; nil skips the check. It also fails when skills.aliases gives an alias to a curated skill the library
// doesn't publish this way. It returns the IDs, as the manifest names them, of the curated skills that listed
// curated skills use in their own repository, directly or through others, or nil when it skips the check. locations
// gives the folder, by skill ID, that problems name for each of authored, where its author edits it, or is nil to
// name its skills/ folder.
func requireCuratedSkills(ctx context.Context, manifest []byte, authored map[string]skills.Skill[[]byte], locations map[string]string, read CuratedReader) (map[string]bool, error) {
	declaration, err := rules.ParseAuthoredManifest(manifest, manifestPath)
	if err != nil || declaration == nil || read == nil {
		return nil, err
	}
	file := manifestLocation(manifest)
	levels, usedBy := libraryLevels(declaration, authored)
	// at returns the location of the field that offers projects the curated skill id: the level that lists it, or,
	// for a dependency library schema version 3 infers, the trailguide-skills-used of the first skill that uses it.
	at := func(id string) (string, string) {
		if users := usedBy[id]; len(users) > 0 {
			folder, ok := locations[users[0]]
			if !ok {
				folder = skills.Directory + "/" + strings.TrimPrefix(users[0], skills.Directory+"/")
			}
			return folder + "/" + skills.File + ": " + skills.SkillsUsedKey, users[0] + " names " + id + " in " + skills.SkillsUsedKey
		}
		field := declaration.Field(id)
		return file + ": " + field, field + " names " + id
	}
	// rename says how to resolve two skills that would install under one name.
	rename := "list one of them, or rename the folder of your own skill"
	if declaration.SchemaVersion >= trailguide.AliasSchemaVersion {
		rename = "publish only one of them, give the curated skill an alias in skills.aliases, or rename the folder of your own skill"
	}
	// Every skill the library authors reaches projects, since one no level lists is available.
	names := map[string]string{}
	for id, skill := range authored {
		names[skill.Name] = id
	}
	listed := levels.Curated()
	wanted := map[string][]string{}
	for _, id := range listed {
		source, skill, _ := SplitCurated(id)
		wanted[source] = append(wanted[source], skill)
	}
	installed, revisions := map[string]map[string]CuratedSkill{}, map[string]string{}
	for _, source := range slices.Sorted(maps.Keys(wanted)) {
		if installed[source], revisions[source], err = read(ctx, source, declaration.Curated[source], wanted[source]); err != nil {
			return nil, err
		}
	}
	for _, id := range listed {
		source, skill, _ := SplitCurated(id)
		if _, ok := installed[source][skill]; !ok {
			location, named := at(id)
			return nil, &ValidationError{Location: location, Problem: named + ", which " + source + " doesn't have at " + revisions[source] + "; check the skill ID, or set sources." + source + ".ref to a revision that has it"}
		}
	}
	// A curated skill installs under the alias the library gives it, or else the name its SKILL.md declares, which
	// needn't be its folder's.
	installName := func(id string) string {
		if alias := declaration.Skills.Aliases[id]; alias != "" {
			return alias
		}
		source, skill, _ := SplitCurated(id)
		return installed[source][skill].Name
	}
	seen := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		seen[name] = names[name]
	}
	for _, id := range listed {
		name := installName(id)
		if other, clash := seen[name]; clash {
			location, _ := at(id)
			return nil, &ValidationError{Location: location, Problem: "projects would install " + other + " and " + id + " both as " + name + "; " + rename}
		}
		seen[name] = id
	}
	forks := map[string]string{}
	if config, err := rules.ParseLibraryConfiguration(manifest); err == nil {
		for _, source := range config.Sources {
			for skill, fork := range source.SkillForks {
				forks[source.Name+":"+skill] = fork.As
			}
		}
	}
	called := map[string]bool{}
	for _, id := range listed {
		source, skill, _ := SplitCurated(id)
		for _, used := range usedSkills(installed[source], skill) {
			usedID := source + ":" + used
			called[usedID] = true
			location, _ := at(id)
			if _, found := installed[source][used]; !found {
				return nil, &ValidationError{Location: location, Problem: id + " uses " + usedID + ", which " + source + " doesn't have at " + revisions[source] + ", so projects can't install " + id + "; stop offering it, or set sources." + source + ".ref to a revision that has both"}
			}
			name := installName(usedID)
			other, clash := seen[name]
			if !clash {
				seen[name] = usedID
				continue
			}
			if other == usedID {
				continue
			}
			problem := id + " uses " + usedID + ", which projects install with it as " + name + ", beside " + other + ", which also installs as " + name
			if forks[usedID] == other {
				problem = id + " uses " + usedID + ", which projects install with it as " + name + " beside your fork " + other + "; fork " + id + " too, so it uses your fork, or stop offering it"
			} else {
				problem += "; stop offering one of them, or rename the folder of your own skill"
			}
			return nil, &ValidationError{Location: location, Problem: problem}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(declaration.Skills.Aliases)) {
		if !slices.Contains(listed, id) && !called[id] {
			return nil, &ValidationError{Location: file + ": skills.aliases." + id, Problem: "skills.aliases gives " + id + " an alias, but the library doesn't publish it: no level lists it, and neither the library's skills nor the curated skills it publishes use it. Remove the alias, or list the skill in recommended"}
		}
	}
	return called, nil
}

// usedSkills returns, sorted, the skills, by ID, that the skill id of known uses, directly or through the skills it
// uses, including those known lacks, whose uses it can't follow.
func usedSkills(known map[string]CuratedSkill, id string) []string {
	found := map[string]bool{}
	pending := slices.Clone(known[id].Uses)
	for len(pending) > 0 {
		used := pending[0]
		pending = pending[1:]
		if found[used] || used == id {
			continue
		}
		found[used] = true
		pending = append(pending, known[used].Uses...)
	}
	return slices.Sorted(maps.Keys(found))
}
