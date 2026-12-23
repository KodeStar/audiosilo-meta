// Typed client for the audiosilo-meta API (the Go server behind
// meta.audiosilo.app). The server serves this built site same-origin, so the
// base URL defaults to "" (relative /api/... requests). For local development
// against a separate API process, set PUBLIC_API_BASE (see site/README.md).
//
// Every shipped island imports from HERE - never fetch() an endpoint inline, so
// the wire shapes live in one auditable place (mirrors the workspace's
// hand-mirrored contract rule).

// Type-only, and deliberately one-way: entity-url is a leaf (it imports
// nothing), so naming its WorkGuide union here keeps the two spellings of "which
// guide pages exist" - the one that BUILDS a guide URL and the one that READS
// one back - a single definition, with no cycle.
import type { WorkGuide } from './entity-url'
import { LANG_PARAM, languageName, toParam } from './languages'

const RAW_BASE = import.meta.env.PUBLIC_API_BASE ?? ''
// Trim a trailing slash so `${BASE}/api/...` never doubles up.
export const API_BASE = RAW_BASE.replace(/\/$/, '')

// --- Wire shapes ----------------------------------------------------------

export interface PersonRef {
  id: string
  name: string
}

export interface SeriesRef {
  id: string
  name: string
  position?: string
  /** Set only when this series is a VARIANT reading order (chronological,
      recommended) of another series: that primary series' slug. Absent for the
      series itself, and on a response from a metaserve serving an artifact older
      than schema_version 7. */
  ordering_of?: string
}

/** The reading orders a series' positions can state, in the schema's own order.
    Mirrors the schema's `$defs/series_ordering` enum (pkg/model SeriesOrderings);
    api.test.ts pins the two equal, as the Go side pins the OpenAPI spec's copy. */
export const SERIES_ORDERINGS = ['publication', 'chronological', 'recommended'] as const

/** The reading order a series' positions state. */
export type SeriesOrdering = (typeof SERIES_ORDERINGS)[number]

/** The compact card shape returned by search, latest, and person/series lists. */
export interface WorkCard {
  id: string
  title: string
  authors: PersonRef[]
  /** The work's BCP 47 language tag ("en", "fr"). The API always sends it -
      every work states one - but it is optional here for the same reason
      release_date is: a response from a metaserve that predates the field, or
      an embedded payload cached before it, carries none. It is what lets a list tell a work from its translations:
      a card in a language outside the reader's own wears a language chip
      (lib/languages.ts needsBadge). */
  language?: string
  series?: SeriesRef | null
  /** The EARLIEST release date across the work's recordings, at whatever
      precision the source stated (`YYYY`, `YYYY-MM`, `YYYY-MM-DD`). Omitted by
      the API when no recording states one, and absent altogether on a response
      from a metaserve that predates the field - so every reader treats it as
      optional. A date in the FUTURE is a catalogued preorder (see
      lib/watchlist.ts), not an error. */
  release_date?: string
  cover_url?: string | null
  added_at?: string | null
  narrators?: PersonRef[]
}

export interface Stats {
  works: number
  recordings: number
  people: number
  series: number
  total_runtime_min: number
  total_chapters: number
  built_at: string
  /** Works per language, most works first. Absent before schema_version 7. */
  languages?: LanguageCount[]
}

export interface LanguageCount {
  /** A BCP 47 tag, exactly as the works carry it. */
  language: string
  works: number
}

/** A work hit COMPOSES the card rather than restating it (the server's
    workResult embeds workCard the same way), so a field the card gains reaches
    the search type too. */
