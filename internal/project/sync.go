// Fetch libraries and refresh vendor, generated output, and the managed guide under one recoverable writer.

package project

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/build"
	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/library"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
)

// Sync imports the rule versions each source's lock entry records, choosing versions only where configuration asks
// for something the entry doesn't have, then validates and renders everything before replacing managed trees and the
// lockfile. A project last synced by Trail Guide 0.5 migrates in the same transaction: its per-source records become
// the lockfile, and no source moves. Each source named in retake is resolved again at its ref, as if it were new.
// Git settings are trusted caller options. Any failure returns no change report, and, unless a rollback left files
// to recover, an *UnchangedError. Authored files stay untouched,
// except that it adds the metadata of a group whose local rules would otherwise lose it, as install does.
func Sync(ctx context.Context, options Options, git imports.Options, retake ...string) (FileChanges, error) {
	// recovered reports that the writer first recovered an interrupted earlier command, which changed files.
	recovered := false
	if err := ctx.Err(); err != nil {
		return FileChanges{}, unchanged(err, recovered)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		return FileChanges{}, unchanged(err, recovered)
	}
	defer root.Close()
	var changes FileChanges
	err = withWriter(ctx, root, options.ToolVersion, func(w *filetxn.Writer) (err error) {
		recovered = w.Recovered()
		// Sync moves a configuration of schema version 2 to version 3, as migrate does, so a project whose
		// configuration changed since its last sync, which migrate can't build offline, still has a way forward.
		before, err := readProjectState(ctx, root, true)
		if err != nil {
			return err
		}
		// The project is checked as the skill moves leave it, so a problem in a skill not yet moved names where it sits.
		defer func() { err = atStoredPaths(err, before.skillMoves) }()
		guide, err := planProjectGuide(ctx, root)
		if err != nil {
			return err
		}
		for _, name := range retake {
			if !slices.ContainsFunc(before.config.Sources, func(source rules.Source) bool { return source.Name == name }) {
				return invalidArguments("--retake names " + name + ", which isn't a source in .trailguide/config.yaml")
			}
		}
		stored, err := readRecords(before.config, before.lock, treeFiles(before.vendor), before.layout, true, retake)
		if err != nil {
			return err
		}
		recorded := recordedSnapshots(before.config, stored)
		if err := requireRefs(ctx, before.config, recorded, git); err != nil {
			return err
		}
		git.GroupMetadata = groupsWithoutLocalMetadata(before)
		imported, err := imports.ImportLibraries(ctx, before.config, recorded, git)
		if err != nil {
			return err
		}
		in := installation{guide: guide, config: before.config, stored: stored, imported: imported, options: options, edited: before.configMigration}
		raised, raiseWarnings, err := raiseForLayoutMove(ctx, root, before, &in)
		if err != nil {
			return err
		}
		if changes, err = install(ctx, root, w, before, in); err != nil {
			return err
		}
		if raised != "" {
			changes.Warnings = append(changes.Warnings, layoutRaiseWarning(raised))
		}
		changes.Warnings = append(changes.Warnings, raiseWarnings...)
		return nil
	})
	if err != nil {
		return FileChanges{}, unchanged(err, recovered)
	}
	// An unedited skills/README.md from an older release names the previous configuration or layout; it's authored
	// content, outside the transaction's targets, so a second step replaces it, as migrate does.
	refreshed, err := refreshSkillsGuide(ctx, root, options.ToolVersion, false)
	if err != nil {
		return FileChanges{}, err
	}
	if refreshed != "" {
		changes.Changed = append(changes.Changed, refreshed)
		slices.Sort(changes.Changed)
	}
	changes.Recovered = recovered
	return changes, nil
}

