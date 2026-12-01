// Read a library's manifest, strictly as its author's configuration or as its consumers read what it publishes, and
// give the canonical form of what it publishes.

package rules

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// Library is a library's manifest, which makes the repository a library, with the sources its skills curate from.
type Library struct {
	trailguide.Library
	// Curated maps the name of each source that Skills curates from to its repository and parsed ref, in place of
	// the embedded Library's; it is nil when the library curates nothing.
	Curated map[string]CuratedSource `json:"curated,omitempty"`
}

// ProjectLevels returns the levels projects get from the library, as trailguide.Library.ProjectLevels gives them for
// used, with the curated sources Curated declares.
func (l Library) ProjectLevels(used []string) trailguide.SkillLevels {
	declared := l.Library
	declared.Curated = map[string]trailguide.CuratedSource{}
	for name, source := range l.Curated {
		declared.Curated[name] = trailguide.CuratedSource{Repository: source.Repository, Path: source.Path}
	}
	return declared.ProjectLevels(used)
}

// ParseLibraryManifest validates text, a library's whole .trailguide/config.yaml, as ParseConfiguration does, for
// the library's author, and returns its library section, or nil when the configuration has none, which means the
// repository isn't a library. Unlike ParsePublishedManifest, which reads what a library publishes as its consumers
// do, it rejects a configuration whose other fields are invalid, and unknown fields in the library section. Errors
// prefix their location with location, such as team/config.yaml. It checks syntax only; callers read the declared
// files themselves.
func ParseLibraryManifest(text []byte, location string) (*Library, error) {
	if !utf8.Valid(text) {
		return nil, invalid(location, "expected UTF-8 text")
	}
	_, data, err := decode.YAML(text, location)
	if err != nil {
		return nil, err
	}
	config, err := ParseConfiguration(data)
	var validation errs.ValidationError
	if errors.As(err, &validation) {
		return nil, invalid(location+": "+validation.ValidationLocation(), validation.ValidationProblem())
	}
	var unsupported *trailguide.UnsupportedLibrarySchemaError
	if errors.As(err, &unsupported) {
		return nil, &trailguide.UnsupportedLibrarySchemaError{Location: location + ": " + unsupported.Location, SchemaVersion: unsupported.SchemaVersion, Supported: unsupported.Supported}
	}
	if err != nil {
		return nil, err
	}
	return config.Library, nil
}

// ParseLibraryFile validates text, a library's .trailguide/library.yaml at location, as trailguide.CheckLibraryFile
// does, for the library's author, and returns its manifest with each source's ref parsed.
func ParseLibraryFile(text []byte, location string) (*Library, error) {
	parsed, err := trailguide.CheckLibraryFile(text, location)
	if err != nil {
		return nil, err
	}
	_, data, err := decode.YAML(text, location)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if _, err := parseMinimumVersion(fields[MinimumVersionField]); err != nil {
		var validation errs.ValidationError
		if errors.As(err, &validation) {
			return nil, invalid(location+": "+validation.ValidationLocation(), validation.ValidationProblem())
		}
		return nil, err
	}
	return withParsedRefs(parsed, location, librarytree.RepositoryPath(librarytree.LibraryFile))
}

// ParseAuthoredManifest validates text, a library's manifest, as its author's tools do: library.yaml with
// ParseLibraryFile, or else a configuration with ParseLibraryManifest, whose result is nil when the configuration has
// no library section. librarytree.ManifestName tells the two apart, and location names the file, such as
// .trailguide/config.yaml, for a configuration; library.yaml's errors name .trailguide/library.yaml.
func ParseAuthoredManifest(text []byte, location string) (*Library, error) {
	if librarytree.ManifestName(text) == librarytree.LibraryFile {
		return ParseLibraryFile(text, librarytree.RepositoryPath(librarytree.LibraryFile))
	}
	return ParseLibraryManifest(text, location)
}

// ParseLibraryConfiguration validates text, a library's manifest, which librarytree.ManifestName tells library.yaml
// from a configuration, as its author's tools do, and returns it as a configuration whose Library is the manifest
// and whose Sources are the sources the library declares, with each source's forks keyed by the ID of the forked
// skill, as a project's configuration records them, so the library's commands read forks the same way in every
// library schema version. For library.yaml, the sources have only a name, repository, ref, and forks; for a
// configuration, it's ParseConfigurationYAML's result, whose Library is nil when the repository isn't a library.
func ParseLibraryConfiguration(text []byte) (Configuration, error) {
	if librarytree.ManifestName(text) != librarytree.LibraryFile {
		return ParseConfigurationYAML(text)
	}
	location := librarytree.RepositoryPath(librarytree.LibraryFile)
	library, err := ParseLibraryFile(text, location)
	if err != nil {
		return Configuration{}, err
	}
	result := Configuration{Sources: []Source{}, SkillTargets: []string{}, Library: library}
	for _, sourceName := range slices.Sorted(maps.Keys(library.Curated)) {
		declared := library.Curated[sourceName]
		source := Source{Name: sourceName, Repository: declared.Repository, Ref: declared.Ref, Path: declared.Path, Groups: GroupSelection{}, Rules: []string{}, Pins: map[string]Pin{}, Exclude: map[string]Exclusion{}, Skills: []string{}, SkillUses: map[string][]string{}, SkillExclude: map[string]SkillExclusion{}, SkillForks: map[string]SkillFork{}, SkillExcludeLevels: map[string]string{}}
		for id, fork := range library.Forks {
			from, skill, _ := strings.Cut(fork.From, ":")
			if from != sourceName {
				continue
			}
			forked := SkillFork{As: id, Reason: fork.Reason}
			if fork.BasedOn != "" {
				if forked.BasedOn, err = ParseGitRef(fork.BasedOn, location+": skills.forks."+id+".basedOn"); err != nil {
					return Configuration{}, err
				}
			}
			source.SkillForks[skill] = forked
		}
		result.Sources = append(result.Sources, source)
	}
	return result, nil
}