export type SearchResult =
  | ({ kind: 'work' } & WorkCard & { narrators: PersonRef[] })
  | { kind: 'person'; id: string; name: string }
  | {
      kind: 'series'
      id: string
      name: string
      works: number
      /** The series' DERIVED primary language subtag. Absent on a tie (the
          members split evenly), and on a response from a metaserve that
          predates the field. */
      language?: string
      /** What the series IS, so same-named series can be told apart on a list
          (lib/series-relation.ts): the reading order it states, and - on a
          VARIANT ordering only - the primary series' slug and name. Absent on a
          response from a metaserve serving an artifact older than
          schema_version 7, or one that predates the fields. */
      ordering?: SeriesOrdering
      ordering_of?: string
      ordering_of_name?: string
      /** The series this one translates (the series page's own shape). */
      translation_of?: SeriesTranslation[]
    }

export interface SearchResponse {
  results: SearchResult[]
}

export interface AsinRef {
  region: string
  asin: string
}

/** A non-affiliate route to a retailer (pkg/query/purchase_links.go): an
    Audible marketplace URL from a region-scoped ASIN, a Libro.fm URL from a
    checksum-valid recording ISBN-13, a LibriVox catalogue page, or a store
    product page the recording states (Audiobook Guild, GraphicAudio:
    pkg/query/storelinks.go, whose `id` is that URL). `availability` is always "unknown" by
    design - whether a retailer currently sells the recording is volatile, and
    the catalogue only holds the durable identifier - so nothing renders it and
    no surface claims a book is on sale.

    `retailer` stays a plain string rather than a union: the server may derive a
    third retailer without the site being rebuilt, and an unknown value must
    render as itself rather than disappear. */
export interface PurchaseLink {
  retailer: string
  id: string
  region?: string
  url: string
  availability: string
  /** Present only when true: a recording free to listen to (LibriVox). */
  free?: boolean
}

/** Facts stated for one production; absent fields remain unknown. */
export interface RecordingSummary {
  id: string
  narrators: PersonRef[]
  language?: string
  abridgement?: 'abridged' | 'unabridged'
  runtime_min?: number
  release_date?: string
  publisher?: string
  chapter_count?: number
}

export interface Recording extends RecordingSummary {
  /** Legacy compatibility: only true proves abridgement on older responses. */
  abridged?: boolean
  asin?: AsinRef[]
  isbn?: string[]
  /** Absent on an older cached response or an embedded payload from a metaserve
      that predates the field, which renders no links rather than an empty block. */
  purchase_links?: PurchaseLink[]
  cover_url?: string | null
}

/** Cross-references to other open databases (the data model's work xrefs).
    All optional - rendered only when present. */
export interface WorkXrefs {
  wikidata?: string
  openlibrary?: string
  goodreads?: string
}

/** A spoiler position on a work's own (edition-independent) timeline.
    chapter is the logical book chapter; 0 = front matter / prior-book knowledge. */
export interface Position {
  chapter: number
}

/** A community-authored, spoiler-tagged character entry (the CC BY-SA layer). */
export interface Character {
  id: string
  name: string
  aliases?: string[]
  role?: 'protagonist' | 'antagonist' | 'supporting' | 'minor'
  reveal: Position
  description?: string
  xref?: { wikidata?: string; goodreads?: string }
}

/** A position-keyed "story so far" recap. through = safe once that chapter is done. */
export interface Recap {
  through: Position
  scope?: 'book' | 'series'
  text: string
}

/** A work's whole-book recap summary (the CC BY-SA layer). in_short is the whole
    book in one paragraph, with the ending included; ending is a plain statement
    of how the book closes. Both fields are optional and are FULL spoilers -
    distinct from the position-gated chaptered recaps above. */
export interface RecapSummary {
  in_short?: string
  ending?: string
}

