// Expose native library initialization, authoring, and read-only validation independently of consuming projects.

package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/fabricahq/trailguide/internal/gitexec"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/library"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/spf13/cobra"
)

// newLibraryCommand registers library-specific location and explicit-input flags.
func newLibraryCommand(use, description string, args cobra.PositionalArgs, options Options) (*cobra.Command, *authoringFlags) {
	cmd := &cobra.Command{Use: use, Short: description, Args: args}
	flags := &authoringFlags{command: cmd, values: map[string]*singleString{}, directory: options.Directory, git: gitexec.Options{GitPath: options.Git.GitPath, Environment: options.Git.Environment}, imports: options.Git, version: options.Version}
	cmd.PostRunE = flags.finishPrompts
	flags.add(cmd, "directory", "Library directory (default Git root, or current directory outside Git)")
	cmd.Flags().Bool("non-interactive", false, "Require explicit flags; never prompt")
	return cmd, flags
}

// libraryOptions resolves the selected target without changing relative body or license inputs.
func (f *authoringFlags) libraryOptions(ctx context.Context, initialize bool) (library.Options, error) {
	directory := f.directory
	if f.value("directory") != "" {
		directory = f.file("directory")
	}
	directory, err := commandDirectory(ctx, directory, "library", initialize)
	return library.Options{Directory: directory, ToolVersion: f.version, Git: f.git, Curated: f.readCurated, ReadSkill: f.readSourceSkill, Forks: f.readForks}, err
}

// readSourceSkill reads a skill from a source the library declares, which a fork copies.
func (f *authoringFlags) readSourceSkill(ctx context.Context, name string, source rules.CuratedSource, id string) (library.SourceSkill, error) {
	return imports.ReadSourceSkill(ctx, name, source, id, f.imports)
}

// readForks compares the skills the library forked from a source with the source's copies.
func (f *authoringFlags) readForks(ctx context.Context, name string, source rules.CuratedSource, forks map[string]rules.SkillFork) ([]library.ForkedSkill, error) {
	return imports.LibraryForks(ctx, name, source, forks, f.imports)
}

// readCurated reads a source the library curates skills from, as a project that uses the library would.
func (f *authoringFlags) readCurated(ctx context.Context, name string, source rules.CuratedSource, ids []string) (map[string]library.CuratedSkill, string, error) {
	return imports.CuratedSkillNames(ctx, name, source, ids, f.imports)
}

// addLibraryCommands installs a separate command tree that never reads consumer configuration.
func addLibraryCommands(root *cobra.Command, options Options, output *commandOutput) {
	library := &cobra.Command{Use: "library", Short: "Create and maintain a shared rule library"}
	library.Long = library.Short + "\n\nA library keeps its manifest in .trailguide/library.yaml (in library schema\nversion 2, the library section of .trailguide/config.yaml), its rules in rules/, shared rule assets in rules/assets/, skill sources in\nskills/src/, the skills library build makes from them in skills/dist/, and change\nnotes in .trailguide/changes/. The same repository can also be a project, whose\nchoices are in .trailguide/config.yaml.\n\nRun init from the Git repository root. Other library commands can run from any\nsubdirectory. Outside Git, run commands from the library root." + documentationHelp
	root.AddCommand(library)
	library.AddCommand(libraryInitCommand(options, output), libraryBuildCommand(options, output), libraryMigrateCommand(options, output), libraryCheckCommand(options, output), libraryChangeCommand(options, output), libraryReleaseCommand(options, output))
	add := &cobra.Command{Use: "add", Short: "Add a library group, rule, or skill"}
	library.AddCommand(add)
	add.AddCommand(libraryGroupCommand(options, output), libraryRuleCommand(options, output), librarySkillCommand(options, output))
	fork := &cobra.Command{Use: "fork", Short: "Fork a skill from a source the library declares"}
	library.AddCommand(fork)
	fork.AddCommand(libraryForkSkillCommand(options, output))
}

