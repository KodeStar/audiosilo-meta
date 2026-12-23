import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { PersonHeader } from '../components/detail/PersonDetail'
import type { Person } from './api'

const person: Person = {
  id: 'ann-example', name: 'Ann Example', authored: [], narrated: [], authored_total: 1, narrated_total: 0, limit: 500, offset: 0,
}
const flat = 'https://assets.fanart.tv/people/flat/ann-example.webp?v=bf88609d'
const render = (extra: Partial<Person>) =>
  renderToStaticMarkup(createElement(PersonHeader, { person: { ...person, ...extra }, roles: ['Author'] }))

describe('PersonHeader', () => {
  it('shows the description after the portrait, the name and the roles', () => {
    const markup = render({ portraits: { flat }, description: 'Ann Example is a British author of crime fiction.' })
    const order = [flat.replace('&', '&amp;'), '>Ann Example</h1>', '>Author</span>', '>Ann Example is a British author of crime fiction.</p>']
    const at = order.map((part) => markup.indexOf(part))
    expect(at).not.toContain(-1)
    expect(at).toEqual([...at].sort((a, b) => a - b))
  })

  it('needs no portrait', () => {
    const markup = render({ description: 'Ann Example is a British author of crime fiction.' })
    expect(markup).not.toContain('<img')
    expect(markup).toContain('>Ann Example is a British author of crime fiction.</p>')
  })

  it('renders the description as text, never as markup', () => {
    expect(render({ description: 'Ann <b>Example</b>' })).toContain('Ann &lt;b&gt;Example&lt;/b&gt;')
  })

  it('leaves no empty paragraph for a person without one', () => {
    expect(render({ portraits: { flat } })).not.toContain('<p')
  })
})
