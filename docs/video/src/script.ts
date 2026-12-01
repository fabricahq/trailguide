/** @fileoverview The tour's scenes and narration, in order; the voiceover script and the composition both read it. */

/** One scene of the tour and the narration spoken over it. */
export type SceneScript = {
  /** Stable ID, used for the scene's component and its voiceover file name. */
  id: SceneId;
  /** What the captions show. */
  narration: string;
  /**
   * What the voice reads, when it differs from the narration: the same words with
   * ElevenLabs audio tags such as `[sharing something new]` and capitals for emphasis.
   */
  speech?: string;
};

/** The IDs of the tour's scenes. */
export type SceneId =
  | 'guidance'
  | 'skills-today'
  | 'enter-trail-guide'
  | 'libraries-and-projects'
  | 'a-library'
  | 'package-manager'
  | 'fork-a-skill'
  | 'what-a-rule-is'
  | 'mix-and-match'
  | 'an-insight'
  | 'into-rules'
  | 'where-they-live'
  | 'skills-as-playbooks'
  | 'get-started'
  | 'close';

/** The tour's scenes, in the order they play. */
export const SCENES = [
  {
    id: 'guidance',
    narration:
      'Your agents need guidance to build the right thing. Without it, they guess, and you keep correcting the same mistakes in review.',
    speech:
      '[sharing something new] Your agents need guidance to build the RIGHT thing. Without it, they guess, and you keep correcting the same mistakes in review.',
  },
  {
    id: 'skills-today',
    narration:
      'Today, the most common way to give that guidance is skills. But skills are hard to track: you copy them between repositories, lose track of where each came from, and take the latest and hope nothing important changed.',
  },
  {
    id: 'enter-trail-guide',
    narration:
      'Enter Trailguide, the package manager for your agent skills. And when you need finer control, it adds a more granular kind of guidance, called a rule.',
  },
  {
    id: 'libraries-and-projects',
    narration:
      'Trailguide has libraries and projects. A library is a repository of the skills and rules you want others to use. A project is a codebase that uses them.',
  },
  {
    id: 'a-library',
    narration:
      'A library is where you write your own skills. It can also curate skills from other repositories, even ones that don’t use Trailguide, and recommend them to every project that uses your library.',
  },
  {
    id: 'package-manager',
    narration:
      'Mark each skill required or recommended. A project installs them with one command, trailguide add skill, into every agent’s folder, and records where each came from. It works with any repository of skills, too, even one that knows nothing about Trailguide. When the library adds a required skill, every project that uses it picks it up on its next trailguide project update.',
  },
  {
    id: 'fork-a-skill',
    narration:
      'Need a skill to work a little differently in one project? Fork it. Trailguide copies it into your project and records the version it started from.',
  },
  {
    id: 'what-a-rule-is',
    narration:
      'Then there are rules. Skills are coarse-grained: one skill walks an agent through a whole task. Rules are fine-grained: each is one best practice in its own Markdown file, with its own version. So a project can adopt, skip, or update one practice at a time, and many skills can share the same rule. Use a skill to teach a workflow. Use a rule to pin down one practice your code must follow.',
  },
  {
    id: 'mix-and-match',
    narration:
      'Mix and match rules and skills from many sources: your organization’s library, public libraries, and your own project. Adopt the ones that fit, and exclude the ones that don’t.',
  },
  {
    id: 'an-insight',
    narration:
      'And because a rule is so small, every insight can become one. Say you’ve just read an article on how to build better software factories.',
  },
  {
    id: 'into-rules',
    narration:
      'Ask your agent to turn it into rules. Each recommendation becomes its own rule, with examples your agent can follow.',
  },
  {
    id: 'where-they-live',
    narration:
      'Keep them in your project, add them to your organization’s library so every project gets them, or publish them in a public library, versioned, for anyone to use.',
  },
  {
    id: 'skills-as-playbooks',
    narration:
      'In a Trailguide library, a skill can declare the rules it uses, so you can improve the playbook and each rule separately, and every skill that uses a rule gets the update.',
  },
  {
    id: 'get-started',
    narration:
      'To get started, tell your agent to install Trailguide. It installs the command line tool, sets up your project, and installs your first skills.',
  },
  {
    id: 'close',
    narration: 'Trailguide. The package manager for agent skills and rules.',
  },
] as const satisfies ReadonlyArray<SceneScript>;

/** The text the voice reads for a scene: its speech, or its narration when it has none. */
export function speechFor(scene: SceneScript): string {
  return scene.speech ?? scene.narration;
}
