// Place a library's files in its repository: each file's library path, which rule IDs, release records, and vendor
// snapshots use, and where the file lives in the repository's Trail Guide directory.

package librarytree

import (
	"encoding/json"
	"iter"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/decode"
)

// Directory is the Trail Guide directory at the repository root. It holds a library's manifest, rules, shared
// assets, and change notes, beside the project files of the same repository.
const Directory = ".trailguide"

// LegacyDirectory is the Trail Guide directory's name from before Code Rules was renamed Trail Guide. Projects that
// haven't renamed it, and every library release published before the rename, keep their files there.
const LegacyDirectory = ".code-rules"

// UsesLegacyDirectory reports whether a tree, given by its repository paths, keeps its Trail Guide directory under
// LegacyDirectory: it has a file there and none in Directory.
func UsesLegacyDirectory(paths iter.Seq[string]) bool {
	legacy := false
	for name := range paths {
		if strings.HasPrefix(name, Directory+"/") {
			return false
		}
		legacy = legacy || strings.HasPrefix(name, LegacyDirectory+"/")
	}
	return legacy
}

// Upgrade returns the repository path file of a tree that keeps its Trail Guide directory under LegacyDirectory with
// that directory spelled as Directory, so the tree reads like one made after the rename.
func Upgrade(file string) string {
	if inside, found := strings.CutPrefix(file, LegacyDirectory+"/"); found {
		return Directory + "/" + inside
	}
	return file
}

// Manifest is the library path of the library's manifest: the repository's configuration, .trailguide/config.yaml,
// whose library section makes the repository a library.
const Manifest = "config.yaml"

// LegacyManifest is the manifest at the repository root of a library in the layout before version 2, which also
// kept its groups, shared assets, and change notes at the repository root.
const LegacyManifest = "rule-library.yaml"

// Vendor is the folder, relative to the Trail Guide directory, of a project's vendor snapshots, one folder per
// source, as fetched; Generated is the folder of the output Trail Guide builds from the configuration, which agents
// read. A library never publishes either.
const (
	Vendor    = "vendor"
	Generated = "generated"
)

// RulesIndex and SkillsIndex are the files, relative to the Trail Guide directory, that list the rules agents read
// and the skills the project installs. Trail Guide writes them beside the configuration rather than in Generated,
// because they're what the AGENTS.md section names.
const (
	RulesIndex  = "RULES.md"
	SkillsIndex = "SKILLS.md"
)

// Managed is the folder of the Trail Guide directory where Trail Guide 0.8 to 0.10 kept Vendor and Generated, as
// PreviousVendor and PreviousGenerated. Sync and migrate move them out of it.
const Managed = "_managed"

// PreviousVendor and PreviousGenerated are where Trail Guide 0.8 to 0.10 kept Vendor and Generated.
const (
	PreviousVendor    = Managed + "/vendor"
	PreviousGenerated = Managed + "/generated"
)

// Written reports whether file, a repository path, is one Trail Guide writes in a project's Trail Guide directory,
// which a library never publishes: in Vendor or Generated, RULES.md or SKILLS.md, or anything under Managed.
func Written(file string) bool {
	inside, found := strings.CutPrefix(file, Directory+"/")
	if !found {
		return false
	}
	if inside == RulesIndex || inside == SkillsIndex {
		return true
	}
	for _, folder := range []string{Vendor, Generated, Managed} {
		if inside == folder || strings.HasPrefix(inside, folder+"/") {
			return true
		}
	}
	return false
}

// RepositoryPath returns where the library file at library path file lives in a repository whose library content is
// in the nested layout, as NestedLayout.RepositoryPath places it: a project's own rules, and a library of library
// schema version 2. A library's commands place files with the Layout its manifest declares instead.
func RepositoryPath(file string) string { return NestedLayout.RepositoryPath(file) }

// LibraryPath returns the library path of the file or directory at repository path file in the nested layout, the
// inverse of RepositoryPath, as NestedLayout.LibraryPath gives it.
func LibraryPath(file string) (string, bool) { return NestedLayout.LibraryPath(file) }

