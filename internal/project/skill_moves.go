// Move a project's authored skills out of the origin folders Trail Guide 0.9 kept them in.

package project

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillrefs"
	"github.com/fabricahq/trailguide/internal/skills"
)

// requireSkillsMoved fails with layout-migration-needed when a project, as config describes it, keeps a skill in an
// origin folder, as Trail Guide 0.9 did. Only sync and migrate move it, so every other command asks to migrate
// before it reads or writes anything else. A library keeps its own layout, so it passes.
func requireSkillsMoved(ctx context.Context, root *os.Root, config rules.Configuration) error {
	if !config.SkillOrigins().Flat {
		return nil
	}
	tree, err := filetxn.ReadTree(ctx, root, skills.Directory)
	if err != nil || tree == nil {
		return err
	}
	return requireNoOriginFolders(skills.DiscoverLayout(slices.Collect(maps.Keys(tree.Files))))
}

// requireNoOriginFolders fails with layout-migration-needed when layout, a project's discovered skill layout, has a
// skill in an origin folder.
func requireNoOriginFolders(layout map[string]string) error {
	if slices.ContainsFunc(slices.Collect(maps.Values(layout)), func(folder string) bool { return folder != "" }) {
		return skillsMigrationNeeded()
	}
	return nil
}

// atStoredPaths returns err with the location of a validation error inside a skill that moves, as moves lists them,
// changed back to the skill's folder on disk: the project is checked as the moves leave it, but until they're written
// the person edits the skill where it sits.
func atStoredPaths(err error, moves []skillMove) error {
	var validation errs.ValidationError
	if len(moves) == 0 || !errors.As(err, &validation) {
		return err
	}
	for _, prefix := range []string{librarytree.Directory + "/", ""} {
		for _, move := range moves {
			moved := prefix + skills.Directory + "/" + move.name
			if rest, inside := strings.CutPrefix(validation.ValidationLocation(), moved); inside && (rest == "" || strings.HasPrefix(rest, "/")) {
				return &ValidationError{Location: prefix + skills.Directory + "/" + skills.Folder(move.origin, move.name) + rest, Problem: validation.ValidationProblem()}
			}
		}
	}
	return err
}

// skillMove is an authored skill that moves from its origin folder, skills/<origin>/<name>, to skills/<name>.
type skillMove struct{ origin, name string }

// flattenedSkills returns tree, a project's skills/ folder, with each skill that sits in an origin folder, as Trail
// Guide 0.9 kept them, moved directly into skills/ and its Markdown links rewritten for the move, and the
// moves, sorted by name. A link into skills/<source>/<name>, for any of sources, the project's source names, names
// skills/<name> too, where the flat layout links to the skill source installs. It returns tree and no moves when no
// skill sits in an origin folder. It fails for the first problem a move can't fix, such as two skills with one name,
// which the project must settle by hand.
func flattenedSkills(tree *filetxn.Tree, sources []string) (*filetxn.Tree, []skillMove, error) {
	if tree == nil {
		return nil, nil, nil
	}
	problems := skills.LayoutProblems(slices.Collect(maps.Keys(tree.Files)), tree.Directories, skills.Origins{Flat: true})
	moves := []skillMove{}
	for _, problem := range problems {
		if problem.MoveTo == "" {
			// authoredSkills reports it, with the rest of the layout's problems.
			return tree, nil, nil
		}
		origin, name, _ := strings.Cut(strings.TrimPrefix(problem.Location, skills.Directory+"/"), "/")
		moves = append(moves, skillMove{origin, name})
	}
	if len(moves) == 0 {
		return tree, nil, nil
	}
	slices.SortFunc(moves, func(a, b skillMove) int { return strings.Compare(a.name, b.name) })
	origins, linked := map[string]bool{}, map[string]bool{}
	for _, move := range moves {
		origins[move.origin] = true
		linked[move.origin] = true
	}
	for _, source := range sources {
		linked[source] = true
	}
	moved := func(file string) (string, bool) {
		for _, move := range moves {
			if rest, inside := strings.CutPrefix(file, move.origin+"/"+move.name+"/"); inside {
				return move.name + "/" + rest, true
			}
		}
		return file, false
	}
	result := &filetxn.Tree{Files: map[string][]byte{}, Directories: []string{}, Executable: []string{}}
	for file, data := range tree.Files {
		next, inMove := moved(file)
		if inMove {
			var err error
			if data, err = rewriteSkillMoveLinks(skillsPath(file), skillsPath(next), data, linked); err != nil {
				return nil, nil, err
			}
		}
		result.Files[next] = data
	}
	for _, directory := range tree.Directories {
		if origins[directory] {
			continue
		}
		next, _ := moved(directory + "/")
		result.Directories = append(result.Directories, strings.TrimSuffix(next, "/"))
	}
	for _, file := range tree.Executable {
		next, _ := moved(file)
		result.Executable = append(result.Executable, next)
	}
	slices.Sort(result.Directories)
	result.Directories = slices.Compact(result.Directories)
	slices.Sort(result.Executable)
	return result, moves, nil
}

