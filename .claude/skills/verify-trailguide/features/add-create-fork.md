# Add, create, and fork

A project uses three verbs for skills and rules. `add skill` and `add rule` install a source's skills or rules: each `SOURCE:SELECTOR` joins `skills.include` or `rules.include` in `.trailguide/config.yaml` and the project syncs, so what it names is installed when the command returns. When SOURCE is a repository the project has no source for, the command adds one at `ref: latest-release`, named after the repository. `trailguide add ...` at the top level does the same as `trailguide project add ...`. `project create skill|rule|group` writes the project's own, and `project fork skill|rule SOURCE:ID` copies a source's to replace it. The forms earlier releases used fail with exit 2 and name the command that replaced them.

## Sub-features

- `add-rule-autosource` adds a source for a library repository at `latest-release`, includes the rule, and syncs, initializing a repository without `.trailguide/`.
- `add-rule-again` reports a selector the include list already has and changes nothing.
- `add-skill-ref-required` refuses a repository without library releases, naming `project add source --ref`.
- `add-skill-two` includes two selectors of an existing source in one command and installs both skills.
- `add-rule-sync-fails` leaves `config.yaml` as it was when the sync refuses what the include names.
- `fork-rule-noversion` forks the version the project's lock records when the target names none.
- `fork-skill` forks an installed skill with `project fork skill SOURCE:SKILL`.
- `create-group` and `create-skill` write the project's own group and skill.
- `retired-*` refuse `add rule --from`, `add skill --from`, `add group`, and a target without a source, writing nothing.

## How to get to it (user POV)

- Run `trailguide add rule SOURCE:SELECTOR...` or `trailguide add skill SOURCE:SELECTOR...`, or the same under `trailguide project add`.
- Run `trailguide project create skill NAME`, `project create rule RULE_PATH`, or `project create group GROUP_PATH`.
- Run `trailguide project fork rule SOURCE:RULE[@VERSION]` or `project fork skill SOURCE:SKILL`, with `--reason`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A remote `skills` with skills `review` and `tidy`, each a `skills/NAME/SKILL.md` with `name`, `description`, and `license: MIT`, committed. It has no tags.
- A remote `lib`, a library with one rule and a release tag. In `<lab>/remotes/lib`: write a `LICENSE`, run `trailguide library init --spdx MIT --license-file LICENSE --non-interactive`, `trailguide library add group practices/testing --name Testing --description Tests. --when-to-read "When testing." --non-interactive`, and `trailguide library add rule practices/testing/red-first` with `--title`, `--when-to-read`, `--impact HIGH`, `--impact-description`, and `--body-file`, all through `tg-lab exec`. Commit it. `library release` needs GitHub, so stand in for it with an annotated tag: `tg-lab exec -- git tag -a release/1 -m "$(printf 'Library release 1.\n\n---\nschemaVersion: 1\nrelease: 1\nrules:\n  practices/testing/red-first: 1.0.0\nchanges:\n  practices/testing/red-first: {change: new, summaries: [Add the rule.]}\n')"`. Keep skills out of that record: a hand-written record that lists a skill fails as invalid.
- A project `app` from `tg-lab project app`, not initialized. Run the commands below in `<lab>/projects/app`.

- **Add with a new source.** Run `tg-lab run add-rule-autosource -- trailguide add rule https://verify.invalid/lib:practices/testing/red-first`. Exit 0; output opens with `Initialized Trail Guide in .trailguide/.`, then `Added the source lib at ref latest-release.` and `Added lib:practices/testing/red-first to rules.include.`, then the sync's changes, init's files among them, including `generated/rules/lib/practices/testing/red-first.md`. Capture `config.yaml` (`sources.lib` with `ref: latest-release`, `rules.include` with the rule) and `trailguide project check` (`Status: up to date.`).
- **Again.** Run `tg-lab run add-rule-again -- trailguide project add rule lib:practices/testing/red-first`. Exit 0; `rules.include already has lib:practices/testing/red-first.` and `0 added, 0 changed`.
- **No releases.** Run `tg-lab run add-skill-ref-required -- trailguide add skill https://verify.invalid/skills:skills/review`. Exit 1; the error says the repository has no `release/<number>` tags and gives `trailguide project add source NAME --repository https://verify.invalid/skills --ref REF`.
- **Two skills.** Add the source with `tg-lab exec -- trailguide project add source skills --repository https://verify.invalid/skills --ref main --non-interactive`, then run `tg-lab run add-skill-two -- trailguide add skill skills:skills/review skills:skills/tidy --json`. `included` lists both; `.claude/skills/` and `.agents/skills/` hold `review` and `tidy`.
- **Sync fails.** Copy `config.yaml` aside, run `tg-lab run add-rule-sync-fails -- trailguide add rule lib:techs/rust/*`. Exit 1 with `techs/rust/_group.yaml: missing required file`; `diff` against the copy shows no change.
- **Fork without a version.** Commit the project, then run `tg-lab run fork-rule-noversion -- trailguide project fork rule lib:practices/testing/red-first --reason "Our wording." --non-interactive`. Exit 0; `Rule forked from lib 1.0.0`, and `rules.forks` keys `practices/testing/red-first` with `from`, `basedOn: "1.0.0"`, and `reason`.
- **Fork a skill.** Run `tg-lab run fork-skill -- trailguide project fork skill skills:skills/review --reason "Our steps." --non-interactive`. Exit 0; `.trailguide/skills/review/SKILL.md` is added.
- **Create.** Run `tg-lab run create-group -- trailguide project create group techs/go --name Go --description Go. --when-to-read "When writing Go." --non-interactive` and `tg-lab run create-skill -- trailguide project create skill release-notes --description "Write release notes." --non-interactive`. Both exit 0; the group's next step is `trailguide project create rule techs/go/my-rule`.
- **Earlier forms.** Commit the project, then run each with `tg-lab run retired-...`: `trailguide project add rule techs/go/errors --from lib@1.0.0` (exit 2, `is now trailguide project fork rule lib:techs/go/errors@1.0.0`), `trailguide project add skill review --from skills:skills/review` (exit 2, `project fork skill skills:skills/review`), `trailguide project add group techs/go` (exit 2, `is now trailguide project create group`), `trailguide add rule techs/go/mine` (exit 2, `run trailguide project create rule techs/go/mine`), and `trailguide add rule nowhere:practices/testing/*` (exit 1, `nowhere names no source of the project and no repository (the project's sources are lib, skills)`). `git status --short` is empty afterwards.

## Gotchas

- A source name is matched before a repository: `lib:...` names the source, `https://verify.invalid/lib:...` the repository, which finds the same source once the project has it.
- SOURCE ends at the first colon when it is a source's name or `owner/name`, so a curated skill's selector such as `lib:curated:skills/x` works; a Git address such as `git@host:owner/repo` ends at the colon after its path.
- `add` initializes a repository without `.trailguide/` even when the add then fails, and the error then names init's files; a bare source name fails before initializing.
- Quote selectors with `*` in a shell that expands globs.
