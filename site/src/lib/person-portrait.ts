// Which of a person's portraits a page shows. Pure, so the choice can be pinned by
// tests without rendering the page.
//
// A portrait is a fanart.tv illustration referenced by URL (the API's
// `portraits`, one per style).

import type { PersonPortraits, PortraitStyle } from './api'

/** The order a page prefers styles in: painted first (the default AudioSilo
    players use too), then engraved, then flat. */
export const PORTRAIT_DISPLAY_ORDER: readonly PortraitStyle[] = ['painted', 'engraved', 'flat']

/** The URL of the portrait to show: the first style the person has in display
    order (so painted when they have it), else undefined (no portrait, and the
    page shows none). */
export function choosePortrait(portraits: PersonPortraits | undefined): string | undefined {
  if (!portraits) return undefined
  for (const style of PORTRAIT_DISPLAY_ORDER) {
    if (portraits[style]) return portraits[style]
  }
  return undefined
}
