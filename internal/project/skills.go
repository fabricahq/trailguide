// Read a project's authored skills, and plan the installed skill folders build, sync, and update replace or remove.

package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/fabricahq/trailguide/internal/build"
	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
)

// authoredSkills returns the authored skills in tree, the project's skills/ folder, by ID, skills/<name>, as
// skills.Read finds them in the origin folders config's skill origins give them: the library's name for the
// library's own skills and the source's name for a fork, or, in a project, directly in skills/. It fails for the first
// problem skills.Read reports that no move fixes. Otherwise, a library whose skill folders sit directly in skills/, as
// Trailguide 0.8 and earlier kept them, fails with skillFolderMoves, and a project whose skills sit in origin
// folders, as Trailguide 0.9 kept them, fails with skillsMigrationNeeded. A nil tree has none. In a library
// of library schema version 3, tree is skills/dist/, whose skills skills.ReadBuilt reads.
func authoredSkills(config rules.Configuration, tree *filetxn.Tree) (map[string]skills.Skill[[]byte], error) {
	if tree == nil {
		return map[string]skills.Skill[[]byte]{}, nil
	}
	// A library of library schema version 3 keeps its own skills as library build makes them, one folder per skill.
	if contentLayout(config).AtRoot() {
		folder := librarytree.RootLayout.SkillsFolder()
		found, problems := skills.ReadBuilt(tree.Files, tree.Executable, tree.Directories, folder)
		if len(problems) > 0 {
			return nil, &ValidationError{Location: problems[0].Location, Problem: problems[0].Problem + ". Edit skills/src/, then run trailguide library build"}
		}
		return found, nil
	}
	origins := config.SkillOrigins()
	found, problems := skills.Read(tree.Files, tree.Executable, tree.Directories, origins)
	if len(problems) == 0 {
		return found, nil
	}
	moves := make([][2]string, 0, len(problems))
	for _, problem := range problems {
		if problem.MoveTo == "" {
			return nil, &ValidationError{Location: ".trailguide/" + problem.Location, Problem: problem.Problem}
		}
		moves = append(moves, [2]string{".trailguide/" + problem.Location + "/", ".trailguide/" + problem.MoveTo + "/"})
	}
	if origins.Flat {
		// readProject moves a project's skills out of their origin folders, so only a write that skips it gets here.
		return nil, skillsMigrationNeeded()
	}
	return nil, &ValidationError{Location: ".trailguide/" + skills.Directory + "/", Problem: skillFolderMoves(origins.Own, moves)}
}

// skillFolderMoves tells a project whose skill folders sit directly in skills/ that each belongs in the folder for its
// origin, own for the project's own skills, listing each of moves, a folder and where it belongs, from the
// repository root, and what to do once they're moved.
func skillFolderMoves(own string, moves [][2]string) string {
	return fmt.Sprintf("this version of Trailguide reads each skill in .trailguide/skills/ from a folder for its origin: %s/ for this project's own skills, and a source's name for a fork of that source's skill. It doesn't move skills itself, so move each folder below, then run the command again:\n\n", own) +
		moveList(moves, 0) +
		"\n\nA skill's ID, such as skills/review, doesn't change, so config.yaml needs no edits. A moved skill sits one folder deeper, so check each link from it to a file outside its folder:\n\n" +
		"  - A link to a file that doesn't move needs one more ../, such as ../../../assets/checklist.md.\n" +
		"  - A link to a skill that moves into the same origin folder stays as it is, such as ../review/SKILL.md.\n" +
		"  - A link to a skill that moves into another origin folder names that folder, such as ../../pstack/show/SKILL.md.\n\n" +
		"Then trailguide project build names any link left broken."
}

// skillFolderPath returns the path, in the Trailguide directory, of the folder of skill name in the origin folder
// origin, or directly in skills/ when origin is empty, as in a project: skills/release-checklist.
func skillFolderPath(origin, name string) string {
	return path.Join(skills.Directory, skills.Folder(origin, name))
}

