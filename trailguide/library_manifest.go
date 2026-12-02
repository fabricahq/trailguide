// Parse a library's manifest, as its consumers and its author read it: its .trailguide/library.yaml, or, in library
// schema version 2, the library section of its configuration and the sources it curates from.

package trailguide

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/gitsource"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/skills"
)

// LibrarySchemaVersion is the newest library schema version this version of Trailguide reads, and the one it writes,
// which every library declares in its manifest's library.schemaVersion. The library schema covers everything a
// library publishes: the manifest, the repository and ref of each source it curates from, rule files, group metadata,
// and the library's layout. Version 2 added library.name and keeps each skill in the folder of its origin, as
// .trailguide/skills/<origin>/<name>/. Version 3 moves a library's rules to rules/ at the repository root, its shared
// rule assets to rules/assets/, and the skills it publishes to skills/dist/<name>/, built from their sources in
// skills/src/, and lets a curated skill's entry in library.skills name the alias projects install it under. Release
// records have their own schema version, ReleaseRecordSchemaVersion.
//
// Consumers ignore fields they don't know in the manifest, so a later Trailguide can add a field without a new
// schema version when ignoring it keeps every reader correct. A change that readers must interpret, even an optional
// field, needs a new schema version.
const LibrarySchemaVersion = 3

// OldestLibrarySchemaVersion is the oldest library schema version this version of Trailguide reads. Every version
// from it to LibrarySchemaVersion is readable.
const OldestLibrarySchemaVersion = 2

// Library is a library's manifest, which makes the repository a library: its .trailguide/library.yaml, or, in library
// schema version 2, the library section of its configuration and the sources its skills curate from.
type Library struct {
	// SchemaVersion is the library schema version the manifest declares, from OldestLibrarySchemaVersion to
	// LibrarySchemaVersion, which decides where the library keeps its files, as Library.RepositoryPath places them
	// and, for its skills, package skillcatalog does.
	SchemaVersion int `json:"schemaVersion"`
	// Name is the library's name. In library schema version 2, it names the folder of its own skills,
	// .trailguide/skills/<name>/. It is a source name: a lowercase letter, then lowercase letters, digits, and
	// hyphens. A project that uses the library names its source for itself, so the two can differ.
	Name string `json:"name"`
	// License is nil when the library declares no license.
	License *LicenseDeclaration `json:"license"`
	// Skills holds the levels the library gives its skills, its own and those it curates.
	Skills SkillLevels `json:"skills"`
	// Curated maps the name of each source the library's skills can curate from to the repository and ref the
	// library declares for it: in library schema version 2, each source that Skills curates from, and from version 3
	// on, every source library.yaml declares, since the library's own skills can use a curated skill no level lists.
	// It is nil when there are none, and ParseLibrarySection, which reads no sources, leaves it nil.
	Curated map[string]CuratedSource `json:"curated,omitempty"`
	// Forks maps the ID of each skill of the library's own that is a fork, skills/<name>, to where it comes from, as
	// library.yaml's skills.forks records it from library schema version 3 on. It is nil when there are none, and
	// in version 2, whose forks are part of the library's configuration as a project, not of its manifest.
	Forks map[string]LibraryFork `json:"forks,omitempty"`
	// OverviewPages is how the library treats overview pages, library.yaml's skills.overviewPages from library
	// schema version 3 on: OverviewPagesRequired, OverviewPagesOptional, or OverviewPagesOff. It is
	// OverviewPagesOptional when the manifest doesn't say, and in library schema version 2, which has no overview
	// pages. It is the author's policy for library check and library add skill; catalogs show whatever pages a
	// library has, so it isn't part of the manifest's JSON.
	OverviewPages string `json:"-"`
}

// The values of skills.overviewPages in library.yaml.
const (
	// OverviewPagesRequired makes library check fail for each skill and stack without an overview page, and has
	// library add skill write a starter page.
	OverviewPagesRequired = "required"
	// OverviewPagesOptional, the default, has library check note each skill and stack without an overview page.
	OverviewPagesOptional = "optional"
	// OverviewPagesOff has library check and library add skill say nothing about missing overview pages.
	OverviewPagesOff = "off"
)

