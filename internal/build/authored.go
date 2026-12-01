// Place a project's authored files where their links resolve: in the Trail Guide directory, or, for a library of
// library schema version 3, at the repository root.

package build

import (
	"strings"

	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
)

// localLayout returns the layout of the project's authored rules and shared assets: the layout its library section
// declares when the repository is a library, whose own rules are the ones it publishes, and otherwise the nested
// layout, in the Trail Guide directory.
func localLayout(config rules.Configuration) librarytree.Layout {
	if config.Library != nil {
		return librarytree.LayoutFor(config.Library.SchemaVersion)
	}
	return librarytree.NestedLayout
}

// authoredLocation returns where the authored file keyed file sits, for messages: its path in the Trail Guide
// directory in the nested layout, such as rules/techs/go/errors.md or assets/diagram.svg, and its path from the
// repository root in the root layout, such as rules/techs/go/errors.md or rules/assets/diagram.svg. Authored files
// are keyed as a library keys its files: a shared asset is keyed assets/<path>, and every other file by its path in
// rules/, such as techs/go/errors.md.
func authoredLocation(file string, layout librarytree.Layout) string {
	return strings.TrimPrefix(layout.RepositoryPath(file), librarytree.Directory+"/")
}

// authoredTarget resolves destination, a link in the authored file keyed file, from where layout places that file,
// and returns the key of the authored file it names, as rules.LibraryTarget does for a library file. A link outside
// the rules and shared assets fails, because authored files can depend only on each other.
func authoredTarget(destination, file string, layout librarytree.Layout) (target, suffix string, local bool, err error) {
	target, suffix, local, err = rules.RelativeTarget(destination, layout.RepositoryPath(file))
	if err != nil || !local {
		return "", "", local, err
	}
	if strings.HasPrefix(destination, "/") && !layout.AtRoot() {
		target = librarytree.Directory + "/" + target
	}
	key, err := authoredKey(target, authoredLocation(file, layout), layout)
	return key, suffix, true, err
}

// authoredKey returns the key of the authored file at target, a repository path that a link in the authored file at
// location names. It fails for a path outside the rules and shared assets.
func authoredKey(target, location string, layout librarytree.Layout) (string, error) {
	if key, ok := layout.LibraryPath(target); ok {
		if first, _, _ := strings.Cut(key, "/"); first == "techs" || first == "practices" || first == "assets" {
			return key, nil
		}
	}
	return "", invalid(location, "links to "+strings.TrimPrefix(target, librarytree.Directory+"/")+", which is outside "+layout.RulesFolder()+"/ and "+layout.AssetsFolder()+"/; link to this rule's own assets directory, or to a shared asset in "+layout.AssetsFolder()+"/")
}
