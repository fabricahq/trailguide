# Library manifest in library.yaml

A library of library schema version 3 keeps its manifest in `.trailguide/library.yaml`: its name, license, the sources it curates and forks skills from, its skill levels, its aliases, and its forks. `.trailguide/config.yaml` holds only what the repository uses as a project, and a library-only repository has none. A library's own skill that no level lists is `available`. A curated skill that no level lists but one of the library's skills names in `trailguide-skills-used` is a `dependency`, which projects install with that skill and can't choose alone. `trailguide library migrate` splits a library section of version 2 into `library.yaml`.

## Sub-features

- `manifest-init` writes `.trailguide/library.yaml`, and no `config.yaml`, in a new library.
- `manifest-available` lists an unlisted own skill with the level `available`, and a skill the project doesn't install with the status `not installed`.
- `manifest-dependency` installs a curated skill that a library skill uses, with the level `dependency`, and refuses a project that names it in `include`.
- `manifest-alias` installs a curated skill under its `skills.aliases` name; check fails on an alias of a skill the library doesn't publish.
- `manifest-legacy-lists` fails check on an `offered` or `dependencies` list, or an `{id, alias}` level entry, in `library.yaml`, saying what replaces it.
- `manifest-section` fails check when `config.yaml` still has a `library` section beside `library.yaml`.
- `manifest-fork` forks a curated skill into the library, records it in `skills.forks` in `library.yaml`, and names it by the skill's alias.
- `manifest-migrate` splits a version 2 library section into `library.yaml`, lists what projects get differently, removes a `config.yaml` that held only the library, and points the check workflow at `library.yaml`.
- `manifest-migrate-release` writes the running release as `library.yaml`'s `minTrailguideVersion`, and warns about a workflow that pins an older release.

## How to get to it (user POV)

- In a library: `trailguide library init`, `trailguide library check`, `trailguide library add skill --from SOURCE:SKILL --reason TEXT`, `trailguide library migrate [--dry-run]`, and editing `.trailguide/library.yaml`.
- In a project: `trailguide project add source`, `trailguide project sync`, `trailguide project list skills`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A license text outside the repositories, `<lab>/license.txt`.
- A non-library remote `extra` with `skills/tidy/SKILL.md` and `skills/grill/SKILL.md`, each with a `license` field, committed.