// ProjectLevels returns the levels projects get from the library, given used, the IDs its own skills name in
// trailguide-skills-used. In library schema version 2, they are the levels the manifest lists. From version 3 on, the
// manifest lists no dependencies: each curated skill of used, from a source the library declares, that no level lists
// and no skill in Forks forks, is added to Dependencies, so projects install it only with the skills that use it. A
// forked skill isn't one, since projects get the fork in its place; library check fails when a skill names one.
func (l Library) ProjectLevels(used []string) SkillLevels {
	if l.SchemaVersion < AliasSchemaVersion {
		return l.Skills
	}
	forked := map[string]bool{}
	for _, fork := range l.Forks {
		forked[fork.From] = true
	}
	dependencies := []string{}
	for _, id := range used {
		source, _, curated := strings.Cut(id, ":")
		if _, declared := l.Curated[source]; curated && declared && !forked[id] {
			dependencies = append(dependencies, id)
		}
	}
	return l.Skills.withDependencies(dependencies)
}

// LibraryFork records where a skill of a library's own came from: a skill of one of the sources the library declares.
type LibraryFork struct {
	// From is the forked skill, the name of a source in the library's sources, a colon, and the skill's ID in that
	// source's repository, such as pstack:skills/build, as curated skills are named.
	From string `json:"from"`
	// BasedOn is the full commit SHA of the source's repository, or, for a skill the source's library curates, of
	// the repository it curates the skill from, whose copy the fork was made from, or empty when the library doesn't
	// record one, such as for a fork rewritten from scratch.
	BasedOn string `json:"basedOn,omitempty"`
	// Reason says why the library publishes its own skill in place of the source's.
	Reason string `json:"reason"`
}

// CuratedSource is a source a library curates skills from, as its configuration's sources declare it: the
// repository as written, and the ref, which is empty when the library follows the repository's library releases.
// Each project resolves the ref for itself.
type CuratedSource struct {
	Repository string `json:"repository"`
	Ref        string `json:"ref,omitempty"`
	// Path is the folder of the repository the source takes, which the IDs of its skills start from, or empty for
	// the whole repository. A source with a path has a branch, tag, or commit ref, since library releases tag a
	// whole repository.
	Path string `json:"path,omitempty"`
}

// LicenseDeclaration records authored terms and paths, without interpreting legal meaning.
// A nil SPDXExpression means the library declared a file but no SPDX identifier. Files and AttributionFiles hold
// library paths, which are the declared paths except for shared rule assets: a declared rules/assets/NOTICE.md in
// library schema version 3, or .trailguide/assets/NOTICE.md in version 2, is assets/NOTICE.md.
type LicenseDeclaration struct {
	SPDXExpression   *string  `json:"spdxExpression"`
	Files            []string `json:"files"`
	AttributionFiles []string `json:"attributionFiles"`
}

// UnsupportedLibrarySchemaError reports a library whose library.schemaVersion is a schema version this version of
// Trailguide doesn't read. Check for it with errors.As. A missing or malformed schemaVersion is a *ValidationError
// instead.
type UnsupportedLibrarySchemaError struct {
	// Location is the manifest's schemaVersion field, such as acme/rules/.trailguide/config.yaml: library.schemaVersion.
	Location string
	// SchemaVersion is the schema version the library declares.
	SchemaVersion int
	// Supported is the newest schema version this version reads, LibrarySchemaVersion. It reads every version from
	// OldestLibrarySchemaVersion to Supported.
	Supported int
}

// Error names both schema versions and says what to upgrade.
func (e *UnsupportedLibrarySchemaError) Error() string {
	advice := "upgrade Trailguide, or the tool that reads the library, to a version that reads library schema version " + strconv.Itoa(e.SchemaVersion)
	if e.SchemaVersion < e.Supported {
		advice = "the library must move to library schema version " + strconv.Itoa(e.Supported) + " and publish a new library release"
	}
	reads := "only library schema version " + strconv.Itoa(e.Supported)
	if OldestLibrarySchemaVersion < e.Supported {
		reads = "library schema versions " + strconv.Itoa(OldestLibrarySchemaVersion) + " to " + strconv.Itoa(e.Supported)
	}
	return e.Location + ": the library uses library schema version " + strconv.Itoa(e.SchemaVersion) + ", but this version reads " + reads + "; " + advice
}