// requireRefs fails with code ref-required when a source of config has no ref, which every source needs, naming the
// library release to write: the one its record in recorded holds, or else the library's newest, which it lists the
// repository's tags for.
func requireRefs(ctx context.Context, config rules.Configuration, recorded map[string]library.Snapshot, git imports.Options) error {
	for _, source := range config.Sources {
		if !source.Ref.IsZero() {
			continue
		}
		if snapshot, ok := recorded[source.Name]; ok && snapshot.Repository == source.Repository && snapshot.Path == source.Path {
			release := snapshot.Release
			if snapshot.NonLibrary {
				release = 0
			}
			return failure("ref-required", rules.RefRequiredProblem(source.Name, release, true), nil)
		}
		newest, err := imports.NewestRelease(ctx, source.Repository, git)
		if err != nil {
			return fmt.Errorf("source %s: %w", source.Name, err)
		}
		return failure("ref-required", rules.RefRequiredProblem(source.Name, newest, false), nil)
	}
	return nil
}

// installation is what install writes. guide is the managed guide as planned under the writer. edited is nil unless
// config is an edited configuration whose bytes install writes to config.yaml. imported holds every source of config.
type installation struct {
	guide  *filetxn.File
	config rules.Configuration
	edited []byte
	// stored is the project's records as the command read them, which supply authored rules' group metadata.
	stored   sourceRecords
	imported map[string]imports.Library
	options  Options
	// forks are the forks an update replaces, each with its files read, and skillForks the skill forks it merges the
	// source's changes into, each with its merged files.
	forks      []forkUpdate
	skillForks []skillForkUpdate
	// dryRun makes install plan and report the transaction without applying it.
	dryRun bool
}

