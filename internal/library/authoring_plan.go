// Plan library authoring with shared live-state checks and no locks held across prompts.

package library

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillbuild"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// GroupPlan identifies a new group in an initialized library and owns no filesystem resources.
type GroupPlan struct {
	id      string
	options Options
}

// RulePlan identifies a new library rule; Commit rechecks that its group still exists.
type RulePlan struct {
	id      string
	options Options
	// released records that a library release was reachable from HEAD when planning.
	released bool
}

// PlanGroup checks the group target before collecting metadata and anchors the library directory.
func PlanGroup(ctx context.Context, id string, options Options) (*GroupPlan, error) {
	options, err := planAuthoring(ctx, options, func(root *os.Root, layout librarytree.Layout, _ Options) error {
		return checkNewGroup(ctx, root, layout, id)
	})
	if err != nil {
		return nil, err
	}
	return &GroupPlan{id, options}, nil
}

// Commit validates metadata and repeats target checks under writer ownership before publishing.
func (p *GroupPlan) Commit(ctx context.Context, metadata trailguide.GroupMetadata) (AuthoringResult, error) {
	if p == nil || p.id == "" {
		return AuthoringResult{}, failure("invalid-operation", "expected a planned group", nil)
	}
	return AddGroup(ctx, p.id, metadata, p.options)
}

// PlanRule checks the path, parent group, and target before collecting rule details. In a Git repository,
// it also finds whether the library has a library release, so the new rule needs a change note; it fails
// in a shallow clone, where that can't be known.
func PlanRule(ctx context.Context, id string, options Options) (*RulePlan, error) {
	released := false
	options, err := planAuthoring(ctx, options, func(root *os.Root, layout librarytree.Layout, options Options) error {
		if err := checkNewRule(ctx, root, layout, id, options); err != nil {
			return err
		}
		git, err := openLibraryGit(ctx, root.Name(), options.Git)
		if err != nil {
			return err
		}
		tags, err := git.releaseTags(ctx)
		released = len(tags) > 0
		return err
	})
	if err != nil {
		return nil, err
	}
	return &RulePlan{id, options, released}, nil
}

// NeedsChangeNote reports that the library had a library release when planning, so the new rule needs a
// change note before library check passes.
func (p *RulePlan) NeedsChangeNote() bool { return p != nil && p.released }

// Commit revalidates live state before creating a complete rule or marked draft when body is nil.
func (p *RulePlan) Commit(ctx context.Context, metadata rules.RuleMetadata, body *string) (AuthoringResult, error) {
	if p == nil || p.id == "" {
		return AuthoringResult{}, failure("invalid-operation", "expected a planned rule", nil)
	}
	return AddRule(ctx, p.id, metadata, RuleOptions{Options: p.options, Body: body})
}

// planAuthoring retains only an absolute location; no root or lock survives input collection.
func planAuthoring(ctx context.Context, options Options, check func(*os.Root, librarytree.Layout, Options) error) (Options, error) {
	directory, err := filepath.Abs(options.Directory)
	if err != nil {
		return Options{}, err
	}
	options.Directory = directory
	root, err := openLibrary(ctx, options, false)
	if err != nil {
		return Options{}, err
	}
	defer root.Close()
	manifest, _, err := libraryManifest(ctx, root)
	if err != nil {
		return Options{}, err
	}
	return options, check(root, librarytree.ManifestLayout(manifestIn(manifest)), options)
}

func checkNewGroup(ctx context.Context, root *os.Root, layout librarytree.Layout, id string) error {
	if err := librarytree.ValidateGroupID(id, "group"); err != nil {
		return err
	}
	return filetxn.RequireAbsent(ctx, root, layout.RepositoryPath(id+"/_group.yaml"), layout.RepositoryPath(id+"/README.md"))
}

func checkNewRule(ctx context.Context, root *os.Root, layout librarytree.Layout, id string, options Options) error {
	if strings.HasSuffix(id, ".md") {
		return failure("invalid-rule-path", "use a rule path without the .md extension", nil)
	}
	group, err := librarytree.GroupFromPath(id+".md", "rule")
	if err != nil {
		return err
	}
	exists, err := hasGroupMetadata(ctx, root, layout, group)
	if err != nil {
		return err
	}
	if !exists {
		directory, err := filepath.Abs(options.Directory)
		if err != nil {
			return err
		}
		command := "trailguide library add group " + group + " --directory='" + strings.ReplaceAll(directory, "'", "'\"'\"'") + "'"
		return failure("missing-group", "group "+group+" does not exist; create it first with "+command+", then retry adding the rule", nil)
	}
	return filetxn.RequireAbsent(ctx, root, layout.RepositoryPath(id+".md"))
}