// requireNoSkillNamed fails when the Trailguide directory has the folder of skill name in the origin folder origin,
// or a skill named name in any origin folder, since a skill's name is its ID. With no origin, as in a project, it also
// fails while any skill still sits in an origin folder, until migrate moves it.
func requireNoSkillNamed(ctx context.Context, root *os.Root, origin, name string) error {
	if err := filetxn.RequireAbsent(ctx, root, skillFolderPath(origin, name)); err != nil {
		return err
	}
	tree, err := filetxn.ReadTree(ctx, root, skills.Directory)
	if err != nil || tree == nil {
		return err
	}
	layout := skills.DiscoverLayout(slices.Collect(maps.Keys(tree.Files)))
	if other, taken := layout[name]; taken {
		return failure("already-exists", skillFolderPath(other, name)+": already a skill named "+name+", and a skill's name is its ID; choose a different name", nil)
	}
	if origin == "" {
		// A new skill beside skills in origin folders would leave the project half moved.
		return requireNoOriginFolders(layout)
	}
	return nil
}

// skillInstall is what a write does to the installed skill folders: the targets and executable files it passes to
// filetxn, the folders it touches as read before planning, and the file changes, by path from the repository root.
type skillInstall struct {
	targets    map[filetxn.Target]map[string][]byte
	executable map[filetxn.Target][]string
	// read holds each folder the write touches, by path from the repository root, as read before planning; a
	// folder that was absent is nil.
	read    map[string]*filetxn.Tree
	changes FileChanges
	// folders lists, sorted by folder, each installed skill folder the write adds, replaces, or removes.
	folders []skillFolderChange
}

// skillFolderChange is one installed skill folder a write adds, replaces, or removes, as check reports it.
type skillFolderChange struct {
	// Folder is the folder's path from the repository root, such as .claude/skills/tdd.
	Folder string
	// Skill is the project ID of the skill installed there, as the generated or the current installed-skills.json
	// record names it.
	Skill string
	// Kind is MissingSkill for a folder the write adds, ModifiedSkill for one it replaces, and UnexpectedSkill for
	// one it removes.
	Kind ProblemKind
}

// planSkillFolders plans the installed skill folders of output, given generated, the generated tree before the
// write, whose installed-skills.json lists the folders Trailguide installed. It replaces each folder output
// installs whose files differ, and removes each folder Trailguide installed that output no longer installs. root is
// the project's Trailguide directory, whose parent is the repository root. It fails with skill-folder-not-managed
// when a folder output installs already exists and Trailguide didn't install it, and with unsafe-path when a skill
// target's folder is a symbolic link.
func planSkillFolders(ctx context.Context, root *os.Root, generated *filetxn.Tree, output build.Output) (skillInstall, error) {
	plan := skillInstall{targets: map[filetxn.Target]map[string][]byte{}, executable: map[filetxn.Target][]string{}, read: map[string]*filetxn.Tree{}}
	installed := build.InstalledSkillIDs(treeFiles(generated)[build.InstalledSkillsFile])
	owned := slices.Sorted(maps.Keys(installed))
	installing := build.InstalledSkillIDs(output.Files[build.InstalledSkillsFile])
	touched := slices.Sorted(maps.Keys(output.Skills))
	for _, folder := range owned {
		if !slices.Contains(touched, folder) {
			touched = append(touched, folder)
		}
	}
	slices.Sort(touched)
	if len(touched) == 0 {
		plan.changes = compareFiles(nil, nil)
		return plan, nil
	}
	read, err := readSkillFolders(ctx, root, touched)
	if err != nil {
		return skillInstall{}, err
	}
	plan.read = read
	before, after := map[string][]byte{}, map[string][]byte{}
	modeChanged := []string{}
	for _, folder := range touched {
		current := read[folder]
		want, installs := output.Skills[folder]
		if current != nil && !slices.Contains(owned, folder) {
			return skillInstall{}, failure("skill-folder-not-managed", fmt.Sprintf("%s already exists, and Trailguide didn't install it, so it won't replace it. Move or delete the folder, or stop including the skill that installs there, then run the command again.", folder), nil)
		}
		if current != nil {
			for name, data := range current.Files {
				before[folder+"/"+name] = data
			}
		}
		if !installs {
			if current != nil {
				plan.targets[filetxn.SkillFolder(folder)] = nil
				plan.folders = append(plan.folders, skillFolderChange{Folder: folder, Skill: installed[folder], Kind: UnexpectedSkill})
			}
			continue
		}
		for name, data := range want.Files {
			after[folder+"/"+name] = data
		}
		var executable []string
		if current != nil {
			executable = current.Executable
			for name := range want.Files {
				if _, ok := current.Files[name]; ok && slices.Contains(executable, name) != slices.Contains(want.Executable, name) {
					modeChanged = append(modeChanged, folder+"/"+name)
				}
			}
		}
		if current != nil && maps.EqualFunc(current.Files, want.Files, bytes.Equal) && slices.Equal(nonNil(executable), want.Executable) {
			continue
		}
		target := filetxn.SkillFolder(folder)
		plan.targets[target] = want.Files
		plan.executable[target] = want.Executable
		kind := ModifiedSkill
		if current == nil {
			kind = MissingSkill
		}
		plan.folders = append(plan.folders, skillFolderChange{Folder: folder, Skill: installing[folder], Kind: kind})
	}
	plan.changes = compareFiles(before, after)
	for _, name := range modeChanged {
		if !slices.Contains(plan.changes.Changed, name) {
			plan.changes.Changed = append(plan.changes.Changed, name)
		}
	}
	slices.Sort(plan.changes.Changed)
	return plan, nil
}

