// Move a project from the configuration and layout earlier releases wrote to the current ones, offline, in one
// transaction.

package project

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
)

// MigrateResult reports what Migrate moved or, for a dry run, would move. Migrated is false when the project already
// has the current configuration and layout, and the lists are then empty. SetsMinimumVersion is the release Migrate
// sets minTrailguideVersion to, or empty when it leaves the field as it is.
type MigrateResult struct {
	FileChanges
	Migrated           bool   `json:"migrated"`
	DryRun             bool   `json:"dryRun"`
	SetsMinimumVersion string `json:"setsMinTrailguideVersion,omitempty"`
	// LibraryConfiguration reports that config.yaml stays at schema version 2 because it has a library section, which
	// trailguide library migrate moves, with the rest of the configuration.
	LibraryConfiguration bool `json:"libraryConfiguration,omitempty"`
}

// Migrate moves a project's configuration of schema version 2, which Trail Guide 0.10 and earlier wrote, to version
// 3, as rules.MigrateConfiguration moves it. It moves a project whose vendor/ and generated/ folders are under
// _managed/, where Trail Guide 0.8 and 0.9 kept them, to the current layout: vendor/ and generated/ at the top of the
// Trail Guide directory, RULES.md and SKILLS.md beside the configuration, and the landing README.md with the full
// guide in generated/GUIDE.md. It also moves each skill in skills/<origin>/<name>/, where Trail Guide 0.9 kept it, to
// skills/<name>/, rewriting its relative links for the move and removing the emptied origin folders; a project needs
// only the moves it has. It builds from the snapshots the project already has, so it needs no network and moves no
// source, and it refreshes the Trail Guide section of AGENTS.md and the installed skill folders in the same
// transaction. A release build also raises minTrailguideVersion to its own version, so the releases that wrote the
// previous configuration or layout refuse the project instead of misreading it or moving it back. With dryRun, it
// reports the changes without writing. A project already current is left as it is. It fails, writing nothing and
// returning a zero result, when the project mixes both layouts (mixed-layout), when its snapshots don't match the
// lock, or when a file it reads changes before it writes (concurrent-change).
func Migrate(ctx context.Context, options Options, dryRun bool) (MigrateResult, error) {
	if err := ctx.Err(); err != nil {
		return MigrateResult{}, err
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		return MigrateResult{}, err
	}
	defer root.Close()
	result := MigrateResult{DryRun: dryRun, FileChanges: compareFiles(nil, nil)}
	err = withWriter(ctx, root, options.ToolVersion, func(w *filetxn.Writer) (err error) {
		result.Recovered = w.Recovered()
		before, err := readProjectState(ctx, root, true)
		if err != nil {
			return err
		}
		// The project is checked as the skill moves leave it, so a problem in a skill not yet moved names where it sits.
		defer func() { err = atStoredPaths(err, before.skillMoves) }()
		if !before.previousLayout() && before.configMigration == nil {
			result.LibraryConfiguration = before.config.Schema < rules.CurrentSchema
			return nil
		}
		result.Migrated = true
		stored, err := readRecords(before.config, before.lock, treeFiles(before.vendor), before.layout, false, nil)
		if err != nil {
			return err
		}
		imported, err := recordedLibraries(ctx, before, stored)
		if err != nil {
			return err
		}
		guide, err := planProjectGuide(ctx, root)
		if err != nil {
			return err
		}
		in := installation{guide: guide, config: before.config, edited: before.configMigration, stored: stored, imported: imported, options: options, dryRun: dryRun}
		raised, raiseWarnings, err := raiseForLayoutMove(ctx, root, before, &in)
		if err != nil {
			return err
		}
		changes, err := install(ctx, root, w, before, in)
		if err != nil {
			return err
		}
		result.SetsMinimumVersion = raised
		changes.Warnings = append(changes.Warnings, raiseWarnings...)
		changes.Recovered = result.Recovered
		result.FileChanges = changes
		return nil
	})
	if err != nil {
		return MigrateResult{}, err
	}
	// An unedited skills/README.md from an older release names the previous configuration or layout; it's authored
	// content, outside the transaction's targets, so a second step replaces it, which running migrate again redoes.
	refreshed, err := refreshSkillsGuide(ctx, root, options.ToolVersion, dryRun)
	if err != nil {
		return MigrateResult{}, err
	}
	if refreshed != "" {
		result.Migrated = true
		result.Changed = append(result.Changed, refreshed)
		slices.Sort(result.Changed)
	}
	return result, nil
}

// refreshSkillsGuide replaces an unedited skills/README.md that an older release wrote with the current one, or, with
// dryRun, only reports that it would. It returns the file's path in the Trail Guide directory, or empty when the file
// is missing, current, or edited.
func refreshSkillsGuide(ctx context.Context, root *os.Root, version string, dryRun bool) (string, error) {
	refresh, err := skillsGuideRefresh(ctx, root)
	if err != nil || refresh == nil || refresh.Previous == nil {
		return "", err
	}
	if dryRun {
		return refresh.Path, nil
	}
	if _, err := edit(ctx, root, version, func() ([]filetxn.File, error) {
		current, err := skillsGuideRefresh(ctx, root)
		if err != nil || current == nil || current.Previous == nil {
			return nil, err
		}
		return []filetxn.File{*current}, nil
	}); err != nil {
		return "", err
	}
	return refresh.Path, nil
}

// recordedLibraries returns each configured source as its vendor snapshot holds it, verified against the lock, in
// the form install takes from an import, so a command can rebuild the project without the network.
func recordedLibraries(ctx context.Context, state projectState, stored sourceRecords) (map[string]imports.Library, error) {
	snapshots, err := decodeSnapshots(state.config, stored, treeFiles(state.vendor))
	if err != nil {
		return nil, inVendorFolder(err, state.layout)
	}
	if err := verifyExecutable(snapshots, state.vendor); err != nil {
		return nil, inVendorFolder(err, state.layout)
	}
	result := map[string]imports.Library{}
	for _, source := range state.config.Sources {
		catalog, err := loadSnapshot(ctx, source, snapshots[source.Name])
		if err != nil {
			return nil, inVendorFolder(err, state.layout)
		}
		result[source.Name] = imports.Library{Catalog: catalog, Snapshot: snapshots[source.Name], Warnings: []string{}, GroupMetadata: map[string][]byte{}}
	}
	return result, nil
}

// inVendorFolder returns err, a snapshot problem located in vendor/, located in layout's vendor folder instead, so a
// project still under _managed/ hears where the file is now.
func inVendorFolder(err error, layout managedLayout) error {
	var problem *ValidationError
	if !layout.previous || !errors.As(err, &problem) {
		return err
	}
	rest, ok := strings.CutPrefix(problem.Location, librarytree.Vendor)
	if !ok || (rest != "" && !strings.HasPrefix(rest, "/")) {
		return err
	}
	moved := *problem
	moved.Location = string(layout.vendor) + rest
	return &moved
}
