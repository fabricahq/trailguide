/** @fileoverview Scene 14: tell your agent to install Trailguide, and where the getting-started guide is. */
import { AgentLine, AgentSession, UserMessage } from '../components/chat';
import { Reveal } from '../components/reveal';
import { SceneFrame } from '../components/scene-frame';
import { Accent, Check, Muted } from '../components/text';
import { COLORS, FONTS } from '../theme';
import { cue, type SceneProps } from './scene-props';

const STEPS = [
  { text: 'Installed Trailguide', detail: null },
  { text: 'Set up the project', detail: 'trailguide project init' },
  { text: 'Installed your first skills', detail: 'trailguide add skill acme-library:recommended' },
] as const;

/** Shows the agent installing Trailguide, then the guide's address. */
export function GetStarted(props: SceneProps) {
  return (
    <SceneFrame durationInFrames={props.durationInFrames}>
      <AgentSession>
        <UserMessage at={0} text="Install Trailguide in this project." />
        {STEPS.map((step, index) => (
          <AgentLine key={step.text} at={cue(props, 0.4 + index * 0.12)}>
            <Check /> {step.text}
            {step.detail === null ? null : (
              <Muted>
                <span style={{ fontFamily: FONTS.mono, fontSize: 26 }}> · {step.detail}</span>
              </Muted>
            )}
          </AgentLine>
        ))}
      </AgentSession>
      <Reveal at={cue(props, 0.8)} style={{ textAlign: 'center', fontSize: 36, color: COLORS.muted }}>
        Get started at <Accent>trailguide.fabricahq.com</Accent>
      </Reveal>
    </SceneFrame>
  );
}