// libraryInitCommand reads explicit publisher terms before creating library-owned files.
func libraryInitCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("init", "Initialize a rule library without overwriting authored files", cobra.NoArgs, options)
	for name, description := range map[string]string{"name": "Library name; defaults to the library folder's name", "spdx": "Library SPDX expression", "license-file": "Existing UTF-8 license text", "notice-file": "Existing UTF-8 notice text"} {
		f.add(cmd, name, description)
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		target, err := f.libraryOptions(cmd.Context(), true)
		if err != nil {
			return err
		}
		if (f.value("spdx") == "") != (f.value("license-file") == "") {
			return usage(fmt.Errorf("supply --spdx and --license-file together"))
		}
		if f.value("notice-file") != "" && f.value("spdx") == "" {
			return usage(fmt.Errorf("--notice-file requires --spdx and --license-file"))
		}
		var terms *library.Terms
		if f.value("spdx") != "" {
			license, err := readAuthoringText(cmd.Context(), f.file("license-file"), "license text")
			if err != nil {
				return err
			}
			terms = &library.Terms{SPDXExpression: f.value("spdx"), License: license}
			if f.value("notice-file") != "" {
				notice, err := readAuthoringText(cmd.Context(), f.file("notice-file"), "notice text")
				if err != nil {
					return err
				}
				terms.Notice = &notice
			}
		}
		result, err := library.Initialize(cmd.Context(), target, f.value("name"), terms)
		if err != nil {
			return err
		}
		output.report = libraryInitializedReport(result, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory})
		return nil
	}
	return cmd
}

// libraryCheckCommand reports counts, caveats, and the pending library release without changing library files.
func libraryCheckCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("check", "Validate the library and its change notes, and preview the next library release", cobra.NoArgs, options)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		result, err := library.Check(cmd.Context(), target)
		if err != nil {
			return err
		}
		output.report = libraryCheckedReport(result)
		return nil
	}
	return cmd
}

// libraryGroupCommand requires all group metadata before attempting exclusive publication.
func libraryGroupCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("group GROUP_PATH", "Create library group metadata", requiredArgument("group path", "practices/testing", "Use a category and group slug, such as practices/testing or techs/go."), options)
	f.addGroupFlags(cmd, "")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := library.PlanGroup(cmd.Context(), args[0], target)
		if err != nil {
			return err
		}
		f.introduction = groupIntroduction(args[0], true)
		if err := f.require("name", "description", "when-to-read"); err != nil {
			return err
		}
		result, err := plan.Commit(cmd.Context(), f.group(""))
		if err != nil {
			return err
		}
		output.report = groupCreatedReport(result.Added, result.Changed, result.Warnings, args[0], authoringScope{library: true, directory: f.value("directory"), workdir: f.directory})
		return nil
	}
	return cmd
}

// libraryRuleCommand creates supplied guidance or a marked canonical draft in an existing group.
func libraryRuleCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("rule RULE_PATH", "Create a complete library rule or marked draft", requiredArgument("rule path", "practices/testing/my-rule", "Include the group path and rule slug, without .md."), options)
	f.addRuleFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := library.PlanRule(cmd.Context(), args[0], target)
		if err != nil {
			return err
		}
		metadata, body, err := f.collectRule(cmd.Context(), args[0], true)
		if err != nil {
			return err
		}
		result, err := plan.Commit(cmd.Context(), metadata, body)
		if err != nil {
			return err
		}
		output.report = ruleCreatedReport(result.Added, result.Changed, result.Warnings, body == nil, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory}, args[0], plan.NeedsChangeNote())
		return nil
	}
	return cmd
}

// libraryBuildCommand builds the library's skills from skills/src/ into skills/dist/ and regenerates skills/README.md.
func libraryBuildCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("build", "Build the library's skills from skills/src/ into skills/dist/", cobra.NoArgs, options)
	cmd.Long = cmd.Short + ".\n\nEach skill in skills/src/skills/ or skills/src/stacks/<stack>/skills/ builds to\nskills/dist/<name>/: its folder without README.md and the files only README.md\nlinks to, plus a copy of each shared file or folder its Markdown links to, in\nskills/src/shared/ or its stack's shared/, with those links rewritten. Links to\nanother of the library's skills point at its built folder. Also writes\nskills/README.md, an index of the skills by stack with their levels and origins.\nlibrary check fails until the built skills match their sources, so commit\nskills/dist/ and skills/README.md with the sources." + documentationHelp
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		result, err := library.Build(cmd.Context(), target)
		if err != nil {
			return err
		}
		output.report = libraryBuiltReport(result, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory})
		return nil
	}
	return cmd
}

