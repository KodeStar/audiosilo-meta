import { useCallback, useState } from 'react'
import { getPerson, getPersonPage, href, type Person, type WorkCard as WorkCardData } from '../../lib/api'
import { cataloguePage } from '../../lib/catalogue'
import {
  authoredNote,
  creditedWorks,
  firstPageRoles,
  narrationNote,
  translationNote,
  workCount,
} from '../../lib/person-credits'
import { choosePortrait } from '../../lib/person-portrait'
import PersonRecordings from './PersonRecordings'
import WorkCard from '../cards/WorkCard'
import { TEXT_LINK } from '../ui'
import { useLanguages } from '../languages/use-languages'
import {
  useEntitySlug,
  useEmbeddedEntity,
  usePageTitle,
  useEntity,
  DetailSpinner,
  DetailError,
  BackLink,
  ImproveRecord,
} from './detail-common'

function WorkGrid({ works }: { works: WorkCardData[] }) {
  // A person page is never FILTERED by language (a credit list is a fact about
  // the person), but a work outside the reader's languages is marked.
  const { context } = useLanguages()
  return (
    <div className="grid grid-cols-2 gap-5 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
      {works.map((w) => (
        <WorkCard key={w.id} work={w} languageContext={context} />
      ))}
    </div>
  )
}

/** One credit section. `count` is the count of the cards rendered below, already
    written with its unit (see person-credits.workCount); `note` carries the
    truncation line when the API returned a page rather than the whole list, so a
    prolific narrator's page says what it is showing instead of quietly
    under-reporting. */
function Section({
  title,
  count,
  note,
  children,
}: {
  title: string
  count: string
  note?: string
  children: React.ReactNode
}) {
  return (
    <section className="mt-12 first:mt-0">
      <h2 className="mb-5 text-xl font-semibold text-hi">
        {title}
        <span className="ml-2 text-sm font-normal text-dim">{count}</span>
      </h2>
      {note ? <p className="mb-5 text-sm text-dim">{note}</p> : null}
      {children}
    </section>
  )
}

/** A person's portrait: fanart.tv's illustration, referenced by URL. A portrait
    fanart.tv has since removed (this page's release predates the next
    metaportraits run) or that fails to load shows nothing rather than a broken
    image; the parent keys it by URL so a new URL gets a fresh try. */