// install renders the project from the installation's imported sources and replaces vendor and generated output,
// an older managed guide, config.yaml when edited, and the authored rule and asset directory of each fork it
// replaces, in one transaction of w. When authored rules would lose the only imported copy of their group's metadata,
// the transaction also writes that copy to rules/<group>/_group.yaml, with a warning. before is the project as read
// under w; any change to it before replacement fails with concurrent-change. The report lists vendor and generated
// paths, config.yaml when edited, authored group metadata it adds, and the authored files of each replaced fork. The
// transaction also refreshes the Trail Guide section of the repository's AGENTS.md, which the report lists separately.
// When before has the previous layout, the transaction moves it to the current one. With in.dryRun, install returns
// the report without writing.
func install(ctx context.Context, root *os.Root, w *filetxn.Writer, before projectState, in installation) (FileChanges, error) {
	snapshots := map[string]snapshot{}
	libraries := map[string]build.Library{}
	warnings := []string{}
	for _, source := range in.config.Sources {
		item := in.imported[source.Name]
		snapshots[source.Name] = item.Snapshot
		libraries[source.Name] = build.Library{Catalog: item.Catalog, Snapshot: item.Snapshot}
		warnings = append(warnings, item.Warnings...)
	}
	vendor, lock, err := encodeSnapshots(in.config, snapshots, in.stored)
	if err != nil {
		return FileChanges{}, err
	}
	kept, err := keptGroupMetadata(in.config, before, in.stored, in.imported)
	if err != nil {
		return FileChanges{}, err
	}
	state := before
	state.config = in.config
	if len(kept)+len(in.forks) > 0 {
		local := maps.Clone(treeFiles(before.local))
		if local == nil {
			local = map[string][]byte{}
		}
		for group, data := range kept {
			local[group+"/_group.yaml"] = data
		}
		for _, fork := range in.forks {
			for name := range forkPaths(local, fork.file) {
				delete(local, name)
			}
			maps.Copy(local, fork.files)
		}
		state.local = &filetxn.Tree{Files: local}
	}
	if len(in.skillForks) > 0 {
		state.skills = mergedSkills(before.skills, in.skillForks, in.config.SkillOrigins())
	}
	output, err := renderProject(ctx, state, libraries, in.options)
	if err != nil {
		return FileChanges{}, err
	}
	installs, err := planSkillFolders(ctx, root, before.generated, output)
	if err != nil {
		return FileChanges{}, err
	}
	agents, err := planAgentsSection(ctx, root, in.config, in.options.ToolVersion)
	if err != nil {
		return FileChanges{}, err
	}
	defer agents.close()
	changes := compareFiles(managedFiles(before.layout, before.lock, treeFiles(before.vendor), treeFiles(before.generated), before.indexes), managedFiles(currentLayout, lock, vendor, output.Files, output.Indexes))
	// The report's paths are relative to the Trail Guide directory, one folder below the repository root.
	mergeChanges(&changes, prefixChanges(installs.changes, "../"))
	targets := map[filetxn.Target]map[string][]byte{filetxn.Vendor: vendor, filetxn.Generated: output.Files, filetxn.Lock: {lockFile: lock}}
	includeIndexes(targets, output)
	if before.layout.previous {
		// Moving to the current layout removes the trees from their previous places in the same transaction.
		targets[before.layout.vendor], targets[before.layout.generated] = nil, nil
	}
	maps.Copy(targets, installs.targets)
	executable := maps.Clone(installs.executable)
	executable[filetxn.Vendor] = vendorExecutable(snapshots)
	skillMoveTargets(before.skillMoves, before.storedSkills, before.skills, targets, executable, &changes)
	for _, group := range slices.Sorted(maps.Keys(kept)) {
		file := path.Join("rules", group, "_group.yaml")
		targets[filetxn.LocalGroupMetadata(group)] = map[string][]byte{file: kept[group]}
		changes.Added = append(changes.Added, file)
		warnings = append(warnings, fmt.Sprintf("Wrote %s, the metadata of group %s from the library that last supplied it, because your authored rules in the group need it and no imported rule supplies it anymore. It's now yours to edit.", file, group))
	}
	for _, fork := range in.forks {
		forkChanges := compareFiles(rulesPaths(forkPaths(treeFiles(before.local), fork.file)), rulesPaths(fork.files))
		changes.Added = append(changes.Added, forkChanges.Added...)
		changes.Changed = append(changes.Changed, forkChanges.Changed...)
		changes.Removed = append(changes.Removed, forkChanges.Removed...)
		assets := rules.RuleAssetDirectory(fork.file)
		var assetFiles map[string][]byte
		for name, data := range fork.files {
			if relative, ok := strings.CutPrefix(name, assets); ok {
				if assetFiles == nil {
					assetFiles = map[string][]byte{}
				}
				assetFiles[relative] = data
			}
		}
		targets[filetxn.LocalRule(fork.file)] = map[string][]byte{path.Join("rules", fork.file): fork.files[fork.file]}
		// A nil map removes the old asset directory when the new fork has no assets.
		targets[filetxn.LocalRuleAssets(fork.file)] = assetFiles
	}
	for _, fork := range in.skillForks {
		origin := in.config.SkillOrigins().ForkOf(fork.source)
		folder := skillFolderPath(origin, fork.name)
		inside := skills.Folder(origin, fork.name) + "/"
		previous := map[string][]byte{}
		for name, data := range treeFiles(before.skills) {
			if relative, ok := strings.CutPrefix(name, inside); ok {
				previous[path.Join(folder, relative)] = data
			}
		}
		merged := map[string][]byte{}
		for name, data := range fork.files.Files {
			merged[path.Join(folder, name)] = data
		}
		forkChanges := compareFiles(previous, merged)
		// compareFiles compares contents alone, so a file whose executable bit alone changed is added here.
		wasExecutable := map[string]bool{}
		if before.skills != nil {
			for _, name := range before.skills.Executable {
				if relative, ok := strings.CutPrefix(name, inside); ok {
					wasExecutable[relative] = true
				}
			}
		}
		for name := range fork.files.Files {
			file := path.Join(folder, name)
			if _, ok := previous[file]; ok && wasExecutable[name] != slices.Contains(fork.files.Executable, name) && !slices.Contains(forkChanges.Changed, file) {
				forkChanges.Changed = append(forkChanges.Changed, file)
			}
		}
		changes.Added = append(changes.Added, forkChanges.Added...)
		changes.Changed = append(changes.Changed, forkChanges.Changed...)
		changes.Removed = append(changes.Removed, forkChanges.Removed...)
		targets[filetxn.AuthoredSkill(origin, fork.name)] = fork.files.Files
		executable[filetxn.AuthoredSkill(origin, fork.name)] = fork.files.Executable
	}
	slices.Sort(changes.Added)
	slices.Sort(changes.Changed)
	slices.Sort(changes.Removed)
	if warning := noSkillTargetsWarning(output, in.config.SkillTargets); warning != "" {
		warnings = append(warnings, warning)
	}
	warnings = append(warnings, retiredCitationWarnings(output)...)
	warnings = append(warnings, output.ExcludedUses...)
	warnings = append(warnings, personalSkillWarnings(in.options.Home, filepath.Dir(root.Name()), output.Files[build.InstalledSkillsFile])...)
	warnings = append(warnings, renameWarnings(output)...)
	changes.Warnings = warnings
	changes.ExcludedSkillLinks = output.ExcludedLinks
	if in.edited != nil {
		targets[filetxn.Config] = map[string][]byte{configurationFile: in.edited}
		changes.Changed = append(changes.Changed, configurationFile)
		slices.Sort(changes.Changed)
	}
	includeProjectGuide(targets, in.guide, &changes)
	agents.include(targets, &changes)
	if in.dryRun {
		return changes, nil
	}
	err = w.ApplyModes(targets, executable, func() error {
		if err := requireUnchanged(ctx, root, before); err != nil {
			return err
		}
		if err := requireLinkedFilesUnchanged(ctx, before.directory, output.LinkedFiles); err != nil {
			return err
		}
		if err := agents.requireUnchanged(ctx); err != nil {
			return err
		}
		if err := requireSkillFoldersUnchanged(ctx, root, installs); err != nil {
			return err
		}
		return requireGuideUnchanged(ctx, root, in.guide)
	})
	if err != nil {
		return FileChanges{}, err
	}
	return changes, nil
}

