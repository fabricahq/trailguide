// Give a library's skill levels as projects see them, with the curated skills its own skills use.

package library

import (
	"maps"
	"slices"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// libraryLevels returns the skill levels of declaration, the library's manifest, as projects see them, which
// rules.Library.ProjectLevels gives for the skills that found, the library's skills by ID, name in
// trailguide-skills-used, and, by ID, the library's own skills that use each curated dependency it adds. Before
// library schema version 3, the manifest lists its dependencies, and the levels are as it declares them. A nil
// declaration has none; a SKILL.md that doesn't parse, which skillProblems reports, names none.
func libraryLevels(declaration *rules.Library, found map[string]skills.Skill[[]byte]) (trailguide.SkillLevels, map[string][]string) {
	usedBy := map[string][]string{}
	if declaration == nil {
		return trailguide.SkillLevels{Required: []string{}, Recommended: []string{}, Available: []string{}, Dependencies: []string{}}, usedBy
	}
	if declaration.SchemaVersion < skills.LibraryFileSchemaVersion {
		return declaration.Skills, usedBy
	}
	users := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(found)) {
		metadata, err := skills.ReadMetadata(found[id].Files[skills.File], id+"/"+skills.File)
		if err != nil {
			continue
		}
		for _, used := range metadata.SkillsUsed {
			if skills.ValidSkillCitation(used) && !slices.Contains(users[used], id) {
				users[used] = append(users[used], id)
			}
		}
	}
	levels := declaration.ProjectLevels(slices.Sorted(maps.Keys(users)))
	for _, id := range levels.Dependencies {
		usedBy[id] = users[id]
	}
	return levels, usedBy
}
