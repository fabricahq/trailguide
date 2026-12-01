/** @fileoverview Scene 7: fork a skill to change it in one project; Trail Guide copies it in and records the commit it started from. */
import { Panel } from '../components/panel';
import { Reveal } from '../components/reveal';
import { SceneFrame } from '../components/scene-frame';
import { Terminal, typingFrames } from '../components/terminal';
import { Check, Muted, Provenance } from '../components/text';
import { COLORS, FONTS } from '../theme';
import { cue, type SceneProps } from './scene-props';

const FORK_COMMAND = 'trailguide project fork skill mattpocock:skills/productivity/grill-me';

/** Shows the fork command, then the fork's entry in config.yaml with the commit it's based on. */
export function ForkASkill(props: SceneProps) {
  const forkAt = cue(props, 0.2);
  const forkOutputAt = forkAt + typingFrames(FORK_COMMAND) + 8;
  return (
    <SceneFrame durationInFrames={props.durationInFrames}>
      <Terminal
        tag="YOUR PROJECT"
        lines={[
          { kind: 'command', text: FORK_COMMAND, at: forkAt },
          {
            kind: 'output',
            at: forkOutputAt,
            content: (
              <>
                <Check />
                {' Forked grill-me  → .trailguide/skills/grill-me/'}
              </>
            ),
          },
        ]}
      />
      <Reveal at={cue(props, 0.55)}>
        <Panel title=".trailguide/config.yaml">
          <div style={{ fontFamily: FONTS.mono, fontSize: 28, lineHeight: 1.6, whiteSpace: 'pre' }}>
            <div>skills:</div>
            <div>{'  forks:'}</div>
            <div>{'    skills/grill-me:'}</div>
            <div>
              {'      from: '}
              <Muted>mattpocock:skills/productivity/grill-me</Muted>
            </div>
            <Reveal at={cue(props, 0.62)}>
              {'      basedOn: '}
              <Provenance>"fe3b143d813e0d9f0b22531e4e4c5f239745d643"</Provenance>
            </Reveal>
            <div>
              {'      reason: '}
              <span style={{ color: COLORS.muted }}>We ask about our own release process.</span>
            </div>
          </div>
        </Panel>
      </Reveal>
    </SceneFrame>
  );
}