// ParseLibraryManifest parses text, a library's whole .trailguide/config.yaml at the location that names it in
// errors, such as acme/rules/.trailguide/config.yaml, as a library's consumers read it, and returns what the library
// publishes, or nil when the configuration has no library section, which means the repository isn't a library. A
// library keeps its manifest in its configuration only in library schema version 2; from version 3 on, it keeps it
// in .trailguide/library.yaml, which ParseLibraryFile reads, and a library section of a later version fails. Read
// library.yaml when the repository has one, and the configuration otherwise.
//
// It reads only the library's published contract. The text must be one YAML mapping, without anchors, aliases,
// explicit tags, or duplicate keys. The library section must declare schemaVersion first: a missing or malformed
// one is a *ValidationError, and a version outside OldestLibrarySchemaVersion to LibrarySchemaVersion is an
// *UnsupportedLibrarySchemaError. The section
// must then be valid, as ParseLibrarySection requires, except that fields it doesn't know are ignored. For each
// source its skills curate from, sources must declare a valid repository and, optionally, a valid ref; two curated
// sources can't name one repository. It ignores schemaVersion, the other sources, the curated sources' other fields,
// and every other field, which configure the repository as a project, so a library is readable whatever its project
// settings. It checks syntax only; callers read the declared license and notice files themselves.
func ParseLibraryManifest(text []byte, location string) (*Library, error) {
	library, err := parseManifest(text, location)
	return library, translate(err)
}

// parseManifest is ParseLibraryManifest with the errors of internal packages untranslated.
func parseManifest(text []byte, location string) (*Library, error) {
	if !utf8.Valid(text) {
		return nil, invalid(location, "expected UTF-8 text")
	}
	_, data, err := decode.YAML(text, location)
	if err != nil {
		return nil, err
	}
	fields, err := decode.Object(data, location)
	if err != nil {
		return nil, err
	}
	section, ok := fields["library"]
	if !ok {
		return nil, nil
	}
	sections, err := decode.Object(section, location+": library")
	if err != nil {
		return nil, err
	}
	version, err := librarySchema(sections, location+": library", false)
	if err != nil {
		return nil, err
	}
	if version >= skills.LibraryFileSchemaVersion {
		return nil, inLibraryFile(location+": library.schemaVersion", version)
	}
	sources, err := curatedSourceFields(fields["sources"], section, location+": sources")
	if err != nil {
		return nil, err
	}
	library, err := parseLibrary(section, slices.Sorted(maps.Keys(sources)), location+": library", false, false)
	if err != nil {
		return nil, err
	}
	if library.Curated, err = parseCuratedSources(sources, library.Skills.Curated(), location+": sources"); err != nil {
		return nil, err
	}
	return library, nil
}

// inLibraryFile reports, at location, a library section of library schema version version, which keeps its manifest
// in .trailguide/library.yaml instead.
func inLibraryFile(location string, version int) error {
	return invalid(location, fmt.Sprintf("library schema version %d keeps the library's manifest in .trailguide/library.yaml, not in the library section of .trailguide/config.yaml; move the section's fields to library.yaml, with the sources the library curates from and its forks, or run trailguide library migrate to move them", version))
}

// ParseLibraryFile parses text, a library's .trailguide/library.yaml at the location that names it in errors, such
// as acme/rules/.trailguide/library.yaml, as the library's consumers read it, and returns what the library publishes.
// Every library from library schema version 3 on has one; a library of version 2 keeps its manifest in its
// configuration, which ParseLibraryManifest reads.
//
// The text must be one YAML mapping, without anchors, aliases, explicit tags, or duplicate keys, that declares
// schemaVersion first: a missing or malformed one is a *ValidationError, and a version outside 3 to
// LibrarySchemaVersion is an *UnsupportedLibrarySchemaError, or a *ValidationError for version 2, which keeps its
// manifest in config.yaml. It then holds:
//
//   - name: the library's name, which no source can have;
//   - license: as in ParseLibrarySection;
//   - sources: the sources the library curates skills from or forks them from, by name, each with a repository and
//     an optional ref, no two with one repository; and
//   - skills: required and recommended, the library's skills at each level, as in ParseLibrarySection, and forks,
//     which maps the ID of each skill of the library's own that is a fork to the skill it forks, from, the commit it
//     is based on, basedOn, and the reason, as LibraryFork describes.
//
// It can also name minTrailguideVersion, the oldest Trailguide release its author's tools may use, which is no part
// of what the library publishes, so this ignores it. Fields it doesn't know are ignored. It checks syntax only; callers read the declared license and notice files
// themselves, and check the library's skills.
func ParseLibraryFile(text []byte, location string) (*Library, error) {
	library, err := parseLibraryFile(text, location, false)
	return library, translate(err)
}

