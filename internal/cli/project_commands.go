// Register the supported commands for consuming projects.

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/project"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/spf13/cobra"
)

// newProjectCommand groups project operations with their flags and help sections.
func newProjectCommand(options Options, output *commandOutput) *cobra.Command {
	command := &cobra.Command{Use: "project", Short: "Manage rules for this project"}
	command.Long = command.Short + "\n\nTrail Guide stores this project's configuration and rules in the .trailguide/\ndirectory at its root. Rules can be project-only, imported from libraries, or both.\nRun init from the Git repository root. Other project commands can run from any\nsubdirectory. Outside Git, run commands from the project root." + documentationHelp
	command.AddGroup(
		&cobra.Group{ID: "main", Title: "Main commands:"},
		&cobra.Group{ID: "utility", Title: "Utility commands:"},
	)
	for _, name := range []string{"sync", "build", "check"} {
		descriptions := map[string]string{"sync": "Fetch configured sources, build guidance, and install skills", "build": "Rebuild guidance and installed skills using local snapshots", "check": "Check configuration, generated guidance, and installed skills"}
		cmd := &cobra.Command{Use: name, Short: descriptions[name], Args: cobra.NoArgs}
		var retake []string
		if name == "sync" {
			cmd.Flags().StringArrayVar(&retake, "retake", nil, "Resolve `SOURCE` again at its ref, ignoring its lock entry; repeat for more sources")
		}
		if name == "check" {
			cmd.Long = "Check project configuration, generated guidance, installed skills, and the Trail Guide guide without changing files or fetching libraries. This checks file consistency, not whether application code follows the rules."
		}
		cmd.RunE = func(cmd *cobra.Command, _ []string) error {
			directory, err := commandDirectory(cmd.Context(), options.Directory, "project", false)
			if err != nil {
				return err
			}
			projectOptions := project.Options{Directory: directory, ToolVersion: options.Version, Home: options.home()}
			var changes project.FileChanges
			switch name {
			case "sync":
				changes, err = project.Sync(cmd.Context(), projectOptions, options.Git, retake...)
			case "build":
				changes, err = project.Build(cmd.Context(), projectOptions)
			case "check":
				report, checkErr := checkProject(cmd.Context(), projectOptions)
				if checkErr == nil {
					output.report = projectCheckedReport(report, directory, options.Directory)
				}
				return checkErr
			}
			if err != nil {
				return err
			}
			output.report = projectChangesReport(name, withExcludedLinkWarnings(changes), directory, options.Directory)
			return nil
		}
		command.AddCommand(cmd)
	}
	command.AddCommand(projectInitCommand(options, output), projectUpdateCommand(options, output), projectMigrateCommand(options, output))
	add := &cobra.Command{Use: "add", Short: "Add a source, or install a source's skills or rules"}
	add.AddCommand(projectSourceCommand(options, output), includeCommand("skill", options, output), includeCommand("rule", options, output), retiredCommand("group", "trailguide project create group"))
	create := &cobra.Command{Use: "create", Short: "Write a skill, rule, or rule group of your own"}
	create.AddCommand(projectCreateSkillCommand(options, output), projectRuleCommand(options, output), projectGroupCommand(options, output))
	fork := &cobra.Command{Use: "fork", Short: "Copy a source's skill or rule to replace it with your own"}
	fork.AddCommand(projectForkSkillCommand(options, output), projectForkRuleCommand(options, output))
	command.AddCommand(add, create, fork, projectRemoveCommand(options, output), projectListCommand(options, output))
	for _, child := range command.Commands() {
		child.GroupID = "main"
		if child.Name() == "build" || child.Name() == "check" || child.Name() == "migrate" {
			child.GroupID = "utility"
		}
	}

	return command
}