- **Init.** In a new remote `lib`, run `TG_LAB=<lab> tg-lab run manifest-init -- trailguide library init --spdx MIT --license-file <lab>/license.txt --non-interactive`. `.trailguide/library.yaml` has `schemaVersion: 3`, `name: lib`, and the license; `.trailguide/config.yaml` doesn't exist. `trailguide library check` exits 0.
- **Available.** Add skills `review` and `fix` with `library add skill`, complete them, list `skills/review` in `skills.recommended`, build, and commit. In a fresh project, add `lib` with `--ref main --skills recommended` and sync. Run `TG_LAB=<lab> tg-lab run manifest-available -- trailguide project list skills`: `lib:skills/fix` has level `available` and status `not installed`; `lib:skills/review` is `recommended` and `installed`.
- **Dependency.** In `lib`, add `sources.extra` with `repository: https://verify.invalid/extra` and `ref: main` to `library.yaml`, and give `fix` the metadata `trailguide-skills-used: extra:skills/grill`. Build, check exits 0, commit. In the project, include `skills/fix`, update, and run `TG_LAB=<lab> tg-lab run manifest-dependency -- trailguide project list skills --json`: `lib:extra:skills/grill` is installed with level `dependency`. Add `extra:skills/grill` to the source's `skills.include` and run `TG_LAB=<lab> tg-lab run manifest-dependency-include -- trailguide project sync`: exit 1 at `sources.lib.skills.include`, saying `extra:skills/grill` is a dependency of the library and to include `skills/fix` instead, and `No files were written.` Remove the entry.
- **Alias.** In `lib`, list `extra:skills/tidy` in `skills.recommended` and add `skills.aliases` with `extra:skills/tidy: lib-tidy`. Check exits 0 and `skills/README.md` shows `lib-tidy`. Commit, update the project, and the skill installs in `.claude/skills/lib-tidy/`. Then add the alias `extra:skills/other: lib-other`, of a skill no level lists and no skill uses, and run `TG_LAB=<lab> tg-lab run manifest-alias-unpublished -- trailguide library check`: exit 1 at `.trailguide/library.yaml: skills.aliases.extra:skills/other`, saying the library doesn't publish it. Remove it.
- **Legacy lists.** Add `offered: [skills/fix]` under `skills` and run `TG_LAB=<lab> tg-lab run manifest-legacy-lists -- trailguide library check`: exit 1 at `.trailguide/library.yaml: skills.offered`, saying version 3 has no offered list. Do the same with `dependencies: [skills/fix]` and with `recommended: [{id: extra:skills/tidy, alias: lib-tidy}]`; each names what replaces it. Revert.
- **Section beside library.yaml.** Write `.trailguide/config.yaml` with `schemaVersion: 2`, `sources: {}`, and `library: {schemaVersion: 2, name: lib}`, and run `TG_LAB=<lab> tg-lab run manifest-section -- trailguide library check`: exit 1, saying `config.yaml` still has a library section and to run `trailguide library migrate` or remove it. Remove the file.
- **Fork.** Run `TG_LAB=<lab> tg-lab run manifest-fork -- trailguide library add skill --from extra:skills/tidy --reason "We tidy differently." --non-interactive`. It writes `skills/src/skills/lib-tidy/SKILL.md` with `name: lib-tidy`, and says the fork is named for the alias, with no step to sync it into the library repository. `library.yaml` lists `skills/lib-tidy` in `recommended`, has a `skills.forks` entry `skills/lib-tidy` with `from: extra:skills/tidy`, `basedOn`, and the reason, and no `aliases` entry. Check exits 0.
- **Migrate.** In a new remote `old`, write `.trailguide/config.yaml` as an earlier release left a library: `schemaVersion: 2`, `sources.extra` at `https://verify.invalid/extra` and `ref: main`, and `library: {schemaVersion: 2, name: old, skills: {offered: [extra:skills/tidy]}}`, with `.github/workflows/trailguide.yml` containing the line `          version=$(yq -r '.minTrailguideVersion // ""' .trailguide/config.yaml)`. Commit. Run `TG_LAB=<lab> tg-lab run manifest-migrate-dry -- trailguide library migrate --dry-run`: it says it would move the library section and remove `config.yaml`, would update the workflow, and lists `extra:skills/tidy` under `Review what projects get from the library now`; `git status --short` is empty. Run `TG_LAB=<lab> tg-lab run manifest-migrate -- trailguide library migrate`: `.trailguide/library.yaml` has `sources.extra` and no `offered`, `.trailguide/config.yaml` is gone, the workflow reads `.trailguide/library.yaml`, and check exits 0. Run it again: `nothing to migrate`.
- **Migrate with a release.** Run `TG_LAB=<lab> tg-lab version 0.10.0`. In a new remote `old2` with a version 2 library section, `minTrailguideVersion: 0.9.0` and `skillTargets: [claude]` in `config.yaml`, and a workflow line `          version=0.8.0`, commit and run `TG_LAB=<lab> tg-lab run manifest-migrate-release -- trailguide-0.10.0 library migrate`: `library.yaml` has `minTrailguideVersion: 0.10.0`, `config.yaml` keeps `minTrailguideVersion: 0.9.0` and `skillTargets`, and a warning says the workflow installs 0.8.0, which can't read `library.yaml`, and to install 0.10.0.

## Gotchas

- The lab's development build writes no `minTrailguideVersion`, in init or migrate. Use `tg-lab version` to see the release behavior, which writes the running release.
- A library's `sources` in `library.yaml` install nothing in the library repository. To use a curated skill there too, declare the source in `config.yaml`.
- A curated source needs a `ref` unless its repository publishes library releases; a non-library remote always does.
- Check reads skill levels from the built skills, so run `trailguide library build` after editing a skill's `trailguide-skills-used`.
- In a project's `skills.include`, a curated skill keeps the ID the library gives it, such as `extra:skills/grill`, without the library's name; `project list skills` shows it as `lib:extra:skills/grill`.
