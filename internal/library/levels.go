// Give a library's skill levels as projects see them, with the curated skills its own skills use.

package library

import (
	"maps"
	"slices"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// libraryLevels returns the skill levels of declaration, the library's manifest, as projects see them, and, by ID,
// the library's own skills that use each curated dependency it adds: from library schema version 3 on, each curated
// skill that a skill of found, the library's skills by ID, names in trailguide-skills-used, from a source the
// manifest declares, and that no level lists, is a dependency, which projects install with the skills that use it.
// Before version 3, the manifest lists its dependencies, and the levels are as it declares them. A nil declaration
// has none; a SKILL.md that doesn't parse, which skillProblems reports, names none.
func libraryLevels(declaration *rules.Library, found map[string]skills.Skill[[]byte]) (trailguide.SkillLevels, map[string][]string) {
	usedBy := map[string][]string{}
	if declaration == nil {
		return trailguide.SkillLevels{Required: []string{}, Recommended: []string{}, Available: []string{}, Dependencies: []string{}}, usedBy
	}
	if declaration.SchemaVersion < skills.LibraryFileSchemaVersion {
		return declaration.Skills, usedBy
	}
	listed := declaration.Skills.Listed()
	for _, id := range slices.Sorted(maps.Keys(found)) {
		metadata, err := skills.ReadMetadata(found[id].Files[skills.File], id+"/"+skills.File)
		if err != nil {
			continue
		}
		for _, used := range metadata.SkillsUsed {
			source, _, curated := SplitCurated(used)
			if _, declared := declaration.Curated[source]; !curated || !declared || slices.Contains(listed, used) || !skills.ValidSkillCitation(used) {
				continue
			}
			if !slices.Contains(usedBy[used], id) {
				usedBy[used] = append(usedBy[used], id)
			}
		}
	}
	return declaration.Skills.WithDependencies(slices.Sorted(maps.Keys(usedBy))), usedBy
}
