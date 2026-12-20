// Which of a person's portraits a page shows. Pure, so the choice can be pinned by
// tests without rendering the page.
//
// A portrait is a fanart.tv illustration referenced by URL (the API's
// `portraits`, one per style); the image is fanart.tv's and licensed by it, which
// is why the page credits it beside the picture.

import type { PersonPortraits, PortraitStyle } from './api'

/** The styles in their fixed order - the API's and the artifact's. */
export const PORTRAIT_STYLES: readonly PortraitStyle[] = ['flat', 'painted', 'engraved']

/** The style a person page shows when the person has one. */
export const DEFAULT_PORTRAIT_STYLE: PortraitStyle = 'flat'

/** The URL of the portrait to show: the preferred style when the person has it,
    else the first style they have in the fixed order, else undefined (no
    portrait, and the page shows none). */
export function choosePortrait(
  portraits: PersonPortraits | undefined,
  preferred: PortraitStyle = DEFAULT_PORTRAIT_STYLE
): string | undefined {
  if (!portraits) return undefined
  if (portraits[preferred]) return portraits[preferred]
  for (const style of PORTRAIT_STYLES) {
    if (portraits[style]) return portraits[style]
  }
  return undefined
}
