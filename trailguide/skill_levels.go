// Parse a library's skill levels: which of its skills projects that use it must, should, or may install, and which
// install only with the skills that use them.

package trailguide

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/skills"
)

// SkillLevels lists, sorted, the IDs of the skills at each level the manifest names: the library's own skills,
// skills/<name>, and the skills it curates, the name of a source in its sources, a colon, and the skill's ID in that
// source's repository, such as mattpocock:skills/to-spec. Available lists the skills library schema version 2's
// library.skills.offered names; from version 3 on, the manifest has no such list, and every skill of the library's
// own that no level lists is available. Dependencies lists the skills the library has only because its other skills
// use them, which projects install only with those skills: library.skills.dependencies in version 2, and from
// version 3 on, none until WithDependencies adds the curated skills the library's own skills use. Each list is empty,
// never nil, when the manifest names none, and a skill is in at most one list. Whether each own skill exists is
// checked against the library's skills, and whether each curated one exists when a project imports it.
//
// Aliases maps the ID of each curated skill the library offers under a name of its own to that name, such as
// pstack:skills/build to fab-build, which projects install it under unless their own skills.rename names it; it is
// nil when there are none. From library schema version 3 on, skills.aliases gives them, for any curated skill the
// library publishes, whether a level lists it or it reaches projects as a dependency.
type SkillLevels struct {
	Required     []string          `json:"required"`
	Recommended  []string          `json:"recommended"`
	Available    []string          `json:"available"`
	Dependencies []string          `json:"dependencies"`
	Aliases      map[string]string `json:"aliases,omitempty"`
}

// AliasSchemaVersion is the first library schema version whose curated skills can have an alias, in skills.aliases.
const AliasSchemaVersion = 3

// Level returns the level of the library's skill id, required, recommended, or available: the level whose list
// names it, dependency for one Dependencies names, or available, the level of every own skill no list names. A
// curated skill no list names reaches projects only as a dependency; see WithDependencies.
func (l SkillLevels) Level(id string) string {
	switch {
	case slices.Contains(l.Required, id):
		return skills.LevelRequired
	case slices.Contains(l.Recommended, id):
		return skills.LevelRecommended
	case slices.Contains(l.Dependencies, id):
		return skills.LevelDependency
	}
	return skills.LevelAvailable
}

// Field returns the field of the manifest that gives skill id its level, such as library.skills.required, or, for a
// dependency, library.skills.dependencies, which only library schema version 2 has, or else skills.required, the
// first list of library.yaml.
func (l SkillLevels) Field(id string) string {
	switch l.Level(id) {
	case skills.LevelDependency:
		return "library.skills." + skills.Dependencies
	case skills.LevelAvailable:
		return "library.skills." + skills.LegacyAvailable
	}
	return "library.skills." + l.Level(id)
}

// Listed returns, sorted, the IDs of every skill a list names; it is empty, never nil, when they name none.
func (l SkillLevels) Listed() []string {
	listed := append([]string{}, slices.Concat(l.Required, l.Recommended, l.Available, l.Dependencies)...)
	slices.Sort(listed)
	return listed
}

// Curated returns, sorted, the IDs of the curated skills the lists name. Only these curated skills reach projects.
func (l SkillLevels) Curated() []string {
	return slices.DeleteFunc(l.Listed(), func(id string) bool { return !strings.Contains(id, ":") })
}

// WithDependencies returns l with each curated skill of used, the IDs of the skills the library's own skills use,
// that no list names added to Dependencies, so projects install it only with the skills that use it. A library of
// library schema version 3 or later lists no dependencies, so its levels name its curated dependencies only after
// this. used can name own skills, and skills listed already, which it leaves as they are.
func (l SkillLevels) WithDependencies(used []string) SkillLevels {
	listed := l.Listed()
	added := slices.Clone(l.Dependencies)
	for _, id := range used {
		if strings.Contains(id, ":") && !slices.Contains(listed, id) && !slices.Contains(added, id) {
			added = append(added, id)
		}
	}
	slices.Sort(added)
	l.Dependencies = added
	return l
}