// projectMigrateCommand moves a project from the configuration and layout earlier releases wrote to the current ones.
func projectMigrateCommand(options Options, output *commandOutput) *cobra.Command {
	cmd := &cobra.Command{Use: "migrate", Short: "Move the project to the configuration and layout this version of Trail Guide writes", Args: cobra.NoArgs}
	cmd.Long = cmd.Short + ".\n\nMoves .trailguide/config.yaml from schema version 2, which Trail Guide 0.10\nand earlier wrote, to version 3: each source's rules and skills entries move to\nthe top-level rules and skills sections, named source:id. Moves\n.trailguide/_managed/vendor/ and .trailguide/_managed/generated/, where Trail\nGuide 0.8 and 0.9 kept them, to .trailguide/vendor/ and .trailguide/generated/,\nputs RULES.md and SKILLS.md beside config.yaml, moves each skill in\n.trailguide/skills/<origin>/<name>/, where Trail Guide 0.9 kept it, to\n.trailguide/skills/<name>/, rewriting its relative links and removing the\nemptied origin folders, and refreshes .trailguide/README.md, the full guide in\n.trailguide/generated/GUIDE.md, the Trail Guide section of AGENTS.md, and the\ninstalled skills. A project needs only the moves it has. It builds from the\nsnapshots the project already has, so it needs no network and moves no source.\nRun it once and commit the result. Use --dry-run to see the changes first." + documentationHelp
	dryRun := cmd.Flags().Bool("dry-run", false, "List what would change without changing anything")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		directory, err := commandDirectory(cmd.Context(), options.Directory, "project", false)
		if err != nil {
			return err
		}
		result, err := project.Migrate(cmd.Context(), project.Options{Directory: directory, ToolVersion: options.Version, Home: options.home()}, *dryRun)
		if err != nil {
			return err
		}
		output.report = projectMigratedReport(result, directory, options.Directory)
		return nil
	}
	return cmd
}

// projectMigratedReport says what project migrate moved, or would move, and what to do next.
func projectMigratedReport(result project.MigrateResult, root, workdir string) commandReport {
	if !result.Migrated {
		human := "Nothing to migrate: the configuration is of version 3, and the project keeps nothing where Trail Guide 0.8 and 0.9 did, neither folders under .trailguide/_managed/ nor skills in origin folders. Run trailguide project check to confirm the rest is current.\n"
		if result.LibraryConfiguration {
			human = "Nothing for project migrate to move: .trailguide/config.yaml has a library section, of library schema version 2, so it stays at configuration version 2 until trailguide library migrate moves the section to .trailguide/library.yaml and the rest of the configuration to version 3. Run trailguide library migrate.\n"
		}
		if result.Recovered {
			human = "First recovered an interrupted earlier command, which restored or finished that command's files.\n" + human
		}
		return commandReport{value: result, human: human}
	}
	report := projectChangesReportFor("migrate", withExcludedLinkWarnings(result.FileChanges), root, workdir, result.DryRun)
	if result.SetsMinimumVersion != "" {
		verb := "Set"
		if result.DryRun {
			verb = "Would set"
		}
		report.human += fmt.Sprintf("%s minTrailguideVersion to %s, so the older releases that wrote the previous configuration or layout refuse the project. Teammates need trailguide %s or newer.\n", verb, result.SetsMinimumVersion, result.SetsMinimumVersion)
	}
	if result.DryRun {
		report.human += "\nNext: Run trailguide project migrate.\n"
	} else {
		folders := migratedFolders(result.FileChanges)
		together := ""
		if len(folders) > 1 {
			together = " together"
		}
		report.human += "\nNext: Review the diff and commit " + englishList(folders) + together + ".\n"
	}
	report.value = result
	return report
}