export interface Work {
  id: string
  title: string
  subtitle?: string
  authors: PersonRef[]
  language?: string
  first_published?: string
  description?: string
  /** Genre slugs from the project's own normalized vocabulary; absent when unknown. */
  genres?: string[]
  series?: SeriesRef[]
  /** The work(s) this one translates, and the works translating it - stated
      links only, in work id order. Both absent when none (or before
      schema_version 7). */
  translation_of?: WorkTranslation[]
  translations?: WorkTranslation[]
  recordings: Recording[]
  /** Print ISBNs attached to the work itself (not a recording). */
  isbn?: string[]
  xrefs?: WorkXrefs
  /** Community-authored expressive layer (CC BY-SA); absent on most works. */
  characters?: Character[]
  recaps?: Recap[]
  /** Whole-book recap summary (CC BY-SA); absent on most works. */
  recap_summary?: RecapSummary
  /** The community's spoiler-free description (CC BY-SA); absent on most works.
      Distinct from `description` above, which is the CC0 record's own field -
      the two are separate keys because they carry different licences. */
  community_description?: CommunityDescription
  position_scale?: { length: number; unit: string; partial?: boolean }
}

/** The other end of a work's translation link. */
export interface WorkTranslation {
  id: string
  title: string
  language: string
}

/** A community-written, spoiler-free description of a work: what a stranger reads
    before deciding to listen. Unlike a recap it is gated by no position, and
    unlike `recap_summary.in_short` it never states the ending. */
export interface CommunityDescription {
  text: string
  license?: string
}

export interface Chapter {
  title: string
  start_ms: number
  length_ms: number
}

export interface ChaptersResponse {
  chapters: Chapter[]
}

/** A person plus a PAGE of each credit list. The *_total fields are the unpaged
    counts: a prolific narrator (or a corporate credit like "Full Cast") has more
    credits than one response carries, so counts come from the totals and the
    lists are what is shown. */
/** One credit on a recording: which recording of which work. */
export interface RecordingCredit {
  work: WorkCard
  recording_id: string
}

/** The portrait styles, the keys of a person's `portraits`, in their fixed
    order (the API's and the artifact's; the first is the one a page prefers).
    Mirrors person.schema.json's `portraits` properties; api.test.ts pins the two. */
export const PORTRAIT_STYLES = ['flat', 'painted', 'engraved'] as const

/** A portrait style. */
export type PortraitStyle = (typeof PORTRAIT_STYLES)[number]

/** fanart.tv portrait URLs, one per stated style. The URL is a reference: the
    image is hosted and licensed by fanart.tv, not part of the CC0 data. */
export type PersonPortraits = Partial<Record<PortraitStyle, string>>

export interface Person {
  id: string
  name: string
  sort_name?: string
  /** Who the person is, in the project's own words: plain text, one paragraph.
      Absent when the record has none. */
  description?: string
  /** Absent when the person has none, and on an artifact older than
      schema_version 15. */
  portraits?: PersonPortraits
  authored: WorkCard[]
  narrated: RecordingCredit[]
  authored_total: number
  narrated_total: number
  /** Additional bounded page embedded by metaserve on person HTML routes. */
  recording_credits?: PersonRecordings
  /** The recordings that credit this person as their own translator (a
      LibriVox project's translator, credited on the recording rather than the
      work). Absent when there are none, and on an artifact older than
      schema_version 9; a translator a work credits is in `authored` already. */
  translated?: RecordingCredit[]
  translated_total?: number
  limit: number
  offset: number
}

/** One work's place in a series: its position string ("1", "2.5", "1-3.5") and
    the work's card. Named because the series page, the watching page and the
    watchlist's classifier all pass it around. */
export interface SeriesEntry {
  position: string
  work: WorkCard
}

export interface Series {
  id: string
  name: string
  /** DERIVED from the members: the primary language subtag more of them state
      than any other (a plurality, not necessarily over half); absent on a tie. */
  language?: string
  ordering?: SeriesOrdering
  /** Set only on a variant ordering: the primary series' slug. */
  ordering_of?: string
  authors: PersonRef[]
  works: SeriesEntry[]
  works_total: number
  limit: number
  offset: number
  /** Additional bounded page embedded by metaserve on series HTML routes. */
  listening_guide?: SeriesListeningGuide
  translation_of?: SeriesTranslation[]
  translations?: SeriesTranslation[]
  /** The whole ordering family - the primary first, then its variants by id -
      served identically on the primary and on every variant. Absent when the
      series has no variant ordering. Every languages field here is absent before
      schema_version 7. */
  orderings?: SeriesOrderingRef[]
}

