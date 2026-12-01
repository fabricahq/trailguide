# Libraries keep their content at the repository root

Amends [ADR 0002](0002-one-config-and-layout-for-every-repo.md): a project still keeps its own rules and skills in `.trailguide/`, but a library of library schema version 3 keeps the rules and skills it publishes at the repository root, in `rules/` and `skills/`, because people who open a library's repository should see its rules and skills first, not a hidden folder. A library writes its skills in `skills/src/`, standalone or in stacks with shared files, and `trailguide library build` follows each skill's links to build a self-contained copy of it in `skills/dist/`, which projects install and skill versions cover. The cost is a build step that library check enforces, a second layout that every reader of a library resolves through `librarytree.Layout`, and a migration, `trailguide library migrate`, for every library of schema version 2.

## Consequences

- One config file still serves projects and libraries, and the manifest and change notes stay in `.trailguide/`.
- Library paths, rule and skill IDs, and the shape of a project's vendor snapshot don't change with the layout, so consumers read a library of either version the same way.
- Built skills link only to their own files and to each other, so projects keep no other file of a library for its skills.
- Origin folders are gone from libraries: `skills.forks` in the config records where a forked skill came from.
- A skill's `README.md` is its page for people browsing the library, and never ships.

## Considered Options

- **Keep libraries in `.trailguide/` (ADR 0002 as written):** one layout, but a library's repository showed nothing of its content at the top.
- **Commit only skill sources and build at install time:** no committed build, but every consumer, including Skillmart, would need the build logic, and diffs of what projects install would be invisible in review.
