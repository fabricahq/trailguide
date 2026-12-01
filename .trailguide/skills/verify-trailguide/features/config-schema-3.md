# Configuration schema 3

A project's `.trailguide/config.yaml` is at schema version 3: `sources` name only each repository and its `ref`, and the top-level `skills` and `rules` sections choose from every source, naming each skill and rule as `source:id`. `skills.installFor` names the agents to install skills for, `skills.aliases` gives a skill another install name, and `skills.forks` and `rules.forks` are keyed by the project's own skill or rule, with `from` naming the source's. A version 2 configuration, which Trail Guide 0.10 and earlier wrote, fails every command but `trailguide project migrate` and `trailguide project sync` with `config-migration-needed`; migrate, or sync, rewrites it in place, keeping comments, and the project is current afterwards.

## Sub-features

- `cfg-fresh` gives a new project `schemaVersion: 3` and `skills.installFor: [claude-code, codex]` from init, and puts `add source` selections in the top-level sections as `source:id`.
- `cfg-refuse` fails build, check, and list in a project with a version 2 configuration with `config-migration-needed`, naming `trailguide project migrate`, and writes nothing.
- `cfg-sync` moves a version 2 configuration changed since the last sync to version 3 and syncs it in one step.
- `cfg-dry-run` lists `config.yaml` as the one change, and writes nothing.
- `cfg-migrate` rewrites the configuration to version 3, keeping comments, moving `skillTargets`, `rename`, skill forks, and rule replacements, and leaves the project current.
- `cfg-shape` refuses version 2 fields in a version 3 configuration, and an ID that names no source, each at its version 3 location.
- `cfg-fork` writes a skill fork from `project fork skill` as a `skills.forks` entry keyed by the fork, with `from`.
- `cfg-raise` makes a release build of migrate set `minTrailguideVersion` to its own version, so the 0.10.0 release refuses the migrated project with `upgrade-required`.

## How to get to it (user POV)

- Run `trailguide project init` and `project add source` with this build.
- Upgrade from Trail Guide 0.10 and run any project command in a project it synced.
- Run `trailguide project migrate`, with or without `--dry-run`.
- Edit `.trailguide/config.yaml` by hand.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A release binary that writes version 2: `git worktree add /tmp/v0100 v0.10.0`, then `TG_LAB=<lab> tg-lab version 0.10.0 /tmp/v0100`, on the lab's PATH as `trailguide-0.10.0`.
- A remote `skills` with `review/SKILL.md` and `tidy/SKILL.md`, each carrying `license: MIT`, committed.

- **Fresh.** In a fresh project, run `TG_LAB=<lab> tg-lab run cfg-fresh-init -- trailguide project init --non-interactive`, then `TG_LAB=<lab> tg-lab run cfg-fresh-add -- trailguide project add source skills --repository https://verify.invalid/skills --ref main --skills review --non-interactive`. `TG_LAB=<lab> tg-lab run cfg-fresh-config -- cat .trailguide/config.yaml` shows `schemaVersion: 3`, a `skills` source with only `repository` and `ref`, and `skills:` with `installFor: [claude-code, codex]` and `include` listing `skills:review`.
- **Old project.** In another project, run `trailguide-0.10.0 project init --non-interactive`, `trailguide-0.10.0 project add source skills --repository https://verify.invalid/skills --ref main --skills review --skills tidy --non-interactive`, and `trailguide-0.10.0 project sync`. Edit `.trailguide/config.yaml` to add a comment line `# Our skill sources.` above `skills:` under `sources`, and `rename: {review: team-review}` under the source's `skills`, run `trailguide-0.10.0 project sync`, and commit with `tg-lab exec -- git add -A` and `tg-lab exec -- git commit -qm old`.
- **Refuse.** Run `TG_LAB=<lab> tg-lab run cfg-build-refused -- trailguide project build`, and the same for `project check` and `project list skills --json`. Each exits 1 with `the configuration is of version 2, which Trail Guide 0.10 and earlier wrote. Run trailguide project migrate once`, adding that `trailguide project sync` moves it too after a change; the JSON error's code is `config-migration-needed`. `TG_LAB=<lab> tg-lab run cfg-refused-status -- git status --short` is empty.
- **Dry run.** `TG_LAB=<lab> tg-lab run cfg-dry-run -- trailguide project migrate --dry-run` starts with `Dry run: nothing was changed.` and lists `Change: config.yaml`. `git status --short` is still empty.
- **Migrate.** `TG_LAB=<lab> tg-lab run cfg-migrate -- trailguide project migrate` exits 0. `TG_LAB=<lab> tg-lab run cfg-migrated -- cat .trailguide/config.yaml` shows `schemaVersion: 3`, the comment kept above the source, `skills:` with `installFor: [claude-code, codex]`, `include` listing `skills:review` and `skills:tidy`, and `aliases` mapping `skills:review` to `team-review`. `TG_LAB=<lab> tg-lab run cfg-migrated-status -- git status --short` shows only `.trailguide/config.yaml`, and `TG_LAB=<lab> tg-lab run cfg-check -- trailguide project check` says `Status: up to date.`
- **Again.** `TG_LAB=<lab> tg-lab run cfg-again -- trailguide project migrate` says `Nothing to migrate: the configuration is of version 3`.
- **Sync.** In a second project set up like the old project, add `--skills tidy` with `trailguide-0.10.0 project add source ...` or edit the source's `skills.include` without syncing, then run `TG_LAB=<lab> tg-lab run cfg-sync -- trailguide project sync`. Exit 0; `config.yaml` is at `schemaVersion: 3` with the comment kept, and `trailguide project check` says `Status: up to date.` In such a project, `trailguide project migrate` fails, naming `trailguide project sync`.
- **Shape.** In the migrated project, move `include` back under `sources.skills.skills` and run `TG_LAB=<lab> tg-lab run cfg-shape-source -- trailguide project check`: exit 1 at `sources.skills.skills`, saying a version 3 source names only its repository, ref, and optional path. Restore it, change one include to `other:review`, and run `TG_LAB=<lab> tg-lab run cfg-shape-source-name -- trailguide project check`: exit 1 at `skills.include[0]`, naming the configuration's sources. Restore the file with `tg-lab exec -- git checkout .trailguide/config.yaml`.
- **Fork.** In the fresh project after `trailguide project sync`, run `TG_LAB=<lab> tg-lab run cfg-fork -- trailguide project fork skill skills:review --reason 'Ours.' --non-interactive`. `cat .trailguide/config.yaml` shows `skills.forks.skills/review` with `from: skills:review`, `basedOn`, and `reason: Ours.`, and `trailguide project build` then `project check` pass.
- **Raise.** Build this checkout as a release with `TG_LAB=<lab> tg-lab version 0.11.0`. In a third project synced and committed by `trailguide-0.10.0`, run `TG_LAB=<lab> tg-lab run cfg-raise -- trailguide-0.11.0 project migrate`. It says `Set minTrailguideVersion to 0.11.0`. Then `TG_LAB=<lab> tg-lab run cfg-raise-old -- trailguide-0.10.0 project sync` exits 1 with `minTrailguideVersion is 0.11.0, but this is trailguide 0.10.0`.

## Gotchas

- Build the 0.10.0 binary from a worktree of its tag; the lab's own `trailguide` writes version 3.
- The lab's own `trailguide` is a development build, which never sets `minTrailguideVersion`; drive `cfg-raise` with a release build.
- A library's `config.yaml` with a `library` section is still read at version 2; `library migrate` moves it. That path is in [Library manifest in library.yaml](./library-manifest.md).
- Commit the old project before migrating, so `git status --short` shows exactly what migrate changed.
