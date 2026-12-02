// Register library add skill, which creates a draft skill through library.PlanSkill, or forks a skill from a source
// the library declares through library.PlanSkillFork.

package cli

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/library"
	"github.com/fabricahq/trailguide/internal/project"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/spf13/cobra"
)

// librarySkillCommand registers library add skill, which creates a draft skill.
func librarySkillCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("skill NAME", "Create a draft skill", skillArguments("fix-bug"), options)
	cmd.Long = cmd.Short + ".\n\nWrites skills/src/skills/NAME/SKILL.md, or, with --stack,\nskills/src/stacks/STACK/skills/NAME/SKILL.md, with the name, the description,\nand the type in its frontmatter, and a body with the trailguide:draft marker,\nthen runs library build. With --overview, or when skills.overviewPages in\nlibrary.yaml is required, it also writes a starter overview.md, the page\ncatalogs such as Skillmart show, which check refuses until you write it. Complete the steps, remove the marker, and run\ntrailguide library build; library check fails until you do. A new skill is\navailable: projects install it only when they name it. To require or recommend\nit, add it to skills.required or skills.recommended in .trailguide/library.yaml.\nIn a library of library schema version 2, the skill goes in\n.trailguide/skills/<library.name>/, and the levels are in the library section\nof config.yaml." + documentationHelp
	f.addSkillFlags(cmd)
	f.add(cmd, "stack", "The stack to add the skill to, in skills/src/stacks/STACK/skills/; leave it out for a standalone skill")
	cmd.Flags().Bool("overview", false, "Write a starter overview.md, the page catalogs such as Skillmart show; by default, only when skills.overviewPages is required")
	// --from and --reason are what library add skill took to fork a skill in earlier releases: hidden, so
	// skillArguments can name library fork skill instead of failing with an unknown flag.
	for _, name := range []string{"from", "reason"} {
		cmd.Flags().String(name, "", "")
		_ = cmd.Flags().MarkHidden(name)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return createLibrarySkill(cmd, f, args[0], output)
	}
	return cmd
}

// libraryForkSkillCommand registers library fork skill, which copies a skill from a source the library declares to
// publish the library's own version of it.
func libraryForkSkillCommand(options Options, output *commandOutput) *cobra.Command {
	cmd, f := newLibraryCommand("skill SOURCE:SKILL", "Fork a skill from a source the library declares", requiredArgument("skill to fork", "pstack:skills/tdd", "Name a source the library declares and the skill's ID in it."), options)
	cmd.Long = cmd.Short + ".\n\nForks the skill to publish your own version of it. Copies the\nskill, with every file's executable bit, from the source's repository at the\nrevision its ref names now, or its newest library release without one, into\nskills/src/skills/<name>/, where <name> is the skill's name, then runs library\nbuild. In a library of library schema version 2, the fork goes in\n.trailguide/skills/<source>/<name>/. The skills its SKILL.md uses get the\nsource's name, such as pstack:skills/tdd, so projects install them from the\nsource with the fork. library.yaml gets an entry in skills.forks, under the\nfork's ID, that names the skill it forks with from, records the commit it\ncopied as basedOn, and records your reason; when a level lists the skill, the\nfork takes its place there. When skills.aliases gives the skill an alias, the\nfork takes the alias as its name, so projects keep installing it under that\nname, and the alias goes. Skills of the library that name the forked skill in\ntrailguide-skills-used must name the fork instead; library check fails until\nthey do. In a library of library schema version 2, the entry\ngoes in the source's skills.forks in config.yaml and names the fork with as.\ntrailguide library check then lists the source's later changes to the skill\nwhenever its ref moves." + documentationHelp
	f.add(cmd, "reason", "Why the library publishes its own version instead of the source's skill")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		from, err := project.ParseSkillForkSource(args[0])
		if err != nil {
			return usage(err)
		}
		target, err := f.libraryOptions(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := library.PlanSkillFork(cmd.Context(), from.Source, from.Skill, target)
		if err != nil {
			return err
		}
		reason := f.value("reason")
		if !cmd.Flags().Changed("reason") {
			if !f.interactive() {
				return usage(fmt.Errorf("--reason is required: the fork replaces %s's %s, and the library records why", from.Source, from.Skill))
			}
			f.introduction = fmt.Sprintf("Forking %s into:\n  %s/\n\n%s gets a fork entry that names the skill it forks, records the commit it\ncopies, and records your reason.\n\n", from, plan.Folder(), path.Base(plan.Manifest()))
			if reason, err = f.askValidated("Why publish your own version instead of the source's skill?", func(value string) error { return validateAnswer("reason", value) }); err != nil {
				return err
			}
		}
		result, err := plan.Commit(cmd.Context(), reason)
		if err != nil {
			return err
		}
		output.report = librarySkillForkedReport(result, from, plan, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory})
		return nil
	}
	return cmd
}

