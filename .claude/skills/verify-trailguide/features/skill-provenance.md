# Skill provenance

A library records a fork once, in `skills.forks` in `.trailguide/library.yaml`, and keeps stacks as folders in `skills/src/stacks/<stack>/`. `trailguide library build` writes both into each built `SKILL.md`, as `trailguide-forked-from` and `trailguide-stack` under `metadata`, and a project that installs the skill shows them in `SKILLS.md`, `generated/installed-skills.json`, and `project list skills`. A project's own fork records where it came from in its installed copy. Authors never write either key: build, check, and project build reject them in a skill's source.

## Sub-features

- `prov-lib-fork` stamps `trailguide-forked-from` (repository, `//`, skill ID, `@` commit) into a library fork's built copy, leaving its source untouched.
- `prov-lib-stack` stamps `trailguide-stack` into a stack skill's built copy, and nothing into a standalone skill that isn't a fork.
- `prov-src-key` fails library build and check, writing nothing, when a source's `SKILL.md` carries either key.
- `prov-built-edit` fails library check with `stale-build` after a hand edit of a built stamp.
- `prov-project-show` shows "Forked from" and "Stack" in `SKILLS.md`, a STACK column and a Forks list in `project list skills`, and `stack` and `forkedFrom` in its `--json` and in `installed-skills.json`.
- `prov-project-fork` forks a stamped skill without its stamps, installs the fork with its own `trailguide-forked-from`, and lists it under Forks.
- `prov-own-key` fails project build when a project's own skill carries either key.
- `prov-compat` lets Trail Guide 0.11.0 install a stamped skill and pass check.

## How to get to it (user POV)

- In a library: `trailguide library fork skill SOURCE:ID --reason TEXT`, `trailguide library add skill NAME --stack STACK`, `trailguide library build`, `trailguide library check`.
- In a project: `trailguide add skill SOURCE:ID`, `trailguide project list skills [--json]`, `trailguide project fork skill SOURCE:ID --reason TEXT`, `trailguide project build`, `trailguide project check`.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`, and a license text at `<lab>/license.txt`.
- A remote `pstack` that isn't a library, with `pstack/skills/poteto-mode/SKILL.md` carrying `license: MIT`, committed.
- A library remote `lib`: `library init`, `library add skill grill-me --stack fivek`, the draft completed, a `sources.pstack` entry (`repository: https://verify.invalid/pstack`, `ref: main`) added to `library.yaml` by hand, built and committed.

- **Library fork.** In `lib`, run `TG_LAB=<lab> tg-lab run prov-lib-fork -- trailguide library fork skill pstack:pstack/skills/poteto-mode --reason "Ours." --non-interactive`. `skills/src/skills/poteto-mode/SKILL.md` has no `trailguide-` key; `skills/dist/poteto-mode/SKILL.md` has `trailguide-forked-from: "https://verify.invalid/pstack//pstack/skills/poteto-mode@<pstack commit>"`. Check exits 0. Commit.
- **Stack.** Show `skills/dist/grill-me/SKILL.md` as `prov-lib-stack`: it has `trailguide-stack: "fivek"`.
- **Key in a source.** Add `metadata: {trailguide-forked-from: ...}` as a block mapping to the fork's source and run `prov-src-key` with `trailguide library build`, then `library check`: both exit 1 naming the source file and saying build writes the key; `git status --short` shows only the source edit. Revert.
- **Hand edit.** Change the commit in the built copy and run `prov-built-edit` with `trailguide library check`: exit 1, `stale-build`. Restore with `git checkout -- skills/dist`.
- **Project.** In a fresh project (`project init --install-for claude-code`), add `lib` with `project add source lib --repository https://verify.invalid/lib --ref main`, then `trailguide add skill lib:skills/poteto-mode` and `lib:skills/grill-me`. Capture `SKILLS.md`, `project list skills`, its `--json`, and `generated/installed-skills.json` as `prov-project-show`; check exits 0. Commit.
- **Project fork.** Run `TG_LAB=<lab> tg-lab run prov-project-fork -- trailguide project fork skill lib:skills/poteto-mode --reason "Ours." --non-interactive`, then build. The fork's source has no `trailguide-` key; `.claude/skills/poteto-mode/SKILL.md` has `trailguide-forked-from: "https://verify.invalid/lib//skills/poteto-mode@<lib commit>"`; the listing's Forks names `skills/poteto-mode`. Check exits 0.
- **Own key.** Add `trailguide-stack: x` to the fork's metadata and run `prov-own-key` with `trailguide project build`: exit 1 at `skills/poteto-mode/SKILL.md`. Revert.
- **Compatibility.** Build 0.11.0 from a worktree of its tag with `tg-lab version 0.11.0 <worktree>`. In a new project, init, add `lib` and `add skill lib:skills/poteto-mode` with `trailguide-0.11.0`, then run `prov-compat` with `trailguide-0.11.0 project check`: exit 0, and the installed copy keeps the stamp.