// requireSkillFoldersUnchanged fails with concurrent-change when a folder plan read changed since, so a write never
// replaces or removes edits made while it ran.
func requireSkillFoldersUnchanged(ctx context.Context, root *os.Root, plan skillInstall) error {
	if len(plan.read) == 0 {
		return nil
	}
	after, err := readSkillFolders(ctx, root, slices.Sorted(maps.Keys(plan.read)))
	if err != nil {
		return err
	}
	for folder, tree := range plan.read {
		if (tree == nil) != (after[folder] == nil) || (tree != nil && tree.Digest() != after[folder].Digest()) {
			return failure("concurrent-change", folder+": the installed skill folder changed during the operation; retry after edits finish", nil)
		}
	}
	return nil
}

// readSkillFolders reads each folder, by path from the repository root, the parent of root, keeping a missing one
// as nil.
func readSkillFolders(ctx context.Context, root *os.Root, folders []string) (map[string]*filetxn.Tree, error) {
	repository, err := filetxn.Open(ctx, filepath.Dir(root.Name()))
	if err != nil {
		return nil, err
	}
	defer repository.Close()
	read := map[string]*filetxn.Tree{}
	for _, folder := range folders {
		tree, err := filetxn.ReadTree(ctx, repository, folder)
		if err != nil {
			return nil, err
		}
		read[folder] = tree
	}
	return read, nil
}

// prefixChanges returns changes with prefix before each path.
func prefixChanges(changes FileChanges, prefix string) FileChanges {
	for _, list := range []*[]string{&changes.Added, &changes.Changed, &changes.Removed} {
		prefixed := []string{}
		for _, name := range *list {
			prefixed = append(prefixed, prefix+name)
		}
		*list = prefixed
	}
	return changes
}

// mergeChanges adds the paths of extra to changes, keeping each list sorted.
func mergeChanges(changes *FileChanges, extra FileChanges) {
	for _, list := range []struct {
		to   *[]string
		from []string
	}{{&changes.Added, extra.Added}, {&changes.Changed, extra.Changed}, {&changes.Removed, extra.Removed}} {
		*list.to = append(nonNil(*list.to), list.from...)
		slices.Sort(*list.to)
	}
}

