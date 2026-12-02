# Trailguide

This guide explains how to manage this project's [Fabrica Trailguide](https://trailguide.fabricahq.com) configuration and the engineering rules that guide agent work.

## Core concepts

- **Rule:** One engineering practice expressed in a Markdown file. It tells agents what to do, when it applies, and which exceptions to respect.
- **Group:** Related rules for a technology, such as `techs/go`, or a practice, such as `practices/testing`. Its description and reading cue help agents select relevant rules.
- **Library:** A versioned collection of groups in a Git repository. Projects import selected groups from libraries and can also author their own groups and rules in `.trailguide/rules/`.

## Connect your coding agent

Trailguide generates the rules, but your coding agent reads them only when its instructions say to. So `trailguide project init`, `build`, `sync`, and `update` keep a section in the repository's `AGENTS.md`, between `<!-- trailguide:begin -->` and `<!-- trailguide:end -->` markers, that tells agents to read `.trailguide/RULES.md` and use the skills `.trailguide/SKILLS.md` lists. They create `AGENTS.md` when it's missing and never change your text outside the markers. Don't edit the section: those commands refuse to replace an edited one, and `trailguide project check` fails when it's missing or outdated.

If your agent reads another instruction file, such as Claude Code's `CLAUDE.md`, have that file import or link `AGENTS.md`. A `CLAUDE.md` containing the line `@AGENTS.md` imports it.

If `AGENTS.md` already points to `.trailguide/RULES.md` outside the markers, Trailguide leaves the file alone. To have Trailguide maintain it instead, delete that section and run `trailguide project build`. A pointer to `.trailguide/generated/RULES.md` or `.trailguide/_managed/generated/RULES.md`, where Trailguide 0.9 and earlier kept the rules, makes commands fail until you change its path or delete that section.

To manage `AGENTS.md` yourself, set `manageAgentsFile: false` in `.trailguide/config.yaml`; commands then neither write nor check it.

Commit `AGENTS.md` with `.trailguide/`, so everyone who checks out the project gets the same instructions.

## Instructions for agents

### Managing rules

Use this guide to **manage rules**. Use `.trailguide/RULES.md` to **read and apply adopted rules** when working on the project.

1. Identify the requested change: add a group or rule to this project, adopt a library, change an existing definition, or verify generated output.
2. Run the corresponding commands below. Run `trailguide project init` **from the Git repository root**. Other project commands can run from any subdirectory and use the root's `.trailguide/config.yaml`. Outside Git, run commands from the project root, the parent of `.trailguide/`.
3. Supply the project's intended metadata and guidance. The examples below illustrate command syntax; replace their values before using them in a real project.
4. Build after editing authored rules. Sync after changing a library's repository, selected groups or rules, pins, or ref. Inspect the resulting diff and resolve errors before reporting completion.
5. Run check. Exit 0 confirms that generated files match their inputs and this guide matches the installed CLI; it does not verify application code against the rules.

Human-readable output is the default. Add `--json` to any command for a structured response. JSON mode never prompts: supply all required flags. Inspect `ok`, `value`, and `error` and the process exit status. Exit 1 means operation failure, invalid inputs, or stale output; exit 2 means invalid usage; exit 130 means the command was interrupted. Use `--help` on a command for all options.

#### Add a group

Choose a technology group path such as `techs/go`, or a practice group path such as `practices/testing`. Use `description` to describe its scope and `when-to-read` to tell agents when to open it. Create a group once, before adding its rules.

```sh
trailguide project create group techs/go \
  --name 'Go' \
  --description 'Go conventions for this project.' \
  --when-to-read 'When writing or reviewing Go code.'
```

Read `.trailguide/rules/techs/go/README.md` for group authoring instructions. Confirm that `.trailguide/rules/techs/go/_group.yaml` contains the intended metadata. Authored group metadata takes precedence over imported metadata for the same group.

#### Add a rule

Choose a rule path within an existing group. If the group is missing, create it first with `trailguide project create group`; rule creation returns an error without creating the group. Supply a complete Markdown body and discovery metadata. This example creates a new body file without overwriting an existing one:

```sh
set -C
cat > return-errors.body.md <<'RULE_BODY'
## Return errors to the caller

### Overview

Return a descriptive error when an operation fails.

### Implementation

Let the caller decide whether to retry, report, or stop.
RULE_BODY
trailguide project create rule techs/go/return-errors \
  --title 'Return errors to the caller' \
  --impact HIGH \
  --impact-description 'Keep failures visible so callers can respond.' \
  --when-to-read 'When calling fallible operations.' \
  --body-file return-errors.body.md
trailguide project build
trailguide project check
```

Confirm that `.trailguide/rules/techs/go/return-errors.md` contains the complete rule and that the generated Go group includes it. The body file is an authoring input; future edits belong in the rule file. Put supporting files that several rules share in `.trailguide/assets/`, and link to them from a rule as `../../../assets/<file>`. If you omit `--body-file`, open the created Markdown file in your editor. Keep its metadata between the `---` lines; below it, write a concise Overview that states the obligation, then the implementation, rationale, correct and incorrect examples, and validation steps. Replace template placeholders, keep the Overview and remove unused sections, and remove the `<!-- trailguide:draft -->` marker before building.

