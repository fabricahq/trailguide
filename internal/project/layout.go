// Find where a project keeps its managed trees, and refuse the previous layout, which only sync and migrate move.

package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/librarytree"
)

// managedLayout is where a project keeps its vendor snapshots and generated output: at the top of the Trail Guide
// directory, or, when previous is set, under _managed/, where Trail Guide 0.8 to 0.10 kept them. A project in the
// previous layout keeps RULES.md and SKILLS.md in its generated tree.
type managedLayout struct {
	vendor, generated filetxn.Target
	previous          bool
}

// currentLayout keeps the managed trees at the top of the Trail Guide directory.
var currentLayout = managedLayout{vendor: filetxn.Vendor, generated: filetxn.Generated}

// vendorLocation names the vendor folder in diagnostics, from the repository root.
func (l managedLayout) vendorLocation() string {
	return librarytree.Directory + "/" + string(l.vendor) + "/"
}

// readLayout returns where the project at root keeps its managed trees. A project with neither tree uses the current
// layout. It fails with mixed-layout when a tree under _managed/ and a current tree are both present, which no command
// writes. An empty _managed/, or an empty current tree, doesn't count, so a migration can move past either.
func readLayout(root *os.Root) (managedLayout, error) {
	previous := []string{}
	for _, name := range []string{librarytree.PreviousVendor, librarytree.PreviousGenerated} {
		present, err := present(root, name)
		if err != nil {
			return managedLayout{}, err
		}
		if present {
			previous = append(previous, name)
		}
	}
	if len(previous) == 0 {
		return currentLayout, nil
	}
	current := false
	for _, target := range []filetxn.Target{filetxn.Vendor, filetxn.Generated} {
		found, err := present(root, string(target))
		if err != nil {
			return managedLayout{}, err
		}
		if found {
			entries, err := fs.ReadDir(root.FS(), string(target))
			found = err != nil || len(entries) > 0
		}
		current = current || found
	}
	if current {
		return managedLayout{}, failure("mixed-layout", fmt.Sprintf(".trailguide/%s/ and .trailguide/%s/ or %s/, where Trail Guide 0.11 and later keep them, are both present. Migrate never writes both, so a merge combined a migrated branch with one that wasn't. Take one branch's .trailguide/%s/, %s/, and %s/ folders and %s, then run trailguide project sync, which moves the project if you kept _managed/ and rebuilds it either way", previous[0], librarytree.Vendor, librarytree.Generated, librarytree.Managed, librarytree.Vendor, librarytree.Generated, lockFile), nil)
	}
	return managedLayout{vendor: filetxn.PreviousVendor, generated: filetxn.PreviousGenerated, previous: true}, nil
}

// present reports whether name exists in root, without following a link.
func present(root *os.Root, name string) (bool, error) {
	_, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check for .trailguide/%s: %w", name, err)
	}
	return true, nil
}

// layoutMigrationNeeded is the failure of every command but sync and migrate in a project in the previous layout.
func layoutMigrationNeeded() error {
	return failure("layout-migration-needed", fmt.Sprintf("the project keeps .trailguide/%s/ where Trail Guide 0.8 to 0.10 did. Run trailguide project migrate once to move its vendor/ and generated/ folders to .trailguide/, RULES.md and SKILLS.md beside the configuration, and any skill in an origin folder to .trailguide/skills/<name>/, which moves no source, and commit the result", librarytree.Managed), nil)
}

// skillsMigrationNeeded is the layout-migration-needed failure of a project whose vendor/ and generated/ have the
// current layout but whose authored skills sit in origin folders, as Trail Guide 0.9 and 0.10 kept them.
func skillsMigrationNeeded() error {
	return failure("layout-migration-needed", "the project keeps its skills in .trailguide/skills/<origin>/ folders, as Trail Guide 0.9 and 0.10 did. Run trailguide project migrate once to move each skill to .trailguide/skills/<name>/, rewriting its links for the move, and commit the result", nil)
}