// SkillPlan identifies a new skill in the library; Commit rechecks that its folder is still absent.
type SkillPlan struct {
	name, stack, folder string
	options             Options
	released            bool
}

// PlanSkill checks the skill's name, and its stack's, which only libraries of library schema version 3 have and may
// be empty, and that the library has no skill by that name, before collecting the skill's description. In a Git
// repository, it also finds whether the library has a library release, so the new skill needs a change note; it
// fails in a shallow clone, where that can't be known.
func PlanSkill(ctx context.Context, name, stack string, options Options) (*SkillPlan, error) {
	released, folder := false, ""
	options, err := planAuthoring(ctx, options, func(root *os.Root, layout librarytree.Layout, options Options) error {
		var err error
		if folder, err = newSkillFolder(ctx, root, layout, name, stack); err != nil {
			return err
		}
		git, err := openLibraryGit(ctx, root.Name(), options.Git)
		if err != nil {
			return err
		}
		tags, err := git.releaseTags(ctx)
		released = len(tags) > 0
		return err
	})
	if err != nil {
		return nil, err
	}
	return &SkillPlan{name, stack, folder, options, released}, nil
}

// Built reports whether library build builds the planned skill from its source, as it does in a library of library
// schema version 3, so the author runs library build after editing it.
func (p *SkillPlan) Built() bool {
	return strings.HasPrefix(p.folder, skillbuild.SourceFolder+"/")
}

// Folder returns the path in the library of the planned skill's folder, such as skills/src/skills/fix-bug, or, in a
// library of library schema version 2, .trailguide/skills/acme/fix-bug.
func (p *SkillPlan) Folder() string { return p.folder }

// NeedsChangeNote reports that the library had a library release when planning, so the new skill needs a change
// note before library check passes.
func (p *SkillPlan) NeedsChangeNote() bool { return p != nil && p.released }

// Commit revalidates live state before creating the skill's SKILL.md, a marked draft with description and kind, a
// trailguide-skill-type or empty, in its frontmatter, and, in a library of library schema version 3, a starter
// overview page when overview is true, or, when overview is nil, when the library's skills.overviewPages is required.
// In a library of library schema version 3, it then builds the
// library's skills, so skills/dist/ has the new one; when the sources don't build, the result warns, and the skill's
// source stays.
func (p *SkillPlan) Commit(ctx context.Context, description, kind string, overview *bool) (AuthoringResult, error) {
	if p == nil || p.name == "" {
		return AuthoringResult{}, failure("invalid-operation", "expected a planned skill", nil)
	}
	data, err := draftSkill(p.name, description, kind)
	if err != nil {
		return AuthoringResult{}, err
	}
	root, err := openLibrary(ctx, p.options, false)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer root.Close()
	dir, err := openTrailGuideDirectory(ctx, root, false)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer dir.Close()
	var layout librarytree.Layout
	changes, err := editIn(ctx, dir, root, p.options.ToolVersion, func() ([]filetxn.File, error) {
		manifest, _, err := libraryManifest(ctx, root)
		if err != nil {
			return nil, err
		}
		layout = librarytree.ManifestLayout(manifestIn(manifest))
		folder, err := newSkillFolder(ctx, root, layout, p.name, p.stack)
		if err != nil {
			return nil, err
		}
		files := []filetxn.File{{Path: path.Join(folder, skills.File), Content: data}}
		if layout.AtRoot() && overview == nil {
			declaration, err := rules.ParseAuthoredManifest(manifestIn(manifest), manifestPath)
			if err != nil {
				return nil, err
			}
			required := declaration != nil && declaration.OverviewPages == trailguide.OverviewPagesRequired
			overview = &required
		}
		if layout.AtRoot() && *overview {
			// A starter overview page, which library check reports until the author writes it.
			files = append(files, filetxn.File{Path: path.Join(folder, skillbuild.OverviewFile), Content: skillbuild.OverviewDraft()})
		}
		return withSkillsGuide(ctx, root, layout, files)
	})
	result, err := authoringResult(changes, err)
	if err != nil || !layout.AtRoot() {
		return result, err
	}
	return buildAfterEdit(ctx, p.options, result), nil
}

// buildAfterEdit builds the skills of the library options names after an edit of its skill sources, adding what the
// build wrote to result, the edit's, or a warning when the sources don't build, since the edit stands either way.
func buildAfterEdit(ctx context.Context, options Options, result AuthoringResult) AuthoringResult {
	built, err := Build(ctx, options)
	if err != nil {
		result.Warnings = append(result.Warnings, "The skill sources didn't build, so skills/dist/ doesn't have the change yet: "+err.Error()+"\nFix the sources, then run trailguide library build.")
		return result
	}
	result.Changed = append(result.Changed, built.Written...)
	if built.MinimumRaised != "" {
		result.Warnings = append(result.Warnings, "Set minTrailguideVersion in .trailguide/library.yaml to "+built.MinimumRaised+": "+built.MinimumReason+"\nTeammates need trailguide "+built.MinimumRaised+" or newer.")
	}
	result.Warnings = append(result.Warnings, built.Warnings...)
	return result
}