/** One bounded work row in the series listening guide. Alternatives are capped,
    so recordings_total may exceed recordings.length. */
export interface ListeningGuideEntry extends SeriesEntry {
  recordings_total: number
  recordings: RecordingSummary[]
  recordings_limit: number
}

export interface SeriesListeningGuide extends Omit<Series, 'works' | 'listening_guide'> {
  entries: ListeningGuideEntry[]
}

export interface PersonRecording {
  work: WorkCard
  recording: RecordingSummary
  series: { id: string; name: string; position: string }[]
}

export interface PersonRecordings {
  recordings: PersonRecording[]
  total: number
  limit: number
  offset: number
}

/** The other end of a series' translation link. */
export interface SeriesTranslation {
  id: string
  name: string
  language?: string
}

/** One member of a series' ordering family. */
export interface SeriesOrderingRef {
  id: string
  name: string
  ordering?: SeriesOrdering
}

export interface LookupResponse {
  work: WorkCard
  recording_id: string
}

// --- Coverage (the contribute page's "what needs work" feed) --------------

/** A dimension of the community expressive layer a work can be missing.
    `description` is the spoiler-free paragraph; it has no guided builder (it
    arrives as a hand-authored PR on the community repository), so it appears in
    `missing` and as a filter but offers no build CTA. */
export type CoverageDimension = 'characters' | 'recaps' | 'recap_summary' | 'description'

/** Catalogue-wide totals. The three sidecar counts are OMITTED when the artifact
    cannot report them (an older build); a real 0 still serializes. Consumers
    distinguish "omitted" (render as unknown) from a genuine 0. */
export interface CoverageTotals {
  works: number
  with_characters?: number
  with_recaps?: number
  with_recap_summary?: number
  with_descriptions?: number
}

/** One work row in the coverage browser. `missing` lists whichever dimensions
    the work still lacks (empty for a fully-covered work in a "has X" view). */
export interface CoverageWork {
  id: string
  title: string
  authors: PersonRef[]
  series?: SeriesRef | null
  /** The work's language tag. Absent on a response from a metaserve that
      predates the field. */
  language?: string
  missing: CoverageDimension[]
}

/** A series with gaps in its catalogued volumes (positions present vs missing
    integer positions). */
export interface CoverageSeriesGap {
  id: string
  name: string
  present: string[]
  missing_positions: number[]
}

/** The /coverage band payload: catalogue-wide totals only. The heavy lists are
    their own paginated endpoints, so this stays tiny no matter how large the
    catalogue grows. Browser availability degrades through the totals (an omitted
    sidecar count) and, per filter, through `available` on CoverageWorksResponse. */
export interface CoverageResponse {
  totals: CoverageTotals
}

/** Which slice of the catalogue the coverage browser lists: works missing at
    least one dimension, or works that HAVE a given dimension. */
export type CoverageFilter =
  | 'missing'
  | 'has_characters'
  | 'has_recaps'
  | 'has_recap_summary'
  | 'has_description'

/** One page of /coverage/works. `total` is the unpaged count (drives the
    pager); `available` is false when the filter's dimension is not evaluable at
    the current artifact schema version (then `works` is empty). */
export interface CoverageWorksResponse {
  works: CoverageWork[]
  total: number
  limit: number
  offset: number
  available: boolean
}

/** One page of /coverage/series-gaps. `total` is the unpaged, post-search
    count. */
export interface SeriesGapsResponse {
  gaps: CoverageSeriesGap[]
  total: number
  limit: number
  offset: number
}

// --- Fetch helpers --------------------------------------------------------