// Layout is where a repository keeps the library content that library paths name: its rules and shared rule assets,
// and its skills. The library schema version decides it: a library of version 2, like every project, keeps them in
// .trailguide/, and a library of version 3 keeps them at the repository root, so visitors see them first. Its
// manifest and change notes stay in .trailguide/ either way. The zero Layout is NestedLayout.
type Layout struct{ root bool }

var (
	// NestedLayout keeps rules in .trailguide/rules/, shared rule assets in .trailguide/assets/, and skills in
	// .trailguide/skills/<origin>/<name>/: a library of library schema version 2, and a project's own content.
	NestedLayout = Layout{}
	// RootLayout keeps rules in rules/ at the repository root, shared rule assets in rules/assets/, the sources of
	// skills in skills/src/, and the skills it publishes, built from them, in skills/dist/<name>/: a library of
	// library schema version 3.
	RootLayout = Layout{root: true}
)

// RootLayoutSchema is the first library schema version whose libraries keep their content at the repository root.
const RootLayoutSchema = 3

// LayoutFor returns the layout of a library of library schema version version: RootLayout from RootLayoutSchema on,
// and NestedLayout before it, including 0 for a repository that declares none, such as a project.
func LayoutFor(version int) Layout { return Layout{root: version >= RootLayoutSchema} }

// ManifestLayout returns the layout that manifest, a repository's .trailguide/config.yaml, declares with its library
// schema version, as DeclaredSchemaVersion reads it: NestedLayout for a project, or for a configuration that doesn't
// parse.
func ManifestLayout(manifest []byte) Layout { return LayoutFor(DeclaredSchemaVersion(manifest)) }

// DeclaredSchemaVersion returns the library schema version manifest, a repository's .trailguide/config.yaml, declares
// in library.schemaVersion, or in library.formatVersion, its name before Trail Guide v0.8.0, without validating
// anything else, so it reads the manifest of a library release in any library schema version. It returns 0 when
// manifest declares none, or doesn't parse.
func DeclaredSchemaVersion(manifest []byte) int {
	_, data, err := decode.YAML(manifest, Directory+"/"+Manifest)
	if err != nil {
		return 0
	}
	var parsed struct {
		Library *struct {
			SchemaVersion *int `json:"schemaVersion"`
			FormatVersion *int `json:"formatVersion"`
		} `json:"library"`
	}
	if json.Unmarshal(data, &parsed) != nil || parsed.Library == nil {
		return 0
	}
	switch {
	case parsed.Library.SchemaVersion != nil:
		return *parsed.Library.SchemaVersion
	case parsed.Library.FormatVersion != nil:
		return *parsed.Library.FormatVersion
	}
	return 0
}

// AtRoot reports whether l keeps library content at the repository root.
func (l Layout) AtRoot() bool { return l.root }

// RulesFolder is the repository path of the folder that holds the technology and practice groups: rules/, or
// .trailguide/rules/.
func (l Layout) RulesFolder() string {
	if l.root {
		return "rules"
	}
	return Directory + "/rules"
}

// AssetsFolder is the repository path of the folder of shared rule assets, library path assets/: rules/assets/, or
// .trailguide/assets/.
func (l Layout) AssetsFolder() string {
	if l.root {
		return "rules/assets"
	}
	return Directory + "/assets"
}

// SkillsFolder is the repository path of the folder that holds the skills a library publishes: skills/dist/, one
// folder per skill, or .trailguide/skills/, one folder per origin, each holding skill folders.
func (l Layout) SkillsFolder() string {
	if l.root {
		return "skills/dist"
	}
	return Directory + "/skills"
}