// draftSkill returns the SKILL.md draft of the skill name, failing at the flag that supplied an invalid description
// or kind.
func draftSkill(name, description, kind string) ([]byte, error) {
	if err := skills.ValidateDescription(description); err != nil {
		return nil, &ValidationError{Location: "--description", Problem: err.Error()}
	}
	if err := skills.ValidateType(kind); err != nil {
		return nil, &ValidationError{Location: "--type", Problem: err.Error()}
	}
	return skills.Draft(name, description, kind, rules.DraftMarker)
}

// newSkillFolder returns the path in the library of the folder of the library's own new skill name: in a library of
// the root layout, layout, skills/src/skills/<name>, or skills/src/stacks/<stack>/skills/<name> in stack, and
// otherwise in the origin folder its library.name names, such as .trailguide/skills/acme/fix-bug. It fails when name
// or stack isn't a valid name, when stack isn't empty in a library of the nested layout, which has no stacks, when
// the library has no manifest, or when it already has a skill named name.
func newSkillFolder(ctx context.Context, root *os.Root, layout librarytree.Layout, name, stack string) (string, error) {
	if !skills.ValidName(name) {
		return "", &ValidationError{Location: "skill name", Problem: "a skill name uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen, such as fix-bug"}
	}
	switch {
	case stack != "" && !layout.AtRoot():
		return "", &ValidationError{Location: "--stack", Problem: "stacks are folders of skills/src/stacks/, which libraries of library schema version 3 have; run trailguide library migrate first, or leave out --stack"}
	case stack != "" && !skills.ValidName(stack):
		return "", &ValidationError{Location: "--stack", Problem: "a stack's name uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen, such as fk-stack"}
	}
	if layout.AtRoot() {
		return requireNoSkillNamed(ctx, root, layout, stack, name)
	}
	origins, err := skillOrigins(ctx, root)
	if err != nil {
		return "", err
	}
	return requireNoSkillNamed(ctx, root, layout, origins.Own, name)
}

// skillOrigins returns the skill origins of the library's configuration, which says which origin folder of skills/
// each skill belongs in. It fails when the library has no manifest, or its configuration is invalid.
func skillOrigins(ctx context.Context, root *os.Root) (skills.Origins, error) {
	_, data, err := readManifest(ctx, root)
	if err != nil {
		return skills.Origins{}, err
	}
	if data == nil {
		return skills.Origins{}, failure("needs-init", "missing "+libraryFilePath+"; run trailguide library init first", nil)
	}
	config, err := rules.ParseLibraryConfiguration(data)
	if err != nil {
		return skills.Origins{}, err
	}
	return config.SkillOrigins(), nil
}

// requireNoSkillNamed returns the path in the library of the folder of the new skill name, which layout places: in
// the root layout, its source folder, standalone, or in the stack named group when group isn't empty, and otherwise
// in the origin folder named group. It fails when that folder exists, or the library has a skill named name anywhere
// else, since a skill's name is its ID.
func requireNoSkillNamed(ctx context.Context, root *os.Root, layout librarytree.Layout, group, name string) (string, error) {
	if !layout.AtRoot() {
		folder := path.Join(layout.SkillsFolder(), skills.Folder(group, name))
		if err := filetxn.RequireAbsent(ctx, root, folder); err != nil {
			return "", err
		}
		existing, err := skillFolderPaths(root, layout, skills.AuthoredID(name))
		if err != nil {
			return "", err
		}
		if len(existing) > 0 {
			return "", failure("already-exists", existing[0]+": already a skill named "+name+", and a skill's name is its ID; choose a different name", nil)
		}
		return folder, nil
	}
	folder := skillbuild.SourceFolder + "/" + skillbuild.SkillsFolder + "/" + name
	if group != "" {
		folder = skillbuild.SourceFolder + "/" + skillbuild.StacksFolder + "/" + group + "/" + skillbuild.SkillsFolder + "/" + name
	}
	if err := filetxn.RequireAbsent(ctx, root, folder); err != nil {
		return "", err
	}
	tree, err := filetxn.ReadTree(ctx, root, skillbuild.SourceFolder)
	if err != nil {
		return "", err
	}
	sources, _, _ := skillbuild.Sources(buildTree(tree))
	if existing, ok := sources[name]; ok {
		return "", failure("already-exists", existing.Path()+": already a skill named "+name+", and a skill's name is its ID; choose a different name", nil)
	}
	return folder, nil
}