/** Thrown for any non-OK response so callers can distinguish 404 from failure. */
export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, {
    signal,
    headers: { Accept: 'application/json' },
  })
  if (!res.ok) {
    throw new ApiError(res.status, `Request failed: ${res.status}`)
  }
  return (await res.json()) as T
}

export function getStats(signal?: AbortSignal): Promise<Stats> {
  return getJSON<Stats>('/api/v1/stats', signal)
}

let statsShared: Promise<Stats> | null = null

/** `/stats`, fetched at most once per page whichever island asks first (the
    homepage stats band, the language selector, the suggestion prompt). It takes
    no abort signal - the request is shared, so one caller unmounting must not
    cancel it for the rest; a caller that goes away just stops listening. A
    failure is not memoized, so a later call retries. */
export function getStatsShared(): Promise<Stats> {
  if (!statsShared) {
    statsShared = getStats().catch((err: unknown) => {
      statsShared = null
      throw err
    })
  }
  return statsShared
}

/** Set `lang` on a request's parameters when a filter is given, and leave it
    off otherwise - so an unfiltered request is byte for byte the request it
    always was. The fetchers take the filter as an EXPLICIT argument and never
    read the reader's stored preference themselves: some callers (the import
    sweep in resolve-books.ts) must search the whole catalogue whatever the
    reader prefers, and a default read from storage would filter them silently. */
function setLang(params: URLSearchParams, lang?: readonly string[]): void {
  const value = lang ? toParam(lang) : ''
  if (value) params.set(LANG_PARAM, value)
}

export function search(
  q: string,
  limit = 20,
  signal?: AbortSignal,
  lang?: readonly string[]
): Promise<SearchResponse> {
  const params = new URLSearchParams({ q, limit: String(limit) })
  setLang(params, lang)
  return getJSON<SearchResponse>(`/api/v1/search?${params.toString()}`, signal)
}

export function getLatestWorks(
  limit = 12,
  signal?: AbortSignal,
  lang?: readonly string[]
): Promise<{ works: WorkCard[] }> {
  const params = new URLSearchParams({ limit: String(limit) })
  setLang(params, lang)
  return getJSON<{ works: WorkCard[] }>(
    `/api/v1/works/latest?${params.toString()}`,
    signal
  )
}

export function getWork(id: string, signal?: AbortSignal): Promise<Work> {
  return getJSON<Work>(`/api/v1/works/${encodeURIComponent(id)}`, signal)
}

export function getChapters(
  workId: string,
  recordingId: string,
  signal?: AbortSignal
): Promise<ChaptersResponse> {
  return getJSON<ChaptersResponse>(
    `/api/v1/works/${encodeURIComponent(workId)}/recordings/${encodeURIComponent(
      recordingId
    )}/chapters`,
    signal
  )
}

/** The largest page /api/v1/people/{id} will serve (its clamp). The person page
    asks for it outright: one request covers all but the handful of corporate
    credits, and those are labelled as truncated rather than silently cut. */
export const PERSON_PAGE_MAX = 500

export function getPerson(id: string, signal?: AbortSignal): Promise<Person> {
  return getPersonPage(id, {}, signal)
}

/** One page of a person's credit lists. The window is the API's own (limit is
    clamped to PERSON_PAGE_MAX server-side), and the response reports
    authored_total/narrated_total, so a caller that needs the WHOLE list can page
    on offset until it has them all - see collectAuthoredWorks in import-parse.ts,
    which is what keeps the import diff from proposing a duplicate work that sits
    past the first page of a prolific author's shelf. */
export function getPersonPage(
  id: string,
  opts: { limit?: number; offset?: number } = {},
  signal?: AbortSignal
): Promise<Person> {
  const params = new URLSearchParams({ limit: String(opts.limit ?? PERSON_PAGE_MAX) })
  if (opts.offset) params.set('offset', String(opts.offset))
  return getJSON<Person>(
    `/api/v1/people/${encodeURIComponent(id)}?${params.toString()}`,
    signal
  )
}

