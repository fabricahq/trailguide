// Split a library's configuration in two for library schema version 3: the library.yaml that publishes the library,
// and the configuration a project reads.

package rules

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/skills"
)

// SplitLibrary is a library's configuration split for library schema version 3: Library is the library.yaml that
// publishes it, Configuration the configuration without what Library took, moved to configuration schema version 3,
// or nil when nothing a project reads is left in it, and Notes, each a change in what projects get that the author
// should review, such as a curated skill the library offered, which schema 3 has no level for.
type SplitLibrary struct {
	Library       []byte
	Configuration []byte
	Notes         []string
}

// SplitLibraryConfiguration splits input, a configuration whose library section declares library schema version 2,
// or 3 as Trail Guide wrote it before library.yaml, as SplitLibrary describes. library.yaml takes the section's name
// and license, moving a license path in .trailguide/assets/ to rules/assets/, minTrailguideVersion, the repository
// and ref of each source the library's
// skills curate from or fork, and the skill levels: required and recommended as they are, with an alias an entry
// gives moved to skills.aliases, and each fork, as skills.forks of the library's own skill, from the source's
// skill. Schema 3 drops the offered and dependencies lists: the library's own skills no level lists are available
// to projects, its curated dependencies follow from what its skills use, and each curated skill it only offered, or
// own skill it listed as a dependency, gets a note. A curated or forked source with nothing else a project selects
// leaves the configuration, which moves to schema version 3 and keeps its own minTrailguideVersion, unless running is a
// newer release, which raises it, since older releases can't read version 3. library.yaml's minTrailguideVersion is running,
// the Trail Guide that splits it, when that's a release, since an older one can't read library.yaml; a development or
// prerelease build leaves it out, so the library's check workflow installs the latest release. It fails when input
// has no library section, or declares another version.
func SplitLibraryConfiguration(input []byte, running string) (SplitLibrary, error) {
	document, _, err := decode.YAML(input, librarytree.Manifest)
	if err != nil {
		return SplitLibrary{}, err
	}
	top := document.Content[0]
	section := mappingValue(top, "library")
	if section == nil {
		return SplitLibrary{}, invalid("library", "the configuration has no library section to move to "+librarytree.LibraryFile)
	}
	version := mappingValue(section, "schemaVersion")
	if version == nil || (version.Value != "2" && version.Value != "3") {
		return SplitLibrary{}, invalid("library.schemaVersion", "expected library schema version 2 or 3, a version whose manifest is the library section")
	}
	// The split moves only the fields it knows, so a misspelled or invalid one fails here instead of being dropped.
	if err := validateLibraryConfiguration(input, version.Value == "3"); err != nil {
		return SplitLibrary{}, err
	}
	sources := mappingValue(top, "sources")
	var split SplitLibrary
	curated := map[string]bool{}
	levels := mapping()
	aliases := map[string]string{}
	// required holds the curated skills the library requires, which the repository installed as a project too.
	var required []string
	skillFields := mappingValue(section, "skills")
	for _, level := range []string{skills.LevelRequired, skills.LevelRecommended, skills.LegacyAvailable, skills.Dependencies} {
		list := mappingValue(skillFields, level)
		if list == nil {
			continue
		}
		kept := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, entry := range list.Content {
			id, alias := entry.Value, ""
			if entry.Kind == yaml.MappingNode {
				if node := mappingValue(entry, "id"); node != nil {
					id = node.Value
				}
				if node := mappingValue(entry, "alias"); node != nil {
					alias = node.Value
				}
			}
			source, _, isCurated := strings.Cut(id, ":")
			if isCurated {
				curated[source] = true
			}
			if level == skills.LevelRequired && isCurated {
				required = append(required, id)
			}
			switch {
			case level == skills.LevelRequired || level == skills.LevelRecommended:
				kept.Content = append(kept.Content, textNode(id))
			case level == skills.LegacyAvailable && isCurated:
				dropped := ""
				if alias != "" {
					// library check fails on an alias for a skill the library doesn't publish.
					dropped, alias = fmt.Sprintf(", and give it back its alias, %s, in skills.aliases", alias), ""
				}
				split.Notes = append(split.Notes, fmt.Sprintf("library.skills.offered listed %s, but library schema 3 has no offered level: projects get a curated skill when a level lists it or a skill of the library uses it. To keep offering it, list it in skills.recommended in %s%s", id, librarytree.LibraryFile, dropped))
			case level == skills.Dependencies && !isCurated:
				split.Notes = append(split.Notes, fmt.Sprintf("library.skills.dependencies listed %s, the library's own skill, which library schema 3 makes available to projects, like every skill of the library's own that no level lists", id))
			}
			if alias != "" && isCurated {
				aliases[id] = alias
			}
		}
		if len(kept.Content) > 0 {
			levels.Content = append(levels.Content, textNode(level), kept)
		}
	}
	if len(aliases) > 0 {
		node := mapping()
		for _, id := range slices.Sorted(maps.Keys(aliases)) {
			node.Content = append(node.Content, textNode(id), textNode(aliases[id]))
		}
		levels.Content = append(levels.Content, textNode("aliases"), node)
	}
	forks := map[string]*yaml.Node{}
	if sources != nil {
		for i := 0; i+1 < len(sources.Content); i += 2 {
			name, source := sources.Content[i].Value, sources.Content[i+1]
			declared := mappingValue(mappingValue(source, "skills"), "forks")
			if declared == nil {
				continue
			}
			curated[name] = true
			for j := 0; j+1 < len(declared.Content); j += 2 {
				skill, fork := declared.Content[j].Value, declared.Content[j+1]
				as := mappingValue(fork, "as")
				if as == nil {
					return SplitLibrary{}, invalid("sources."+name+".skills.forks."+skill+".as", "expected the ID of the library's skill that forks it")
				}
				node := mapping(textNode("from"), textNode(name+":"+skill))
				for _, field := range []string{"basedOn", "reason"} {
					if value := mappingValue(fork, field); value != nil {
						node.Content = append(node.Content, textNode(field), value)
					}
				}
				forks[as.Value] = node
			}
		}
	}
	if len(forks) > 0 {
		node := mapping()
		for _, id := range slices.Sorted(maps.Keys(forks)) {
			node.Content = append(node.Content, textNode(id), forks[id])
		}
		levels.Content = append(levels.Content, textNode("forks"), node)
	}
	library := mapping(textNode("schemaVersion"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(skills.LibraryFileSchemaVersion)})
	if release, ok := ReleaseVersion(running); ok {
		library.Content = append(library.Content, textNode(MinimumVersionField), textNode(release.String()))
	}
	for _, field := range []string{"name", "license"} {
		if value := mappingValue(section, field); value != nil {
			library.Content = append(library.Content, keyOf(section, field), value)
		}
	}
	moveLicensePaths(mappingValue(section, "license"))
	if len(curated) > 0 {
		node := mapping()
		for _, name := range slices.Sorted(maps.Keys(curated)) {
			source := mappingValue(sources, name)
			if source == nil {
				return SplitLibrary{}, invalid("sources", "the library curates skills from "+name+", which isn't a source; add it with its repository")
			}
			declared := mapping()
			for _, field := range []string{"repository", "ref"} {
				if value := mappingValue(source, field); value != nil {
					declared.Content = append(declared.Content, textNode(field), value)
				}
			}
			node.Content = append(node.Content, textNode(name), declared)
		}
		library.Content = append(library.Content, textNode("sources"), node)
	}
	if len(levels.Content) > 0 {
		key := keyOf(section, "skills")
		if key == nil {
			key = textNode("skills")
		}
		library.Content = append(library.Content, key, levels)
	}
	if split.Library, err = encodeYAML(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{library}}); err != nil {
		return SplitLibrary{}, err
	}
	if _, err := ParseLibraryFile(split.Library, librarytree.LibraryFile); err != nil {
		return SplitLibrary{}, err
	}
	removeKey(top, "library")
	for _, name := range slices.Sorted(maps.Keys(curated)) {
		source := mappingValue(sources, name)
		sourceSkills := mappingValue(source, "skills")
		declared := mappingValue(sourceSkills, "forks")
		removeKey(sourceSkills, "forks")
		if sourceSkills != nil && len(sourceSkills.Content) == 0 {
			removeKey(source, "skills")
		}
		if onlyAddress(source) {
			removeKey(sources, name)
		} else if declared != nil && sourceSkills != nil && len(sourceSkills.Content) > 0 {
			// The source still selects skills the repository installs as a project, which no longer reads the
			// library's forks, so each forked skill is excluded instead, as the fork kept it out before.
			excludeForkedSkills(sourceSkills, name, declared, &split)
		}
	}
	for _, id := range required {
		name, skill, _ := strings.Cut(id, ":")
		if include := mappingValue(mappingValue(mappingValue(sources, name), "skills"), "include"); include != nil && slices.ContainsFunc(include.Content, func(entry *yaml.Node) bool { return entry.Value == skill || entry.Value == "*" }) {
			continue
		}
		split.Notes = append(split.Notes, fmt.Sprintf("this repository installed %s because the library requires it, but a project's configuration doesn't read %s, so the next project sync removes it from this repository's agents; to keep it, include it from its source in %s", id, librarytree.LibraryFile, librarytree.Manifest))
	}
	if !projectSettings(top) {
		return split, nil
	}
	remaining, err := encodeConfiguration(document)
	if err != nil {
		return SplitLibrary{}, err
	}
	// Without its library section, the configuration is a project's, which reads version 3 only.
	if split.Configuration, err = MigrateConfiguration(remaining); err != nil {
		return SplitLibrary{}, err
	}
	// Releases before configuration version 3 can't read it, so a release raises the configuration's minimum, as
	// project migrate does, and they refuse it with upgrade-required instead.
	release, ok := ReleaseVersion(running)
	if current, set := MinimumVersion(split.Configuration); !ok || set && current.Compare(release) >= 0 {
		return split, nil
	}
	if split.Configuration, err = SetConfigurationMinimumVersion(split.Configuration, release); err != nil {
		return SplitLibrary{}, err
	}
	split.Notes = append(split.Notes, fmt.Sprintf("%s moves to configuration schema version %d, which older releases can't read, so its minTrailguideVersion is now %s", librarytree.Manifest, CurrentSchema, release))
	return split, nil
}