Follow the [rule authoring rubric](https://github.com/fabricahq/trailguide/blob/main/docs/src/content/docs/reference/rule-authoring.md). To override an imported rule, exclude it in `rules.exclude`, or fork it: a `rules.forks` entry keyed by your authored rule's ID, with the imported rule as `from`, such as `from: team:techs/go/wrap-errors`. Adding an authored rule does not automatically replace an imported rule.

#### Add a source

A source is a library, or any other Git repository with skill folders. Obtain the publisher's Git repository address, the rules you intend to adopt, and the skills you intend to install. Inspect the source's guidance, skills, and license terms before adopting it. Replace this illustrative repository and selection:

```sh
trailguide project add source team \
  --repository 'https://github.com/example/engineering-rules' \
  --rules 'techs/go/*' \
  --skills skills/build-feature
trailguide project sync
trailguide project check
```

`trailguide project add source` records the declaration without fetching. `trailguide project sync` imports each selected rule's newest version from the library's releases, and every selected skill from the same library release, validates them, and installs vendor and generated files and the skills' installed copies together. It records every rule's version and every skill in `.trailguide/lock.json`, and later syncs take everything from that same record: to take a skill a newer library release adds, run `trailguide project update`. If any source fails, the previous complete output stays in place. Run `trailguide project list rules` to see each rule's version, and inspect the retained license terms in `.trailguide/generated/libraries/team/README.md` and the source's files in `.trailguide/vendor/team/`.

Repeat `--rules` for each rule selector: a group prefix such as `techs/go/*`, which also takes rules the library adds to the group later, on `trailguide project update`, a single rule ID such as `techs/go/shared`, or a wildcard. Quote wildcards: `--rules 'techs/*'` or `--rules '*'`. Repeat `--skills` for each skill ID, such as `skills/build-feature`, or pass `--skills '*'` for every skill the source offers; supply at least one `--rules` or `--skills`. `--ref` takes the source at a tag, such as a library release tag `release/5`, a full commit SHA, or a branch such as `main`; a repository without library releases needs it. Sync keeps the commit it recorded for a branch, and `trailguide project update` moves it to the branch's newest commit. A library source on a branch takes changes the library hasn't released, without change notes, and sync and update warn about it; leave `--ref` out to follow the library's releases. Abbreviated commits aren't supported.

#### Install skills

Sync and build install each included skill, and each skill you author or fork from a source in `.trailguide/skills/<name>/SKILL.md`, into the folder of each agent that `skills.installFor` in `.trailguide/config.yaml` names: `.claude/skills/` for `claude-code`, and `.agents/skills/` for `codex` and the other agents that read it. Commit the installed copies with the rest of the project. Don't edit them: sync and build replace them, and they never replace a folder in a skill target that Trailguide didn't install. `.trailguide/SKILLS.md` lists every skill, what it does, and where it's installed.

#### Keep a rule at its current version

To keep an imported rule at its version, read the version from the source's entry in `.trailguide/lock.json` and add a pin to the `rules.pins` list in `.trailguide/config.yaml`, naming the rule by its source, with the reason you were given:

```yaml
rules:
  include: [team:techs/go/*]
  pins:
    - id: team:techs/go/shared
      version: "1.0.0"
      reason: Waiting on the author's response to our question.
```

Then run `trailguide project sync`. A pin can also move a rule to another published version, up or down. During an update, `--keep` writes the same pin for you.

#### Update rules

`trailguide project sync` never moves a rule to a newer version on its own. Adopt newer rule versions, new rules, and retirements only when the person you work for asks, never as part of another task. Preview the update first, then apply it:

```sh
trailguide project update
trailguide project update --yes
trailguide project check
```

The preview lists each library's changes with the summary of every version in between: `major`, `minor`, and `patch` changes, `new` rules, `retired` rules, `replaced` rules (library rules the project replaced with an authored rule), and `pinned` rules that a pin keeps where they are. Major changes, new rules, and retirements can change what the code must do: show them to the person who asked, and don't apply a major change without their consent. Without a terminal, `trailguide project update` only previews and exits 0; `--yes` applies exactly the versions that run previews, which can differ from an earlier preview if a library has published since. Add `--json` for the preview's rows in `value.sources`.

To keep a rule at its current version, add `--keep team:<rule-id> --reason '<why>'`, which writes a pin. To decline a new rule, add `--exclude team:<rule-id> --reason '<why>'`, which writes an exclusion. Name `team` to update only that library, or `team:<rule-id>` to move only that rule. The update writes pins and exclusions to `.trailguide/config.yaml` together with `vendor/` and `generated/`; review all three before committing.

#### Maintain and verify the project

- After editing authored rules, run `trailguide project build`, then `trailguide project check`. In Git repositories, both work from any subdirectory.
- After changing a library's repository, selected groups or rules, pins, or ref, run `trailguide project sync`, then `trailguide project check`. Sync imports the recorded versions of the other rules and chooses versions only for what changed; inspect the changes in `vendor/` before committing them.
- To adopt newer rule versions, run `trailguide project update` as described above; sync never does on its own, and check never writes files.
- Review configuration, authored rules, vendor snapshots, and generated output together. Keep project-specific notes in a separate file.
- Use `trailguide library --help` when authoring a separately published library. Project authoring and publisher authoring use different command trees.

#### Keep this guide current

Trailguide owns this guide. After upgrading the CLI, refresh it from the project root:

```sh
trailguide project build
trailguide project check
```

`trailguide project build` and `trailguide project sync` rewrite this guide with the rest of `generated/`, and refresh the landing `README.md` and the `AGENTS.md` section. Edits to this guide are lost on the next build; keep project-specific notes in a separate file. `trailguide project init` refreshes only the landing `README.md`, the section, and setup files. These commands preserve valid configuration and authored rules. If the landing `README.md` has manual edits or an unrecognized format, they stop and ask you to save those notes in a separate file and move it aside before rerunning.

Include `trailguide project check` in CI after installing the pinned CLI version. It verifies generated guidance, this guide, the landing `README.md`, and the section without writing files. It fails if generated output is stale, or any of them is missing or differs from what that version writes. Run `trailguide project build` to refresh them. Trailguide's own tests execute the command examples above against the real CLI on every change.
