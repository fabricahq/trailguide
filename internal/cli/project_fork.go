// Collect a fork's source, version, and reason, then fork the rule through project.PlanFork.

package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/fabricahq/trailguide/internal/project"
	"github.com/spf13/cobra"
)

// forkRule forks the rule that argument names, SOURCE:RULE[@VERSION], taking the version the project records for
// the source's rule when argument names none. It asks for the reason in a terminal when the project includes the rule
// from that source and --reason is missing.
func forkRule(cmd *cobra.Command, argument string, f *authoringFlags, options Options, output *commandOutput) error {
	target, err := f.options(cmd.Context(), false)
	if err != nil {
		return err
	}
	id, from, err := ruleForkTarget(cmd.Context(), argument, target)
	if err != nil {
		return err
	}
	plan, err := project.PlanFork(cmd.Context(), id, from, target, options.Git)
	if err != nil {
		return err
	}
	reason, given := f.value("reason"), cmd.Flags().Changed("reason")
	switch {
	case plan.Replaces() == "" && given:
		return usage(fmt.Errorf("--reason applies only when the project imports the rule from the library it forks, and no source imports %s from %s; omit --reason", id, from.Library))
	case plan.Replaces() != "" && !given:
		if !f.interactive() {
			return usage(fmt.Errorf("--reason is required: the project imports %s from %s, so the fork replaces it, and its rules.forks entry records why", id, plan.Replaces()))
		}
		f.introduction = fmt.Sprintf("Forking %s %s from %s into:\n  .trailguide/rules/%s.md\n\nThe project imports this rule from %s, so the fork replaces it: config.yaml\ngets a rules.forks entry that names the fork and records your reason.\n\n", id, from.Version, from.Library, id, plan.Replaces())
		if reason, err = f.askValidated("Why use the fork instead of the imported rule?", func(value string) error { return validateAnswer("reason", value) }); err != nil {
			return err
		}
	}
	result, err := plan.Commit(cmd.Context(), reason)
	if err != nil {
		return err
	}
	output.report = ruleForkedReport(result, id, from, plan, f.directory)
	return nil
}

// ruleForkedReport lists the fork's files and explains what the fork replaced and how to build it.
func ruleForkedReport(result project.AuthoringResult, id string, from project.ForkSource, plan *project.ForkPlan, workdir string) commandReport {
	var out strings.Builder
	fmt.Fprintf(&out, "Rule forked from %s %s, published in library release %d.\n", from.Library, from.Version, plan.Release())
	formatAuthored(&out, result.Added, result.Changed, result.Warnings, workdir)
	instruction := "Next: Edit the forked rule to change what it says. A fork has no version: it changes\nonly when you edit it. The library's license still applies to the copied text."
	if source := plan.Replaces(); source != "" {
		instruction += "\nconfig.yaml now forks " + source + ":" + id + " in rules.forks, which replaces it with yours,\nbased on " + from.Version.String() + "; trailguide project update lists the library's later changes to it."
	}
	steps := []nextStep{{Instruction: instruction}, {Instruction: "Then rebuild this project's guidance:", Commands: []string{"trailguide project build", "trailguide project check"}}}
	return authoredReport(&out, result.Added, result.Changed, result.Warnings, steps)
}

// ruleForkTarget reads argument, SOURCE:RULE[@VERSION], splitting at the last colon, because repository addresses
// contain colons, and returns the rule's ID and the source and version to fork. Without a version, it takes the
// version of the source's rule that the project's lock records, which a source the project doesn't have can't supply.
func ruleForkTarget(ctx context.Context, argument string, target project.Options) (string, project.ForkSource, error) {
	colon := strings.LastIndex(argument, ":")
	if colon <= 0 || colon == len(argument)-1 {
		return "", project.ForkSource{}, usage(fmt.Errorf("%q: expected SOURCE:RULE, such as fabrica:techs/go/wrap-errors, optionally with @VERSION", argument))
	}
	source, id := argument[:colon], argument[colon+1:]
	if at := strings.LastIndex(id, "@"); at >= 0 {
		from, err := project.ParseForkSource(source + id[at:])
		if err != nil {
			return "", project.ForkSource{}, usage(err)
		}
		return id[:at], from, nil
	}
	listing, err := project.ListRules(ctx, target)
	if err != nil {
		return "", project.ForkSource{}, err
	}
	for _, rule := range listing.Rules {
		if rule.Source == source && rule.Path == id {
			if rule.Version == nil {
				return "", project.ForkSource{}, usage(fmt.Errorf("%s has unreleased changes in the project's copy, so it has no version to fork; name one, such as %s@1.0.0", argument, argument))
			}
			return id, project.ForkSource{Library: source, Version: *rule.Version}, nil
		}
	}
	return "", project.ForkSource{}, usage(fmt.Errorf("the project's sources have no rule %s to fork; check the ID with trailguide project list rules, or name a version of a library's rule, such as %s@1.0.0", argument, argument))
}