// withParsedRefs returns parsed, a manifest that trailguide's parsers validated at location, with each of its
// sources' refs parsed, and manifest, the repository path of the manifest, recorded on each.
func withParsedRefs(parsed *trailguide.Library, location, manifest string) (*Library, error) {
	result := &Library{Library: *parsed}
	result.Library.Curated = nil
	for name, source := range parsed.Curated {
		if result.Curated == nil {
			result.Curated = map[string]CuratedSource{}
		}
		curated := CuratedSource{Repository: source.Repository, Path: source.Path, Manifest: manifest}
		if source.Ref != "" {
			var err error
			// trailguide's parsers validated the ref with the same parser.
			if curated.Ref, err = ParseGitRef(source.Ref, location+": sources."+name+".ref"); err != nil {
				return nil, err
			}
		}
		result.Curated[name] = curated
	}
	return result, nil
}

// ParsePublishedManifest reads text, a library's manifest at library path name or a snapshot's copy of what it
// publishes, at location, as the library's consumers do: library.yaml with trailguide.ParseLibraryFile, or, for a
// library of library schema version 2, its .trailguide/config.yaml with trailguide.ParseLibraryManifest, only the
// library section and the repository and ref of each source it curates from, ignoring the configuration's
// schemaVersion and project
// settings. It returns nil for a configuration without a library section, and fails with a validation error or a
// *trailguide.UnsupportedLibrarySchemaError.
func ParsePublishedManifest(name string, text []byte, location string) (*Library, error) {
	parse := trailguide.ParseLibraryManifest
	if name == librarytree.LibraryFile {
		parse = trailguide.ParseLibraryFile
	}
	parsed, err := parse(text, location)
	if err != nil || parsed == nil {
		return nil, err
	}
	return withParsedRefs(parsed, location, librarytree.RepositoryPath(name))
}

// PublishedManifest returns what a library publishes of text, its manifest at library path name and location, when
// it validates as ParsePublishedManifest reads it: for library.yaml, the file as canonical JSON, with sorted object
// keys and without minTrailguideVersion, and for a configuration, the canonical manifest PublishedManifestOf gives, so the configuration's project
// settings stay in the repository. Comments and formatting stay in the repository either way. It returns nil for a
// configuration without a library section.
func PublishedManifest(name string, text []byte, location string) ([]byte, error) {
	declaration, err := ParsePublishedManifest(name, text, location)
	if err != nil || declaration == nil {
		return nil, err
	}
	_, data, err := decode.YAML(text, location)
	if err != nil {
		return nil, err
	}
	if name == librarytree.LibraryFile {
		var value map[string]any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		// The oldest Trail Guide its author's tools may use is no part of what the library publishes.
		delete(value, MinimumVersionField)
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return append(encoded, '\n'), nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	return PublishedManifestOf(fields["library"], fields["sources"])
}

// PublishedManifestOf returns the canonical manifest of a library section and its configuration's sources, both
// given as JSON, without validating them: JSON with sorted object keys, holding the section as written and, under
// sources, the repository and ref of each source the section's skills curate from, which projects resolve for
// themselves. Two configurations that publish the same contract give the same bytes, whatever their project settings.
func PublishedManifestOf(section, sources json.RawMessage) ([]byte, error) {
	var value any
	if err := json.Unmarshal(section, &value); err != nil {
		return nil, err
	}
	var declared map[string]map[string]any
	_ = json.Unmarshal(sources, &declared)
	published := map[string]any{}
	for _, name := range skills.CuratedSources(section) {
		source := map[string]any{"repository": declared[name]["repository"]}
		if ref, ok := declared[name]["ref"]; ok {
			source["ref"] = ref
		}
		published[name] = source
	}
	encoded, err := json.Marshal(map[string]any{"sources": published, "library": value})
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

// parseLibrary validates a configuration's library section strictly, as trailguide.ParseLibrarySection does, whose
// curated skills must curate from sources, the configuration's sources.
func parseLibrary(input json.RawMessage, sources []Source) (*Library, error) {
	names := []string{}
	for _, source := range sources {
		names = append(names, source.Name)
	}
	section, err := trailguide.ParseLibrarySection(input, names, "library")
	if err != nil {
		return nil, err
	}
	return &Library{Library: *section, Curated: curatedSources(section.Skills, sources)}, nil
}

// LicensePaths returns unique retained library paths in UTF-16 code-unit order without modifying the declaration.
func LicensePaths(license *trailguide.LicenseDeclaration) []string {
	paths := []string{}
	seen := make(map[string]bool)
	if license != nil {
		for _, list := range [][]string{license.Files, license.AttributionFiles} {
			for _, path := range list {
				if !seen[path] {
					paths = append(paths, path)
					seen[path] = true
				}
			}
		}
	}
	slices.SortFunc(paths, compareText)
	return paths
}

// compareText matches the pinned reference's deterministic UTF-16 ordering for Unicode paths.
func compareText(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

// Field returns the field of the library's manifest that gives skill id its level, as SkillLevels.Field names it in
// library schema version 2, such as library.skills.required, and without its library. prefix from version 3 on,
// whose levels are top-level in library.yaml, such as skills.required.
func (l *Library) Field(id string) string {
	field := l.Skills.Field(id)
	if l.SchemaVersion >= skills.LibraryFileSchemaVersion {
		return strings.TrimPrefix(field, "library.")
	}
	return field
}
