# Skill folders

A project keeps each skill it authors or forks in its own folder, `.trailguide/skills/<name>/`, and its configuration's `skills.forks` records which source a fork replaces. Trail Guide 0.9 kept them in origin folders, `skills/local/<name>/` and `skills/<source>/<name>/`: other commands, and `project create skill`, refuse such a project, with `config-migration-needed` first, since 0.9 also wrote a version 2 configuration, and with `layout-migration-needed` from init, and `trailguide project migrate` moves each skill, rewriting its links. A library of library schema version 2 still keeps origin folders: its own skills in `.trailguide/skills/<library.name>/`, and a fork in `.trailguide/skills/<source>/`; library check and sync refuse any other layout, and a project's copy of such a library mirrors them. A library of version 3 keeps its skills in `skills/src/` instead, as [Library layout](./library-layout.md) covers. Skill IDs stay `skills/<name>`.

## Sub-features

- `fold-local` writes a project's own skill in `.trailguide/skills/<name>/`.
- `fold-fork` forks into `.trailguide/skills/<name>/`, beside the project's own skills.
- `fold-fork-merge` merges a source's change into a fork, including for a source named with a doubled hyphen, such as `team--tools`.
- `fold-mig-refuse` fails build, init, and `project create skill` in a project that Trail Guide 0.9 wrote, build and `project create skill` with `config-migration-needed` and init with `layout-migration-needed`, and writes nothing.
- `fold-mig-run` moves each skill out of its origin folder, keeping executable bits and rewriting links for the move, removes the origin folders, and check passes.
- `fold-mig-dup` refuses to migrate two origin folders that hold a skill of one name, naming both, and writes nothing.
- `origin-library-add` writes a schema 2 library's new skill in `.trailguide/skills/<library.name>/`.
- `origin-library-check` rejects a skill directly in a schema 2 library's `skills/`, an origin folder the library doesn't have, and a second skill with one name.
- `origin-sync-refused` refuses to sync a library whose layout library check rejects, writing nothing.
- `origin-vendor` keeps the library's origin folders in `vendor/<source>/skills/`, so the skills' relative links resolve there.

## How to get to it (user POV)

- In a project: `trailguide project add source`, `trailguide project sync`, `trailguide project create skill NAME`, `trailguide project fork skill SOURCE:SKILL`, `trailguide project update --merge-fork SOURCE:SKILL`.
- Upgrade from Trail Guide 0.9 and run `trailguide project migrate` in a project it synced.
- In a library of schema version 2: `trailguide library add skill NAME`, `trailguide library check`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A release binary that writes origin folders: `git worktree add /tmp/v091 v0.9.1`, then `TG_LAB=<lab> tg-lab version 0.9.1 /tmp/v091`, on the lab's PATH as `trailguide-0.9.1`.
- A remote `skills` with `review/SKILL.md`, which links to `[audit](../audit/SKILL.md)`, and `audit/SKILL.md` with an executable `audit/scripts/run.sh`, each `SKILL.md` carrying `license: MIT`, committed.

Project skills, with this build:

- **Local skill.** In a fresh project with the remote added as `team--tools` at `--ref main --skills '*'` and synced, run `TG_LAB=<lab> tg-lab run fold-local -- trailguide project create skill release-checklist --description "Check a release." --type playbook --non-interactive`. It writes `.trailguide/skills/release-checklist/SKILL.md`.
- **Fork.** Run `TG_LAB=<lab> tg-lab run fold-fork -- trailguide project fork skill team--tools:review --reason "Our review." --non-interactive`. It writes `.trailguide/skills/review/SKILL.md`, and `.trailguide/skills/` holds only `README.md` and the two skill folders. Remove the draft marker from `release-checklist`, build, and commit.
- **Fork merge.** Change `review` in the remote and commit, then run `TG_LAB=<lab> tg-lab run fold-fork-merge -- trailguide project update team--tools --yes --merge-fork team--tools:review`. Exit 0; it lists `Change: skills/review/SKILL.md`, which has the remote's change, and `project check` exits 0.

A project that Trail Guide 0.9 wrote:

