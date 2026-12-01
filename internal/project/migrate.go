// Move a project from the layout Trail Guide 0.8 to 0.10 wrote to the current one, offline, in one transaction.

package project

import (
	"context"
	"maps"

	"github.com/fabricahq/trailguide/internal/filetxn"
)

// MigrateResult reports what Migrate moved or, for a dry run, would move. Migrated is false when the project already
// has the current layout, and the lists are then empty.
type MigrateResult struct {
	FileChanges
	Migrated bool `json:"migrated"`
	DryRun   bool `json:"dryRun"`
}

// Migrate moves a project whose vendor/ and generated/ folders are under _managed/, where Trail Guide 0.8 to 0.10
// kept them, to the current layout: vendor/ and generated/ at the top of the Trail Guide directory, RULES.md and
// SKILLS.md beside the configuration, and the landing README.md with the full guide in generated/GUIDE.md. It
// builds from the snapshots the project already has, so it needs no network and moves no source, and it refreshes
// the Trail Guide section of AGENTS.md and the installed skill folders in the same transaction. With dryRun, it
// reports the changes without writing. A project already in the current layout is left as it is.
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
		snapshots, err := decodeSnapshots(before.config, stored, treeFiles(before.vendor))
		if err != nil {
			return err
		}
		vendor, lock, err := encodeSnapshots(before.config, snapshots, stored)
		if err != nil {
			return err
		}
		guide, err := planProjectGuide(ctx, root)
		if err != nil {
			return err
		}
		output, err := prepareRecorded(ctx, before, stored, options)
		if err != nil {
			return err
		}
		installs, err := planSkillFolders(ctx, root, before.generated, output)
		if err != nil {
			return err
		}
		agents, err := planAgentsSection(ctx, root, before.config, options.ToolVersion)
		if err != nil {
			return err
		}
		defer agents.close()
		changes := compareFiles(managedFiles(before.layout, before.lock, treeFiles(before.vendor), treeFiles(before.generated), before.indexes), managedFiles(currentLayout, lock, vendor, output.Files, output.Indexes))
		// The report's paths are relative to the Trail Guide directory, one folder below the repository root.
		mergeChanges(&changes, prefixChanges(installs.changes, "../"))
		changes.Warnings = append(retiredCitationWarnings(output), output.ExcludedUses...)
		changes.ExcludedSkillLinks = output.ExcludedLinks
		targets := map[filetxn.Target]map[string][]byte{filetxn.Vendor: vendor, filetxn.Generated: output.Files, filetxn.Lock: {lockFile: lock}, before.layout.vendor: nil, before.layout.generated: nil}
		includeIndexes(targets, output)
		maps.Copy(targets, installs.targets)
		executable := maps.Clone(installs.executable)
		executable[filetxn.Vendor] = vendorExecutable(snapshots)
		includeProjectGuide(targets, guide, &changes)
		agents.include(targets, &changes)
		changes.Recovered = result.Recovered
		result.FileChanges = changes
		if dryRun {
			return nil
		}
		return w.ApplyModes(targets, executable, func() error {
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
			return requireGuideUnchanged(ctx, root, guide)
		})
	})
	if err != nil {
		return MigrateResult{}, err
	}
	return result, nil
}
