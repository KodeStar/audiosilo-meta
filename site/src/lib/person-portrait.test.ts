import { describe, it, expect } from 'vitest'
import { choosePortrait } from './person-portrait'

const flat = 'https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=bf88609d'
const painted = 'https://assets.fanart.tv/people/painted/terry-pratchett.webp?v=0123abcd'
const engraved = 'https://assets.fanart.tv/people/engraved/terry-pratchett.webp?v=89abcdef'

describe('choosePortrait', () => {
  it('shows nothing for a person without portraits', () => {
    expect(choosePortrait(undefined)).toBeUndefined()
    expect(choosePortrait({})).toBeUndefined()
  })
  it('defaults to the flat style', () => {
    expect(choosePortrait({ flat, painted, engraved })).toBe(flat)
  })
  it('honours a preferred style the person has', () => {
    expect(choosePortrait({ flat, engraved }, 'engraved')).toBe(engraved)
  })
  it('falls back to the first style the person has, in the fixed order', () => {
    expect(choosePortrait({ painted, engraved })).toBe(painted)
    expect(choosePortrait({ flat, engraved }, 'painted')).toBe(flat)
    expect(choosePortrait({ engraved })).toBe(engraved)
  })
})