// libraryMigrateCommand moves a library of library schema version 2 to version 3.
func libraryMigrateCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("migrate", "Move the library to library schema version 3, with its content at the repository root", cobra.NoArgs, options)
	cmd.Long = cmd.Short + ".\n\nMoves .trailguide/rules/ to rules/, .trailguide/assets/ to rules/assets/, and\neach skill in .trailguide/skills/<origin>/<name>/ to skills/src/skills/<name>/,\nrewrites the links the moved files make to each other, and moves the library\nsection of .trailguide/config.yaml to .trailguide/library.yaml, with the\ncurated sources, skill levels, and forks, at library schema version 3. Removes\nconfig.yaml when nothing a project reads is left in it, and the old folders'\nguides, then runs library build. Rule and skill IDs don't change. Schema 3 has\nno offered or dependencies list: the library's own skills no level lists are\navailable, and curated dependencies follow from trailguide-skills-used, so a\ncurated skill the library only offered is listed for review. A\nskill link the build can't keep, such as one to a rule or another file outside\nthe skill's folder, is listed: move what it points to into skills/src/shared/\nor link to a web address instead, then run library build. Projects need a\nTrail Guide that reads library schema version 3 before they update to the\nlibrary's first release in it. Use --dry-run to see the moves first." + documentationHelp
	dryRun := cmd.Flags().Bool("dry-run", false, "List what would move without changing anything")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		result, err := library.Migrate(cmd.Context(), target, *dryRun)
		if err != nil {
			return err
		}
		output.report = libraryMigratedReport(result, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory})
		return nil
	}
	return cmd
}