export function getSeries(id: string, signal?: AbortSignal): Promise<Series> {
  return getJSON<Series>(`/api/v1/series/${encodeURIComponent(id)}`, signal)
}

export function getSeriesPage(
  id: string,
  opts: { limit?: number; offset?: number } = {},
  signal?: AbortSignal
): Promise<Series> {
  const params = new URLSearchParams({ limit: String(opts.limit ?? 50), offset: String(opts.offset ?? 0) })
  return getJSON<Series>(`/api/v1/series/${encodeURIComponent(id)}?${params}`, signal)
}

/** Bounded candidate recordings for only one page of series works. */
export function getSeriesListeningGuide(
  id: string,
  opts: { limit?: number; offset?: number } = {},
  signal?: AbortSignal
): Promise<SeriesListeningGuide> {
  const params = new URLSearchParams({ limit: String(opts.limit ?? 50), offset: String(opts.offset ?? 0) })
  return getJSON<SeriesListeningGuide>(`/api/v1/series/${encodeURIComponent(id)}/listening-guide?${params}`, signal)
}

/** Narration credits preserve separate productions of the same work. */
export function getPersonRecordings(
  id: string,
  opts: { limit?: number; offset?: number; series?: string; lang?: string } = {},
  signal?: AbortSignal
): Promise<PersonRecordings> {
  const params = new URLSearchParams({ limit: String(opts.limit ?? 50), offset: String(opts.offset ?? 0) })
  if (opts.series) params.set('series', opts.series)
  if (opts.lang) params.set('lang', opts.lang)
  return getJSON<PersonRecordings>(`/api/v1/people/${encodeURIComponent(id)}/recordings?${params}`, signal)
}

/** The contribution coverage band: catalogue-wide totals + list availability. */
export function getCoverage(signal?: AbortSignal): Promise<CoverageResponse> {
  return getJSON<CoverageResponse>('/api/v1/coverage', signal)
}

/** One page of the coverage browser: works filtered by expressive-layer status,
    optionally narrowed by a title/author query and by language, paginated. */
export function getCoverageWorks(
  opts: {
    filter: CoverageFilter
    q?: string
    limit?: number
    offset?: number
    lang?: readonly string[]
  },
  signal?: AbortSignal
): Promise<CoverageWorksResponse> {
  const params = new URLSearchParams({ filter: opts.filter })
  if (opts.q) params.set('q', opts.q)
  if (opts.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts.offset) params.set('offset', String(opts.offset))
  setLang(params, opts.lang)
  return getJSON<CoverageWorksResponse>(`/api/v1/coverage/works?${params.toString()}`, signal)
}

/** One page of series with gaps in their catalogued volumes, optionally narrowed
    by a series-name query. */
export function getSeriesGaps(
  opts: { q?: string; limit?: number; offset?: number } = {},
  signal?: AbortSignal
): Promise<SeriesGapsResponse> {
  const params = new URLSearchParams()
  if (opts.q) params.set('q', opts.q)
  if (opts.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts.offset) params.set('offset', String(opts.offset))
  const qs = params.toString()
  return getJSON<SeriesGapsResponse>(
    `/api/v1/coverage/series-gaps${qs ? `?${qs}` : ''}`,
    signal
  )
}

/** Exact ASIN/ISBN lookup. Returns null on a 404 (no exact match). */
export async function lookup(
  kind: 'asin' | 'isbn',
  value: string,
  signal?: AbortSignal
): Promise<LookupResponse | null> {
  try {
    const params = new URLSearchParams({ [kind]: value })
    return await getJSON<LookupResponse>(
      `/api/v1/lookup?${params.toString()}`,
      signal
    )
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null
    throw err
  }
}

// --- Formatting + href helpers (shared by every card/detail view) ---------

