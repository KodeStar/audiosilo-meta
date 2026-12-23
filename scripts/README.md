# scripts

Operator scripts for maintainer-run data operations. Nothing here runs in CI or
in the served application - these are the steps a maintainer performs by hand,
recorded so they are reproducible and reviewable.

## people-descriptions - gather and write people's descriptions

`evidence.py`, `context.py`, `write.py`, `names.py`, `dates.py` and `known.py` are the steps between
`metapersondesc list` and `metapersondesc apply`. [PEOPLE-DESCRIPTIONS.md](../PEOPLE-DESCRIPTIONS.md)
has the commands in order. Read it first: `write.py`, `names.py` and `known.py` spend a Claude allowance.
`portrait-agent-prompt.md` is for an agent that writes the descriptions while it makes portraits.

## libex-export-rows.sql - dump to importable rows

`libex-export-rows.sql` is the validated query that turns a libex
(libexdb.com) database dump into the NDJSON row shape
`metaimport libex` parses. It emits one JSON object per line with only the
factual columns the importer reads; the dump's description, summary, rating and
copyright columns are never selected. It excludes AI-narrated rows (see below)
and everything that is not a book (it keeps `content_delivery_type`
`SinglePartBook` and `MultiPartBook`, so podcasts, periodicals, parts, bundles
and series containers are out), and it orders by `sku_group` so the per-region
editions of one title come out adjacent - the importer folds those into one
recording through its same-narrator ASIN merge.

Authors, narrators, genres and series come from their join tables as JSON
arrays. Chapters come from `tracks`, whose `chapters` column is an **object
wrapping the list** (`{"chapters": [...]}`) - the query unwraps it with
`->'chapters'`, because the importer type-asserts an array and silently reads
"no chapters" from anything else. `books.isbn` is deliberately not exported: it
is sometimes the print edition's ISBN, and `recording.isbn` is a hard dedup key.

### AI narrations are excluded twice, from THIS source

A synthetic voice is not a person, and naming one in a credit list mints a
person record for a text-to-speech engine. That is the harm, and from the bulk
mirror the answer is to drop the row: 145,558 rows of the dump credit an AI
voice, and seeding them would make one synthetic record the most prolific
narrator in the catalogue off nobody's attestation.

A user's OWN library is the other tier and takes the other answer - the book is
admitted, and the credit folds onto one canonical "Virtual Voice" record
(`internal/importer/synthetic.go`). Nothing in this file changes for that: the
bulk export keeps both filters exactly as described below.

libex has an `is_vvab` ("virtual voice")
flag that looks like the filter for this, and the query still applies it, **but
it does not work**: measured over the full 1.13M-row dump, 145,558 books credit
an AI voice and `is_vvab` is `false` on 145,550 of them. The evidence lives in
the narrator credit.

So the query also filters on the credit itself, using an evidence-driven list of
the forms the dump actually contains ("Virtual Voice" and its Spanish, French,
Italian and German siblings; Audible's "AI Voice *persona*" family; trailing
markers like "(Voz de IA)" and "(AI)"). Any one AI credit disqualifies the row.
That removes ~145,550 rows from a full export.

The same three shapes are implemented in `internal/importer/libex.go`
(`aiNarratorNames` / `aiNarratorPrefix` / `aiNarratorMarkers`), which refuses
the same rows at parse time for every `metaimport libex` mode - so a dump
exported without this filter, or one an older copy of this script produced, is
still safe. **The two lists must be kept in step**; each file's comment says so.
The refusals are reported as one aggregated warning line per run. The parse
layer is libex-only, which is what keeps the two tiers apart: the same credit
reaching the importer from a user's library export folds instead of refusing.

### Unidentifiable credits are excluded too

The second credit-side refusal: a row is refused whole
when **any** of its author or narrator credits names someone this catalogue
cannot identify. A person's identity here is their slug, and `Slugify` keeps only
ASCII letters and digits (accented Latin folds onto its base letter), so a name
written entirely in Korean, Cyrillic, Chinese, Japanese, Greek or Arabic slugs
away to nothing and falls back to the shared catch-all `person` record. On a bulk
seed that fallback would make one record the credited author or narrator of
thousands of unrelated books - a falsehood, where an absent book is merely a gap.
Measured over the 142,550-row seed selection: 2,075 rows (1.5%), 417 distinct
names. It reverses cheaply - when `Slugify` learns to transliterate, the refused
rows re-import from the same dump.