// libraryMigratedReport says what library migrate moved, or would move, and what to do next.
func libraryMigratedReport(result library.MigrateResult, scope authoringScope) commandReport {
	var out strings.Builder
	if result.Already {
		fmt.Fprintf(&out, "The library is already in library schema version %d; nothing to migrate.\n", result.SchemaVersion)
		return commandReport{value: result, human: out.String()}
	}
	moved, rewrote, removed := "Moved", "Rewrote", "Removed"
	if result.DryRun {
		out.WriteString("Dry run: nothing was changed.\n")
		moved, rewrote, removed = "Would move", "Would rewrite", "Would remove"
	} else {
		out.WriteString("Migrated the library to library schema version 3.\n")
	}
	if len(result.Moves) > 0 {
		out.WriteString(moved + ":\n")
		for _, move := range result.Moves {
			fmt.Fprintf(&out, "  %s -> %s (%d file(s))\n", move.From, move.To, move.Files)
		}
	}
	if result.ConfigRemoved {
		fmt.Fprintf(&out, "%s the library section of .trailguide/config.yaml to .trailguide/library.yaml, at library schema version %d, and %s config.yaml, which held nothing else a project reads.\n", moved, result.SchemaVersion, strings.ToLower(removed))
	} else {
		fmt.Fprintf(&out, "%s the library section of .trailguide/config.yaml to .trailguide/library.yaml, at library schema version %d. config.yaml keeps what the repository uses as a project.\n", moved, result.SchemaVersion)
	}
	if result.WorkflowUpdated {
		updated := "Updated"
		if result.DryRun {
			updated = "Would update"
		}
		fmt.Fprintf(&out, "%s .github/workflows/trailguide.yml to read minTrailguideVersion from .trailguide/library.yaml.\n", updated)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(&out, "Warning: %s\n", warning)
	}
	if len(result.Notes) > 0 {
		fmt.Fprintf(&out, "Review what changes:\n  - %s\n", strings.Join(result.Notes, "\n  - "))
	}
	if len(result.Rewritten) > 0 {
		fmt.Fprintf(&out, "%s links in:\n  %s\n", rewrote, strings.Join(result.Rewritten, "\n  "))
	}
	if len(result.Removed) > 0 && result.Resumed {
		fmt.Fprintf(&out, "%s the old folders, whose content an earlier migration moved before it stopped:\n  %s\n", removed, strings.Join(result.Removed, "\n  "))
	} else if len(result.Removed) > 0 {
		fmt.Fprintf(&out, "%s files outside any rule group or skill, which library schema version 2 didn't read either:\n  %s\n", removed, strings.Join(result.Removed, "\n  "))
	}
	if len(result.Problems) > 0 {
		fmt.Fprintf(&out, "\nThese skill links leave the skill's folder for something library build can't copy:\n  - %s\n", strings.Join(result.Problems, "\n  - "))
		if result.DryRun {
			fmt.Fprintf(&out, "\nNext: Run it, then move what each link points to into skills/src/shared/, or link to a web address instead, and build and validate the library:\n  %s\n  %s\n  %s\n", scope.command("migrate"), scope.command("build"), scope.command("check"))
			return commandReport{value: result, human: out.String()}
		}
		fmt.Fprintf(&out, "\nNext: Move what each link points to into skills/src/shared/, or link to a web address instead, then build and validate the library:\n  %s\n  %s\n", scope.command("build"), scope.command("check"))
		return commandReport{value: result, human: out.String()}
	}
	if result.DryRun {
		fmt.Fprintf(&out, "\nNext: Run it:\n  %s\n", scope.command("migrate"))
		return commandReport{value: result, human: out.String()}
	}
	if result.BuildProblem != "" {
		fmt.Fprintf(&out, "\nlibrary build failed, so skills/dist/ isn't built yet:\n  %s\n\nNext: Fix it, then build and validate the library:\n  %s\n  %s\n", strings.ReplaceAll(result.BuildProblem, "\n", "\n  "), scope.command("build"), scope.command("check"))
		return commandReport{value: result, human: out.String()}
	}
	fmt.Fprintf(&out, "Built %d skill(s) into skills/dist/.\n", len(result.Built.Skills))
	fmt.Fprintf(&out, "\nNext: Update README.md if it describes the old folders. Once the library has a library release, record each rule whose links migrate rewrote with %s. Then review the diff, validate the library, and commit:\n  %s\n", scope.command("change RULE_ID --bump patch"), scope.command("check"))
	return commandReport{value: result, human: out.String()}
}

// libraryBuiltReport says which skills the build changed and removed, and what to do next.
func libraryBuiltReport(result library.BuildResult, scope authoringScope) commandReport {
	var out strings.Builder
	switch {
	case len(result.Written) == 0:
		fmt.Fprintf(&out, "Built skills are current: %d skill(s).\n", len(result.Skills))
		return commandReport{value: result, human: out.String()}
	default:
		fmt.Fprintf(&out, "Built %d skill(s).\n", len(result.Skills))
	}
	if len(result.Changed) > 0 {
		fmt.Fprintf(&out, "Changed:\n  %s\n", strings.Join(result.Changed, "\n  "))
	}
	if len(result.Removed) > 0 {
		fmt.Fprintf(&out, "Removed, since their sources are gone:\n  %s\n", strings.Join(result.Removed, "\n  "))
	}
	out.WriteString("Wrote:\n")
	for _, file := range result.Written {
		fmt.Fprintf(&out, "  %s\n", displayPath(scope.workdir, file))
	}
	if result.MinimumRaised != "" {
		fmt.Fprintf(&out, "\nSet minTrailguideVersion in .trailguide/library.yaml to %s: the built skills record their provenance, which\nreleases before %s would call stale and strip. Teammates need trailguide %s or newer.\n", result.MinimumRaised, rules.ProvenanceRelease, result.MinimumRaised)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(&out, "Warning: %s\n", warning)
	}
	commit := "skills/dist/ and skills/README.md"
	if result.MinimumRaised != "" {
		commit = "skills/dist/, skills/README.md, and .trailguide/library.yaml"
	}
	fmt.Fprintf(&out, "\nNext: Commit %s with the sources, then validate the library:\n  %s\n", commit, scope.command("check"))
	return commandReport{value: result, human: out.String()}
}
