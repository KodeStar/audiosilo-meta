import { describe, it, expect } from 'vitest'
import { PORTRAIT_STYLES } from './api'
import { choosePortrait, PORTRAIT_DISPLAY_ORDER } from './person-portrait'

const flat = 'https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=bf88609d'
const painted = 'https://assets.fanart.tv/people/painted/terry-pratchett.webp?v=0123abcd'
const engraved = 'https://assets.fanart.tv/people/engraved/terry-pratchett.webp?v=89abcdef'

describe('choosePortrait', () => {
  it('shows nothing for a person without portraits', () => {
    expect(choosePortrait(undefined)).toBeUndefined()
    expect(choosePortrait({})).toBeUndefined()
  })
  it('defaults to the painted style', () => {
    expect(choosePortrait({ flat, painted, engraved })).toBe(painted)
  })
  it('falls back to the first style the person has: painted, engraved, flat', () => {
    expect(choosePortrait({ flat, engraved })).toBe(engraved)
    expect(choosePortrait({ flat })).toBe(flat)
  })
  it('orders every style the schema knows, once', () => {
    expect([...PORTRAIT_DISPLAY_ORDER].sort()).toEqual([...PORTRAIT_STYLES].sort())
  })
})