// parseSkillLevels validates the skills of a library's manifest at location: an object of the lists skills.ListsFor
// gives for version, required, recommended, offered, and dependencies in library schema version 2, and required and
// recommended from version 3 on, of skill IDs, each listed once, each curated one from one of sources, the names of
// the sources the library declares. A missing object lists none. From AliasSchemaVersion on, it also holds aliases,
// a map from the ID of a curated skill of one of sources to a valid skill name no other skill of the library has,
// and forks, which parseLibraryForks reads. With strict, unknown fields are rejected, and offered and dependencies
// explained, since version 3 has neither; otherwise they're ignored.
func parseSkillLevels(input json.RawMessage, location string, sources []string, strict bool, version int) (SkillLevels, error) {
	result := SkillLevels{Required: []string{}, Recommended: []string{}, Available: []string{}, Dependencies: []string{}}
	if input == nil {
		return result, nil
	}
	fields, err := decode.Object(input, location)
	if err != nil {
		return SkillLevels{}, err
	}
	lists := skills.ListsFor(version)
	if strict {
		known := lists
		if version >= skills.LibraryFileSchemaVersion {
			if err := legacyLists(fields, location); err != nil {
				return SkillLevels{}, err
			}
			known = append(slices.Clone(lists), aliasesKey, "forks")
		}
		if err := decode.KnownFields(fields, known, location); err != nil {
			return SkillLevels{}, err
		}
	}
	seen := map[string]string{}
	for _, level := range lists {
		raw, ok := fields[level]
		if !ok {
			continue
		}
		where := location + "." + level
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return SkillLevels{}, invalid(where, "expected a list of the library's skill IDs, such as [skills/build-feature]")
		}
		ids := []string{}
		for i, item := range items {
			at := fmt.Sprintf("%s[%d]", where, i)
			if len(item) > 0 && item[0] == '{' && version >= AliasSchemaVersion {
				var entry struct{ ID, Alias string }
				if json.Unmarshal(item, &entry) == nil && entry.ID != "" && entry.Alias != "" {
					return SkillLevels{}, invalid(at, fmt.Sprintf("expected a skill ID, not a mapping: list %s here, and give it its alias in skills.%s, as %s: %s", entry.ID, aliasesKey, entry.ID, entry.Alias))
				}
				return SkillLevels{}, invalid(at, "expected a skill ID; give a curated skill's alias in skills."+aliasesKey+", such as {pstack:skills/build: fab-build}")
			}
			id, err := decode.Text(item, at)
			if err != nil {
				return SkillLevels{}, err
			}
			if _, _, curated := strings.Cut(id, ":"); curated {
				if err := validateCuratedSkill(id, at, sources); err != nil {
					return SkillLevels{}, err
				}
			} else if name, authored := strings.CutPrefix(id, skills.Directory+"/"); !authored || !skills.ValidName(name) {
				return SkillLevels{}, invalid(at, "expected the ID of one of the library's skills, skills/<name>, such as skills/build-feature, got "+decode.Quote(id))
			}
			if other, listed := seen[id]; listed {
				switch {
				case other == level:
					return SkillLevels{}, invalid(at, id+" is listed more than once; list each skill once")
				case level == skills.Dependencies:
					return SkillLevels{}, invalid(at, id+" is already "+other+", so projects can choose it; a dependency installs only with the skills that use it, so list it in one place")
				}
				return SkillLevels{}, invalid(at, id+" is already "+other+"; give each skill one level")
			}
			seen[id] = level
			ids = append(ids, id)
		}
		slices.Sort(ids)
		switch level {
		case skills.LevelRequired:
			result.Required = ids
		case skills.LevelRecommended:
			result.Recommended = ids
		case skills.Dependencies:
			result.Dependencies = ids
		default:
			result.Available = ids
		}
	}
	if version >= AliasSchemaVersion {
		if result.Aliases, err = parseAliases(fields[aliasesKey], location+"."+aliasesKey, sources); err != nil {
			return SkillLevels{}, err
		}
	}
	if err := requireDistinctAliases(result, location); err != nil {
		return SkillLevels{}, err
	}
	return result, nil
}