// CheckLibraryFile parses text, a library's .trailguide/library.yaml at location, as ParseLibraryFile does, but as
// its author's tools validate it: fields it doesn't know fail, and a list of library schema version 2 that version 3
// drops, offered or dependencies, fails with what takes its place.
func CheckLibraryFile(text []byte, location string) (*Library, error) {
	library, err := parseLibraryFile(text, location, true)
	return library, translate(err)
}

// parseLibraryFile is ParseLibraryFile, or with strict CheckLibraryFile, with the errors of internal packages
// untranslated.
func parseLibraryFile(text []byte, file string, strict bool) (library *Library, err error) {
	if !utf8.Valid(text) {
		return nil, invalid(file, "expected UTF-8 text")
	}
	_, data, err := decode.YAML(text, file)
	if err != nil {
		return nil, err
	}
	// Fields are located from file plus a colon, as in acme/.trailguide/library.yaml: skills.forks, which
	// fieldLocations writes once the parse fails.
	location := file + ":"
	defer func() { err = fieldLocations(translate(err), file) }()
	fields, err := decode.Object(data, location)
	if err != nil {
		return nil, err
	}
	version, err := librarySchema(fields, location, strict)
	if err != nil {
		return nil, err
	}
	if version < skills.LibraryFileSchemaVersion {
		return nil, invalid(location+".schemaVersion", fmt.Sprintf("library schema version %d keeps the library's manifest in the library section of .trailguide/config.yaml; library.yaml needs library schema version %d", version, LibrarySchemaVersion))
	}
	if strict {
		if err := decode.KnownFields(fields, []string{"license", "minTrailguideVersion", "name", "schemaVersion", "skills", "sources"}, location); err != nil {
			return nil, err
		}
	}
	sources, err := librarySources(fields["sources"], location+".sources", strict)
	if err != nil {
		return nil, err
	}
	library, err = parseLibrary(data, slices.Sorted(maps.Keys(sources)), location, strict, true)
	if err != nil {
		return nil, err
	}
	if len(sources) > 0 {
		library.Curated = sources
	}
	var skillFields map[string]json.RawMessage
	if raw := fields["skills"]; raw != nil {
		// parseLibrary validated skills as an object.
		skillFields, _ = decode.Object(raw, location+".skills")
	}
	if library.Forks, err = parseLibraryForks(skillFields["forks"], location+".skills.forks", library.Curated, library.Skills, strict); err != nil {
		return nil, err
	}
	// skills.overviewPages is the author's policy, so consumers read an invalid one as the default.
	if library.OverviewPages, err = parseOverviewPages(skillFields[overviewPagesKey], location+".skills."+overviewPagesKey); err != nil {
		if strict {
			return nil, err
		}
		library.OverviewPages = OverviewPagesOptional
	}
	return library, nil
}

// overviewPagesKey is the field of library.yaml's skills that sets how the library treats overview pages.
const overviewPagesKey = "overviewPages"

// parseOverviewPages validates input, skills.overviewPages of a library.yaml at location, and returns it, or
// OverviewPagesOptional when it is missing.
func parseOverviewPages(input json.RawMessage, location string) (string, error) {
	if input == nil {
		return OverviewPagesOptional, nil
	}
	value, err := decode.Text(input, location)
	if err == nil && !slices.Contains([]string{OverviewPagesRequired, OverviewPagesOptional, OverviewPagesOff}, value) {
		err = invalid(location, "expected required, optional, or off, got "+decode.Quote(value))
	}
	return value, err
}

// fieldLocations returns err, a translated error of parseLibraryFile, with its location, file plus a colon and the
// field's path from the root, such as acme/.trailguide/library.yaml:.skills.forks, written as acme/.trailguide/library.yaml:
// skills.forks, or as file alone for the root.
func fieldLocations(err error, file string) error {
	relocate := func(location string) string {
		if location == file+":" {
			return file
		}
		if field, ok := strings.CutPrefix(location, file+":."); ok {
			return file + ": " + field
		}
		return location
	}
	var validation *ValidationError
	var unsupported *UnsupportedLibrarySchemaError
	switch {
	case errors.As(err, &validation):
		validation.Location = relocate(validation.Location)
	case errors.As(err, &unsupported):
		unsupported.Location = relocate(unsupported.Location)
	}
	return err
}

