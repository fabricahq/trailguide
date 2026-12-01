/** @fileoverview Scene 2: skills are the common way to guide agents, but they're hard to track: copied between repositories, from unknown sources, at whatever version was latest. */
import { Panel } from '../components/panel';
import { Reveal } from '../components/reveal';
import { SceneFrame } from '../components/scene-frame';
import { Chip } from '../components/text';
import { COLORS, FONTS } from '../theme';
import { cue, type SceneProps } from './scene-props';

const INSIGHTS = [
  'Prefer end-to-end tests for user flows',
  'Use property tests for invariants',
  'Never mock the database',
  'Quarantine flaky tests',
  'Keep test output short',
] as const;

const PROBLEMS = [
  { text: 'Copied between repositories', at: 0.3 },
  { text: 'Where did it come from?', at: 0.48 },
  { text: 'Take the latest and hope', at: 0.68 },
] as const;

/** Shows a skill copied into a project with no record of its source or version. */
export function SkillsToday(props: SceneProps) {
  return (
    <SceneFrame durationInFrames={props.durationInFrames}>
      <Reveal at={0}>
        <Panel
          title={
            <span style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>.claude/skills/testing/SKILL.md</span>
              <Reveal at={cue(props, 0.68)}>
                <span style={{ color: COLORS.warning }}>version: latest?</span>
              </Reveal>
            </span>
          }
        >
          <div style={{ fontFamily: FONTS.mono, fontSize: 30, lineHeight: 1.65 }}>
            <div># Testing</div>
            {INSIGHTS.map((insight) => (
              <div key={insight}>- {insight}</div>
            ))}
          </div>
        </Panel>
      </Reveal>
      <div style={{ display: 'flex', gap: 24 }}>
        {PROBLEMS.map((problem) => (
          <Reveal key={problem.text} at={cue(props, problem.at)}>
            <Chip>{problem.text}</Chip>
          </Reveal>
        ))}
      </div>
    </SceneFrame>
  );
}