// legacyLists fails, at location, the skills of a library.yaml, when they hold a list of library schema version 2
// that version 3 drops, explaining what takes its place.
func legacyLists(fields map[string]json.RawMessage, location string) error {
	if _, ok := fields[skills.LegacyAvailable]; ok {
		return invalid(location+"."+skills.LegacyAvailable, "library schema version 3 has no offered list: every skill of the library's own that no level lists is available to projects, and a curated skill reaches them when a level lists it or the library's skills use it. Remove offered, and list a curated skill you want projects to choose in recommended")
	}
	if _, ok := fields[skills.Dependencies]; ok {
		return invalid(location+"."+skills.Dependencies, "library schema version 3 has no dependencies list: projects install a curated skill with the library's skills whose "+skills.SkillsUsedKey+" names it. Remove dependencies")
	}
	return nil
}

// aliasesKey is the field of a library's skills, from AliasSchemaVersion on, that gives curated skills their aliases.
const aliasesKey = "aliases"

// parseAliases reads input, the aliases at location of a library's skills: a map from the ID of a curated skill of
// one of sources, the names of the sources the library declares, to the name projects install it under, a valid
// skill name. It returns nil when input is missing or empty. Whether the library publishes each skill is checked
// against its skills, since a curated skill its own skills use reaches projects without a level listing it.
func parseAliases(input json.RawMessage, location string, sources []string) (map[string]string, error) {
	if input == nil {
		return nil, nil
	}
	fields, err := decode.Object(input, location)
	if err != nil {
		return nil, invalid(location, "expected a map from a curated skill's ID to the name projects install it under, such as {pstack:skills/build: fab-build}")
	}
	var aliases map[string]string
	for _, id := range slices.Sorted(maps.Keys(fields)) {
		at := location + "." + id
		if !strings.Contains(id, ":") {
			return nil, invalid(at, "only a curated skill takes an alias; rename the folder of the library's own skill "+id+" to the name you want projects to see")
		}
		if err := validateCuratedSkill(id, at, sources); err != nil {
			return nil, err
		}
		alias, err := decode.Text(fields[id], at)
		if err != nil {
			return nil, err
		}
		if !skills.ValidName(alias) {
			return nil, invalid(at, "expected a skill name of 1 to 64 lowercase letters, digits, and hyphens, such as fab-build, got "+decode.Quote(alias))
		}
		if aliases == nil {
			aliases = map[string]string{}
		}
		aliases[id] = alias
	}
	return aliases, nil
}

// requireDistinctAliases checks, at location, that no alias in levels is another alias's or one of the library's own
// listed skills' name.
func requireDistinctAliases(levels SkillLevels, location string) error {
	names := map[string]string{}
	for _, id := range levels.Listed() {
		if name, own := strings.CutPrefix(id, skills.Directory+"/"); own {
			names[name] = id
		}
	}
	for _, id := range slices.Sorted(maps.Keys(levels.Aliases)) {
		alias := levels.Aliases[id]
		if other, taken := names[alias]; taken {
			return invalid(location, fmt.Sprintf("%s and %s would both install as %s; give one another name", other, id, alias))
		}
		names[alias] = id
	}
	return nil
}

// validateCuratedSkill checks that id, listed at location, names a curated skill: the name of one of sources, a
// colon, and the skill's ID in that source's repository, such as mattpocock:skills/to-spec.
func validateCuratedSkill(id, location string, sources []string) error {
	source, skill, _ := strings.Cut(id, ":")
	if !skills.ValidSourceName(source) {
		return invalid(location, "expected a curated skill as the name of a source in sources, a colon, and the skill's ID in that source's repository, such as mattpocock:skills/to-spec, got "+decode.Quote(id))
	}
	if err := skills.ValidateID(skill, location); err != nil {
		return err
	}
	if !slices.Contains(sources, source) {
		return invalid(location, id+" comes from "+source+", which isn't a source in sources; add sources."+source+" with the repository the skill comes from, and a ref unless the repository publishes library releases")
	}
	return nil
}