This one has **no SQL twin**: the rule is Unicode folding in Go, not a name list,
and re-spelling it in SQL would be a second implementation free to disagree with
the first. The whole-row refusal is also deliberately **libex-only** - the
OpenAudible, Libation and `audiosilo-books` importers read a *user's own*
library, where refusing their book to keep a shared database tidy would be the
wrong trade. Like the AI refusals, the libex refusals are reported as one
aggregated warning line per run (naming both the rows and the offending
credits). The library importers never credit the catch-all either: the book is
imported with that credit left off and listed under `credits not recorded`
(reason `unsluggable`), and a book left with no individual author or no
narrator is skipped.

### Collective and placeholder credits

A credit that names no individual is classified by **what it states**, never by
the language it states it in, into exactly four buckets. Only one of them is
refused:

1. **Collective statements** - "a full cast performed this", "several
   contributors wrote this". True, and true in every language: *Full Cast*, *a
   full cast*, *ensemble cast*, *diverse Sprecher*, *elenco*, *distribution
   complète*; *Various*, *Various Authors*, *Autori Vari*, *divers auteurs*,
   *varios narradores*, *Diverse*; *Anonymous*, *anónimo*, *anonyme*;
   *Uncredited*. These **import**, folded onto one canonical record per
   statement (`full-cast`, `various`, `anonymous`, `uncredited`).
2. **Unknown-identity statements** - "who this was is not known": *Unknown*,
   the bibliographic *N.N.* (nomen nescio), *auteur inconnu*, *narratore
   sconosciuto*, *autor desconocido*. These **import**, folded onto `unknown`.
   It is deliberately a different record from `anonymous`: anonymity is a
   choice, an unknown identity is a gap.
3. **Booking placeholders** - the retailer's scheduling artifact, naming nobody
   at all: *to be announced*, *to be confirmed*, *tbd*, *tba*, *tbc*, *n/a*.
   These are **refused**, whole-row, in both the query and the importer -
   except a placeholder *narrator* on a **preorder** (a release date after the
   run day), which the importer leaves off: the book is catalogued with no
   narrators until a listing names them. The dump-to-rows query still drops
   every placeholder row, so such a preorder reaches the importer from the
   live service or the sync bot.
4. **Branded ensembles** - a named troupe (*The Colonial Radio Players*,
   *Museum Audiobooks cast*, *Das Schauspiel-Ensemble vom Landestheater
   Detmold*, *Linguistics Team*). A real group with a real name, so it keeps
   its own person record and nothing folds it.

**One list, one rule.** The fold lives in one table,
`internal/importer/collective.go`, applied at one place - the tail of the shared
credit cleaning, so authors, narrators and role credits all pass through it and
every importer inherits it, not just libex. Matching is the **whole cleaned
name**, exactly, case- and accent-insensitively: never a pattern and never a
substring, which is what keeps bucket 4 (and the people named Cast, Castle,
Sorvari) intact. Every entry is measured over the full dump and pinned by a
test.

The SQL query's placeholder filter is the twin of bucket 3 **only**. It
deliberately has no twin for buckets 1 and 2: those rows are wanted, and
dropping them at export time would lose books that import perfectly well. An
export produced by an older copy of the query refused some of them; that is
harmless - the bound only loosened, and re-exporting picks them up.

## The import posture (read this first)

This project is **not a mirror** of a retailer database. Per
[LICENSING.md](../LICENSING.md) and [GOVERNANCE.md](../GOVERNANCE.md), libex is a
bounded source: we import **curated tranches** that complete series the
catalogue already tracks, each one maintainer-reviewed before it lands. The
selection step below is what makes that bound mechanical instead of a matter of
discipline, and its report is what a reviewer reads. A run that would import
"everything" is not a tranche - re-scope it.

## The operator flow

### 1. Restore the dump

The dump arrives in Postgres 16 custom format. Restore it into a scratch
database - a disposable container keeps it off any real server:

```sh
docker run -d --name libex-scratch -e POSTGRES_PASSWORD=scratch -p 55432:5432 postgres:16
createdb -h localhost -p 55432 -U postgres libex
pg_restore -h localhost -p 55432 -U postgres -d libex --no-owner --no-privileges libex.dump
```

### 2. Export the rows

```sh
psql -h localhost -p 55432 -U postgres -d libex -tA -f scripts/libex-export-rows.sql > full.ndjson
```

`-tA` is load-bearing: tuples-only, unaligned, so each line is exactly one JSON
object and nothing else.