// RepositoryPath returns where the library file at library path file lives in the repository. Library paths are the
// paths that rule IDs and release records use, and don't depend on the layout. The manifest is
// .trailguide/config.yaml; groups, at techs/ and practices/, live in RulesFolder; shared assets, at assets/, live in
// AssetsFolder; change notes, at changes/, live in .trailguide/changes/. Any other path is a license or notice file,
// at the same path relative to the repository root.
func (l Layout) RepositoryPath(file string) string {
	if file == Manifest {
		return Directory + "/" + Manifest
	}
	switch first, _, _ := strings.Cut(file, "/"); first {
	case "techs", "practices":
		return l.RulesFolder() + "/" + file
	case "assets":
		return strings.TrimSuffix(l.AssetsFolder(), "/assets") + "/" + file
	case "changes":
		return Directory + "/" + file
	}
	return file
}

// LibraryPath returns the library path of the file or directory at repository path file, the inverse of
// RepositoryPath. It reports false for a path that holds no library file: anything else in .trailguide/, such as
// vendor/ and generated/, or a README.md in RulesFolder; the skills folder, whose files have no library paths; and a path outside
// .trailguide/ whose library path would be one of a library file elsewhere, such as assets/logo.svg or config.yaml
// at the repository root, or, in RootLayout, any other path in rules/ or skills/.
func (l Layout) LibraryPath(file string) (string, bool) {
	if inside, found := strings.CutPrefix(file, Directory+"/"); found {
		first, _, _ := strings.Cut(inside, "/")
		switch {
		case first == "changes" || inside == Manifest:
			return inside, true
		case l.root:
			return "", false
		case first == "assets":
			return inside, true
		}
		if rule, found := strings.CutPrefix(inside, "rules/"); found {
			if first, _, _ := strings.Cut(rule, "/"); first == "techs" || first == "practices" {
				return rule, true
			}
		}
		return "", false
	}
	first, _, _ := strings.Cut(file, "/")
	if l.root && first == "rules" {
		rule, _ := strings.CutPrefix(file, "rules/")
		if group, _, _ := strings.Cut(rule, "/"); file != "rules" && (group == "techs" || group == "practices" || group == "assets") {
			return rule, true
		}
		return "", false
	}
	if file == Directory || (l.root && first == "skills") || l.RepositoryPath(file) != file {
		return "", false
	}
	return file, true
}

// SnapshotPath returns where the library file at library path file is stored in a project's snapshot of the
// library, vendor/<source>/: its path relative to the library's Trail Guide directory, as RepositoryPath places it,
// so a rule at rules/techs/go/x.md keeps its relative links to shared assets at assets/. A license or notice file
// outside the Trail Guide directory keeps its path relative to the repository root.
func SnapshotPath(file string) string {
	return strings.TrimPrefix(NestedLayout.RepositoryPath(file), Directory+"/")
}

// snapshotNames are the top-level names in a project's snapshot of a library that SnapshotPath gives the files of
// its Trail Guide directory, or that the project keeps for its records of the source: _source.json, curated/ for
// the skills the library curates, and RepositoryFolder for the files its skills link to.
var snapshotNames = []string{"_source.json", RepositoryFolder, "assets", "curated", "changes", Manifest, "rules", "skills"}

// RepositoryFolder is the folder of a project's snapshot of a library that holds the files the project keeps from
// outside the library's Trail Guide directory because installed skills link to them, each at its path from the
// repository root, so that no such file, wherever it is in the repository, takes the place of one of the library's
// own. A license or notice file can't be declared under it.
const RepositoryFolder = "_repository"

// InSnapshotNames reports whether file, the library path of a file outside the Trail Guide directory, such as a
// license file, starts with one of the names a snapshot keeps for the library's Trail Guide directory or the project's
// records of the source, in any letter case. Stored at its repository path, such a file could take the place of one
// of theirs, as rules/techs/go/errors.md at the repository root would take rule techs/go/errors's.
func InSnapshotNames(file string) bool {
	first, _, _ := strings.Cut(file, "/")
	return slices.ContainsFunc(snapshotNames, func(name string) bool { return strings.EqualFold(first, name) })
}
