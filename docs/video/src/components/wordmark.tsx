/** @fileoverview The Trailguide logo, drawn from the docs site's horizontal logo file for dark backgrounds. */
import { Img } from 'remotion';

/** Props for Wordmark. */
export type WordmarkProps = { fontSize: number };

/** The logo file's width and height, in its own units. */
const LOGO_WIDTH = 302;
const LOGO_HEIGHT = 72;

/** Draws the logo, sized so its name matches a font size in pixels. */
export function Wordmark({ fontSize }: WordmarkProps) {
  const height = Math.round(fontSize * 1.25);
  return (
    <Img
      src={new URL('../../../public/brand/logos/trailguide-horizontal-dark.svg', import.meta.url).href}
      alt="Trailguide"
      style={{ display: 'inline-block', height, width: Math.round((height * LOGO_WIDTH) / LOGO_HEIGHT) }}
    />
  );
}