Check psql's exit status before going any further (`echo $?`, or run it under
`set -e`). The redirect creates `full.ndjson` whether the query succeeded or
not, so a connection dropped halfway through leaves a short file that looks
perfectly importable - and the selection step reads it as the whole dump.

The row count is roughly 918k on the current dump: 1.06M books minus the ~145k
AI-narrated ones the credit filter drops (see "AI narrations are excluded
twice"). If your export is nearer 1.06M, the credit filter did not run - your
copy of the query is out of date. Nothing breaks either way, because
`metaimport libex` refuses those rows again at parse time and says so in one
aggregated warning line, but the export is the cheaper place to lose them.

### 3. Select a tranche

```sh
go run ./cmd/metaimport libex-select full.ndjson --data data -o subset.ndjson [--max-per-series N] \
  [--attach-editions] [--refusals refusals.ndjson] [--attachments attachments.ndjson]
```

This writes no records. It keeps only rows that genuinely complete a series
already in the catalogue: the ASIN must not already be recorded, the language
and marketplace must both map, the credits must pass both credit-side refusals
above (a row the import will refuse must not be selected - it would promise a
completion the tranche cannot deliver, and would claim the series slot ahead of
an importable sibling), and the row must claim a usable series position
that nothing else already holds. A position an earlier row of the same run
claimed would import as a work stranded outside its series, so the later row is
refused. A position the CATALOGUE already fills is refused too - unless
`--attach-editions` is given and the row is another edition of the work there
(the importer's identity machinery resolves it to exactly that work, and no
title veto applies): such a row is kept for attachment and listed by
`--attachments`, and `metaimport libex --attach-editions` then imports it as
another recording of that work, or another ASIN on one, never as a second work.
Do not pass `--reported` here: it also keeps a row stating no series, under
the language, marketplace and credit refusals alone, which is for the sync bot's
reported-ASIN lane (a few ASINs read one at a time, under GOVERNANCE.md's bound)
and over a full export would select nearly every series-less row.
**Every** series claim the import would act on - every claim stating a
usable position - must resolve to a catalogued series, not just the first one
that does: the import places the new work in all of them and creates any series
the catalogue does not already hold, so a row claiming one known series and one
unknown one is refused as `another claimed series is not in the catalogue`. A
series the row names is only one it may JOIN: a same-named series of other
authors is refused as `catalogue series belongs to other authors`, and one whose
derived language (the strict majority of its members' languages) is known and
not the row's as `catalogue series is in another language` (code
`series-other-language`) - an Italian edition does not complete the Spanish
series, it would found its own. The selected rows are re-emitted verbatim as
NDJSON. Then read the report:
rows read and selected, the projected new works (counted per title, so the
per-region sibling rows of one title count once), the per-series breakdown, and
the exclusion counts - one per rule, adding up with the selected rows to every
row read. `--refusals` lists every refused row by ASIN with its rule's stable
code (internal/importer/refusalcodes.go), for a caller that acts on them. `--max-per-series` caps the new works taken from any
one series, in series-position order, so a runaway franchise stays reviewable;
whatever it cut is printed. `--date` (default today, UTC) is the run day the
preorder-estimate rule reads (internal/importer/estimate.go: a row whose release
date is later than the day it was captured - its `updatedAt` when it carries
one, else this date - is a preorder listing whose runtime is an estimate),
exactly as the import's own `--date` does; give both the same day.

If the report describes a tranche that is too large or too broad to review,
tighten it (a smaller cap, or a catalogue with fewer stub series) and select
again. The report is the artifact a reviewer signs off on.

### 4. Dry-run the import

```sh
go run ./cmd/metaimport libex subset.ndjson --data data --dry-run
```

Read the plan and the warnings before anything is written.

### 5. Import in tranches

```sh
go run ./cmd/metaimport libex subset.ndjson --data data
```

Split a large subset into several files and land them as separate reviewable
PRs rather than one unreadable diff. After each run: `go run ./cmd/metacheck
--profile core` and `go run ./cmd/metafmt --check --profile core`.

`--conflicts` (step 6) is wired here too and can point at the same file, but
expect this pass to leave it empty: the create path reaches the contradiction
guard only through the ASIN-dedup attestation, which is a user-library behaviour
a libex run never performs. Same reason as step 7.

### 6. Backfill the records we already have

The selection deliberately excludes rows whose ASIN is already in the catalogue,
because those are enrichment fodder rather than new imports. Backfill them from
the full export:

```sh
go run ./cmd/metaimport libex full.ndjson --data data --enrich --conflicts conflicts.ndjson
```

`--conflicts` is the **conflict worklist**, and this is the pass that produces
most of it. A row whose runtime or release date disagrees with the record its
ASIN matched is refused whole (the disagreement is the run's own evidence that
the ASIN sits on a different production), and without the flag that refusal is
one warning line in a run that prints hundreds of thousands. With it, each
refusal also appends one NDJSON row naming both values and the record they
disagree about:

```json
{"run":"enrich","asin":"B0ABCDEFGH","work":"<work-slug>","recording":"<recording-id>","field":"runtime_min","recorded":81,"stated":492,"source_type":"libex-import","detected_at":"2026-08-02"}
```

The run is unchanged by the flag - same warnings, same counters, same writes -
so it is safe to add to a real wave, and `--dry-run --conflicts <path>` surveys
a dump's disagreements without touching data. Read the worklist AFTER the wave:
most rows are the mirror describing another edition, but a large `recorded` /
`stated` gap on a runtime is how a genuinely WRONG recorded value surfaces. The
81-vs-492 figures above are a real case that was found by hand: the recording
was stored at 81 minutes while the dump and the recording's own chapter table
both said 492. Sort by the gap, check a handful against the source, and fix the
records through the ordinary correction path.

The file is APPENDED to, so several runs accumulate one worklist, and a run
killed part-way keeps every conflict it had already found.

### 7. Pick up the alternate narrations

The steps so far only ever add books the catalogue does not have. A **second
narration of a book it already holds** falls through every one of them: its ASIN
matches nothing, so step 6 ignores it; it fills no free series position, so step
3 excludes it; and the plain create path would mint a duplicate work rather than
a sibling recording. That is why the catalogue could hold Harry Potter and the
Chamber of Secrets with only the Stephen Fry narration while the Jim Dale one
and the full-cast edition sat in the export, unreachable.

The recordings-only pass is the step that picks them up:

```sh
go run ./cmd/metaimport libex full.ndjson --data data --recordings-only --dry-run
go run ./cmd/metaimport libex full.ndjson --data data --recordings-only --conflicts conflicts.ndjson
```

`--conflicts` is accepted here too, and pointing it at the SAME file as step 6
is the intended use: the worklist is appended to and every row names the pass
that found it (`"run":"recordings-only"`), so one file holds the wave's whole
disagreement list. Expect it to stay empty in this pass, though: the
contradiction guard is reached here only through the ASIN-dedup attestation,
which is a user-library behaviour a libex run never performs. The mode is wired
for it so a worklist is never silently missing a pass, not because this pass is
expected to fill one.

It is bounded by **this** catalogue, like the enrichment pass. Each row is
resolved to a work already here by its cleaned title and its exact author set;
if it resolves, the row becomes a new recording under that work (or its ASIN
merges into a matching sibling recording, which is how a regional re-release
attaches to the narration that already exists). If it does not resolve, the row
is counted and dropped - the mode **never creates a work and never touches a
series file**.

Read the two skip buckets on the summary line:

- *skipped (already present)* - the ASIN is catalogued; nothing to do.
- *skipped (work not in the catalogue)* - the expected outcome for most rows.
  The run names a few examples in one aggregated warning; skim them. They should
  be books we genuinely do not hold, plus the things that are deliberately not
  the work at all: excerpts, trivia and companion titles, "making of" episodes.
  A row you recognize as a book we DO hold means the title matching missed it -
  worth a look before you dismiss it.

Run it after step 6 so the two passes do not compete for the same rows, and land
its diff as its own reviewable PR: the recordings it adds are mostly high-profile
alternate narrations, which is exactly the diff a reviewer can sanity-check by
eye.

**Memory.** The libex parse layer streams the file: each row is decoded,
parsed and dropped, so what the parse holds is the compact record of each
accepted row (about 1.4GB for the 915k-row dump, against 7.4GB when it held the
file and every decoded row). The rest of the peak is planning's - the loaded
catalogue plus the batch censuses, which read EVERY accepted row by design so no
row's credits or series depend on which rows came with it - and measured over
the full dump against the current catalogue a `--recordings-only` dry run peaks
at about 10GB RSS (a create dry run about 15.5GB). Run the full dump on a machine
with that headroom. Do not split the input to save memory: the catalogue's share
does not shrink with the chunk, and each chunk would be judged against a smaller
batch census than the whole dump gives it.

### 8. Clean up

Drop the scratch container and the exported rows when you are done; neither the
dump nor `full.ndjson` belongs in the repo.

```sh
docker rm -f libex-scratch
```

## libex-fill - automatic cover/chapter enrichment

`metaimport libex-fill` is the automatic counterpart to `libex --enrich`. Rather
than being handed rows, it works out which recordings need filling, fetches just
those ASINs from the live libex service, and feeds them through the ordinary
enrichment pass.

```sh
go run ./cmd/metaimport libex-fill --data data [--works a,b] [--limit N] [--dry-run]
```

It selects recordings that carry an ASIN but have **no cover URL, no chapter
list, or both**, and by default covers only the **user-library tier**
(audiosilo-books / Libation / OpenAudible / hand submissions). That bound is
where the gap is: measured over the tree, audiosilo-books records are 32%
without a cover and 100% without chapters, because a personal library export
states neither, while libex-seeded records are 0.1% without a cover. Filling
covers across the whole catalogue would be ~136,000 lookups against a free
public service to fix about 130 records. `--all-tiers` lifts the bound.

Records are read from libex's mirrored copy (`/db/book/{asin}`) first and its
live Audible fetch (`/book/{asin}`) second - the mirror is cheap and covers most
of the catalogue, and the live path serves the recent releases the mirror has
not caught up with. Rows are projected down to exactly the shape
`libex-export-rows.sql` emits, so a fetched row is indistinguishable from a dump
row and goes through the same parse and enrichment path with no special case:
same fill-absent rule, same runtime/date contradiction guard, same
`libex-import` provenance.

A lookup that misses or fails is counted, never fatal - a partial fill is better
than none, and the gap is simply left for the next run.

`.github/workflows/intake.yml` runs it after an import-form contribution, which
is what keeps a newly contributed library from landing with placeholder covers.


## metaremediate - the GraphicAudio part-product repair

`cmd/metaremediate` is a **one-off** repair, `metamigrate`'s sibling: a
user-library import seeded the catalogue with GraphicAudio's multi-part
dramatized adaptations as separate works ("The Blood Mirror (2 of 2)
[Dramatized Adaptation]", "Oathbringer (3 of 6)"). Those are Audible PRODUCTS,
not books: one book is one work, and the parts had also taken the book's numeric
slot in its series, which is where the plain text edition belongs.

The default is a dry run that writes nothing and prints the whole plan, which is
what a maintainer reviews:

```sh
go run ./cmd/metaremediate --data data -v
```

### The complete-set rows (optional, but do it)

Audible sells a whole-book product alongside the parts ("Black Prism [Dramatized
Adaptation]", ASIN B09FRBS927). Feeding those rows in is what lets a newly
minted work carry a real product title, identifier, length and chapter list
instead of a title derived from the parts. Without them the merge still
completes; it just states less.

The rows are exported with the **committed** query, so every exclusion in it
still applies (AI credits, junk credits, placeholders). The only change is an
allowlist join, made mechanically:

```sh
# 1. The allowlist: every GraphicAudio row that is NOT itself a part product.
psql -h localhost -p 55432 -U postgres -d libex <<'SQL'
DROP TABLE IF EXISTS remediate_asins;
CREATE TABLE remediate_asins(asin varchar(12) PRIMARY KEY);
INSERT INTO remediate_asins(asin)
SELECT b.asin FROM books b
WHERE b.publisher ILIKE '%graphic%audio%'
  AND b.title !~ '[(,][[:space:]]*(Part[[:space:]]+|Vol\.[[:space:]]*)?[0-9]+[[:space:]]+of[[:space:]]+[0-9]+'
  AND b.content_delivery_type IN ('SinglePartBook','MultiPartBook');
SQL

# 2. The export, through the committed query plus one join.
sed 's/^FROM books b$/FROM books b JOIN remediate_asins f ON f.asin = b.asin/' \
  scripts/libex-export-rows.sql > /tmp/rows-allowlisted.sql
psql -h localhost -p 55432 -U postgres -d libex -tA -f /tmp/rows-allowlisted.sql > complete-sets.ndjson
```

The same two steps produce the PLAIN-edition rows in step 3 below: only the
allowlist's contents change.

### The order the steps go in

The tool never invents a work. Where the catalogue holds no plain text edition
for a book, its plain series slot keeps the merged dramatization - so the plain
works have to be IMPORTED BEFORE the repair is applied, or those slots stay
wrong until somebody runs it again. The dry run is what tells you which books
those are.

```sh
# 1. What is missing? The dry run lists every book with no plain edition.
go run ./cmd/metaremediate --data data --complete-sets complete-sets.ndjson -v

# 2. Import those plain editions, author-matched (see the caution below), with
#    the ordinary create path - never hand-composed.
go run ./cmd/metaimport libex plain-editions.ndjson --data data

# 3. Apply the repair. One pass now does the merge AND the series swap.
go run ./cmd/metaremediate --data data --complete-sets complete-sets.ndjson --write

# 4. The gate.
go run ./cmd/metafmt --write --profile core && go run ./cmd/metacheck --profile core
# The REAL artifact composes both repositories; -data alone builds the core half only.
go run ./cmd/metabuild -data data --community ../audiosilo-meta-community/data \
  -o /tmp/meta.sqlite   # outside the repo; never committed
```

A second `--write` is a no-op: the tool is idempotent, and running it twice is a
cheap way to prove the tree settled.

**Author-match the plain rows.** A title alone is not a book - the dump holds an
S. J. Lewis "Hunting Party" as well as Elizabeth Moon's. Build the plain-edition
allowlist by matching the dump's authors against the catalogue's author set for
that book, take precision over recall, and report what you skipped.

### What it refuses

Everything the tool cannot resolve is left exactly as it was and printed under
`refusals`, by category. On the live tree they are: a book whose parts are
recorded under two author sets (one of them is a narrator credited as an
author); a part carrying more than one recording (so which production it belongs
to is not stated); a merged slug another work already holds; a book with more
than one candidate plain edition; and any series whose repair would put two
works on one position. Each is a maintainer's call, not a rule to relax.

## genrepaths - derive the genre table's by_path half

`internal/importer/audiblegenres.json` maps Audible categories onto the genre
vocabulary in three tables. `by_asin` (browse-node id) and `by_name` (display
name) are hand-authored decisions. `by_path` is **derived**, never
hand-authored, and `scripts/genrepaths` is what derives it.

`by_path` exists for sources that state a category as a LADDER of names instead
of a node id - OpenAudible's `genre` field, `"Romance:Contemporary"` - whose leaf
name alone cannot say what the node would ("Contemporary", "Historical" and
"Military" all mean something else under Romance). The importer resolves a
ladder level as `by_path[region][path]`, else `by_path["us"][path]`, else
`by_name[leaf]`, with `region` the row's own marketplace. The generator walks
every marketplace's taxonomy and writes an entry exactly where that chain would
answer differently from the path's NODE in that marketplace. The entry holds the
node's ID, which the importer resolves like any node (`by_asin`, else `by_name`
of the leaf), so re-pinning a node in `by_asin` reaches every path naming it
with no regeneration; a node that resolves to nothing stops the lookup (a
suppression, so an English path the US pins cannot override a marketplace whose
own node is unmapped). US is derived first, because every other marketplace
falls back to it. The marketplace list, the path key and a node's answer are the
importer's own (`importer.Marketplaces`, `importer.GenrePathKey`,
`importer.ResolveGenreNode`), and a marketplace with no taxonomy file is an
error.

**Inputs:**

- libex's category taxonomy for each marketplace,
  `GET https://libexdb.com/categories?region=<us|uk|ca|au|in|de|fr|es|it|jp|br>` -
  one JSON tree of `{id, name, children}` per marketplace, saved as
  `<region>.json` in one directory (`-fetch` downloads them, one paced request
  at a time);
- the table's own `by_asin` and `by_name`, read from the file it rewrites.

**Outputs:** the `by_path` half of the table (the other two halves are rewritten
byte-for-byte as they were), and `internal/importer/testdata/genrepaths.json`,
the verification file: for each marketplace, the node each checked path names
(every path whose node `by_asin` pins, every path any `by_path` carries, every
root, and every path under a children's root). `TestGenrePathsMatchTheirNodes`
re-checks each of them against its node and
`TestChildrensPathsAvoidAdultAdviceGenres` runs the children's rule over them,
so **a `by_asin` or `by_name` edit that changes what some path must answer fails
the importer tests until this is re-run**.

```sh
go run ./scripts/genrepaths -categories /tmp/genre-taxonomies -fetch   # first time: download, then derive
go run ./scripts/genrepaths -categories /tmp/genre-taxonomies          # after a by_asin/by_name edit
go test ./internal/importer/ -run 'Genre|Childrens'
```

A same-path conflict inside one marketplace (two nodes, one spelling) is printed
to stderr, and the first node in the taxonomy's own order is kept.

The generator also derives two keys from the table's hand-curated `format` list
(the FORMAT nodes - Audio Performances & Dramatizations and its children, the
Radio and Film & TV leaves, in every marketplace; see
`internal/importer/audiblegenres.go`) and its hand-curated `format_fiction_only`
subset (the Radio and Film & TV leaves, a format only beside a fiction genre of
the table's `genre_kinds`), through `importer.DeriveFormatTree`, in the shape
the format rule consumes: `format_tree`, every node of every root subtree that
holds a format node mapped to its format flags and its transitively closed
ancestors, and `format_paths`, every path of those subtrees per
marketplace mapped to its node (for a ladder claim). Those paths join the
verification file, so `TestFormatTreeMatchesGenrePaths` - which re-derives both
keys from it - fails until the generator is re-run after a `format` edit, and
`TestFormatNodesArePinned` holds the list itself to the format paths it states
per marketplace.

### Regenerate catalogued works' genres

`metaimport libex --regenerate-genres` re-derives the `genres` of catalogued
works from the libex rows of their own recordings, under the current mapping
table (format rule included) and the recording vote (see
`internal/importer/regenerate.go` and LICENSING.md's trust-tier rule 5). It
needs the rows of EVERY catalogued ASIN - a recording with an ASIN but no row
makes its work add-only - so export them all in one file. The list is too long
for a `-v` command-line argument, so set the variable on the script's stdin:

```sh
rg --files data/works -g '*.json' | xargs jq -r '
  .entries[] | .recordings[]? | .asin[]?.asin' | LC_ALL=C sort -u > /tmp/all-asins.txt

{ printf '\\set asins %s\n' "'$(paste -sd, /tmp/all-asins.txt)'"; cat scripts/libex-export-rows.sql; } |
  docker exec -i libex-pg psql -X -U postgres -d libex -tA -v ON_ERROR_STOP=1 > /tmp/all-rows.ndjson

go run ./cmd/metaimport libex /tmp/all-rows.ndjson --regenerate-genres \
  --rows-as-of 2026-07-29 --dry-run --genre-changes /tmp/genre-changes.ndjson
# Review the worklist (one {"work","removed","added","mode"} line per work), then
# repeat without --dry-run.
```

It touches no field but `genres`, creates nothing and stamps no source, so the
data pull request is genres only, and a second run over the same rows is a
no-op. A row that contradicts its recording's runtime casts no vote (a release
date may differ - a regional re-release has its own), and the summary notes how
many.

**`--rows-as-of` is required: set it to the dump's snapshot date.** The
regeneration never judges a record with evidence older than the record, so a
work whose newest provenance (its `added_at`, every recording's, every
`sources[].imported_at`) is later than that day is left as it is and counted.
Provenance dates are IMPORT dates, so the snapshot date also holds back every
work imported from this same dump after the snapshot: over the 2026-07-29 dump
it holds back 138,009 works (the August waves and every enrichment batch since).
A later day is safe only if EVERY import up to it used rows no newer than the
export - check the data history first. For the 2026-07-29 dump the sync bot's
first live-row import was 2026-09-21, so 2026-09-20 holds back 10,690 works and
judges the August waves too, but earlier live lookups exist (the 2026-08-09
live-libex gap fill, the chapter live-lookup batches), which is why the snapshot
date is the default: a day after any import of newer rows lets those works be
trimmed of genres the newer rows stated.

### Regenerate LibriVox works' genres

`metaimport librivox import --regenerate-genres` is the same regeneration over a
LibriVox snapshot, matched by project id: how a change to the LibriVox genre
table (`pkg/model/librivox.go`, `model.LibrivoxGenres`) reaches the works the
tranches already wrote. Run it over the whole snapshot (`--ids 1-`) so every
recording of a work casts its vote:

```sh
go run ./cmd/metaimport librivox import --from ~/dev/librivox-snapshot --ids 1- \
  --regenerate-genres --rows-as-of 2026-10-30 --dry-run --genre-changes /tmp/lv-genre-changes.ndjson
```

A work that also holds a libex (ASIN-carrying) recording is only added to, as
is one a user-library source contributed to. `--rows-as-of` is the LAST day a
LibriVox tranche was imported from that snapshot (the 2026-10-27 snapshot was
imported through 2026-10-30), not the fetch day: every provenance stamp up to it
came from the same rows. Run it over the snapshot with the OLD table first
(a binary built from the base commit): the works it changes there are not the
table's doing - a work whose projects landed in different tranches stores the
first tranche's vote, and a libex work a project attached to never took
LibriVox's genres - so a table change's data commit reviews the two worklists
side by side.

### Relocate cross-language recordings

`metaimport libex --relocate` moves a recording filed under a work in another
language, using rows for that recording's ASINs. Generate the ASIN list directly
from the pack tree (requires `rg`, `jq`, and `sort`):

```sh
rg --files data/works -g '*.json' | xargs jq -r '
  .entries[] | .language as $work_language | .recordings[]? |
  select((.language | split("-")[0]) != ($work_language | split("-")[0])) |
  .asin[]?.asin' | LC_ALL=C sort -u > /tmp/xrec-asins.txt

docker exec -i libex-pg psql -X -U postgres -d libex -tA \
  -v ON_ERROR_STOP=1 -v asins="$(paste -sd, /tmp/xrec-asins.txt)" \
  < scripts/libex-export-rows.sql > /tmp/xrec-rows.ndjson

go run ./cmd/metaimport libex /tmp/xrec-rows.ndjson --relocate \
  --dry-run --skipped /tmp/relocate-skipped.ndjson
# Review the notes and refusals, then repeat without --dry-run.
```

The optional `asins` variable (psql >= 10) makes `libex-export-rows.sql`
export only those ASINs, without its content or credit filters: **every copy is language evidence**,
including a copy the importer refuses at parse time. The list names recordings
the catalogue already holds, so an unfiltered row can supply facts only for a
recording that was admitted before; a copy refused at parse (an AI or
unidentifiable credit) refuses its recording as `relocate-row-unusable`. Supply all ASINs together;
do not split a recording's rows across runs. No matching input row means no action.

Every supplied row naming a recording must state the same known language as
that recording; its work must have a different primary language subtag and keep
at least one recording in its own language. The shared `pkg/check` narration
profile vetoes contradictory narrator evidence, excluding the originating work.
Unknown or mixed evidence does not veto. First the create guard's normalized
identity probe is asked in the recording's language with the row's author sets.
Exactly one same-language match other than the old work is the destination;
two or more refuse with `relocate-ambiguous-home` and sorted `candidates` in the
`--skipped` row. Collection, stated-volume contradiction and serial-suffix
vetoes still exclude matches. No match falls through to ordinary language-gated
work resolution and creation, including the slug chain, credit cleaning and
genre mapping. Rows resolving to different destinations are
refused together. No translation link is inferred.

Recordings move raw, retaining chapters, cover, `added_at`, identifiers and old
sources, with the run's libex provenance appended. A recording-id collision gets
the ordinary numbered slug. A same-narrator sibling with compatible runtime and
abridgement absorbs identifiers and sources, fills absent fields from the mover,
and keeps the longer chapter list (ties keep the sibling's); each discarded field
and value is named in a note. Series claims have `--existing-series-only`
semantics. A claimed slot on a catalogued series deriving the recording's
language is re-pointed from the old work when `SameSlot` agrees. Other memberships
and the old work's other fields stay unchanged.

`--relocate`, `--enrich` and `--recordings-only` are mutually exclusive;
`--attach-editions` is create-only. The summary counts moved recordings separately
as `relocated-to-existing`, `relocated-to-new-work` (including destinations
created earlier in this run), or `merged-into-sibling`, plus memberships
re-pointed and recording refusals by code. `--skipped` remains an atomic NDJSON
worklist of `{"asin","reason"}` rows; a `relocate-ambiguous-home` row also
carries `candidates` (omitted from every other row, so a create run's worklist is
unchanged). In relocation it deliberately includes
already-catalogued ASINs: those are the records needing review. Its new stable
codes are `relocate-rows-language`, `relocate-recording-language`,
`relocate-work-language`, `relocate-no-home-recording`,
`relocate-narration-contradicts`, `relocate-destination-conflict` and
`relocate-row-unusable`, plus `relocate-ambiguous-home`; ordinary create admission
codes also apply.
The worklist counts input copies; the refusal summary counts recordings.
A second run moves nothing already relocated and repeats any outstanding refusals.
Every real run validates the written tree through `pkg/check`.
