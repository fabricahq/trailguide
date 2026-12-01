# Trail Guide

This folder holds the skills and rules this project's coding agents follow, managed with [Trail Guide](https://trailguide.fabricahq.com). The `AGENTS.md` at the repository root tells agents to read `RULES.md` and `SKILLS.md` here.

## What's here

| Path | What it is | Who edits it |
| --- | --- | --- |
| `config.yaml` | The sources, skills, and rules this project uses | You |
| `lock.json` | The exact revision of every source, rule, and skill | Trail Guide |
| `RULES.md` | The rules agents read, with links to each rule group | Trail Guide |
| `SKILLS.md` | The skills the project installs, when it installs any | Trail Guide |
| `rules/` | This project's own rules | You |
| `skills/` | This project's own skills, including forks of a source's skills | You |
| `assets/` | Files that several of this project's rules share | You |
| `vendor/` | A copy of each source, as Trail Guide fetched it | Trail Guide |
| `generated/` | The resolved rules, rule group pages, the record of installed skills, and the full guide | Trail Guide |

Commit all of it. Edit only the files marked as yours: Trail Guide rewrites the rest and `trailguide project check` fails when they differ from what it would write.

## Common commands

```sh
trailguide project sync      # fetch and install what config.yaml lists
trailguide project update    # move sources to their newest versions
trailguide project check     # confirm generated files match their inputs
```

If your coding agent reads another file instead of `AGENTS.md`, such as `CLAUDE.md`, import or link `AGENTS.md` there.

[The full guide](generated/GUIDE.md) covers every task, such as adding rules and skills, forking a source's skill, and connecting your coding agent. `trailguide project build` and `sync` write it with the rest of `generated/`, so it appears after the first build.