// validateLibraryConfiguration validates input, a configuration with a library section, as ParseConfigurationYAML
// does. A section of library schema version 3, which Trail Guide reads only from library.yaml now, is checked for
// fields the split doesn't know instead, and the rest of the configuration as ParseConfigurationYAML checks it.
func validateLibraryConfiguration(input []byte, three bool) error {
	if !three {
		_, err := ParseConfigurationYAML(input)
		return err
	}
	document, _, err := decode.YAML(input, librarytree.Manifest)
	if err != nil {
		return err
	}
	top := document.Content[0]
	known := map[string][]string{"library": {"schemaVersion", "name", "license", "skills"}, "library.skills": {skills.LevelRequired, skills.LevelRecommended, skills.LegacyAvailable, skills.Dependencies}}
	section := mappingValue(top, "library")
	for _, field := range []string{"library", "library.skills"} {
		node := section
		if field == "library.skills" {
			node = mappingValue(section, "skills")
		}
		if node == nil {
			continue
		}
		if node.Kind != yaml.MappingNode {
			return invalid(field, "expected an object")
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			if !slices.Contains(known[field], node.Content[i].Value) {
				return invalid(field+"."+node.Content[i].Value, "unknown field")
			}
		}
	}
	for _, level := range known["library.skills"] {
		list := mappingValue(mappingValue(section, "skills"), level)
		if list == nil {
			continue
		}
		if list.Kind != yaml.SequenceNode {
			return invalid("library.skills."+level, "expected a list of skill IDs")
		}
		for _, entry := range list.Content {
			switch {
			case entry.Kind == yaml.ScalarNode:
			case entry.Kind == yaml.MappingNode && mappingValue(entry, "id") != nil && len(entry.Content) <= 4 && (len(entry.Content) == 2 || mappingValue(entry, "alias") != nil):
			default:
				return invalid("library.skills."+level, "expected skill IDs, or entries with an id and an alias")
			}
		}
	}
	removeKey(top, "library")
	rest, err := encodeYAML(document)
	if err != nil {
		return err
	}
	_, err = ParseConfigurationYAML(rest)
	return err
}

