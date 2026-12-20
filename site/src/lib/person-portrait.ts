// Which of a person's portraits a page shows. Pure, so the choice can be pinned by
// tests without rendering the page.
//
// A portrait is a fanart.tv illustration referenced by URL (the API's
// `portraits`, one per style); the image is fanart.tv's and licensed by it, which
// is why the page credits it beside the picture.

import { PORTRAIT_STYLES, type PersonPortraits } from './api'

/** The URL of the portrait to show: the first style the person has in the fixed
    order (so flat when they have it), else undefined (no portrait, and the page
    shows none). */
export function choosePortrait(portraits: PersonPortraits | undefined): string | undefined {
  if (!portraits) return undefined
  for (const style of PORTRAIT_STYLES) {
    if (portraits[style]) return portraits[style]
  }
  return undefined
}