// noSkillTargetsWarning returns the warning for a project that installs skills but has no skill targets, so no copy
// was installed, or empty when it has targets or no skills.
func noSkillTargetsWarning(output build.Output, targets []string) string {
	if len(targets) > 0 || len(output.SkillIDs) == 0 {
		return ""
	}
	return fmt.Sprintf("The project has no skill targets, so no copy of its %d skill(s) was installed. Agents can find them through .trailguide/SKILLS.md. To install copies, list the agents to install them for in skills.installFor in .trailguide/config.yaml, such as [claude-code, codex], then run trailguide project build.", len(output.SkillIDs))
}

// renameWarnings returns one warning for each skill output installs under the name skills.rename gives it, saying
// that only the installed SKILL.md's name changed, so text that mentions the old name still does.
func renameWarnings(output build.Output) []string {
	warnings := []string{}
	for _, skill := range output.RenamedSkills {
		warnings = append(warnings, fmt.Sprintf("%s is installed as %s. Mentions of %s in skill text aren't rewritten; check the skills that call it by that name.", skill.ID, skill.To, skill.From))
	}
	return warnings
}

// retiredCitationWarnings returns a warning for each rule an authored skill in output cites that its library
// retired. Build and sync install the skill anyway; check fails.
func retiredCitationWarnings(output build.Output) []string {
	warnings := []string{}
	for _, retired := range output.RetiredCitations {
		warnings = append(warnings, retired.Error())
	}
	return warnings
}

// clashFailure converts a *build.ClashError to its CLI failure, returning other errors unchanged.
func clashFailure(err error) error {
	var clash *build.ClashError
	if errors.As(err, &clash) {
		return failure("skill-name-clash", clash.Error(), nil)
	}
	return err
}

// skillsGuide explains the skills/ folder to people: what's theirs there, where installed copies go, and how to change
// a source's skill.
//
//go:embed skills-guide.md
var skillsGuide string

// withSkillsGuide returns files with skills/README.md, the folder's guide, added when the project at root has none, so
// a project that authors skills explains its skills/ folder. It never replaces a guide, which the project may edit.
func withSkillsGuide(ctx context.Context, root *os.Root, files []filetxn.File) ([]filetxn.File, error) {
	refresh, err := skillsGuideRefresh(ctx, root)
	if err != nil || refresh == nil {
		return files, err
	}
	return append(files, *refresh), nil
}

// previousSkillsGuides are the SHA-256 digests of the skills/README.md texts that Trailguide 0.8 and 0.9
// wrote, which point to folders under _managed/, the text development builds wrote before skills left their origin
// folders, which describes those folders, the text 0.10 wrote, which names the version 2 configuration's fields, and
// the text development builds wrote before project create skill and project fork skill, which names add skill --from,
// and the text 0.11 and 0.12 wrote, which spells the product's name as two words.
var previousSkillsGuides = []string{
	"8a0e54f34148a1f419615dc47027a6c6e72844025abc8699fea94e3bc6026ed8",
	"2d53a747fc9ff06df002ada45f9be5d23a6e2921bf18a9fd3031bc35c50ad773",
	"8bfc97c286f064560e30de12550b1bd7f5e4589680681123b79972b60916a0bf",
	"8f286077241f6bfc8a0474df5d6f84ed590b6202f47cae88894c3d40827ae038",
	"0ec19ef9ab5fc419285c1f7a55a50fe5be66bb0873c7b37fede67d3013f48597",
	"34ed731df62a4051d6238fef41dcbcb10641b7e87a4612feeacd6beb795937b9",
}

// skillsGuideRefresh returns the write that gives the project the current skills/README.md: when it has none, or
// one that an older release wrote and nobody edited since. It returns nil when the file is current or edited, which
// leaves it the project's.
func skillsGuideRefresh(ctx context.Context, root *os.Root) (*filetxn.File, error) {
	name := path.Join(skills.Directory, skills.Guide)
	existing, err := filetxn.ReadOptional(ctx, root, name)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(existing)
	if existing != nil && !slices.Contains(previousSkillsGuides, hex.EncodeToString(sum[:])) {
		return nil, nil
	}
	return &filetxn.File{Path: name, Content: []byte(skillsGuide), Previous: existing}, nil
}
