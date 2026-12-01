// Read the skills a library curates from the sources in its manifest, which its skill levels name.

package rules

import (
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/trailguide"
)

// CuratedSource is a source a library's manifest names that it curates skills from: the repository, the ref that
// each project resolves for itself when it updates, and the folder of the repository it takes, if any.
type CuratedSource struct {
	Repository string `json:"repository"`
	// Ref is the zero GitRef when the library follows the repository's newest library release.
	Ref GitRef `json:"ref,omitzero"`
	// Path is the folder of the repository the source takes, which the IDs of its skills start from, or empty for
	// the whole repository.
	Path string `json:"path,omitempty"`
	// Manifest is the repository path of the library's manifest that declares the source, which advice on its ref
	// names, or empty for .trailguide/config.yaml, the manifest of library schema version 2.
	Manifest string `json:"-"`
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
		result[name] = CuratedSource{Repository: sources[index].Repository, Ref: sources[index].Ref, Path: sources[index].Path}
	}
	return result
}