// migratedFolders names the folders and files a migration changed, relative to the repository root: .trailguide/,
// AGENTS.md when it changed, and each skill target folder whose installed copies changed.
func migratedFolders(changes project.FileChanges) []string {
	names := []string{".trailguide/"}
	if changes.Agents != nil {
		names = append(names, changes.Agents.Path)
	}
	written := slices.Concat(changes.Added, changes.Changed, changes.Removed)
	for _, folder := range slices.Sorted(maps.Values(rules.SkillTargetFolders)) {
		// The report lists a target folder's files relative to the Trail Guide directory, one folder below them.
		if slices.ContainsFunc(written, func(file string) bool { return strings.HasPrefix(file, "../"+folder+"/") }) {
			names = append(names, folder+"/")
		}
	}
	return names
}

// englishList joins items as a sentence does: "a", "a and b", or "a, b, and c".
func englishList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	}
	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}

func projectInitCommand(options Options, output *commandOutput) *cobra.Command {
	initialize, f := newAuthoringCommand("init", "Set up trailguide in this project", cobra.NoArgs, options)
	initialize.Long = initialize.Short + "\n\nCreates the .trailguide/ directory at the Git repository root, with the project\nconfiguration, config.yaml, and a README.md that says what each file is for;\nthe first build adds the full guide, generated/GUIDE.md. It also adds a section\nto AGENTS.md that tells your coding agent to read the rules, creating the file\nif needed. Run it from the repository root; outside Git, run it from the\nproject root. Running it again keeps your configuration and rules, and\nrefreshes an outdated, unedited README.md and section.\n\nA new configuration installs skills for the agents your team uses, in the\nfolders they read: init asks which ones in a terminal, and otherwise installs\nfor claude-code and codex. Name them with --install-for, repeated or separated\nby commas, or pass none to install no copies. On an existing configuration,\ninit changes skills.installFor only when you pass --install-for.\n\nLearn more: https://trailguide.fabricahq.com/start-here/set-up-project/"
	var installFor []string
	initialize.Flags().StringSliceVar(&installFor, "install-for", nil, "Agents to install skills for (repeat or separate with commas): "+strings.Join(rules.InstallAgentNames(), ", ")+", or none")
	// --skill-targets named folders in earlier releases; it stays hidden to name --install-for instead.
	initialize.Flags().StringArray("skill-targets", nil, "")
	_ = initialize.Flags().MarkHidden("skill-targets")
	initialize.RunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("skill-targets") {
			return usage(fmt.Errorf("--skill-targets is now --install-for, which names agents: claude is claude-code, agents is codex or another agent that reads .agents/skills/, and none stays none"))
		}
		agents, err := parseInstallFor(installFor, cmd.Flags().Changed("install-for"))
		if err != nil {
			return usage(err)
		}
		target, err := f.options(cmd.Context(), true)
		if err != nil {
			return err
		}
		asked := agents == nil && !project.Initialized(target.Directory) && f.interactive()
		if asked {
			if agents, err = askInstallFor(f); err != nil {
				return err
			}
		}
		result, err := project.InitializeWithInstallFor(cmd.Context(), target, agents, asked)
		if err != nil {
			return err
		}
		output.report = projectInitializedReport(result, f.directory)
		return nil
	}
	return initialize
}

// parseInstallFor returns the agents --install-for names, an empty list for none, or nil when the flag wasn't
// passed, so init keeps, asks for, or defaults them.
func parseInstallFor(values []string, passed bool) ([]string, error) {
	if !passed {
		return nil, nil
	}
	agents := []string{}
	// pflag reads --install-for "" as no values, which would otherwise mean none.
	if !slices.ContainsFunc(values, func(value string) bool { return strings.TrimSpace(value) != "" }) {
		return nil, fmt.Errorf("--install-for needs an agent, or none; use %s", strings.Join(rules.InstallAgentNames(), ", "))
	}
	for _, value := range values {
		value = strings.TrimSpace(value)
		switch {
		case value == "none" && len(values) > 1:
			return nil, fmt.Errorf("--install-for none can't be combined with an agent")
		case value == "none":
		case rules.InstallAgents[value] == "":
			return nil, fmt.Errorf("--install-for %q names no agent Trail Guide knows; use %s, or none", value, strings.Join(rules.InstallAgentNames(), ", "))
		case slices.Contains(agents, value):
			return nil, fmt.Errorf("--install-for %s is given more than once; give each agent once", value)
		default:
			agents = append(agents, value)
		}
	}
	return agents, nil
}