// librarySources validates sources, the sources of a library.yaml at location, and returns them by name: each a
// valid source name with a valid repository, an optional valid ref, and an optional path, a folder of the repository
// that needs a branch, tag, or commit ref, no two with one repository and path. With strict, a source's unknown
// fields fail; otherwise they're ignored. A missing field declares none.
func librarySources(input json.RawMessage, location string, strict bool) (map[string]CuratedSource, error) {
	result := map[string]CuratedSource{}
	if input == nil {
		return result, nil
	}
	declared, err := decode.Object(input, location)
	if err != nil {
		return nil, invalid(location, "expected a mapping of source names to sources, such as pstack: {repository: https://github.com/cursor/plugins.git, ref: main}")
	}
	repositories := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		where := location + "." + name
		if !skills.ValidSourceName(name) || name == skills.LocalOrigin {
			return nil, invalid(where, "expected a source name: a lowercase letter, then lowercase letters, digits, and hyphens, other than local")
		}
		fields, err := decode.Object(declared[name], where)
		if err != nil {
			return nil, err
		}
		if strict {
			if err := decode.KnownFields(fields, []string{"path", "ref", "repository"}, where); err != nil {
				return nil, err
			}
		}
		repository, err := decode.Text(fields["repository"], where+".repository")
		if err != nil {
			return nil, err
		}
		address, err := gitsource.ParseRepository(fields["repository"], where+".repository")
		if err != nil {
			return nil, err
		}
		source := CuratedSource{Repository: repository}
		if raw, ok := fields["path"]; ok {
			if source.Path, err = decode.Text(raw, where+".path"); err != nil {
				return nil, err
			}
			if !ValidSourcePath(source.Path) {
				return nil, invalid(where+".path", gitsource.SourcePathProblem(source.Path, MaxSourcePathSegments))
			}
		}
		key := address.Identity + "\x00" + source.Path
		if other, taken := repositories[key]; taken {
			if source.Path != "" {
				return nil, invalid(where, "folder "+source.Path+" of repository "+repository+" is declared more than once: sources."+other+" names it too; declare each folder once")
			}
			return nil, invalid(where, "repository "+repository+" is declared more than once: sources."+other+" names it too; declare each repository once")
		}
		repositories[key] = name
		var ref gitsource.GitRef
		if raw, ok := fields["ref"]; ok {
			if ref, err = gitsource.ParseRefField(raw, where+".ref"); err != nil {
				return nil, err
			}
			source.Ref = ref.String()
		}
		if source.Path != "" && (ref.IsZero() || ref.FollowsReleases()) {
			return nil, invalid(where+".ref", gitsource.PathRefProblem(ref))
		}
		result[name] = source
	}
	return result, nil
}

// parseLibraryForks validates forks, the skills.forks of a library.yaml at location: a mapping of the IDs of the
// library's own skills, skills/<name>, to their forks, each with the skill it forks, from, a curated skill ID whose
// source is in sources, a non-blank reason, and optionally the full commit SHA, basedOn, of the copy it was made
// from. No two forks can fork one skill, and levels can't list a forked skill, since the library publishes its fork
// in the skill's place. With strict, a fork's unknown fields fail; otherwise they're ignored. It returns nil when
// there are none.
func parseLibraryForks(input json.RawMessage, location string, sources map[string]CuratedSource, levels SkillLevels, strict bool) (map[string]LibraryFork, error) {
	if input == nil {
		return nil, nil
	}
	entries, err := decode.Object(input, location)
	if err != nil {
		return nil, invalid(location, "expected a mapping of the library's skills to the skills they fork, such as skills/build: {from: pstack:skills/build, reason: ...}")
	}
	result := map[string]LibraryFork{}
	forked := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(entries)) {
		where := location + "." + id
		if name, own := strings.CutPrefix(id, skills.Directory+"/"); !own || !skills.ValidName(name) {
			return nil, invalid(where, "expected the ID of one of the library's own skills, skills/<name>, such as skills/build, got "+decode.Quote(id))
		}
		fields, err := decode.Object(entries[id], where)
		if err != nil {
			return nil, err
		}
		if strict {
			if err := decode.KnownFields(fields, []string{"basedOn", "from", "reason"}, where); err != nil {
				return nil, err
			}
		}
		var fork LibraryFork
		if fields["from"] == nil {
			return nil, invalid(where+".from", "expected the skill this one forks, the name of a source in sources, a colon, and the skill's ID in that source's repository, such as pstack:skills/build")
		}
		if fork.From, err = decode.Text(fields["from"], where+".from"); err != nil {
			return nil, err
		}
		if err := validateCuratedSkill(fork.From, where+".from", slices.Sorted(maps.Keys(sources))); err != nil {
			return nil, err
		}
		if other, taken := forked[fork.From]; taken {
			return nil, invalid(where+".from", fork.From+" is already forked by "+other+"; fork each skill once")
		}
		forked[fork.From] = id
		if slices.Contains(levels.Listed(), fork.From) {
			return nil, invalid(where+".from", "skills."+levels.Level(fork.From)+" lists "+fork.From+" too, but the library publishes "+id+" in its place; list "+id+" instead")
		}
		if fork.Reason, err = decode.Text(fields["reason"], where+".reason"); err != nil {
			return nil, err
		}
		if strings.TrimSpace(fork.Reason) == "" {
			return nil, invalid(where+".reason", "say why the library publishes its own skill in place of "+fork.From)
		}
		if raw, ok := fields["basedOn"]; ok {
			if fork.BasedOn, err = decode.Text(raw, where+".basedOn"); err != nil || !fullCommit(fork.BasedOn) {
				return nil, invalid(where+".basedOn", `expected the full 40-character commit SHA, in quotes, of the copy the fork was made from, such as "699e1e7488c53c05ca13409f40da83cd37682091"`)
			}
		}
		result[id] = fork
	}
	return result, nil
}

