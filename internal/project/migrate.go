// Move a project from the layout Trail Guide 0.8 to 0.10 wrote to the current one, offline, in one transaction.

package project

import (
	"context"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
)

// MigrateResult reports what Migrate moved or, for a dry run, would move. Migrated is false when the project already
// has the current layout, and the lists are then empty. SetsMinimumVersion is the release Migrate sets
// minTrailguideVersion to, or empty when it leaves the field as it is.
type MigrateResult struct {
	FileChanges
	Migrated           bool   `json:"migrated"`
	DryRun             bool   `json:"dryRun"`
	SetsMinimumVersion string `json:"setsMinTrailguideVersion,omitempty"`
}

// Migrate moves a project whose vendor/ and generated/ folders are under _managed/, where Trail Guide 0.8 to 0.10
// kept them, to the current layout: vendor/ and generated/ at the top of the Trail Guide directory, RULES.md and
// SKILLS.md beside the configuration, and the landing README.md with the full guide in generated/GUIDE.md. It
// builds from the snapshots the project already has, so it needs no network and moves no source, and it refreshes
// the Trail Guide section of AGENTS.md and the installed skill folders in the same transaction. A release build also
// raises minTrailguideVersion to its own version, so the releases that wrote the previous layout refuse the project
// instead of moving it back. With dryRun, it reports the changes without writing. A project already in the current
// layout is left as it is. It fails, writing nothing and returning a zero result, when the project mixes both layouts
// (layout-mixed), when its snapshots don't match the lock, or when a file it reads changes before it writes
// (concurrent-change).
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
	err = withWriter(ctx, root, options.ToolVersion, func(w *filetxn.Writer) error {
		result.Recovered = w.Recovered()
		before, err := readProject(ctx, root)
		if err != nil {
			return err
		}
		if !before.layout.previous {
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
		result.SetsMinimumVersion = raisedMinimum(before.config, options.ToolVersion)
		changes, err := install(ctx, root, w, before, installation{guide: guide, config: before.config, stored: stored, imported: imported, options: options, dryRun: dryRun})
		if err != nil {
			return err
		}
		changes.Recovered = result.Recovered
		result.FileChanges = changes
		return nil
	})
	if err != nil {
		return MigrateResult{}, err
	}
	return result, nil
}

// recordedLibraries returns each configured source as its vendor snapshot holds it, verified against the lock, in
// the form install takes from an import, so a command can rebuild the project without the network.
func recordedLibraries(ctx context.Context, state projectState, stored sourceRecords) (map[string]imports.Library, error) {
	snapshots, err := decodeSnapshots(state.config, stored, treeFiles(state.vendor))
	if err != nil {
		return nil, err
	}
	if err := verifyExecutable(snapshots, state.vendor); err != nil {
		return nil, err
	}
	result := map[string]imports.Library{}
	for _, source := range state.config.Sources {
		catalog, err := loadSnapshot(ctx, source, snapshots[source.Name])
		if err != nil {
			return nil, err
		}
		result[source.Name] = imports.Library{Catalog: catalog, Snapshot: snapshots[source.Name], Warnings: []string{}, GroupMetadata: map[string][]byte{}}
	}
	return result, nil
}