- **Old project.** In another project, run `trailguide-0.9.1 project init --non-interactive`, add the remote as `tools`, sync, run `trailguide-0.9.1 project add skill --from tools:audit --reason "Our audit." --non-interactive`, and `trailguide-0.9.1 project add skill release-checklist ...`. Remove its draft marker and append `Run [our audit](../../tools/audit/SKILL.md), compare [review](../../../../.claude/skills/review/SKILL.md), and read [our notes](../../../../docs/release.md).`, add `docs/release.md`, sync with `trailguide-0.9.1`, and commit. `.trailguide/skills/` holds `local/release-checklist/` and `tools/audit/`.
- **Refuse.** Run `TG_LAB=<lab> tg-lab run fold-mig-build-refused -- trailguide project build` and `TG_LAB=<lab> tg-lab run fold-mig-add-refused -- trailguide project create skill tidy --description "Tidy." --non-interactive`. Each exits 1 with `config-migration-needed`, saying `the configuration is of version 2` and naming `trailguide project migrate`, since a 0.9 project's configuration is refused before its layout. `TG_LAB=<lab> tg-lab run fold-mig-init-refused -- trailguide project init --non-interactive` exits 1 with `layout-migration-needed`. `git status --short` is empty.
- **Migrate.** `trailguide project migrate --dry-run` lists `Add: skills/audit/scripts/run.sh` and `Remove: skills/tools/audit/scripts/run.sh` and writes nothing. Then run `TG_LAB=<lab> tg-lab run fold-mig-run -- trailguide project migrate`. Exit 0. `find .trailguide/skills -type f` lists `README.md`, `audit/SKILL.md`, `audit/scripts/run.sh`, which is still executable, and `release-checklist/SKILL.md`, and no `local/` or `tools/`. The appended line now reads `Run [our audit](../audit/SKILL.md), compare [review](../../../.claude/skills/review/SKILL.md), and read [our notes](../../../docs/release.md).` `trailguide project check` exits 0, and a second migrate says `Nothing to migrate`.
- **Duplicate.** In a migrated project, add `.trailguide/skills/local/tidy/SKILL.md` and `.trailguide/skills/team--tools/tidy/SKILL.md`, both named `tidy`, and commit. `TG_LAB=<lab> tg-lab run fold-mig-dup -- trailguide project migrate` exits 1 with `skills/local/tidy is also a skill named tidy` at `.trailguide/skills/team--tools/tidy`, and `git status --short` is empty.

Libraries of library schema version 2:

- A library remote `lib`: in `<lab>/remotes/lib`, write `LICENSE` and run `TG_LAB=<lab> tg-lab run lib-init -- trailguide library init --spdx MIT --license-file LICENSE --non-interactive`. `library init` writes `.trailguide/library.yaml` at version 3, which has no origin folders, so replace `.trailguide/library.yaml` with a schema 2 manifest, as a library made before version 3 has it: remove `library.yaml` and write `.trailguide/config.yaml` with `schemaVersion: 2`, `sources: {}`, and `library: {schemaVersion: 2, name: lib, license: {spdxExpression: MIT, file: LICENSE.md, notices: []}}`.
- **Library skill.** Run `TG_LAB=<lab> tg-lab run origin-library-add -- trailguide library add skill review --description "Review a change." --type review --non-interactive`. It writes `.trailguide/skills/lib/review/SKILL.md`. Replace its body, removing the draft marker, with links to `[the checklist](references/checklist.md)`, `[audit](../audit/SKILL.md)`, and `[the guide](../../../../docs/guide.md)`; add `references/checklist.md`, a skill `audit` in `.trailguide/skills/lib/audit/` that links to `[the review checklist](../review/references/checklist.md)`, and `docs/guide.md` at the root. `trailguide library check` exits 0.
- **Rejected layouts.** Add `.trailguide/skills/flat/SKILL.md` and `.trailguide/skills/zeta/review/SKILL.md`, then run `TG_LAB=<lab> tg-lab run origin-library-check -- trailguide library check`. Exit 1, naming `skills/flat` (move it to `skills/lib/flat/`) and `skills/zeta` (not an origin folder). Remove `flat` but keep `zeta`, and commit.
- **Sync refused.** In a fresh project with the source added at `--ref main --skills '*'`, run `TG_LAB=<lab> tg-lab run origin-sync-refused -- trailguide project sync`. Exit 1, the error lists `.trailguide/skills/zeta` and ends `No files were written.`; `git status --short` is empty. Remove `zeta` from the remote, commit, and sync again: exit 0.
- **Vendor and links.** Run `TG_LAB=<lab> tg-lab run origin-vendor -- find .trailguide/vendor/lib -type f`. Skills are at `skills/lib/review/...` and `skills/lib/audit/SKILL.md`, and `docs/guide.md` is under `_repository/`. In `.claude/skills/review/SKILL.md`, the guide link points into `.trailguide/generated/references/lib/_repository/docs/guide.md` and the `audit` link stays `../audit/SKILL.md`.

## Gotchas

- `library init` names the library after its folder; a remote created with `tg-lab remote lib` gets `library.name: lib`.
- From a schema 2 library skill's `SKILL.md`, the repository root is `../../../../`; from a project skill's, it's `../../../`.
- The 0.9.1 binary must come from a worktree; the lab's own `trailguide` writes the flat layout and refuses origin folders.
- Leave `library.schemaVersion` at `3` and `library add skill` writes `skills/src/skills/<name>/` instead, and a link to `docs/` at the root fails the build.
- A source on `ref: main` warns on every sync that it follows a branch. It's expected.