// excludeForkedSkills adds to sourceSkills, the skills of the configuration's source name, an exclude entry for each
// skill of forks, a schema 2 source's skills.forks, with a note for each.
func excludeForkedSkills(sourceSkills *yaml.Node, name string, forks *yaml.Node, split *SplitLibrary) {
	exclude := mappingValue(sourceSkills, "exclude")
	if exclude == nil {
		exclude = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		sourceSkills.Content = append(sourceSkills.Content, textNode("exclude"), exclude)
	}
	exclude.Style = 0
	for j := 0; j+1 < len(forks.Content); j += 2 {
		skill, fork := forks.Content[j].Value, forks.Content[j+1]
		as := mappingValue(fork, "as").Value
		reason := "The library publishes its fork, " + as + ", in its place."
		if given := mappingValue(fork, "reason"); given != nil && given.Value != "" {
			reason = given.Value
		}
		exclude.Content = append(exclude.Content, mapping(textNode("id"), textNode(skill), textNode("reason"), textNode(reason)))
		split.Notes = append(split.Notes, fmt.Sprintf("sources.%s.skills.forks forked %s as %s, which moved to skills.forks in %s; %s now excludes %s in skills.exclude, so this repository still doesn't install it", name, skill, as, librarytree.LibraryFile, librarytree.Manifest, QualifiedID(name, skill)))
	}
}

