// Register project create skill, which creates a draft skill through project.PlanLocalSkill, and project fork skill,
// which forks a skill a source installs through project.PlanSkillFork.

package cli

import (
	"fmt"
	"strings"

	"github.com/fabricahq/trailguide/internal/project"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/spf13/cobra"
)

// projectCreateSkillCommand registers project create skill, which writes a draft skill of the project's own.
func projectCreateSkillCommand(options Options, output *commandOutput) *cobra.Command {
	skill, sf := newAuthoringCommand("skill NAME", "Write a draft skill of your own", requiredArgument("skill name", "release-checklist", "The name is the skill's folder and the name agents know it by."), options)
	skill.Long = "Write a draft skill of your own.\n\nWrites .trailguide/skills/NAME/SKILL.md, or\n.trailguide/skills/<library.name>/NAME/ in a library of library schema version 2,\nwith the name, the description, and the type in its frontmatter, and a body\nwith the trailguide:draft marker. Complete the steps and remove the marker;\nbuild fails until you do." + documentationHelp
	sf.addSkillFlags(skill)
	skill.RunE = func(cmd *cobra.Command, args []string) error {
		return createProjectSkill(cmd, sf, args[0], output)
	}
	return skill
}

// projectForkSkillCommand registers project fork skill, which copies a source's skill to install in its place.
func projectForkSkillCommand(options Options, output *commandOutput) *cobra.Command {
	skill, sf := newAuthoringCommand("skill SOURCE:SKILL", "Copy a source's skill to replace it with your own", requiredArgument("skill to fork", "fabrica:skills/fix-bug", "Name a source and the skill's ID in it."), options)
	skill.Long = "Copy a source's skill into this project to replace it with your own.\n\nCopies the skill from vendor/, as the source's last sync recorded it,\nwith every file's executable bit, into .trailguide/skills/<name>/, where <name>\nis the name agents already know the skill by. The skills and rules its SKILL.md\ncites get the source's name, such as fabrica:skills/tdd, so they still name the\nsource's, and the skills the configuration's skills.uses adds for it join\ntrailguide-skills-used. config.yaml gets a skills.forks entry keyed by your\nskill, such as skills/fix-bug, that names the source's skill as from, such as\nfabrica:skills/fix-bug, records the commit it copied as basedOn, and records\nyour reason, so the fork installs in place of the source's skill and\ntrailguide project update lists the source's later changes to it." + documentationHelp
	sf.add(skill, "reason", "Why you use your own version instead of the source's skill")
	skill.RunE = func(cmd *cobra.Command, args []string) error {
		from, err := project.ParseSkillForkSource(args[0])
		if err != nil {
			return usage(err)
		}
		target, err := sf.options(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := project.PlanSkillFork(cmd.Context(), from, target)
		if err != nil {
			return err
		}
		reason := sf.value("reason")
		if !cmd.Flags().Changed("reason") {
			if !sf.interactive() {
				return usage(fmt.Errorf("--reason is required: the fork replaces %s's %s, and its skills.forks entry records why", from.Source, from.Skill))
			}
			sf.introduction = fmt.Sprintf("Forking %s into:\n  %s/\n\nThe fork replaces the source's skill: config.yaml gets a skills.forks entry that\nnames the fork and records your reason.\n\n", from, plan.Folder())
			if reason, err = sf.askValidated("Why use the fork instead of the source's skill?", func(value string) error { return validateAnswer("reason", value) }); err != nil {
				return err
			}
		}
		result, err := plan.Commit(cmd.Context(), reason)
		if err != nil {
			return err
		}
		output.report = skillForkedReport(result, from, plan, sf.directory)
		return nil
	}
	return skill
}

// createProjectSkill writes the draft skill name, validating its inputs before prompting for a missing description.
func createProjectSkill(cmd *cobra.Command, sf *authoringFlags, name string, output *commandOutput) error {
	kind, err := sf.collectSkill(cmd, name)
	if err != nil {
		return err
	}
	target, err := sf.options(cmd.Context(), false)
	if err != nil {
		return err
	}
	plan, err := project.PlanLocalSkill(cmd.Context(), name, target)
	if err != nil {
		return err
	}
	description, err := sf.askDescription(plan.Folder(), false)
	if err != nil {
		return err
	}
	result, err := plan.Commit(cmd.Context(), description, kind)
	if err != nil {
		return err
	}
	output.report = skillCreatedReport(result.Added, result.Changed, result.Warnings, name, authoringScope{workdir: sf.directory}, false, false, false)
	return nil
}

// skillForkedReport lists the fork's files and explains what the fork replaced and how to install it.
func skillForkedReport(result project.AuthoringResult, from project.SkillForkSource, plan *project.SkillForkPlan, workdir string) commandReport {
	var out strings.Builder
	fmt.Fprintf(&out, "Skill forked from %s at commit %s.\n", from, shortCommit(plan.BasedOn()))
	formatAuthored(&out, result.Added, result.Changed, result.Warnings, workdir)
	if result.MinimumRaised != "" {
		fmt.Fprintf(&out, "\nSet minTrailguideVersion in .trailguide/config.yaml to %s: the fork's installed copy records where\nit came from, which releases before %s would call stale and strip. Teammates need trailguide %s or newer.\n", result.MinimumRaised, rules.ProvenanceRelease, result.MinimumRaised)
	}
	for _, warning := range result.RaiseWarnings {
		fmt.Fprintf(&out, "Warning: %s\n", warning)
	}
	instruction := "Next: Edit the forked skill to change its steps. A fork has no version: it changes\nonly when you edit it. The source's license still applies to the copied files." +
		"\nconfig.yaml now forks " + from.String() + " as skills/" + plan.Name() + ", based on commit " + shortCommit(plan.BasedOn()) + ";\ntrailguide project update lists the source's later changes to it."
	steps := []nextStep{}
	if fixes := plan.Fixes(); len(fixes) > 0 {
		steps = append(steps, nextStep{Instruction: forkFixesInstruction(fixes, "trailguide project build refuses it")})
	}
	install := nextStep{Instruction: "Then install the fork in place of the source's skill:", Commands: []string{"trailguide project build", "trailguide project check"}}
	if plan.LinksOutside() {
		install = nextStep{Instruction: "Then install the fork in place of the source's skill. Sync, unlike build, also drops the files\nonly the source's skill linked to, from the revision .trailguide/lock.json records:", Commands: []string{"trailguide project sync", "trailguide project check"}}
	}
	steps = append(steps, nextStep{Instruction: instruction}, install)
	return authoredReport(&out, result.Added, result.Changed, result.Warnings, steps)
}