// fullCommit reports whether text is a full commit SHA: 40 lowercase hexadecimal digits.
func fullCommit(text string) bool {
	if len(text) != 40 {
		return false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ParseLibrarySection parses section, a configuration's library section as JSON, as its author's tools validate it,
// for a caller that decodes the configuration and reads its other fields itself. location names the section in
// errors, such as acme/rules/.trailguide/config.yaml: library, and sources are the names of the configuration's
// sources, which curated skills must come from. The section holds:
//
//   - schemaVersion: the library schema version, from OldestLibrarySchemaVersion to LibrarySchemaVersion; a missing
//     or malformed one is a *ValidationError, and another version an *UnsupportedLibrarySchemaError;
//   - name: the library's name, which can't be a name of sources;
//   - license: the SPDX expression of the library's terms, its license file, and its notice files, at paths
//     relative to the repository root that must hold library-wide files, outside rules, their asset directories,
//     and skills; and
//   - skills: the library's skills at each level, required, recommended, and offered, which it reads as Available,
//     and its dependencies, each listed once, as the IDs of its own skills, skills/<name>, or of curated skills,
//     <source>:<skill ID>, such as anthropic:skills/skill-creator.
//
// It reads library schema version 2, whose manifest is this section; a later version fails, since it keeps its
// manifest in .trailguide/library.yaml, which CheckLibraryFile validates. Unknown fields are rejected, unlike in
// ParseLibraryManifest. It doesn't check that declared files or skills exist, and leaves Curated nil.
func ParseLibrarySection(section json.RawMessage, sources []string, location string) (*Library, error) {
	fields, err := decode.Object(section, location)
	var version int
	if err == nil {
		version, err = librarySchema(fields, location, true)
	}
	if err == nil && version >= skills.LibraryFileSchemaVersion {
		err = inLibraryFile(location+".schemaVersion", version)
	}
	if err != nil {
		return nil, translate(err)
	}
	library, err := parseLibrary(section, sources, location, true, false)
	return library, translate(err)
}

// librarySchema checks the schemaVersion of a library section's fields at location: a whole number from
// OldestLibrarySchemaVersion to LibrarySchemaVersion, which it returns. A missing one is explained to the library's
// author, or to its consumers.
func librarySchema(fields map[string]json.RawMessage, location string, author bool) (int, error) {
	location += ".schemaVersion"
	raw, ok := fields["schemaVersion"]
	switch {
	case !ok && author:
		return 0, invalid(location, "missing; add schemaVersion: "+strconv.Itoa(LibrarySchemaVersion)+", the library schema version this library publishes")
	case !ok:
		return 0, invalid(location, "missing; the library doesn't declare the library schema version it publishes, so this version can't read it. Its maintainer must add schemaVersion: "+strconv.Itoa(LibrarySchemaVersion)+" to the library section and publish a library release")
	}
	version, err := strconv.Atoi(string(raw))
	if err != nil || version < 1 {
		return 0, invalid(location, "expected the library schema version, a whole number such as "+strconv.Itoa(LibrarySchemaVersion))
	}
	if version < OldestLibrarySchemaVersion || version > LibrarySchemaVersion {
		return 0, &UnsupportedLibrarySchemaError{Location: location, SchemaVersion: version, Supported: LibrarySchemaVersion}
	}
	return version, nil
}

// curatedSourceFields returns, by name, the entries of sources, a configuration's sources as JSON at location, that
// the raw library section's skills curate from, without validating them. Sources may be missing when the library
// curates nothing. A curated skill whose source sources doesn't declare is left for the section's parser to report.
func curatedSourceFields(sources, section json.RawMessage, location string) (map[string]json.RawMessage, error) {
	names := skills.CuratedSources(section)
	if len(names) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	declared, err := decode.Object(sources, location)
	if err != nil {
		return nil, err
	}
	result := map[string]json.RawMessage{}
	for _, name := range names {
		if entry, ok := declared[name]; ok {
			result[name] = entry
		}
	}
	return result, nil
}

// parseCuratedSources validates the entries of sources at location that curated, the curated skill IDs of a valid
// library section, come from: each an object with a valid repository and an optional valid ref, its other fields
// ignored, and no two with one repository. It returns nil when curated is empty.
func parseCuratedSources(sources map[string]json.RawMessage, curated []string, location string) (map[string]CuratedSource, error) {
	if len(curated) == 0 {
		return nil, nil
	}
	result := map[string]CuratedSource{}
	repositories := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		where := location + "." + name
		fields, err := decode.Object(sources[name], where)
		if err != nil {
			return nil, err
		}
		repository, err := decode.Text(fields["repository"], where+".repository")
		if err != nil {
			return nil, err
		}
		address, err := gitsource.ParseRepository(fields["repository"], where+".repository")
		if err != nil {
			return nil, err
		}
		if other, declared := repositories[address.Identity]; declared {
			return nil, invalid(where, "repository "+repository+" is declared more than once: sources."+other+" curates from it too; curate each repository through one source")
		}
		repositories[address.Identity] = name
		source := CuratedSource{Repository: repository}
		if raw, ok := fields["ref"]; ok {
			ref, err := gitsource.ParseRefField(raw, where+".ref")
			if err != nil {
				return nil, err
			}
			source.Ref = ref.String()
		}
		result[name] = source
	}
	return result, nil
}

// parseLibrary validates a library section, or with file a library.yaml, at location, whose curated skills must
// curate from sources, after its schema version: with strict, as its author's tools do, fields it doesn't know fail,
// and otherwise, as its consumers do, they're ignored. It leaves Curated and Forks to its callers.
func parseLibrary(input json.RawMessage, sources []string, location string, strict, file bool) (*Library, error) {
	fields, err := decode.Object(input, location)
	if err != nil {
		return nil, err
	}
	if strict && !file {
		if err := decode.KnownFields(fields, []string{"license", "name", "schemaVersion", "skills"}, location); err != nil {
			return nil, err
		}
	}
	result := &Library{OverviewPages: OverviewPagesOptional}
	if result.SchemaVersion, err = librarySchema(fields, location, strict); err != nil {
		return nil, err
	}
	layout := librarytree.LayoutFor(result.SchemaVersion)
	if result.Name, err = libraryName(fields["name"], sources, location+".name", file); err != nil {
		return nil, err
	}
	if raw, ok := fields["license"]; ok {
		if result.License, err = parseLicense(raw, location+".license", strict, layout); err != nil {
			return nil, err
		}
	}
	if result.Skills, err = parseSkillLevels(fields["skills"], location+".skills", sources, strict, result.SchemaVersion); err != nil {
		return nil, err
	}
	return result, nil
}

// libraryName validates input, a library section's name, or with file library.yaml's, at location: a source name,
// which no source in sources has, since a library of library schema version 2 keeps its own skills and a source's
// forks each in a folder of skills/ named for them, and a project names a library's curated skills by source. A
// missing name fails.
func libraryName(input json.RawMessage, sources []string, location string, file bool) (string, error) {
	if input == nil && file {
		return "", invalid(location, "missing; add the library's name, such as name: acme")
	}
	if input == nil {
		return "", invalid(location, "missing; add the library's name, such as name: acme, which names the folder of its own skills, skills/<name>/")
	}
	name, err := decode.Text(input, location)
	if err != nil {
		return "", err
	}
	if !skills.ValidSourceName(name) || name == skills.LocalOrigin {
		return "", invalid(location, "expected a lowercase letter, then lowercase letters, digits, and hyphens, other than local, such as acme; got "+decode.Quote(name))
	}
	if slices.Contains(sources, name) && file {
		return "", invalid(location, "names the source "+name+" too; rename the library or the source")
	}
	if slices.Contains(sources, name) {
		return "", invalid(location, "names the source "+name+" too, and a library's own skills and a source's forks each have their own folder in skills/; rename the library or the source")
	}
	return name, nil
}

// parseLicense validates a license declaration of a library in layout and returns the library paths of its declared
// files, without checking file presence. Declared paths are relative to the repository root and must be library-wide
// files, never a rule's Markdown file or a file in an asset directory inside a group. With strict, unknown fields are
// rejected; otherwise they're ignored.
func parseLicense(input json.RawMessage, location string, strict bool, layout librarytree.Layout) (*LicenseDeclaration, error) {
	fields, err := decode.Object(input, location)
	if err != nil {
		return nil, err
	}
	if strict {
		if err := decode.KnownFields(fields, []string{"file", "notices", "spdxExpression"}, location); err != nil {
			return nil, err
		}
	}
	file, err := termsPath(fields["file"], location+".file", layout)
	if err != nil {
		return nil, err
	}
	var rawNotices []json.RawMessage
	if json.Unmarshal(fields["notices"], &rawNotices) != nil || rawNotices == nil {
		return nil, invalid(location+".notices", "expected an array of notice paths")
	}
	notices := make([]string, len(rawNotices))
	for i, raw := range rawNotices {
		path, err := termsPath(raw, fmt.Sprintf("%s.notices[%d]", location, i), layout)
		if err != nil {
			return nil, err
		}
		notices[i] = path
	}
	var expression *string
	if raw, ok := fields["spdxExpression"]; ok {
		text, err := decode.Text(raw, location+".spdxExpression")
		if err != nil {
			return nil, err
		}
		if strings.ContainsFunc(text, controlCharacter) {
			return nil, invalid(location+".spdxExpression", "expected a single-line license expression")
		}
		if !validSPDXExpression(text) {
			return nil, invalid(location+".spdxExpression", "expected an SPDX expression using recognized identifiers or LicenseRef- custom terms")
		}
		expression = &text
	}
	result := LicenseDeclaration{SPDXExpression: expression, Files: []string{file}, AttributionFiles: []string{}}
	seen := map[string]bool{file: true}
	for _, path := range notices {
		if !seen[path] {
			result.AttributionFiles = append(result.AttributionFiles, path)
			seen[path] = true
		}
	}
	return &result, nil
}

// termsPath reads a declared license or notice path of a library in layout, relative to the repository root, and
// returns its library path. The file must be library-wide: outside .trailguide/ and, in the root layout, rules/ and
// skills/, or among the shared rule assets, or in a group's folder. A rule's Markdown file or a file in an asset
// directory inside a group belongs to that rule's version, so declaring it would let a library release replace a rule
// version's content. A path in .code-rules/, which a library declared before Code Rules was renamed Trailguide, reads
// as the same path in .trailguide/, where tree upgrades and git mv put its file. A file outside the library's content
// keeps its repository path in a project's snapshot of the library, so it can't start with a name the snapshot keeps
// for the library's other files.
func termsPath(input json.RawMessage, location string, layout librarytree.Layout) (string, error) {
	declared, err := decode.Path(input, location)
	if err != nil {
		return "", err
	}
	path, ok := layout.LibraryPath(librarytree.Upgrade(declared))
	if !ok || path == librarytree.Manifest || path == librarytree.LibraryFile || strings.HasPrefix(path, "changes/") || (path == declared && librarytree.InSnapshotNames(path)) {
		outside := ".trailguide/"
		if layout.AtRoot() {
			outside = "rules/, skills/, and .trailguide/"
		}
		return "", invalid(location, decode.Quote(declared)+" can't hold a license or notice file; keep it outside "+outside+", such as LICENSE.md at the repository root, or in "+layout.AssetsFolder()+"/. At the repository root, _source.json, config.yaml, library.yaml, and the _repository/, assets/, curated/, changes/, practices/, rules/, skills/, and techs/ folders are reserved for the library's own files and a project's copy of the library")
	}
	if librarytree.IsRuleContent(path) {
		return "", invalid(location, decode.Quote(declared)+" belongs to a rule's version; keep license and notice files outside rules and their asset directories, such as LICENSE.md at the repository root")
	}
	return path, nil
}

// controlCharacter identifies bytes that cannot occur in a single-line SPDX expression.
func controlCharacter(r rune) bool { return r < 32 || r == 127 }
