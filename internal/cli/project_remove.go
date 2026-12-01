// Register project remove source, which takes a source and every entry naming it out of the project and syncs.

package cli

import (
	"fmt"
	"strings"

	"github.com/fabricahq/trailguide/internal/project"
	"github.com/spf13/cobra"
)

// projectRemoveCommand registers project remove and its source subcommand.
func projectRemoveCommand(options Options, output *commandOutput) *cobra.Command {
	remove := &cobra.Command{Use: "remove", Short: "Remove a source from the project"}
	source := &cobra.Command{
		Use:   "source NAME",
		Short: "Remove a source and every skill and rule entry that names it",
		Args:  requiredArgument("source name", "fabrica", "Name a source of .trailguide/config.yaml."),
	}
	source.Long = source.Short + ".\n\nRemoves sources.NAME from .trailguide/config.yaml, with every entry of the\nskills and rules sections that names NAME: include selectors, exclude and pin\nentries, aliases, uses, and forks of its skills and rules. Then the project\nsyncs, so its skills, generated rules, and vendor snapshot leave the project\nwhen the command returns. A skill or rule of your own that forked one of the\nsource's keeps its files, and is yours alone from then on. When the sync fails,\nthe configuration is restored." + documentationHelp
	source.RunE = func(cmd *cobra.Command, args []string) error {
		directory, err := commandDirectory(cmd.Context(), options.Directory, "project", false)
		if err != nil {
			return err
		}
		result, err := project.RemoveSource(cmd.Context(), project.Options{Directory: directory, ToolVersion: options.Version, Home: options.home()}, options.Git, args[0])
		if err != nil {
			return err
		}
		output.report = removedSourceReport(result, directory, options.Directory)
		return nil
	}
	remove.AddCommand(source)
	return remove
}

// removedSourceReport says what remove source took out of the configuration, then lists the sync's changes.
func removedSourceReport(result project.RemoveSourceResult, root, workdir string) commandReport {
	result.FileChanges = withExcludedLinkWarnings(result.FileChanges)
	report := projectChangesReport("sync", result.FileChanges, root, workdir)
	var out strings.Builder
	fmt.Fprintf(&out, "Removed the source %s.\n", result.Source)
	for _, entry := range result.Entries {
		section, value, _ := strings.Cut(entry, " ")
		fmt.Fprintf(&out, "Removed %s from %s.\n", value, section)
	}
	for _, id := range result.SkillForks {
		fmt.Fprintf(&out, "Your skill %s no longer forks a skill of %s; its files stay as your own.\n", id, result.Source)
	}
	for _, id := range result.RuleForks {
		fmt.Fprintf(&out, "Your rule %s no longer forks a rule of %s; its files stay as your own.\n", id, result.Source)
	}
	report.human = out.String() + report.human
	report.value = result
	return report
}
