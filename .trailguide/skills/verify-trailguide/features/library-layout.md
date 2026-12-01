# Library layout at the repository root

A library of library schema version 3 keeps its rules in `rules/` and its skills in `skills/` at the repository root. Authors write skills in `skills/src/`, standalone in `skills/src/skills/` or in stacks in `skills/src/stacks/<stack>/skills/`, with shared files in `skills/src/shared/` or a stack's `shared/`. `trailguide library build` builds a self-contained copy of each skill into `skills/dist/<name>/`, copying in the shared files its links reach, and writes the index `skills/README.md`. `trailguide library check` fails until the build is current. Projects install the built skills. `trailguide library migrate` moves a library of version 2 from `.trailguide/` to the root, and a curated skill can be published under an alias.

## Sub-features

- `layout-init` creates a library of schema version 3 that passes check.
- `layout-add-skill` writes a standalone skill and a stack skill in `skills/src/`, builds them, and check fails on the drafts.
- `layout-stale` fails check with `stale-build` after a source edit without a build, and passes after `library build`.
- `layout-shared` copies linked shared files into the built skill, rewrites the links, and points a link to another skill at its built folder.
- `layout-build-errors` fails build and check, writing nothing, for a link that leaves `skills/src/`, a link to another stack's `shared/`, and a link to a README.
- `layout-readme` fails check for a README image without alt text, and the README never ships.
- `layout-consume` installs a schema 3 library's built skills in a project, with the shared copies.
- `layout-migrate` previews with `--dry-run`, then moves a schema 2 library to the root, rewrites its links, and builds; a rerun has nothing to do; an existing `rules/` refuses.
- `layout-nested` fails check with `nested-content` when a schema 3 library still has `.trailguide/rules/`.
- `layout-init-project` moves a project's own rules and skills to the root when it runs `library init`.
- `layout-alias` installs a curated skill under the library's alias, unless the project's `skills.aliases` names it.

## How to get to it (user POV)

- In a library: `trailguide library init`, `trailguide library add skill NAME [--stack STACK]`, `trailguide library build`, `trailguide library check`, `trailguide library migrate [--dry-run]`.
- In a project: `trailguide project add source`, `trailguide project sync`, `trailguide project check`, `trailguide project list skills`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A library remote `lib`, and a license text outside it, `<lab>/license.txt`.