// mergedSkills returns authored, the project's authored skills, with the folder of each of forks, where origins put
// it, holding its merged files instead.
func mergedSkills(authored *filetxn.Tree, forks []skillForkUpdate, origins skills.Origins) *filetxn.Tree {
	result := &filetxn.Tree{Files: map[string][]byte{}, Directories: []string{}, Executable: []string{}}
	if authored != nil {
		maps.Copy(result.Files, authored.Files)
		result.Directories = slices.Clone(authored.Directories)
		result.Executable = slices.Clone(authored.Executable)
	}
	for _, fork := range forks {
		prefix := skills.Folder(origins.ForkOf(fork.source), fork.name) + "/"
		inFork := func(name string) bool { return strings.HasPrefix(name, prefix) }
		maps.DeleteFunc(result.Files, func(name string, _ []byte) bool { return inFork(name) })
		result.Directories = slices.DeleteFunc(result.Directories, inFork)
		result.Executable = slices.DeleteFunc(result.Executable, inFork)
		for name, data := range fork.files.Files {
			result.Files[prefix+name] = data
			for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
				result.Directories = append(result.Directories, prefix+parent)
			}
		}
		for _, name := range fork.files.Executable {
			result.Executable = append(result.Executable, prefix+name)
		}
	}
	slices.Sort(result.Directories)
	result.Directories = slices.Compact(result.Directories)
	slices.Sort(result.Executable)
	return result
}

// forkPaths returns the files of local, by path relative to rules/, that belong to the authored rule at file: the
// rule and every file in its asset directory.
func forkPaths(local map[string][]byte, file string) map[string][]byte {
	assets := rules.RuleAssetDirectory(file)
	paths := map[string][]byte{}
	for name, data := range local {
		if name == file || strings.HasPrefix(name, assets) {
			paths[name] = data
		}
	}
	return paths
}

// rulesPaths returns files, which are keyed by path relative to rules/, keyed instead by path relative to the Code
// Rules directory.
func rulesPaths(files map[string][]byte) map[string][]byte {
	result := map[string][]byte{}
	for name, data := range files {
		result[path.Join("rules", name)] = data
	}
	return result
}

