# Take one folder of a repository as a source

A source, in a project's `config.yaml` or a library's `library.yaml`, can set `path` to one folder of its repository, such as a plugin a repository of plugins keeps in `pstack/`. Trailguide reads that folder as if it were the whole repository: skill and rule IDs start from it, so `pstack:skills/architect` names `pstack/skills/architect`, `pstack:*` takes only that folder's skills, and a manifest at `<path>/.trailguide/library.yaml` makes the folder a library. Library releases tag a whole repository, so a source with a path takes a branch, tag, or commit as its ref. The lockfile records the path.

## Sub-features

- `path-add-noref`, `path-add-release`, and `path-add-dots` refuse `project add source --path` without `--ref`, with `latest-release`, and with a path that leaves the repository, writing nothing.
- `path-add` writes `path` under the source in `config.yaml`, with the skill as `pstack:skills/architect`.
- `path-sync` installs only the folder's selected skill; `path-lock` shows the lock entry with `"path": "pstack"` and IDs relative to the folder.
- `path-add-skill` adds another skill of the folder by its ID there, through the source's name.
- `path-dup` refuses a second source of the same folder of the same repository.
- `path-second` takes another folder of the same repository as a second source.
- `path-edited-check` reports the project out of date after `path` changes; `path-missing-sync` refuses a folder the repository doesn't have with `path-not-found`, writing nothing.
- `path-update` moves a folder source on a branch to its newest commit, taking only the folder's changes.
- `path-lib-*` take a library kept in a folder of a monorepo, with its rules, and warn that the folder has no library releases.
- `lib-path-noref`, `lib-path-release`, and `lib-path-dup` make `library check` refuse a `library.yaml` source with a path and no ref, with `latest-release`, and two sources of one folder of one repository; `lib-path-missing` refuses a folder the repository doesn't have, naming `library.yaml`.
- `lib-path-check` and `lib-path-fork*` read a curated folder in `library check` and fork a skill from it by its ID in the folder, keeping `path`; `lib-path-fork-drift` lists the folder's later changes to the forked skill.
- `proj-curated-*` install a library's curated skill from the folder, record `path` in the lock's `curated` entry, name the folder in `SKILLS.md`, and update it; `proj-whole-noverride*` and `proj-folder-override*` show that only a project source of the same folder overrides the library's ref.

## How to get to it (user POV)

- Run `trailguide project add source NAME --repository URL --path FOLDER --ref BRANCH`, or write `path:` under the source in `.trailguide/config.yaml`, then `trailguide project sync`.
- In a library, write `path:` under a source in `.trailguide/library.yaml`, then `trailguide library check` or `trailguide library fork skill SOURCE:SKILL`. A project gets the curated skills through the library source.

## Driving it with tg-lab

Preconditions:

- `tg-lab doctor` reports `doctor: ok`.
- A remote `plugins` with `pstack/skills/architect/SKILL.md`, `pstack/skills/how/SKILL.md`, and `other/skills/review/SKILL.md`, each with `name`, `description`, and `license: MIT`, committed. No tags.
- A remote `mono` whose `team/` folder holds a library: build it in a separate remote `teamlib` with `library init`, `library add group techs/go`, and `library add rule techs/go/errors` (see [Add, create, fork, and remove a source](add-create-fork.md) for the flags), copy its files without `.git` into `<lab>/remotes/mono/team/`, add a root `README.md`, and commit `mono`.
- A project `app`, initialized with `trailguide project init --non-interactive --install-for claude-code` and committed.

Steps, in `<lab>/projects/app`:

- **Refusals.** Run `tg-lab run path-add-noref -- trailguide project add source pstack --repository https://verify.invalid/plugins --path pstack --skills skills/architect --non-interactive` (exit 1, `pass --ref, such as --ref main`), the same with `--ref latest-release` as `path-add-release` (exit 1, `Location: --ref`, `can't select a folder of one`), and with `--path ../pstack --ref main` as `path-add-dots` (exit 1, `Location: --path`). `git status --short` is empty.
- **Add.** Run `tg-lab run path-add -- trailguide project add source pstack --repository https://verify.invalid/plugins --path pstack --ref main --skills skills/architect --non-interactive`. `config.yaml` has `path: pstack` under `sources.pstack` and `pstack:skills/architect` in `skills.include`. Commit.
- **Sync.** Run `tg-lab run path-sync -- trailguide project sync`. Only `.claude/skills/architect/SKILL.md` is installed, and `vendor/pstack/skills/architect/SKILL.md` added. Run `tg-lab run path-lock -- cat .trailguide/lock.json`: the entry has `"path": "pstack"`, and `availableSkills` lists `skills/architect` and `skills/how` but not `review`. `trailguide project check` reports `Status: up to date.` Commit.
- **Add a skill.** Run `tg-lab run path-add-skill -- trailguide add skill pstack:skills/how`; `.claude/skills/how/` is installed. Commit.
- **Duplicates and a second folder.** `tg-lab run path-dup -- trailguide project add source pstack2 --repository https://verify.invalid/plugins --path pstack --ref main --non-interactive` exits 1 with `import each folder of a repository with one source`, and `tg-lab run path-dup-status -- git status --short` is empty. `tg-lab run path-second -- trailguide project add source other --repository https://verify.invalid/plugins --path other --ref main --skills '*' --non-interactive`, then `trailguide project sync`, installs `review`. Commit.
- **Changed and missing path.** Edit `path: other` to `path: others`. `tg-lab run path-edited-check -- trailguide project check` exits 1 at `lock.json.sources.other`. `tg-lab run path-missing-sync -- trailguide --json project sync` exits 1 with `"code": "path-not-found"` and `sources.other.path: the repository has no folder others at commit ...` and `No files were written.`; `git status --short` shows only `config.yaml`. Restore it with `git checkout`.
- **Fork refused.** `tg-lab run path-fork-refused -- trailguide project fork rule pstack:techs/go/x@1.0.0 --reason R --non-interactive` exits 1 saying `sources.pstack takes the pstack folder of its repository`.
- **Update.** Append a line to `pstack/skills/how/SKILL.md` and to `other/skills/review/SKILL.md` in `plugins` and commit. `tg-lab run path-update -- trailguide project update pstack --yes` lists `changed skills/how` only, and the installed `how` has the new line; check passes.
- **Library in a folder.** Commit, then `tg-lab run path-lib-add -- trailguide project add source team --repository https://verify.invalid/mono --path team --ref main --rules 'techs/go/*' --non-interactive` and `tg-lab run path-lib-sync -- trailguide project sync`: it adds `generated/rules/team/techs/go/errors.md` and `vendor/team/library.yaml`, and warns `Source team takes the team folder of its repository, which holds a library.` `trailguide project list rules` shows `team:techs/go/errors` with no version; check passes.

