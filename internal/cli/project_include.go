// Register add skill and add rule, which install a source's skills or rules through project.Include, at the top level
// and under project add, and point the forms earlier releases used to create and fork to their new commands.

package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/project"
	"github.com/spf13/cobra"
)

// includeKinds describes the two things add installs: the configuration list it extends, an example selector, and
// the commands that replaced the forms add skill and add rule took in earlier releases.
var includeKinds = map[string]struct {
	list, example, create, fork string
}{
	"skill": {list: "skills", example: "fabrica:skills/review-change", create: "trailguide project create skill NAME", fork: "trailguide project fork skill SOURCE:SKILL"},
	"rule":  {list: "rules", example: "fabrica:practices/testing/*", create: "trailguide project create rule RULE_PATH", fork: "trailguide project fork rule SOURCE:RULE"},
}

// retiredAddFlags are the options that created or forked a skill or rule with add in earlier releases.
var retiredAddFlags = []string{"reason", "title", "when-to-read", "impact", "impact-description", "body-file", "description", "type"}

// includeCommand registers add skill or add rule, as kind says: each argument, SOURCE:SELECTOR, joins the
// configuration's include list, adding its source when the project has none for that repository, and the project
// syncs.
func includeCommand(kind string, options Options, output *commandOutput) *cobra.Command {
	about := includeKinds[kind]
	cmd := &cobra.Command{
		Use:   kind + " SOURCE:SELECTOR...",
		Short: fmt.Sprintf("Install a source's %ss, adding the source when the project doesn't have it", kind),
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("from") {
				return fmt.Errorf("add %s --from is now %s; run that instead", kind, strings.Replace(about.fork, "SOURCE:"+strings.ToUpper(kind), retiredForkTarget(kind, cmd.Flag("from").Value.String(), args), 1))
			}
			if len(args) == 0 {
				return fmt.Errorf("missing %s: name what to install as SOURCE:SELECTOR, such as %s.\n\nUsage:\n  %s", kind, about.example, cmd.UseLine())
			}
			for _, arg := range args {
				if !strings.Contains(arg, ":") {
					return fmt.Errorf("%s names no source: to install a source's %s, write SOURCE:SELECTOR, such as %s; to write a %s of your own, run %s", arg, kind, about.example, kind, strings.Replace(about.create, strings.Fields(about.create)[4], arg, 1))
				}
			}
			for _, name := range retiredAddFlags {
				if cmd.Flags().Changed(name) {
					return fmt.Errorf("--%s doesn't apply to add %s, which installs a source's %ss; to write a %s of your own, run %s, and to fork one, run %s", name, kind, kind, kind, about.create, about.fork)
				}
			}
			return nil
		},
	}
	cmd.Long = fmt.Sprintf("%s.\n\nEach SOURCE:SELECTOR adds the selector to %s.include in .trailguide/config.yaml,\nunder the name of the source SOURCE names, then the project syncs, so what it names is installed when the command returns.\nSOURCE is a source of the project, a GitHub repository written owner/name, such\nas fabricahq/public-library, or a Git address. When the project has no source\nfor that repository, the command adds one at ref latest-release, named after the\nrepository, and says so. SELECTOR is a selector in the source, such as %s.\nIn a repository without .trailguide/, it runs trailguide project init first.\n\nTo write a %s of your own, run %s. To copy a source's\n%s to replace it with your own, run %s.", cmd.Short, about.list, strings.SplitN(about.example, ":", 2)[1], kind, about.create, kind, about.fork) + documentationHelp
	// The options add skill and add rule took to create or fork in earlier releases are hidden, so Args can name the
	// command that replaced them instead of failing with an unknown flag.
	cmd.Flags().String("from", "", "")
	_ = cmd.Flags().MarkHidden("from")
	for _, name := range retiredAddFlags {
		cmd.Flags().String(name, "", "")
		_ = cmd.Flags().MarkHidden(name)
	}
	cmd.Flags().Bool("non-interactive", false, "")
	_ = cmd.Flags().MarkHidden("non-interactive")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		targets := []project.IncludeTarget{}
		for _, arg := range args {
			target, err := project.ParseIncludeTarget(arg, about.example)
			if err != nil {
				return usage(err)
			}
			targets = append(targets, target)
		}
		// Run from anywhere in an initialized project, as other project commands do; initializing needs the root.
		directory, err := commandDirectory(cmd.Context(), options.Directory, "project", false)
		if err != nil {
			return err
		}
		if !project.Initialized(directory) {
			if directory, err = commandDirectory(cmd.Context(), options.Directory, "project", true); err != nil {
				return err
			}
		}
		result, err := project.Include(cmd.Context(), project.Options{Directory: directory, ToolVersion: options.Version, Home: options.home()}, options.Git, about.list, targets)
		if err != nil {
			return err
		}
		output.report = includedReport(kind, result, directory, options.Directory)
		return nil
	}
	return cmd
}

// retiredForkTarget writes what project fork takes for the --from value add skill or add rule took in earlier
// releases: a skill's SOURCE:SKILL as it was, and a rule's SOURCE@VERSION joined with the rule path argument as
// SOURCE:RULE@VERSION.
func retiredForkTarget(kind, from string, args []string) string {
	if kind != "rule" || len(args) != 1 || strings.Contains(from, ":") {
		return from
	}
	source, version, found := strings.Cut(from, "@")
	if !found {
		return source + ":" + args[0]
	}
	return source + ":" + args[0] + "@" + version
}

// includedReport says what add skill or add rule added to the configuration, then lists the sync's changes.
func includedReport(kind string, result project.IncludeResult, root, workdir string) commandReport {
	// The JSON value carries the same excluded-link warnings as the human report.
	result.FileChanges = withExcludedLinkWarnings(result.FileChanges)
	report := projectChangesReport("sync", result.FileChanges, root, workdir)
	var out strings.Builder
	if result.Initialized {
		out.WriteString("Initialized Trail Guide in .trailguide/.\n")
	}
	for _, name := range slices.Sorted(maps.Keys(result.AddedSources)) {
		fmt.Fprintf(&out, "Added the source %s at ref %s.\n", name, result.AddedSources[name])
	}
	for _, id := range result.Included {
		fmt.Fprintf(&out, "Added %s to %ss.include.\n", id, kind)
	}
	for _, id := range result.AlreadyIncluded {
		fmt.Fprintf(&out, "%ss.include already has %s.\n", kind, id)
	}
	report.human = out.String() + report.human
	report.value = result
	return report
}

// retiredCommand registers a command an earlier release had, which now fails, naming the command that replaced it.
func retiredCommand(use, replacement string) *cobra.Command {
	return &cobra.Command{
		Use:                use,
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return usage(fmt.Errorf("%s is now %s; run that instead", cmd.CommandPath(), replacement))
		},
	}
}