- **Init.** In `<lab>/remotes/lib`, run `TG_LAB=<lab> tg-lab run layout-init -- trailguide library init --spdx MIT --license-file <lab>/license.txt --non-interactive`. `.trailguide/library.yaml` has `schemaVersion: 3`; nothing is created in `.trailguide/rules/` or `.trailguide/skills/`. `trailguide library check` exits 0.
- **Add skills.** Run `trailguide library add skill review --description "Review a change." --non-interactive` and `TG_LAB=<lab> tg-lab run layout-add-skill -- trailguide library add skill build-ui --stack web --description "Build a UI." --non-interactive`. They write `skills/src/skills/review/SKILL.md` and `skills/src/stacks/web/skills/build-ui/SKILL.md`, and each built copy in `skills/dist/`; `skills/README.md` lists both, under a `web` heading for the stack. Its next steps say to run `trailguide library build`, then `trailguide library check`. `trailguide library check` exits 1, naming both drafts.
- **Stale build.** Replace `review`'s body, without the draft marker, with plain steps, and do the same for `build-ui`. Run `TG_LAB=<lab> tg-lab run layout-stale -- trailguide library check`: exit 1 with `stale-build`, naming `skills/dist/review/ isn't what skills/src/skills/review/ builds` and saying to run `trailguide library build`. Run `trailguide library build`, then check: exit 0.
- **Shared files.** Add `skills/src/shared/checklist.md` and `skills/src/stacks/web/shared/tokens.md`. Link `review` to `[checklist](../../shared/checklist.md)`, and `build-ui` to `[tokens](../../shared/tokens.md)`, `[checklist](../../../../shared/checklist.md)`, and `[review](../../../../skills/review/SKILL.md)`. Run `TG_LAB=<lab> tg-lab run layout-shared -- trailguide library build`, then show `skills/dist/build-ui/SKILL.md`: it links `tokens.md`, `checklist.md`, and `../review/SKILL.md`, and `skills/dist/build-ui/` holds `tokens.md` and `checklist.md`. Check exits 0. Commit.
- **Build errors.** Link `review` to `[rule](../../../../rules/x.md)`, `[tokens](../../stacks/web/shared/tokens.md)`, and `[page](README.md)`, with a `README.md` in its folder. Run `TG_LAB=<lab> tg-lab run layout-build-errors -- trailguide library build`: exit 1, `skills/src/ doesn't build:` lists all three links, and `git status --short` shows only the source edits, nothing in `skills/dist/`. Revert the links.
- **README.** Give `review`'s `README.md` the line `![](shot.png)` with a small `shot.png` beside it, build, and run `TG_LAB=<lab> tg-lab run layout-readme -- trailguide library check`: exit 1, naming the image without alt text. Change it to `![The review screen](shot.png)`, build, check exits 0, and `skills/dist/review/` has neither `README.md` nor `shot.png`. Commit.
- **Consume.** In a fresh project, add the source with `--repository https://verify.invalid/lib --ref main --skills '*'` and sync. Run `TG_LAB=<lab> tg-lab run layout-consume -- trailguide project list skills --json`: `skills/review` and `skills/build-ui` are installed. `.claude/skills/build-ui/` holds `tokens.md` and `checklist.md`, its `SKILL.md` links `../review/SKILL.md`, and `trailguide project check` exits 0.
- **Migrate.** In a new remote `old`, make a schema 2 library, as a library from an earlier release has it: write `.trailguide/config.yaml` with `schemaVersion: 2`, `sources: {}`, and `library: {schemaVersion: 2, name: old, license: {spdxExpression: MIT, file: LICENSE.md, notices: []}}`, with `LICENSE.md` present, then `library add group practices/testing`, `library add rule practices/testing/test-failures`, and `library add skill review`, which write `.trailguide/rules/` and `.trailguide/skills/old/review/`. Complete the drafts, link the rule to `[diagram](../../../assets/flow.md)` with `.trailguide/assets/flow.md` present, check exits 0, and commit. Run `TG_LAB=<lab> tg-lab run layout-migrate-dry -- trailguide library migrate --dry-run`: it lists the three moves with `Would move` and `git status --short` is empty. Run `TG_LAB=<lab> tg-lab run layout-migrate -- trailguide library migrate`: `rules/practices/testing/`, `rules/assets/flow.md`, `skills/src/skills/review/`, and `skills/dist/review/` exist, the rule links `../../assets/flow.md`, `.trailguide/library.yaml` has `schemaVersion: 3`, and check exits 0. Run it again: `nothing to migrate`. In another schema 2 library with a `rules/` folder at the root, migrate exits 1 with `migrate-conflict` and writes nothing.
- **Nested content.** In the migrated library, add `.trailguide/rules/practices/x/_group.yaml` and run `TG_LAB=<lab> tg-lab run layout-nested -- trailguide library check`: exit 1 with `nested-content`, naming `.trailguide/rules/`, saying to move what isn't in `rules/` yet, fix its links, remove the folder, and build, and that migrate only moves a schema 2 library. Remove it.
- **Init a project.** In a fresh project, add a rule group and a rule with `trailguide project add group` and `project add rule`, and a skill with `trailguide project add skill notes --description "Take notes." --non-interactive`. Run `TG_LAB=<lab> tg-lab run layout-init-project -- trailguide library init --non-interactive`: it lists the moves to `rules/` and `skills/src/skills/notes/`, and `trailguide library check` fails only on drafts the user still has to finish.
- **Alias.** In `lib`, add a source `extra`, a non-library remote with a skill `skills/tidy/SKILL.md` carrying a `license` field, at `ref: main`, declared in `sources` in `.trailguide/library.yaml`, list `extra:skills/tidy` in `skills.recommended`, and map it to `lib-tidy` in `skills.aliases`. Check exits 0 and `skills/README.md` shows `lib-tidy (extra:skills/tidy)`. Commit. In a fresh project that takes `lib` with `--ref main --skills '*'`, sync. Run `TG_LAB=<lab> tg-lab run layout-alias -- trailguide project list skills --json`: the skill installs as `lib-tidy`, in `.claude/skills/lib-tidy/`. Add `skills.aliases` mapping `lib:extra:skills/tidy` to `tidy-up` in the project's configuration and sync: it installs as `tidy-up`.

## Gotchas

- From `skills/src/skills/<name>/SKILL.md`, `skills/src/` is `../../`, and from a stack skill, `skills/src/stacks/<stack>/skills/<name>/SKILL.md`, it's `../../../../`.
- `library build` doesn't check frontmatter or drafts; only `library check` does. Build after each source edit, before check, or check reports `stale-build` first.
- Check stops at the first failing step: content left in `.trailguide/`, the build, the built copy (`stale-build`), README images, then the skills' metadata and drafts. Expect a second run to report the next kind of problem. Build and check failures in `skills/src/` carry the code `invalid-skill`.
- In a repository that's a schema 3 library, `project add skill --from` and `project update --merge-fork` refuse with `library-content-at-root` and point to `library add skill --from`.
- `library release` is out of the harness's reach, so skill versions over `skills/dist/` are covered by Go tests, not here.
