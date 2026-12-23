# Licensing

audiosilo-meta separates **code** from **data**, and licenses each on its own
terms. Read this before contributing - by opening a pull request or an issue-form
submission you agree to the terms below.

## At a glance

| What | Licence | Notes |
|---|---|---|
| Code (tooling, schemas, CI, future server) | **AGPL-3.0-only** | See [`LICENSE`](LICENSE). Matches audiosilo-server. |
| Data - factual core | **CC0-1.0** (public domain dedication) | The works, recordings, people, and series. Every such record carries `license: "CC0-1.0"`. |
| Data - derived layer | **CC BY-SA 4.0** | Community-authored characters, recaps and work descriptions, and any Fandom / LibraryThing CK derived content. Kept in a **separate repository**, [KodeStar/audiosilo-meta-community](https://github.com/KodeStar/audiosilo-meta-community), as the `data/works-community/` pack family (each entry a work's `characters`, `recaps` and `description` members), so the boundary is a repository boundary as well as a schema-enforced one. |
| Publisher blurbs, cover art, person portraits | **Not accepted** | Referenced, never copied. Covers and fanart.tv portraits are URLs only (the image's licence is its host's); descriptions must be community-written. |

## Why two data licences

The factual metadata this project exists to collect - titles, authors,
narrators, series order, runtimes, chapter titles and timestamps, identifiers -
is not copyrightable (facts are free under Feist v. Rural). Dedicating it to the
public domain with **CC0-1.0** removes all friction: anyone can build on the data
without attribution obligations, and downstream forks stay maximally open.

The **CC BY-SA 4.0** layer covers *derived, expressive* content -
community-authored character descriptions, recaps and the spoiler-free work
description, and anything derived from
Fandom wikis or LibraryThing Common Knowledge (both CC BY-SA 3.0 at source; see
"The 4.0 upgrade" below for why that still flows in).
Share-alike is desirable there: it keeps derivative works open. This layer lives
in the `data/works-community/` pack family, where each entry holds one work's
`characters`, `recaps` and `description` members - so the CC0 core is never contaminated by
share-alike obligations. An entry may also state a `position_scale`, the ruler those
positions are numbered on: community data about the sidecars with no `license` field
of its own, in this layer by where it sits, and unable to make an entry alone. The
boundary is **enforced structurally by the schema**, not by convention: a core
record (work/recording/person/series) can only carry `CC0-1.0`, and a sidecar can
only carry `CC-BY-SA-4.0` - the `license` enum differs between them, and
`metacheck` rejects any record that crosses the line.

### The licence split is now a REPOSITORY split (2026-08-21)

Since the community-repo cutover the CC BY-SA layer does not live here at all: it
is [KodeStar/audiosilo-meta-community](https://github.com/KodeStar/audiosilo-meta-community),
its own repository, under its own `LICENSE` (CC BY-SA 4.0), with its own issue
forms, its own intake bot and its own review bar. **This repository is CC0 data
plus AGPL code and holds no share-alike content at all**, which is a claim a
downstream consumer can now check by looking at the repository rather than by
reading a schema.

Nothing about the model changed with it: the same PACK-SPEC layout, the same
schemas, the same `license` enum, the same tooling (the community repo runs this
repo's `metacheck`/`metafmt`/`metaissue` under the `community` tree profile). Two
consequences worth stating:

- **The two halves are one database.** The release artifact is composed from both
  checkouts by `metabuild -data data --community <dir>` in this repo's
  `release.yml`, so `meta.sqlite` carries the CC BY-SA layer exactly as before -
  and an artifact therefore mixes the two licences, which is why the per-record
  `license` field stays the authoritative statement for any consumer that
  redistributes.
- **A leftover here is a red check.** Core CI runs `--profile core`, under which
  a `data/works-community/` directory in this repository is an unrecognized
  location rather than a family, so share-alike content cannot quietly return.

Authoring the layer is documented in that repository's
[AUTHORING.md](https://github.com/KodeStar/audiosilo-meta-community/blob/main/AUTHORING.md),
which moved with it - as did EXTRACTION.md and EXTRACTION-AUDIO.md. This
repository keeps one-paragraph stubs at those three paths pointing there, and no
copy of the text: a guide that walked a contributor into adding a file under
`data/works-community/` here would be walking them into a red check.

## The 4.0 upgrade (2026-08-21)

The community layer was **CC BY-SA 3.0** until 2026-08-21, when every entry was
relicensed to **CC BY-SA 4.0** in one change. Every sidecar in the tree at that
point had been authored in-house, so there was no third-party 3.0 content to
carry forward: the schema enum was *replaced* rather than widened, and there is
no dual-licensed period to reason about.

Why upgrade:

- **The original reason for 3.0 survives it.** Fandom and LibraryThing Common
  Knowledge are BY-SA 3.0 at source, and 3.0's ShareAlike clause permits
  licensing an adaptation under a later version of the licence. Our posture is
  derived, own-words content and never verbatim mirroring, so 3.0 sources still
  flow into a 4.0 project.
- **The reverse never held.** 4.0 content cannot flow into a 3.0 project, and
  Wikipedia has been BY-SA 4.0 since 2023. Staying on 3.0 would have foreclosed
  every 4.0 source permanently.
- **4.0 explicitly licenses sui generis database rights** - directly relevant to
  a project that *is* a database, and to the EU/UK right discussed under
  "Imports bring facts only" below. It also adds the 30-day cure provision and
  is one international instrument rather than ported jurisdiction variants.

A contribution made before the upgrade is covered by it because the contributor
and the maintainer were the same person; from 2026-08-21 the contribution
checkbox on the characters/recaps issue forms names 4.0. Those two forms now live
in the community repository (see above), so the paragraph below is about a
submission made there.

A submission whose attachment was authored against the old instructions
therefore fails validation with a bare value-mismatch message
naming the `license` field - and the fix is mechanical: change the one value to
`"CC-BY-SA-4.0"` and nothing else about the file needs to move.

## The CC0 core

The factual core - works, recordings, people, and series - is dedicated to the
public domain under
[CC0-1.0](https://creativecommons.org/publicdomain/zero/1.0/). This covers:

- Works: title, subtitle, authors, language, first-published year, series
  membership, contributor credits (who translated, edited or illustrated the
  book - a role someone held is a fact about the book, stated by a source and
  never inferred), and genre labels drawn from the project's own controlled
  vocabulary (see "Genres" below).
- Recordings: narrators, abridged flag, runtime, release date, publisher name,
  region-scoped ASINs, ISBNs, chapter titles and timestamps, cover URL.
- People: author and narrator names, their identifiers, and the entity kind
  (individual / group / publisher / synthetic) when someone has classified the
  record - or, for `synthetic`, when the credit itself said so.
  A person's `description` is ours too: a short text written in a contributor's
  own words from facts on a page about them, never a publisher's or agency's
  biography ([PEOPLE-DESCRIPTIONS.md](PEOPLE-DESCRIPTIONS.md)).
  A person's portrait URLs are references, not images (see "Referenced, never
  copied" below).
- Series: names and the ordered list of member works (with string positions such
  as `"2.5"`).
- Identifiers and cross-references of every kind.

**Your submission is a CC0 dedication.** When you contribute a record (by pull
request or issue form) you dedicate that contribution to the public domain under
CC0-1.0, and you confirm you have the right to do so. The pull-request and
issue-form templates carry an explicit confirmation checkbox; ticking it is the
lightweight contributor agreement for this project. Do not submit data you are
not free to dedicate this way.

## Referenced, never copied

These categories of copyrighted expression are deliberately kept **out** of the
repository:

- **Cover art** is stored as a URL (`cover_url`) pointing at the publisher's or
  retailer's own hosting. The repository never contains image files. This keeps
  the repo text-only and avoids redistributing copyrighted artwork.
- **Person portraits** are stored as URLs (a person's `portraits`, one per
  style) pointing at illustrations hosted by
  [fanart.tv](https://fanart.tv). The URL is a reference and travels with the
  CC0 record; the image itself is **not** part of the CC0 data and is not
  licensed by this project - its licence is set by fanart.tv, and anyone
  displaying it follows fanart.tv's terms. The URLs are written only by
  `cmd/metaportraits` from fanart.tv's own feed, and a portrait fanart.tv
  removes is removed here by the next run. The text beside a portrait is not a
  reference but CC0 data, written to
  [PEOPLE-DESCRIPTIONS.md](PEOPLE-DESCRIPTIONS.md).
- **Publisher blurbs and marketing descriptions** are copyrighted and are not
  accepted. A book's or a person's description, if present, must be
  **community-written in the contributor's own words**. Pasting a publisher or
  retailer synopsis, or somebody's biography, will be rejected.

## Genres

A work may carry `genres`: labels from a **controlled vocabulary this project
owns** (the enum in `schema/common.schema.json`). The vocabulary is a flat,
retailer-neutral list maintained by schema change (so every addition is
maintainer-reviewed), and a genre label on a work is a community-assigned
classification dedicated to the public domain with the rest of the record.

What is deliberately **not** accepted is any retailer's genre *taxonomy*: the
category trees that stores curate (their node names, hierarchy, and typed
tags) are their editorial arrangement, and copying one wholesale is exactly the
"selection and arrangement" that compilation copyright and database rights
protect. Importers therefore never store a retailer's genre strings verbatim -
they map them onto our vocabulary in code, and anything that does not map is
dropped. (A LibriVox recording's own genre names are the one exception, kept on
the recording under the public-domain exception below; the work's genres are
still mapped.)

A retailer category that names a **format** rather than a subject - Audible's
"Audio Performances & Dramatizations" (with its Dramatizations and Storytelling
children), and the "Radio" and "Film & TV" leaves under "Entertainment &
Performing Arts", in every marketplace - says how a book was produced, not what
it is about. It contributes a genre only when nothing else the retailer states
about the same product maps to one: a full-cast radio dramatization of a crime
novel is a crime novel, while a radio panel show with no other category stays
in arts and entertainment. The same holds for the "Arts & Entertainment"
ancestors such a product lists only because of the format category. "Radio"
and "Film & TV" are a format only for FICTION: the same leaves file books ABOUT
radio, film and television ("Westworld and Philosophy"), so beside no fiction
genre they are the subject and keep arts and entertainment. Which genres count
as fiction is the project's own classification of its vocabulary.

## Imports bring facts only

The import path (OpenAudible `books.json`, Libation exports, per-title
Audible/Audnexus/Libex lookup at contribution time, and curated batch imports
from a cooperating catalogue) ingests **factual fields only** - title, ASIN,
narrator names, series order, runtime, chapter titles and timestamps,
contributor roles a source stated on a credit, and normalized genres per the
section above. Publisher marketing copy (the
`description` / `summary` fields), ratings, and cover images are copyrighted or
derived expression and are stripped, not imported.

Facts are free, but *bulk extraction from someone else's database* is not the
same act as recording a fact: the EU/UK sui generis database right protects a
catalogue against the extraction of a substantial part of it, whatever the
copyright status of the individual rows. The import posture is therefore
**bounded and auditable**, in four accepted shapes:

- **Per-title lookup at contribution time** - a contributor adds one book and a
  lookup fills in its facts.
- **Enrichment of records already here** - filling absent facts on catalogued
  works/recordings, matched by identifier, from a source whose operator permits
  it.
- **Curated batch imports** - bounded, human-reviewed tranches with a stated
  selection rationale (for example, completing series the catalogue already
  holds volumes of), landed as reviewable pull requests, never as an unbounded
  mirror. The one standing automation of this shape - the series-completion bot
  described in
  [GOVERNANCE.md](GOVERNANCE.md#series-completion-bot-audiosilo-meta-sync) - has
  its tranches reviewed by the automated verifier under that section's rules
  rather than by a person, and stays bounded the same way: from its feeds it
  fills free positions in series the catalogue already holds, attaches another
  edition of a volume already held only as a recording of that work, and may
  never add a series, so that pass is a completion pass and never a mirror. Its records carry the same typed
  `sources[]` provenance as every other import and retract with the source.
  Coming-soon (preorder) titles are imported with their **announced** release
  date - a fact the source states - and are corrected like any other fact when
  the announcement and reality part company.
- **Reported titles, read one at a time** - the same bot's reported-ASIN lane
  (the same GOVERNANCE.md section). It rests on its own reasoning, set out below,
  because the reasoning of the other three shapes does not reach it.

Wholesale mirroring of a third-party catalogue remains out of bounds, with the
one exception "The public-domain exception" below names. Every
imported record is stamped with a typed `sources[]` entry naming its origin, so
the retraction promise below covers an entire source at once - and so a record's
origin can be ranked, which is what "Trust tiers" below is about.

### Why the reported-ASIN lane is not a mirror

"Completing series we already hold" cannot justify this lane: a reported
standalone completes nothing. Nor is it a contribution-time lookup, since no
contributor stands behind the row and no person attests it, and it lands as a
bulk-mirror record like the rest of the bot's output. So it has to stand on what
it actually is:

- **The source does not choose what is taken.** The lane reads the one listing an
  ASIN names, because somebody reported that ASIN as missing here. It does not
  walk a retailer's catalogue, feed or categories, so what accumulates follows
  no selection or arrangement of the source's.
- **The amount is capped by rate.** At most 25 records per pull request, new works
  and attached editions counted together, and one pull request per 48 hours: about
  4,600 records a year however long the queue is. The libex export held for the
  seed (August 2026) has about 900,000 rows that pass the language, marketplace and
  credit refusals, which would take that lane about two centuries.
- **Facts only, and only real ones.** A record needs a retailer listing behind it,
  the import is the same facts-only path as every other, and AI-narrated listings
  and unusable credits are refused as they are everywhere.
- **It can be undone.** Records carry the typed `libex-import` provenance and
  retract with the source; rightsholders have the opt-out below; and the first
  user library to match a mirror-only record by ASIN takes it over, unless it
  contradicts the record's runtime or release date ("Trust tiers" below).

**What this reasoning does not claim.** The queue is anonymous and its counts are
unverified, so nothing proves that a reported book is in anyone's library, and a
determined reporter could steer the lane through any listings they choose. Demand
is why the lane exists and it decides what is read first; it is not what bounds
the lane. **The rate is what keeps this from being a mirror**, so raising it is a
change to this section first. The rate does not end the question either: the
EU/UK right also reaches repeated and systematic extraction of insubstantial
parts where that unreasonably harms the database's maker, and a small steady
rate is repeated. This project's position is that a capped trickle of bare facts
about individually named books, in public pull requests, with retraction and an
opt-out, is on the right side of that line. That is a good-faith judgement and
not legal advice, like the rest of this file; the lane's kill switch
(GOVERNANCE.md) is there for the day it proves wrong.

## The public-domain exception: LibriVox

[LibriVox](https://librivox.org) is the **one named exception** to "never an
unbounded mirror". The project mirrors LibriVox's whole catalogue, every
language, under source type `librivox`. The exception rests on two facts that
hold for LibriVox and for no catalogue we otherwise import from:

- **The recordings are in the public domain.** LibriVox volunteers release every
  recording into the public domain, and the texts they read are public-domain
  texts. There is no rightsholder whose market a catalogue of them could take
  from.
- **The catalogue states facts about them.** What we take is the factual record
  of each project - who wrote it, who read it, what it is called, how long each
  section runs and where the files are - which is what this database is.

The purpose is to carry load LibriVox's volunteer server cannot: its API now
caps and asks clients to slow down, and a full mirror is the only thing that
lets an application stop calling it. The mirror is fetched politely (`limit=100`,
five seconds between requests, a User-Agent naming meta.audiosilo.app and a
contact address, backing off on `429`/`5xx`), from a local snapshot that is never
committed. The backfill landed in reviewed tranches by project-id range; what
LibriVox has catalogued since is added daily by the series-completion bot's
LibriVox lane, with the same manners and under its own invariant
([GOVERNANCE.md](GOVERNANCE.md#the-librivox-lane)).

**Facts only.** A LibriVox record carries the title, the authors, the readers
(as narrators, and per section as each chapter's `readers`), the translators (as
`translator` credits on the recording, the project's own, and on a work the
import creates also as the work's credits), the language, the runtime, the sections
(as chapters, each with its `audio_url` and, where it differs from the position,
LibriVox's `section_number`), the genres mapped onto our vocabulary, the
LibriVox ids and the archive.org identifier and links. The project's own title
(`librivox_title`) and genre names (`librivox_genres`) are kept verbatim on the
recording as well, the one place a source's genre strings are stored: they are
LibriVox's statement about a public-domain recording under this exception, so
that the LibriVox-shaped feed can answer and filter exactly as LibriVox does.
They never become the work's `genres`, which stay this project's vocabulary
mapped in code, as for every other source (see "Genres"). It never carries the project `description`: it is often quoted from
Wikipedia ("Summary from Wikipedia"), so it is neither ours to relicense nor
CC0. The audio and the cover art stay on archive.org; we hold URLs.

**The exception names LibriVox only.** It is not a general licence to mirror
another catalogue, public-domain or otherwise: a second source would need its
own section here, argued on its own facts, before any tooling points at it.

## Store listings: a maintainer-named import

Some books are sold only by a store the identifier-derived links do not reach
(Audible by ASIN, Libro.fm by ISBN): today the Audiobook Guild and GraphicAudio
stores. A maintainer may import such a store's **public product listing** for a
book they name, under source type `store-listing` (`metaimport store`, from a
reviewed input file). It is a curated batch import in the sense above, bounded
more tightly:

- **Bounded to what a maintainer names.** Each listing is a book a maintainer
  chose and reviewed (for example, books a real library holds that the
  catalogue lacks), landed as a reviewable pull request. Nothing walks a store's
  catalogue, feed or categories, and the series-completion bot does not use this
  import.
- **Facts only.** Title, authors, narrators, series and position, runtime,
  release date, publisher, the store's page URL (kept on the recording's
  `links`, as the store states it) and a cover URL. Never the blurb, ratings,
  reviews, prices or the store's genre strings; the importer reads none of
  them, so a file that carries them stores nothing of them.
- **Through the ordinary rules.** The same identity, duplicate and person rules
  as every import; a listing of a production already catalogued adds its page
  to that recording rather than a second one, and changes none of its other
  facts (its series claims are placed as any row's). Records carry the `store-listing` provenance and
  retract with it, and they rank with the bulk mirror below: a user's own
  library or hand edit outranks them.

The store page is a route, not an availability claim: the API shows it as a
purchase link whose availability is `unknown`, like every other, and a dead link
is corrected as a data edit. A store that objects is handled under "Takedown and
rightsholder opt-out" below. Adding a store is a schema change (the `links` key
and its host check) and an edit to this section.

## Trust tiers and the user-overwrite rule

A bulk import is a starting point, not an answer. A record seeded from a
third-party mirror states real facts, but **nobody has attested it** - no person
has said "this is my book and these are its details". The project's aim is that
real users become the provenance over time, so the import rules rank sources and
let an attestation win.

The ordering, over the `sources[]` entry `type`:

| Tier | Source types | What it may do |
|---|---|---|
| **User library** | `user` (issue forms and hand edits), `openaudible-import`, `libation-import`, `audiosilo-books-import` (metascan folder scans, the site's `/import`) | May overwrite a bulk-mirror-only record |
| Reference | `audible-lookup`, `openlibrary`, `wikidata`, `inventaire`, `community`, anything unclassified | No overwrite authority; its presence also means a record is not mirror-only |
| **Bulk mirror** | `libex-import`, `librivox` (the public-domain exception above), `store-listing` (store listings above) | Overwritable by the tier above: a user hand edit outranks any of them |

The rule, applied at **record** granularity (not per field):

1. A record is **bulk-mirror-only** ("libex-only") when it has at least one
   source and *every* one of them is bulk-mirror tier.
2. When a user-library import matches such a record by ASIN, the facts the
   export **states** replace the recorded ones, and the run's source entry is
   appended. Facts the export does not state keep the mirror's values - silence
   is not an assertion. The record is now user-attested.
3. After that first attestation the ordinary rules resume, unchanged: the
   recorded value wins and a row that contradicts the record is refused whole.
   On the **create path** an already-catalogued book is a skip, and a skip stays
   a skip - a later user import does not backfill an attested record, even where
   a fact is absent from it, except that an unclaimed ISBN its row states is
   appended, since ISBNs are only ever added. Only **enrichment** (`metaimport ... --enrich`)
   fills what is absent. Where two users disagree on a fact the import rules
   *check* - a runtime more than 10% apart, or a release date that is not the
   same date at another precision - the **first writer's value stands** and the
   disagreement is flagged for a maintainer to adjudicate, never resolved by
   letting the later writer win. Disagreements on the other fields (publisher
   spelling, cover URL, chapter tables) are **not** detected: the recorded value
   simply stands, silently, so the first writer wins there too but nobody is
   told. Correcting one is what the "Correct data" form is for.
4. The safety guards hold in every tier: a runtime more than 10% apart, or a
   genuinely different release date, means the row describes a different
   production and is not applied at all. So does a row whose ASIN sits on a work it
   shares no author surname and no title word with: that ASIN names another book,
   so nothing of the row is written and it is reported. The release-date guard has one
   deliberate exception - the **ASIN merge**, where a user's regional re-release
   folds its ASIN into an existing recording. That match is inferred (same work,
   same narrators) and a regional edition legitimately carries its own date, so
   the date is not treated as a disagreement there - nor does it replace the
   recorded date; the runtime guard, which is what distinguishes a re-release
   from a different production, still decides whether the merge happens at all.
   A recorded date is only ever replaced by one that *extends* it (a full date
   over the year it starts with): a year-only export leaves a recorded full date
   alone, and another edition's date never moves it. A user row with **no ASIN**
   that meets a recording of the same work and narrators applies none of its facts,
   because nothing identifies the match. It adds its ISBN only to an already-attested
   recording, when that recording is the only candidate, the runtimes agree and the
   row's year does not predate the recording's by more than a year. It **never**
   adds one to a bulk-mirror-only recording: the source stamp would end that status
   on a match that identifies nothing, so the row is refused and reported
   (`isbn-not-attached: mirror-only`), and a later row with the ASIN attests the
   record and carries the ISBN then. No recording takes an ISBN a work holds as its
   print ISBN (`xref.isbn`), in either its ISBN-10 or ISBN-13 spelling. Identity
   is never rewritten by an import - a work's title and authors, a recording's
   narrators, and the ASIN/ISBN identifier sets are corrections (the "Correct
   data" form), not imports. `added_at` is a creation stamp, never a fact from
   an export.
5. **Genres are the one additive fact.** A user library states a book's genre
   as ONE category (OpenAudible's `genre` field is the book's primary Audible
   category), where the mirror states every category the retailer files the
   book under - a partial statement, not a replacement for the whole set. So a
   user-library row's mapped genres are **added** to the work's set, on a
   mirror-only work and an already-attested one alike, and never remove a
   genre. Nothing about rules 2-4 changes for any other field.

   A **mirror-only** genre set is not a union of every row the mirror holds:
   it is the **vote over the work's recordings**. Each recording (its regional
   ASINs together, as one publisher's one tagging) is one vote; with three or
   more recordings that state a genre, a genre is kept when at least two of
   them state it, and with fewer the recordings' genres are all kept. That is
   what the mirror's create path writes, what its enrichment writes into a
   work that had no genres, and what the genre regeneration (`metaimport libex
   --regenerate-genres`, and its LibriVox twin)
   re-derives for an existing work - and the regeneration may only
   TRIM a set no user-library source contributed to (a user-library source on
   the work or on any of its recordings counts), and only when every
   recording carrying an ASIN or a LibriVox project id was in the evidence
   (one carrying both is wholly in it for neither run alone). A set any user-library
   source contributed to is only ever added to, by the vote as by a user row.
   The regeneration appends no source: the genres are derived from rows the
   work already cites.

The intake bot applies the same rule, through the same code: a form submission
(Add a work, Add a recording) that names a bulk-mirror-only recording by ASIN
takes it over exactly as a library import's row would - rules 2 to 5 unchanged,
including the disagreement guard, which routes the submission to a maintainer
with nothing applied. So does a submission whose authors, narrators or language
differ from the record its ASIN names, or whose ISBN another recording carries:
a mistyped ASIN must not attest somebody else's book. A submission that meets such a record only by title, ISBN
or narrator set is not an ASIN match, so it goes to a maintainer rather than
being applied or closed as a duplicate; its message names the record's ASINs,
and adding the matching one to the issue turns it into a takeover.

**A known gap, accepted deliberately.** Provenance is per record, so "remove
everything the mirror gave us" cleanly deletes bulk-mirror-only records, but on
a *mixed* record we cannot tell which individual fields the mirror seeded.
Closing that would mean recording the filled field names in the source entry (or
per-field provenance); it is not done today, and the retraction promise below is
therefore whole-record for mixed records.

The same gap shapes what a retraction may *delete*. Once users have attested
part of a mirror tranche, a whole-record retraction of the mirror must keep the
records that attested works still depend on - in particular the **people**: a
credit resolves by slug, and a person record seeded by the mirror is reused by
later imports without ever being stamped by them, so it can still read as
bulk-mirror-only while attested works credit it. Deleting it would leave
dangling references. `metacheck` catches exactly that (an unresolvable author or
narrator id is a problem, not a warning), so a retraction sweep is run through
the validator before it is merged rather than trusted to the tier test alone.

## Provenance and retraction

Every entity carries a `sources[]` array recording where each fact came from
(`{type, ref?, imported_at?}`). This makes each record's provenance auditable and
means **any source can be retracted wholesale** if it later proves problematic -
we can find and remove every record derived from it.

## Takedown and rightsholder opt-out

If you are a rightsholder (author, narrator, publisher, or their agent) and
believe a record here infringes your rights, or you wish to opt a title out,
contact **kode@audiosilo.app**.

The process:

1. **Identify.** Tell us the specific records (paths, slugs, or ASINs/ISBNs) and
   the basis of the request.
2. **Review.** We acknowledge the request and review it. Because the core is
   factual data (not copyrightable), many requests will not have a legal basis -
   but we operate a good-faith opt-out channel regardless, and we honour valid
   DMCA-style notices.
3. **Dispute window.** Where a request is contested (for example, a contributor
   asserts a fact is uncopyrightable and independently sourced), there is a short
   window for the parties to respond before a final decision.
4. **Removal.** Valid requests result in the affected records being removed from
   `data/` and from the next SQLite release artifact. Because provenance is
   tracked, we can also retract an entire source.

This is a good-faith policy for a young project, not legal advice. It will be
formalised as the project matures.