function Portrait({ src, name }: { src: string; name: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return null
  return (
    <img
      src={src}
      alt={`Portrait of ${name}`}
      width={112}
      height={112}
      decoding="async"
      onError={() => setFailed(true)}
      className="h-24 w-24 shrink-0 rounded-full border border-edge bg-surface object-cover sm:h-28 sm:w-28"
    />
  )
}

/** Who the page is about: portrait, name and roles, then the person's description
    when the record has one. The description is a row of its own rather than a third
    line beside the portrait, so it keeps a readable width on a phone. It is plain
    text and is rendered as text. */
export function PersonHeader({ person, roles }: { person: Person; roles: string[] }) {
  const portrait = choosePortrait(person.portraits)
  return (
    <header className="mb-10">
      <div className="flex items-center gap-6">
        {portrait ? <Portrait key={portrait} src={portrait} name={person.name} /> : null}
        <div>
          <h1 className="text-3xl font-bold tracking-tight text-hi sm:text-4xl">{person.name}</h1>
          {roles.length > 0 ? (
            <div className="mt-3 flex flex-wrap gap-2">
              {roles.map((r) => (
                <span
                  key={r}
                  className="rounded-full border border-edge bg-surface px-3 py-1 text-xs font-medium text-dim"
                >
                  {r}
                </span>
              ))}
            </div>
          ) : null}
        </div>
      </div>
      {person.description ? <p className="mt-6 max-w-2xl leading-relaxed">{person.description}</p> : null}
    </header>
  )
}

function Loaded({ person, hydrated, page }: { person: Person; hydrated: boolean; page: number }) {
  usePageTitle(person.name, hydrated)

  // A later recording-credit page (?page=N) carries the credits alone: the
  // written, narrated and translated lists stay on the first page, one link away.
  const laterPage = page > 1
  const backRoles = firstPageRoles(page, person)
  const narrated: WorkCardData[] = creditedWorks(person.narrated)
  const translated: WorkCardData[] = creditedWorks(person.translated)

  // Roles and the empty state read the TOTALS: a later page's embedded payload
  // carries the totals without the lists it does not show.
  const authoredTotal = person.authored_total ?? person.authored?.length ?? 0
  const narratedTotal = person.narrated_total ?? narrated.length
  const translatedTotal = person.translated_total ?? translated.length
  const roles: string[] = []
  if (authoredTotal > 0) roles.push('Author')
  if (narratedTotal > 0) roles.push('Narrator')
  if (translatedTotal > 0) roles.push('Translator')

  return (
    <div className="container py-10">
      <div className="mb-8">
        <BackLink />
      </div>

      <PersonHeader person={person} roles={roles} />

      {/* One rule for both sections: the heading counts the cards rendered below
          it and NAMES that unit, and the note - shown only when the API returned
          a window - states that window in the API's own unit and names it too.
          The two units genuinely differ for a narrator (several recordings of
          one work are several credits, one card), so leaving either number bare
          made a truncated narrator page look self-contradictory. */}
      {!laterPage && person.authored && person.authored.length > 0 ? (
        <Section
          title="Wrote"
          count={workCount(person.authored.length)}
          note={authoredNote(person.authored.length, person.authored_total)}
        >
          <WorkGrid works={person.authored} />
        </Section>
      ) : null}

      {narratedTotal > 0 ? (
        <PersonRecordings
          person={person}
          page={page}
          fallback={!laterPage && narrated.length > 0 ? (
            <Section
              title="Narrated"
              count={workCount(narrated.length)}
              note={narrationNote(person.narrated?.length ?? 0, person.narrated_total, narrated.length)}
            >
              <WorkGrid works={narrated} />
            </Section>
          ) : null}
        />
      ) : null}

      {!laterPage && translated.length > 0 ? (
        <Section
          title="Recordings translated"
          count={workCount(translated.length)}
          note={translationNote(
            person.translated?.length ?? 0,
            person.translated_total,
            translated.length
          )}
        >
          <WorkGrid works={translated} />
        </Section>
      ) : null}

      {backRoles ? (
        <p className="mt-12 text-sm text-dim">
          Titles {backRoles} by {person.name} are listed on{' '}
          <a className={TEXT_LINK} href={href.person(person.id)}>the first page</a>.
        </p>
      ) : null}

      {authoredTotal === 0 && narratedTotal === 0 && translatedTotal === 0 ? (
        <p className="rounded-xl border border-edge bg-surface px-6 py-12 text-center text-sm text-dim">
          No works are linked to this person yet.
        </p>
      ) : null}

      <ImproveRecord kind="person" id={person.id} />
    </div>
  )
}

export default function PersonDetail() {
  const id = useEntitySlug('person')
  const embedded = useEmbeddedEntity<Person>(id)
  // The recording-credit page (?page=N), read once. A later page shows none of
  // the credit lists, only their totals, so without an embedded payload it asks
  // for the smallest window rather than PERSON_PAGE_MAX of each list.
  const [page] = useState(() => cataloguePage(window.location.search))
  const fetchPerson = useCallback(
    (slug: string, signal: AbortSignal) => (page > 1 ? getPersonPage(slug, { limit: 1 }, signal) : getPerson(slug, signal)),
    [page]
  )
  const state = useEntity<Person>(id, fetchPerson, embedded)
  if (state.status === 'loading') return <DetailSpinner />
  if (state.status === 'error') return <DetailError notFound={state.notFound} kind="person" />
  return <Loaded person={state.data} hydrated={embedded !== null} page={page} />
}