// moveLicensePaths rewrites each path of license, a library section's license, in .trailguide/assets/ to the same
// file in rules/assets/, where library schema version 3 keeps shared assets.
func moveLicensePaths(license *yaml.Node) {
	nested, root := librarytree.NestedLayout.AssetsFolder()+"/", librarytree.RootLayout.AssetsFolder()+"/"
	paths := []*yaml.Node{mappingValue(license, "file")}
	if notices := mappingValue(license, "notices"); notices != nil {
		paths = append(paths, notices.Content...)
	}
	for _, node := range paths {
		if node != nil && node.Kind == yaml.ScalarNode && strings.HasPrefix(node.Value, nested) {
			node.Value = root + strings.TrimPrefix(node.Value, nested)
		}
	}
}

// onlyAddress reports whether source, a configuration's source, says only where the source is, its repository and
// ref, so it selects nothing a project installs beyond its library's required skills.
func onlyAddress(source *yaml.Node) bool {
	for i := 0; i+1 < len(source.Content); i += 2 {
		if key := source.Content[i].Value; key != "repository" && key != "ref" {
			return false
		}
	}
	return true
}

// projectSettings reports whether top, a configuration's top-level mapping, holds anything a project reads besides
// its schema version and minimum Trail Guide version: a source, skill targets, or manageAgentsFile.
func projectSettings(top *yaml.Node) bool {
	for i := 0; i+1 < len(top.Content); i += 2 {
		key, value := top.Content[i].Value, top.Content[i+1]
		switch {
		case key == "schemaVersion" || key == "minTrailguideVersion":
		case key == "sources" && len(value.Content) == 0:
		default:
			return true
		}
	}
	return false
}

// keyOf returns the node of key in mapping, which holds the comments written above and beside it, or nil when
// mapping lacks it.
func keyOf(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i]
		}
	}
	return nil
}

// mapping returns a block mapping of content, alternating keys and values.
func mapping(content ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: content}
}
