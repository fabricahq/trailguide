# Skills

Each skill this project authors is a folder here, named for the skill, with its `SKILL.md` and any files it uses. That includes the project's forks of a source's skills, which [config.yaml](../config.yaml) records in `skills.forks`, keyed by the fork, with the source's skill as `from`.

Edit the project's skills here. Trail Guide installs a copy of every skill the project includes, these and those from its sources, into the folder of each agent that `skills.installFor` in [config.yaml](../config.yaml) names, such as `.claude/skills/` and `.agents/skills/` at the repository root. Those copies are output: build, sync, and update replace them, so edits there are lost. Run `trailguide project build` after editing a skill here.

To change a skill a source supplies, fork it into this folder with `trailguide project add skill --from SOURCE:SKILL`, and edit the fork. The source's own copy stays in `../vendor/`, which Trail Guide maintains.

Once the project includes a skill, [`../SKILLS.md`](../SKILLS.md) lists every installed skill, where it comes from, and where it's installed. [The full guide](../generated/GUIDE.md), which the first build writes, has the commands for managing skills.