// skillsPath returns the repository path of file, a path relative to the project's skills/ folder.
func skillsPath(file string) string {
	return librarytree.Directory + "/" + skills.Directory + "/" + file
}

// rewriteSkillMoveLinks returns data, the file at repository path from that moves to to, with each relative link
// rewritten for the flat layout: a link into skills/<origin>/<name>, for any of origins, names skills/<name>, where
// that skill sits, or, for a source's skill, where the flat layout links to its installed copy; any other link keeps
// its target. A link whose text still names its target from the new place keeps its text. A file that isn't Markdown
// is returned as it is.
func rewriteSkillMoveLinks(from, to string, data []byte, origins map[string]bool) ([]byte, error) {
	if !skillrefs.IsMarkdown(from) {
		return data, nil
	}
	text := string(data)
	start := rules.MarkdownBodyStart(text)
	destinations, err := rules.MarkdownDestinations(text[start:])
	if err != nil {
		return nil, invalidSnapshot(from, "its links can't be located in the Markdown, so migrate can't move the skill: "+err.Error())
	}
	inSkills := librarytree.Directory + "/" + skills.Directory + "/"
	var out []byte
	last := 0
	for _, destination := range destinations {
		if strings.HasPrefix(destination.Value, "#") || strings.HasPrefix(destination.Value, "?") || strings.HasPrefix(destination.Value, "/") {
			continue
		}
		target, suffix, local, err := rules.RelativeTarget(destination.Value, from)
		if err != nil || !local {
			continue
		}
		after := target
		if rest, inside := strings.CutPrefix(target, inSkills); inside {
			if origin, inner, nested := strings.Cut(rest, "/"); nested && origins[origin] {
				after = inSkills + inner
			}
		}
		if kept, _, _, err := rules.RelativeTarget(destination.Value, to); err == nil && kept == after {
			continue
		}
		value := rules.RelativeLink(to, after)
		if strings.HasSuffix(strings.TrimSuffix(destination.Value, suffix), "/") && !strings.HasSuffix(value, "/") {
			value += "/"
		}
		value += suffix
		if value == destination.Value {
			continue
		}
		out = append(out, data[last:start+destination.Start]...)
		out = append(out, rules.EscapeDestination(value)...)
		last = start + destination.End
	}
	if out == nil {
		return data, nil
	}
	return append(out, data[last:]...), nil
}

// skillMoveTargets adds to targets, executable, and changes the writes that move each of moves out of its origin
// folder: the folder in skills/<origin>/ removed, and the skill's files, from moved, the flattened skills/ folder,
// written to skills/<name>/. Change paths are relative to the Trail Guide directory.
func skillMoveTargets(moves []skillMove, before, moved *filetxn.Tree, targets map[filetxn.Target]map[string][]byte, executable map[filetxn.Target][]string, changes *FileChanges) {
	// replaced holds each origin folder a moved skill of that name replaces whole, which removes the origin folder's
	// other skills with it, so none of them gets a removal of its own nested in that replacement.
	replaced := map[string]bool{}
	for _, move := range moves {
		replaced[move.name] = true
	}
	for _, move := range moves {
		files := map[string][]byte{}
		for file, data := range moved.Files {
			if rest, inside := strings.CutPrefix(file, move.name+"/"); inside {
				files[rest] = data
				changes.Added = append(changes.Added, path.Join(skills.Directory, file))
			}
		}
		for file := range before.Files {
			if strings.HasPrefix(file, move.origin+"/"+move.name+"/") {
				changes.Removed = append(changes.Removed, path.Join(skills.Directory, file))
			}
		}
		running := []string{}
		for _, file := range moved.Executable {
			if rest, inside := strings.CutPrefix(file, move.name+"/"); inside {
				running = append(running, rest)
			}
		}
		if !replaced[move.origin] {
			targets[filetxn.AuthoredSkill(move.origin, move.name)] = nil
		}
		targets[filetxn.AuthoredSkill("", move.name)] = files
		executable[filetxn.AuthoredSkill("", move.name)] = running
	}
	slices.Sort(changes.Added)
	slices.Sort(changes.Removed)
}

// sourceNames returns the names of config's sources.
func sourceNames(config rules.Configuration) []string {
	names := make([]string, 0, len(config.Sources))
	for _, source := range config.Sources {
		names = append(names, source.Name)
	}
	return names
}
