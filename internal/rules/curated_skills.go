// Read the skills a library curates from the sources in its manifest, which its skill levels name.

package rules

import (
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/trailguide"
)

// CuratedSource is a source a library's manifest names that it curates skills from: the repository and the ref
// that each project resolves for itself when it updates.
type CuratedSource struct {
	Repository string `json:"repository"`
	// Ref is the zero GitRef when the library follows the repository's newest library release.
	Ref GitRef `json:"ref,omitzero"`
}

// curatedSources returns, by name, the sources of sources that the library's skills curate from, or nil when they
// curate from none.
func curatedSources(levels trailguide.SkillLevels, sources []Source) map[string]CuratedSource {
	if len(levels.Curated()) == 0 {
		return nil
	}
	result := map[string]CuratedSource{}
	for _, id := range levels.Curated() {
		name, _, _ := strings.Cut(id, ":")
		index := slices.IndexFunc(sources, func(source Source) bool { return source.Name == name })
		result[name] = CuratedSource{Repository: sources[index].Repository, Ref: sources[index].Ref}
	}
	return result
}