// askInstallFor asks which agents the team uses, defaulting to project.DefaultInstallFor for an empty answer.
func askInstallFor(f *authoringFlags) ([]string, error) {
	label := fmt.Sprintf("Which agents does your team use? Skills install into the folders they read.\nChoose from %s, separated by commas, or none [%s]:", strings.Join(rules.InstallAgentNames(), ", "), strings.Join(project.DefaultInstallFor, ", "))
	answer, err := f.askValidated(label, func(answer string) error {
		if strings.TrimSpace(answer) == "" {
			return nil
		}
		_, err := parseInstallFor(strings.Split(answer, ","), true)
		return err
	})
	if err != nil || strings.TrimSpace(answer) == "" {
		return nil, err
	}
	return parseInstallFor(strings.Split(answer, ","), true)
}

func projectSourceCommand(options Options, output *commandOutput) *cobra.Command {
	source, sf := newAuthoringCommand("source NAME", "Configure a source of rules and skills (without fetching)", requiredArgument("source name", "team", "The name identifies this source in your project configuration."), options)
	for name, description := range map[string]string{"repository": "Git repository URL", "ref": "Library release (release/N), latest-release, branch, tag, or full commit SHA to take the source from; defaults to the newest library release", "path": "Folder of the repository to take as the source, such as pstack; IDs in the source are relative to it, and its ref must be a branch, tag, or commit"} {
		sf.add(source, name, description)
	}
	source.Long = sourceSelectionHelp + documentationHelp
	sf.prompts = map[string]string{"repository": "Git repository URL"}
	var ruleSelectors, skillSelectors []string
	source.Flags().StringArrayVar(&ruleSelectors, "rules", nil, "Rule `selector` for rules.include (repeat): a rule ID, a group prefix such as techs/go/*, or *")
	source.Flags().StringArrayVar(&skillSelectors, "skills", nil, "Skill `selector` for skills.include (repeat): a skill ID such as skills/build-feature, recommended, or *")
	source.RunE = func(cmd *cobra.Command, args []string) error {
		target, err := sf.options(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := project.PlanSource(cmd.Context(), args[0], target)
		if err != nil {
			return err
		}
		sf.introduction = sourceSelectionIntroduction(args[0])
		if err := sf.collectSource(&ruleSelectors, &skillSelectors); err != nil {
			return err
		}
		ref, chosen := sf.value("ref"), ""
		if ref == "" && sf.value("path") != "" {
			return &filetxn.Error{Code: "ref-required", Problem: "a source with --path takes a branch, tag, or commit as its ref, since library releases tag a whole repository; pass --ref, such as --ref main"}
		}
		if ref == "" {
			if ref, err = newestReleaseRef(cmd.Context(), args[0], sf.value("repository"), options.Git); err != nil {
				return err
			}
			chosen = ref
		}
		result, err := plan.Commit(cmd.Context(), project.SourceInput{Repository: sf.value("repository"), Ref: ref, Path: sf.value("path"), Rules: ruleSelectors, Skills: skillSelectors})
		if err != nil {
			return err
		}
		output.report = sourceAddedReport(result, authoringScope{workdir: sf.directory}, args[0], chosen)
		return nil
	}
	return source
}

// newestReleaseRef returns release/<number> for the newest library release of repository, the ref project add source
// records without --ref, listing the repository's release tags. A repository without any fails with code
// ref-required, asking for --ref.
func newestReleaseRef(ctx context.Context, name, repository string, git imports.Options) (string, error) {
	address, _ := json.Marshal(repository)
	if _, err := rules.ParseRepository(address, "--repository"); err != nil {
		return "", err
	}
	newest, err := imports.NewestRelease(ctx, repository, git)
	if err != nil {
		return "", fmt.Errorf("list the library releases of sources.%s: %w", name, err)
	}
	if newest == 0 {
		return "", &filetxn.Error{Code: "ref-required", Problem: "the repository has no release/<number> tags, so it isn't a library or hasn't published its first library release; pass --ref with the branch, tag, or full commit SHA to take it from"}
	}
	return fmt.Sprintf("release/%d", newest), nil
}

func projectGroupCommand(options Options, output *commandOutput) *cobra.Command {
	group, gf := newAuthoringCommand("group GROUP_PATH", "Write a rule group of your own", requiredArgument("group path", "practices/testing", "Use a category and group slug, such as practices/testing or techs/go."), options)
	gf.addGroupFlags(group, "")
	group.RunE = func(cmd *cobra.Command, args []string) error {
		target, err := gf.options(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := project.PlanLocalGroup(cmd.Context(), args[0], target)
		if err != nil {
			return err
		}
		gf.introduction = groupIntroduction(args[0], false)
		if err := gf.require("name", "description", "when-to-read"); err != nil {
			return err
		}
		result, err := plan.Commit(cmd.Context(), gf.group(""))
		if err != nil {
			return err
		}
		output.report = groupCreatedReport(result.Added, result.Changed, result.Warnings, args[0], authoringScope{workdir: gf.directory})
		return nil
	}
	return group
}

func projectRuleCommand(options Options, output *commandOutput) *cobra.Command {
	rule, rf := newAuthoringCommand("rule RULE_PATH", "Write a rule of your own, or an unfinished draft", requiredArgument("rule path", "practices/testing/my-rule", "Include the group path and rule slug, without .md."), options)
	rf.addRuleFlags(rule)
	rule.RunE = func(cmd *cobra.Command, args []string) error {
		target, err := rf.options(cmd.Context(), false)
		if err != nil {
			return err
		}
		plan, err := project.PlanLocalRule(cmd.Context(), args[0], target)
		if err != nil {
			return err
		}
		metadata, body, err := rf.collectRule(cmd.Context(), args[0], false)
		if err != nil {
			return err
		}
		result, err := plan.Commit(cmd.Context(), metadata, body)
		if err != nil {
			return err
		}
		output.report = ruleCreatedReport(result.Added, result.Changed, result.Warnings, body == nil, authoringScope{workdir: rf.directory}, args[0], false)
		return nil
	}
	return rule
}

// projectForkRuleCommand registers project fork rule, which copies one version of a library rule into the project.
func projectForkRuleCommand(options Options, output *commandOutput) *cobra.Command {
	rule, rf := newAuthoringCommand("rule SOURCE:RULE[@VERSION]", "Copy a library rule to replace it with your own", requiredArgument("rule to fork", "fabrica:techs/go/wrap-errors", "Name a source and the rule's ID in it, and optionally a version, such as fabrica:techs/go/wrap-errors@1.3.0."), options)
	rule.Long = rule.Short + ".\n\nCopies one version of the rule into .trailguide/rules/, under the same ID, so you\ncan change what it says. Without @VERSION, it forks the version the project's\nlast sync recorded for the source. SOURCE is a source of the project, or a\nlibrary's repository address, which needs @VERSION. When the project includes\nthe rule from that source, the fork replaces it: config.yaml gets a rules.forks\nentry keyed by your rule, with the source's rule as from, the forked version as\nbasedOn, and --reason." + documentationHelp
	rf.add(rule, "reason", "Why the project uses the fork instead of the rule it includes; required when it includes the rule")
	rule.RunE = func(cmd *cobra.Command, args []string) error {
		return forkRule(cmd, args[0], rf, options, output)
	}
	return rule
}