// groupsWithoutLocalMetadata returns, sorted, the groups of the project's authored rules that have no authored
// metadata.
func groupsWithoutLocalMetadata(state projectState) []string {
	local := treeFiles(state.local)
	groups := []string{}
	for file := range local {
		id, versioned := librarytree.VersionedRule(file)
		if !versioned || file != id+".md" {
			continue
		}
		group := strings.Join(strings.SplitN(id, "/", 3)[:2], "/")
		if _, ok := local[group+"/_group.yaml"]; !ok && !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	slices.Sort(groups)
	return groups
}

// keptGroupMetadata returns, by group ID, the metadata to write to rules/ for each group whose authored rules would
// otherwise have none: the project has no authored metadata for it, no source now imports it, and one of stored's
// records lists the group's metadata, including the record of a source the configuration no longer has. Each copy
// comes from the first such record: configured sources in configuration order, then removed sources in name order. A
// configured source's copy is the metadata in the library release that now supplies its shared files, from
// imported, when that release still has the group; otherwise, and for a removed source, it is the vendored copy. It
// is empty, never nil, when no group needs one. It fails when a removed source's lock entry was changed outside
// Trail Guide and its vendor folder holds the group's metadata, or the vendored copy it would use differs from its
// record's digest, so modified metadata never becomes authored guidance.
func keptGroupMetadata(config rules.Configuration, before projectState, stored sourceRecords, imported map[string]imports.Library) (map[string][]byte, error) {
	supplied := map[string]bool{}
	for _, source := range config.Sources {
		for _, group := range imported[source.Name].Catalog.Groups {
			supplied[group.ID] = true
		}
	}
	needed := slices.DeleteFunc(groupsWithoutLocalMetadata(before), func(group string) bool { return supplied[group] })
	kept := map[string][]byte{}
	if len(needed) == 0 {
		return kept, nil
	}
	vendored := treeFiles(before.vendor)
	names := []string{}
	for _, source := range config.Sources {
		names = append(names, source.Name)
	}
	removed := slices.Concat(slices.Collect(maps.Keys(stored.records)), slices.Collect(maps.Keys(stored.refused)))
	slices.Sort(removed)
	for _, name := range removed {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, group := range needed {
		for _, name := range names {
			// Nothing an entry changed outside Trail Guide lists can be trusted, so one whose source's vendor folder
			// holds a copy of the group's metadata refuses; one that doesn't is never used.
			if refusal, refused := stored.refused[name]; refused {
				if _, holds := vendored[name+"/"+librarytree.SnapshotPath(group+"/_group.yaml")]; holds {
					return nil, refusal
				}
				continue
			}
			record, ok := stored.records[name]
			if !ok {
				continue
			}
			recorded, listed := record.digests[group+"/_group.yaml"]
			if !listed {
				continue
			}
			if current, ok := imported[name].GroupMetadata[group]; ok {
				kept[group] = current
				break
			}
			file := name + "/" + librarytree.SnapshotPath(group+"/_group.yaml")
			data, ok := vendored[file]
			if !ok || digest(data) != recorded {
				return nil, invalidSnapshot(string(before.layout.vendor)+"/"+file, fmt.Sprintf("missing or modified since sync imported it, so it can't become rules/%s/_group.yaml, the metadata your authored rules in the group need. Restore it: run trailguide project sync with the previous configuration, then change the configuration and sync again; or write rules/%s/_group.yaml yourself", group, group))
			}
			kept[group] = data
			break
		}
	}
	return kept, nil
}

// managedFiles prefixes source-relative and generated-relative paths with their trees' places in layout for an
// unambiguous combined change report, with the lockfile, lock, when it isn't nil.
func managedFiles(layout managedLayout, lock []byte, vendor, generated, indexes map[string][]byte) map[string][]byte {
	result := outputFiles(layout, generated, indexes)
	if lock != nil {
		result[lockFile] = lock
	}
	for name, data := range vendor {
		result[string(layout.vendor)+"/"+name] = data
	}
	return result
}

// outputFiles returns the generated files and the index files, RULES.md and SKILLS.md, by path in the Trail Guide
// directory, with generated in layout's generated folder.
func outputFiles(layout managedLayout, generated, indexes map[string][]byte) map[string][]byte {
	result := make(map[string][]byte, len(generated)+len(indexes))
	maps.Copy(result, indexes)
	for name, data := range generated {
		result[string(layout.generated)+"/"+name] = data
	}
	return result
}

// includeIndexes adds RULES.md and SKILLS.md to a transaction's targets, removing SKILLS.md when output installs no
// skill.
func includeIndexes(targets map[filetxn.Target]map[string][]byte, output build.Output) {
	for _, name := range []string{librarytree.RulesIndex, librarytree.SkillsIndex} {
		var files map[string][]byte
		if data, ok := output.Indexes[name]; ok {
			files = map[string][]byte{name: data}
		}
		targets[filetxn.Target(name)] = files
	}
}

// raiseForLayoutMove sets in's configuration's minTrailguideVersion to this build's version, from a release build,
// when the field names no release or an older one and before has the previous layout, under _managed/, or a
// configuration of schema version 2, or the configuration needs the provenance raise needsProvenanceRaise describes:
// the releases that wrote that layout would take the moved trees for an older layout still and move them back, and
// those that wrote version 2 can't read version 3, so the raise shuts them out with a message naming the release to
// install. It returns the version it set, or empty, and the warning that the repository's library check workflow
// installs an older release, which then refuses the repository, or none.
func raiseForLayoutMove(ctx context.Context, root *os.Root, before projectState, in *installation) (string, []string, error) {
	if !before.previousLayout() && before.configMigration == nil && !needsProvenanceRaise(in.config) {
		return "", nil, nil
	}
	version, ok := minimumRaise(in.config, in.options.ToolVersion)
	if !ok {
		return "", nil, nil
	}
	current := before.configBytes
	if in.edited != nil {
		current = in.edited
	}
	var err error
	if in.edited, in.config, err = setMinimumVersion(current, in.config.Library, version); err != nil {
		return "", nil, err
	}
	workflow, err := checkWorkflowRelease(ctx, root)
	if err != nil {
		return "", nil, err
	}
	warnings := []string{}
	if workflow != nil && workflow.Compare(version) < 0 {
		warnings = append(warnings, library.CheckWorkflowRaiseWarning(*workflow, version))
	}
	return version.String(), warnings, nil
}

// needsProvenanceRaise reports whether config forks a source's skill, whose installed copy records where it came
// from, while its minTrailguideVersion still admits a release before rules.ProvenanceRelease, which would call that
// copy stale and strip the record. Once the field names that release or a newer one, it no longer applies, so the
// raise happens once.
func needsProvenanceRaise(config rules.Configuration) bool {
	return rules.AdmitsPreProvenance(config.MinimumVersion) && slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return len(source.SkillForks) > 0 })
}