// createLibrarySkill writes the draft skill name, validating its inputs before prompting for a missing description.
func createLibrarySkill(cmd *cobra.Command, f *authoringFlags, name string, output *commandOutput) error {
	kind, err := f.collectSkill(cmd, name)
	if err != nil {
		return err
	}
	target, err := f.libraryOptions(cmd.Context(), false)
	if err != nil {
		return err
	}
	plan, err := library.PlanSkill(cmd.Context(), name, f.value("stack"), target)
	if err != nil {
		return err
	}
	description, err := f.askDescription(plan.Folder(), true)
	if err != nil {
		return err
	}
	// Without --overview or --overview=false, the library's skills.overviewPages decides.
	var overview *bool
	if cmd.Flags().Changed("overview") {
		value, _ := cmd.Flags().GetBool("overview")
		overview = &value
	}
	result, err := plan.Commit(cmd.Context(), description, kind, overview)
	if err != nil {
		return err
	}
	wrotePage := slices.ContainsFunc(result.Added, func(file string) bool { return path.Base(file) == "overview.md" })
	output.report = skillCreatedReport(result.Added, result.Changed, result.Warnings, name, authoringScope{library: true, directory: f.value("directory"), workdir: f.directory}, plan.NeedsChangeNote(), plan.Built(), wrotePage)
	return nil
}

// librarySkillForkedReport lists the fork's files and explains what the library now records and publishes.
func librarySkillForkedReport(result library.AuthoringResult, from project.SkillForkSource, plan *library.SkillForkPlan, scope authoringScope) commandReport {
	var out strings.Builder
	fmt.Fprintf(&out, "Skill forked from %s at %s, commit %s.\n", from, plan.Skill().Revision, shortCommit(plan.Skill().Commit))
	formatAuthored(&out, result.Added, result.Changed, result.Warnings, scope.workdir)
	id := "skills/" + plan.Name()
	instruction := "Next: Edit the forked skill to change its steps. The source's license still applies\nto the copied files; credit the source in your library's notices." +
		"\n" + path.Base(plan.Manifest()) + " now records that " + id + " is based on " + from.String() + " at commit\n" + shortCommit(plan.Skill().Commit) + ", so trailguide library check lists the source's later changes to it." +
		"\nProjects that use the library install the fork, not " + from.Source + "'s skill; keep " + from.Source + " declared so\ncheck can keep comparing the fork with it."
	manifest, levels := "library.skills", "library.skills"
	if path.Base(plan.Manifest()) == "library.yaml" {
		manifest, levels = "library.yaml", "skills.required or skills.recommended in library.yaml"
	}
	if plan.Listed() {
		instruction += "\n" + manifest + " now lists " + id + " in place of " + from.String() + ", at the same level."
	} else {
		instruction += "\nThe fork is available: projects install it only when they name it. To require or recommend it,\nadd " + id + " to " + levels + "."
	}
	if plan.Aliased() {
		instruction += "\nThe fork is named " + plan.Name() + ", the alias the library gave " + from.String() + ", so projects\nkeep installing it under that name; the alias is gone from skills.aliases."
	}
	if !plan.Listed() && path.Base(plan.Manifest()) == "library.yaml" {
		instruction += "\nA skill of the library that names " + from.String() + " in trailguide-skills-used must name " + id + "\ninstead; library check fails until it does."
	}
	steps := []nextStep{}
	if fixes := plan.Fixes(); len(fixes) > 0 {
		steps = append(steps, nextStep{Instruction: forkFixesInstruction(fixes, "library check fails and projects can't install the fork")})
	}
	steps = append(steps, nextStep{Instruction: instruction})
	// A library of library schema version 2 is a project too, whose source's skills.forks entry installs the fork
	// once it takes the revision the fork copied; library.yaml's forks install nothing in the repository.
	switch {
	case path.Base(plan.Manifest()) == "library.yaml":
	case plan.FollowsReleases():
		steps = append(steps, nextStep{Instruction: "To install the fork in this repository, update the source to the release the fork copied:", Commands: []string{"trailguide project update " + from.Source}})
	default:
		steps = append(steps, nextStep{Instruction: "To install the fork in this repository, sync it:", Commands: []string{"trailguide project sync"}})
	}
	steps = append(steps, nextStep{Instruction: "Then validate the library:", Commands: []string{scope.command("check")}})
	return authoredReport(&out, result.Added, result.Changed, result.Warnings, steps)
}

// forkFixesInstruction asks the author to make fixes, the changes a fork's SKILL.md needs that Trailguide couldn't
// make, and then remove the draft marker; consequence says what the marker blocks until then.
func forkFixesInstruction(fixes []string, consequence string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Finish the fork: Trailguide couldn't finish adapting the skill, so it marked the fork's\nSKILL.md as a draft. Until you finish it, %s.\nIn the fork:\n", consequence)
	for _, fix := range fixes {
		fmt.Fprintf(&out, "  - %s\n", fix)
	}
	out.WriteString("Then remove the " + rules.DraftMarker + " line.")
	return out.String()
}
