/** @fileoverview Scene 6: a library sets each skill's level, a project installs them with add skill, a repository without Trail Guide works too, and a skill the library adds arrives on the next update. */
import { ItemRow, LibraryCard } from '../components/cards';
import { Reveal } from '../components/reveal';
import { SceneFrame } from '../components/scene-frame';
import { Terminal, typingFrames } from '../components/terminal';
import { Check, Muted } from '../components/text';
import { COLORS } from '../theme';
import { cue, type SceneProps } from './scene-props';

const SKILLS = [
  { name: 'write-tests', level: 'required' },
  { name: 'review-change', level: 'required' },
  { name: 'tdd', level: 'recommended' },
] as const;

const NEW_SKILL = 'debug-flaky-tests';
const ADD_COMMAND = 'trailguide add skill acme:recommended';
const THIRD_PARTY_COMMAND = 'trailguide add skill mattpocock:skills/productivity/grill-me';
const UPDATE_COMMAND = 'trailguide project update';

function Level({ level }: { level: 'required' | 'recommended' }) {
  return <span style={{ color: level === 'required' ? COLORS.success : COLORS.action }}>{level}</span>;
}

/** Shows levels, one add for the library, one for a repository without Trail Guide, then a new library skill arriving through an update. */
export function PackageManager(props: SceneProps) {
  const addAt = cue(props, 0.14);
  const addOutputAt = addAt + typingFrames(ADD_COMMAND) + 8;
  const thirdPartyAt = cue(props, 0.46);
  const thirdPartyOutputAt = thirdPartyAt + typingFrames(THIRD_PARTY_COMMAND) + 8;
  const newSkillAt = cue(props, 0.72);
  const updateAt = cue(props, 0.8);
  const updateOutputAt = updateAt + typingFrames(UPDATE_COMMAND) + 8;
  return (
    <SceneFrame durationInFrames={props.durationInFrames}>
      <Reveal at={0}>
        <LibraryCard name="acme/.trailguide" subtitle="Your organization’s library" visibility="private">
          {SKILLS.map((skill, index) => (
            <ItemRow
              key={skill.name}
              kind="skill"
              id={skill.name}
              note={
                <Reveal at={cue(props, 0.04 + index * 0.04)}>
                  <Level level={skill.level} />
                </Reveal>
              }
            />
          ))}
          <Reveal at={newSkillAt}>
            <ItemRow
              kind="skill"
              id={NEW_SKILL}
              note={
                <span>
                  <span style={{ color: COLORS.warning, marginRight: 20 }}>new</span>
                  <Level level="required" />
                </span>
              }
            />
          </Reveal>
        </LibraryCard>
      </Reveal>
      <Terminal
        tag="YOUR PROJECT"
        lines={[
          { kind: 'command', text: ADD_COMMAND, at: addAt },
          {
            kind: 'output',
            at: addOutputAt,
            content: (
              <>
                <Check />
                {' 3 skills from acme  → .claude/skills  .agents/skills'}
              </>
            ),
          },
          { kind: 'command', text: THIRD_PARTY_COMMAND, at: thirdPartyAt },
          {
            kind: 'output',
            at: thirdPartyOutputAt,
            content: (
              <>
                <Check />
                {' grill-me  '}
                <Muted>from mattpocock/skills, which doesn’t use Trail Guide</Muted>
              </>
            ),
          },
          { kind: 'command', text: UPDATE_COMMAND, at: updateAt },
          {
            kind: 'output',
            at: updateOutputAt,
            content: (
              <>
                <span style={{ color: COLORS.success }}>+</span>
                {` ${NEW_SKILL}  `}
                <Muted>new required skill from acme</Muted>
              </>
            ),
          },
        ]}
      />
    </SceneFrame>
  );
}