// provenanceRaise returns data, the configuration config was read from, with minTrailguideVersion raised to version,
// this build's version, when needsProvenanceRaise applies and version is a release, the version it set, and the
// warning that the repository's library check workflow installs an older release; edited is nil when it raises
// nothing.
func provenanceRaise(ctx context.Context, root *os.Root, data []byte, config rules.Configuration, version string) (edited []byte, raised string, warnings []string, err error) {
	if !needsProvenanceRaise(config) {
		return nil, "", nil, nil
	}
	release, ok := minimumRaise(config, version)
	if !ok {
		return nil, "", nil, nil
	}
	if edited, _, err = setMinimumVersion(data, config.Library, release); err != nil {
		return nil, "", nil, err
	}
	workflow, err := checkWorkflowRelease(ctx, root)
	if err != nil {
		return nil, "", nil, err
	}
	if workflow != nil && workflow.Compare(release) < 0 {
		warnings = append(warnings, library.CheckWorkflowRaiseWarning(*workflow, release))
	}
	return edited, release.String(), warnings, nil
}

// layoutRaiseWarning says that a move out of the previous configuration or layout, or a fork's recorded origin, set
// minTrailguideVersion to raised.
func layoutRaiseWarning(raised string) string {
	return fmt.Sprintf("Set minTrailguideVersion to %s, so older releases refuse the project instead of misreading its configuration or layout, moving it back, or stripping the origin a fork's installed copy records. Teammates need trailguide %s or newer.", raised, raised)
}