/**
 * Today in YYYY-MM-DD. Read at CALL time (never at module scope) so a module
 * that stamps a provenance date stays safe to import during the static build -
 * the date belongs to the reader's browser session, not to the build machine.
 * Shared by every "reviewed/retrieved <date>" line (github-prefill, libex-map).
 */
export function today(): string {
  return new Date().toISOString().slice(0, 10)
}

/** "16h 36m" / "45m" from a runtime in minutes. */
export function formatRuntime(min?: number): string | null {
  if (!min || min <= 0) return null
  const h = Math.floor(min / 60)
  const m = Math.round(min % 60)
  if (h === 0) return `${m}m`
  if (m === 0) return `${h}h`
  return `${h}h ${m}m`
}

/** "mm:ss" or "h:mm:ss" from a millisecond offset (chapter start). */
export function formatOffset(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

/** A human year from an ISO-ish date string ("2021-05-04" -> "2021"). */
export function formatYear(date?: string | null): string | null {
  if (!date) return null
  const m = /^(\d{4})/.exec(date)
  return m ? m[1] : date
}

/** A readable language name from a BCP-47 code ("en" -> "English"), falling
    back to the raw value when it is not a valid code (older data may already
    carry a display name). lib/languages.ts languageName is the one
    implementation; this is its nullable spelling. */
export function formatLanguage(code?: string | null): string | null {
  return code ? languageName(code) : null
}

/** "Ann Leckie, Jane Doe" - the comma join used wherever a people list
    (authors/narrators) renders as plain text rather than links. */
export function personNames(people: { name: string }[]): string {
  return people.map((p) => p.name).join(', ')
}

// The detail pages live at PATH routes, which metaserve renders server-side (a
// real crawlable page, with the island hydrating over it). The query-parameter
// URLs these replaced - /work?id=x - 301 onto them and stay live forever, so
// every link ever shared keeps working; the built shells stay in dist as the
// fallback those redirects and `yarn dev` land on.
export const href = {
  work: (id: string) => `/works/${encodeURIComponent(id)}`,
  person: (id: string) => `/people/${encodeURIComponent(id)}`,
  series: (id: string, page = 1) => `/series/${encodeURIComponent(id)}${page > 1 ? `?page=${page}` : ''}`,
  personRecordings: (id: string, page = 1) => `/people/${encodeURIComponent(id)}${page > 1 ? `?page=${page}` : ''}#recording-credits`,
  recording: (workId: string, recordingId: string) =>
    `/works/${encodeURIComponent(workId)}#recording-${encodeURIComponent(recordingId)}`,
  chapters: (workId: string, recordingId: string, page = 1) =>
    `/works/${encodeURIComponent(workId)}/recordings/${encodeURIComponent(recordingId)}/chapters${page > 1 ? `?page=${page}` : ''}`,
  /** A work's community-guide sub-page (the crawlable story-so-far recap or
      character guide). metaserve serves it only for a work that carries that
      sidecar, so link to it from the presence of the member, never blind. */
  workGuide: (id: string, guide: WorkGuide) => `/works/${encodeURIComponent(id)}/${guide}`,
  /** The guided sidecar builder, primed for one work and one dimension. */
  build: (id: string, kind: 'characters' | 'recaps') =>
    `/build?work=${encodeURIComponent(id)}&kind=${kind}`,
}

/** Detect a bare ASIN (Audible product code): 10 chars, starts with B0. */
export function looksLikeAsin(q: string): boolean {
  return /^B0[A-Za-z0-9]{8}$/.test(q.trim())
}

/** Detect an ISBN-10 or ISBN-13 (hyphens/spaces allowed). */
export function looksLikeIsbn(q: string): boolean {
  const digits = q.replace(/[\s-]/g, '')
  return /^(\d{9}[\dXx]|\d{13})$/.test(digits)
}

/** Normalised ISBN (strip separators) for the lookup query. */
export function normaliseIsbn(q: string): string {
  return q.replace(/[\s-]/g, '')
}
