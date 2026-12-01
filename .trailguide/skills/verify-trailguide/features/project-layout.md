# Project layout and migrate

A project keeps `vendor/` and `generated/` at the top of `.trailguide/`, with `RULES.md` and `SKILLS.md` beside `config.yaml`, where the `AGENTS.md` section points agents. `README.md` is a short page about the folder, and the full guide is `generated/GUIDE.md`. `vendor/.gitattributes` marks the snapshots as vendored. A project that Trail Guide 0.8 and 0.9 wrote keeps them under `.trailguide/_managed/`: other commands refuse it with `layout-migration-needed`, and `trailguide project migrate` moves it offline, in one step, without moving a source.

## Sub-features

- `fresh` gives a new project the current layout from init, add source, and sync.
- `mig-refuse` fails build, check, and init in a project under `_managed/` with `layout-migration-needed`, naming `trailguide project migrate`, and writes nothing.
- `mig-dry-run` lists the changes migrate would make and writes nothing.
- `mig-run` moves the project: `_managed/` is gone, the new files are there, `AGENTS.md` and the installed skills are refreshed, and check passes. Moving its skills out of origin folders is in [Skill folders](./skill-folders.md).
- `mig-again` reports nothing to migrate on a current project.
- `mig-raise` makes a release build of migrate set `minTrailguideVersion` to its own version, so the 0.9.1 release refuses the migrated project with `upgrade-required` instead of moving it back.

## How to get to it (user POV)

- Run `trailguide project init`, `project add source`, and `project sync` with this build.
- Upgrade from Trail Guide 0.9 and run any project command in a project it synced.
- Run `trailguide project migrate`, with or without `--dry-run`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A release binary that writes `_managed/`: `git worktree add /tmp/v091 v0.9.1`, then `TG_LAB=<lab> tg-lab version 0.9.1 /tmp/v091`, on the lab's PATH as `trailguide-0.9.1`.
- A remote `skills` with `review/SKILL.md` carrying `license: MIT`, committed.

- **Fresh.** In a fresh project, run `trailguide project init --non-interactive`, `trailguide project add source skills --repository https://verify.invalid/skills --ref main --skills '*' --non-interactive`, then `TG_LAB=<lab> tg-lab run fresh-sync -- trailguide project sync`. `TG_LAB=<lab> tg-lab run fresh-tree -- sh -c 'find .trailguide -type f | sort'` lists `README.md`, `RULES.md`, `SKILLS.md`, `generated/GUIDE.md`, `vendor/.gitattributes`, and `vendor/skills/review/SKILL.md`, and no `_managed/`.
- **Old project.** In another project, run the same three commands with `trailguide-0.9.1`, then commit with `tg-lab exec -- git add -A` and `tg-lab exec -- git commit -qm old`. `.trailguide/_managed/` holds `vendor/` and `generated/`.
- **Refuse.** Run `TG_LAB=<lab> tg-lab run mig-build-refused -- trailguide project build` and the same for `project check`. Each exits 1 naming `trailguide project migrate`: a project that 0.9.1 synced also has a version 2 configuration, so the message is `the configuration is of version 2, which Trail Guide 0.10 and earlier wrote. Run trailguide project migrate once`, with the code `config-migration-needed`. A project with a version 3 configuration still under `_managed/` gets `the project keeps .trailguide/_managed/ where Trail Guide 0.8 and 0.9 did`. `git status --short` is empty.
- **Dry run.** Run `TG_LAB=<lab> tg-lab run mig-dry-run -- trailguide project migrate --dry-run`. It starts with `Dry run: nothing was changed.`, says `Trail Guide guide to update` and `Trail Guide section to update`, and lists `Add: RULES.md`. `TG_LAB=<lab> tg-lab run mig-dry-run-status -- git status --short` is empty.
- **Migrate.** Run `TG_LAB=<lab> tg-lab run mig-run -- trailguide project migrate`. Exit 0, and `.trailguide/config.yaml` is at `schemaVersion: 3`, as [Configuration schema 3](./config-schema-3.md) describes, ending with `Next: Review the diff and commit .trailguide/ and AGENTS.md together.`; the line also names a skill folder whose installed copies migrate rewrote. The tree matches the fresh project's, `AGENTS.md` says ``Read `.trailguide/RULES.md` ``, `.claude/skills/review/` is still installed, and `TG_LAB=<lab> tg-lab run mig-check -- trailguide project check` says `Status: up to date.`
- **Again.** `TG_LAB=<lab> tg-lab run mig-again -- trailguide project migrate` says `Nothing to migrate: the configuration is of version 3, and the project keeps nothing where Trail Guide 0.8 and 0.9 did`.

- **Raise.** Build this checkout as a release with `TG_LAB=<lab> tg-lab version 0.11.0`. In a third project synced and committed by `trailguide-0.9.1`, run `TG_LAB=<lab> tg-lab run mig-raise -- trailguide-0.11.0 project migrate`. It says `Set minTrailguideVersion to 0.11.0` and lists `Change: config.yaml`. Then `TG_LAB=<lab> tg-lab run mig-raise-old -- trailguide-0.9.1 project sync` exits 1 with `minTrailguideVersion is 0.11.0, but this is trailguide 0.9.1`, and `git status --short` shows only migrate's changes.

## Gotchas

- Build the 0.9.1 binary from a worktree of its tag; the lab's own `trailguide` writes the new layout.
- The lab's own `trailguide` is a development build, which never sets `minTrailguideVersion`; drive `mig-raise` with a release build.
- Commit the old project before migrating, so `git status --short` shows exactly what migrate changed.
