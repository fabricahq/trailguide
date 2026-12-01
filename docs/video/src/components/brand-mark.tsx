/** @fileoverview The Trailguide symbol, the folded map from the docs site's logo files. */
import { COLORS } from '../theme';

/** Props for BrandMark. */
export type BrandMarkProps = { size: number };

/** Draws the Trailguide symbol at a square size in pixels. */
export function BrandMark({ size }: BrandMarkProps) {
  return (
    <svg width={size} height={size} viewBox="-4 -12 68 68" aria-hidden="true">
      <g fill="none" stroke={COLORS.ink} strokeWidth={3} strokeLinejoin="round" strokeLinecap="round">
        <path d="M0 8L20 0L40 8L60 0V36L40 44L20 36L0 44ZM20 0V36M40 8V44" />
        <path d="M26 17L34 20.2M26 23L34 26.2" strokeWidth={2.5} />
      </g>
    </svg>
  );
}