### A library curating from a folder

Preconditions: a remote `plugins` as above, with `skills/architect/SKILL.md` at its root too (a decoy with different text), committed; the file `<lab>/license.txt`; a remote `lib` with `trailguide library init --spdx MIT --license-file <lab>/license.txt --non-interactive`.

Steps, in `<lab>/remotes/lib`, editing `sources` in `.trailguide/library.yaml` before each:

- **Refusals.** `pstack: {repository: https://verify.invalid/plugins, path: pstack}` with `recommended: [pstack:skills/architect]`: `tg-lab run lib-path-noref -- trailguide library check` exits 1 at `.trailguide/library.yaml: sources.pstack.ref`, `needs a ref`. With `ref: latest-release`, `tg-lab run lib-path-release -- trailguide library check` exits 1 at the same location, `can't select a folder of one`. With a second source `again` of the same address (spelled identically; `.git` is ignored only on GitHub.com and GitLab.com) and `path: pstack`, `tg-lab run lib-path-dup -- trailguide library check` exits 1, `declare each folder once`. With `ref: main, path: gone`, `tg-lab run lib-path-missing -- trailguide library check` exits 1, `The library curates skills from the gone folder of its source pstack` and `Fix sources.pstack.path in .trailguide/library.yaml`.
- **Check and fork.** With `ref: main, path: pstack`, `tg-lab run lib-path-check -- trailguide library check` exits 0. `tg-lab run lib-path-fork -- trailguide library fork skill pstack:skills/how --reason "R" --non-interactive` copies the folder's `how`; `library.yaml` keeps `path: pstack` and records `from: pstack:skills/how`. `tg-lab run lib-path-check2 -- trailguide library check` exits 0. Commit.
- **Drift.** Append to `pstack/skills/how/SKILL.md` and to the root `skills/architect/SKILL.md` in `plugins`, commit, and `tg-lab run lib-path-fork-drift -- trailguide library check` lists `skills/how ... Changed at main` with `SKILL.md`.
- **Project.** In a new project `app`, `tg-lab run proj-curated-add -- trailguide project add source lib --repository https://verify.invalid/lib --ref main --skills 'pstack:skills/architect' --non-interactive`, then `tg-lab run proj-curated-sync -- trailguide project sync`. The installed `architect` has the folder's text, not the decoy's; the lock's `sources.lib.curated.pstack` has `"path": "pstack"` and files keyed `skills/architect/SKILL.md`; `SKILLS.md` says `from the pstack folder of https://verify.invalid/plugins`; `tg-lab run proj-curated-check -- trailguide project check` reports `Status: up to date.` Commit.
- **Overrides.** With FIRST the first commit of `plugins`, run `tg-lab run proj-whole-noverride -- trailguide project add source whole --repository https://verify.invalid/plugins --ref FIRST --skills pstack/skills/how --non-interactive` and `tg-lab run proj-whole-noverride-sync -- trailguide project sync`, then `tg-lab run proj-whole-noverride-lock -- cat .trailguide/lock.json`: `sources.lib.curated.pstack` has no `source` and keeps the library's commit. Reset with `tg-lab exec -- git checkout -- .` and `tg-lab exec -- git clean -fd`. Run `tg-lab run proj-folder-override -- trailguide project add source mine --repository https://verify.invalid/plugins --path pstack --ref FIRST --skills skills/how --non-interactive`, `tg-lab run proj-folder-override-sync -- trailguide project sync`, and `tg-lab run proj-folder-override-lock -- cat .trailguide/lock.json`: `curated.pstack.source` is `mine` at FIRST. `tg-lab run proj-folder-override-check -- trailguide project check` reports `Status: up to date.` Reset as before.
- **Update.** Append to `pstack/skills/architect/SKILL.md` in `plugins` and commit. `tg-lab run proj-curated-update -- trailguide project update lib --yes` shows `lib curates pstack  main: <old> -> <new>` and `changed pstack:skills/architect`; the installed copy has the new line, and `tg-lab run proj-curated-update-check -- trailguide project check` reports `Status: up to date.`

## Gotchas

- `add skill https://verify.invalid/plugins:...` names the whole repository, never a folder source; name the source instead.
- A project source added only to override a curated folder still needs its own `--skills`: a non-library source with no skills selected fails sync.
