// Package build compiles a validated Catalog into a read-only SQLite artifact
// (see SchemaVersion) with an FTS5 search index and covering indexes for ASIN
// and ISBN lookup. The build is deterministic: entities are inserted in id
// order so an unchanged dataset yields byte-stable table contents.
package build

import (
	"database/sql"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/pkg/model"
	_ "modernc.org/sqlite"
)

// SchemaVersion is written to meta(schema_version). Bumped to 2 when the
// characters/recaps tables were added; bumped to 3 when the recap_summaries
// table (per-work in_short / ending) was added; bumped to 4 when work genres
// arrived in the work_genres table; bumped to 5 when the slug redirect
// (tombstone) table arrived; bumped to 6 when the community work_descriptions
// table (the spoiler-free per-work description) arrived; bumped to 7 when the
// LANGUAGES layer arrived - the translations table (translation_of links, works
// and series), three series columns (the DERIVED language, ordering and
// ordering_of) and search_fts.language; bumped to 8 when the LIBRIVOX layer
// arrived - the recordings' LibriVox and publication columns (librivox_id,
// archive_id, the four links, copyright_year, added_at), chapters.audio_url,
// the people's LibriVox ids and life years, and the work_credits and
// recording_sources tables; bumped to 9 when the LIBRIVOX RECORDING layer
// arrived - recordings.librivox_title, chapters.section_number and the
// recording_credits, chapter_readers and recording_librivox_genres tables (a
// LibriVox project's own title, section numbers, translators, section readers
// and genre names) and recording_sources.added_at (the source-filtered
// works/latest's order); bumped to 10 when the community position_scales table
// (the ruler a work's sidecars are numbered on) arrived; bumped to 11 when the
// STORE LINKS arrived - recordings.link_audiobookguild and
// recordings.link_graphicaudio (a recording's product page in a store the
// identifier-derived purchase links do not reach); bumped to 12 when a work's
// ALTERNATE TITLES arrived in the work_alternate_titles table; bumped to 13
// when recordings.abridgement retained the presence of the source's abridged
// flag; bumped to 14 when the REVISION layer arrived - the page_revisions table
// (each page's last meaningful content change) and meta(revisions_at,
// revisions_base), which Build leaves empty and internal/revision fills;
// bumped to 15 when a person's PORTRAITS arrived in the person_portraits table
// (fanart.tv portrait URLs, one row per stated style).
//
// It versions what a reader may SELECT, so it is bumped only when a table or
// column appears. Adding an index is invisible to every reader (the same rows
// come back, faster), so the index additions below did not bump it - an older
// artifact without them still serves correctly, just more slowly.
const SchemaVersion = 15

const ddl = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE works (
  id             TEXT PRIMARY KEY,
  title          TEXT NOT NULL,
  subtitle       TEXT,
  language       TEXT NOT NULL,
  first_published TEXT,
  description    TEXT,
  added_at       TEXT,
  wikidata       TEXT,
  openlibrary    TEXT,
  goodreads      TEXT,
  license        TEXT NOT NULL
);
CREATE TABLE work_authors (work_id TEXT NOT NULL, person_id TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_work_authors_person ON work_authors(person_id);
CREATE INDEX idx_work_authors_work ON work_authors(work_id);
CREATE TABLE work_isbns (work_id TEXT NOT NULL, isbn TEXT NOT NULL);
CREATE INDEX idx_work_isbns_isbn ON work_isbns(isbn);
CREATE TABLE work_genres (work_id TEXT NOT NULL, genre TEXT NOT NULL);
CREATE INDEX idx_work_genres_work ON work_genres(work_id);
-- schema_version 8: a work's role credits (translator, editor, ...), in the
-- record's order. The LibriVox feed reads its translators from here.
CREATE TABLE work_credits (work_id TEXT NOT NULL, person_id TEXT NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_work_credits_work ON work_credits(work_id);
-- schema_version 12: the other titles a work is published or known under, in the
-- record's order. Search reaches them through the work's search_fts names.
CREATE TABLE work_alternate_titles (work_id TEXT NOT NULL, title TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_work_alternate_titles_work ON work_alternate_titles(work_id);
-- The stats languages census (GROUP BY language, read once per snapshot at
-- load) walks this as a covering index. It is deliberately the language alone:
-- works/latest orders by (added_at IS NULL), which no index column can serve. The
-- language-scoped latest (internal/serve's lang filter) needed no index of its own:
-- it narrows through this one for a minority language and scans for a majority one.
CREATE INDEX idx_works_language ON works(language);
-- Optional display-order directory indexes (this one, idx_people_name_nocase and
-- idx_series_name_nocase below), first built with schema 13 (an index bumps no
-- version: a schema 11 or 12 artifact without them still serves).
CREATE INDEX idx_works_title_nocase ON works(title COLLATE NOCASE, id);

CREATE TABLE recordings (
  work_id      TEXT NOT NULL,
  id           TEXT NOT NULL,
  abridged     INTEGER NOT NULL,
  language     TEXT NOT NULL,
  runtime_min  INTEGER,
  release_date TEXT,
  publisher    TEXT,
  cover_url    TEXT,
  license      TEXT NOT NULL,
  -- schema_version 8 (the LibriVox layer), appended so no column moves. NULL
  -- for every recording that states none - all but the LibriVox ones today.
  librivox_id    INTEGER,
  archive_id     TEXT,
  link_librivox  TEXT,
  link_zip       TEXT,
  link_rss       TEXT,
  link_text      TEXT,
  copyright_year INTEGER,
  -- When the recording entered the database: the record's added_at, else its
  -- newest sources[].imported_at (addedAt's rule for works). The LibriVox feed's
  -- since reads it.
  added_at       TEXT,
  -- schema_version 9: the LibriVox project's own title, markers kept (the
  -- LibriVox feed's title). NULL for every other recording.
  librivox_title TEXT,
  -- schema_version 11: the recording's store product pages (links.audiobookguild,
  -- links.graphicaudio), as the store states them. NULL for every recording a
  -- store listing did not state.
  link_audiobookguild TEXT,
  link_graphicaudio   TEXT,
  -- schema_version 13: NULL when the source did not state the abridged flag.
  abridgement TEXT CHECK (abridgement IN ('abridged', 'unabridged')),
  PRIMARY KEY (work_id, id)
);
-- lookup?librivox_id= and the LibriVox feed (its id filter, and its pages in
-- project-id order) read this. Partial: only a LibriVox recording carries an id,
-- and every read names librivox_id in a comparison, which implies NOT NULL.
CREATE INDEX idx_recordings_librivox ON recordings(librivox_id) WHERE librivox_id IS NOT NULL;
-- One row per (recording, source type) its sources[] name, deduplicated: what
-- the API's ?source= filter joins through. (type, work_id) leads so the filter's
-- "works with a recording of this source" is a covering range read.
-- schema_version 9 appends added_at, the recording's own (recordings.added_at,
-- addedAtOf's rule), and the index carries it: the source-filtered works/latest
-- takes each work's newest recording of the source as MAX(added_at) straight
-- off the index, never joining recordings.
CREATE TABLE recording_sources (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, type TEXT NOT NULL, added_at TEXT);
CREATE INDEX idx_recording_sources_type ON recording_sources(type, work_id, recording_id, added_at);
-- schema_version 9: a recording's own role credits (a LibriVox project's
-- translator), in the record's order, and a LibriVox project's own genre names,
-- verbatim, in LibriVox's order. The LibriVox feed reads both per recording.
CREATE TABLE recording_credits (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, person_id TEXT NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_recording_credits_recording ON recording_credits(work_id, recording_id);
-- A person page's translated list (pkg/query translatedPageSQL).
CREATE INDEX idx_recording_credits_person ON recording_credits(person_id);
CREATE TABLE recording_librivox_genres (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, genre TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_recording_librivox_genres_recording ON recording_librivox_genres(work_id, recording_id);
CREATE TABLE recording_narrators (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, person_id TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_recording_narrators_person ON recording_narrators(person_id);
CREATE INDEX idx_recording_narrators_person_recording ON recording_narrators(person_id, work_id, recording_id);
-- Every GET /works/{id} and every search hit reads these three tables per
-- recording, by (work_id, recording_id). Without a work_id index that is a full
-- table scan each time (measured with EXPLAIN QUERY PLAN) - invisible at a few
-- thousand rows, a real cost at 100k+ works. The index is (work_id,
-- recording_id) rather than the work_id alone the scale report named: the
-- predicate always carries both columns, and a work_id-only index still leaves
-- the recording filter to a row scan of that work's rows. A work-only lookup
-- (store.go's narratorsByWork, which reads a whole page of hits in one query)
-- uses the same index by prefix.
CREATE INDEX idx_recording_narrators_recording ON recording_narrators(work_id, recording_id);

CREATE TABLE recording_asins (
  region       TEXT NOT NULL,
  asin         TEXT NOT NULL,
  work_id      TEXT NOT NULL,
  recording_id TEXT NOT NULL,
  UNIQUE (region, asin)
);
CREATE INDEX idx_recording_asins_asin ON recording_asins(asin);
CREATE INDEX idx_recording_asins_recording ON recording_asins(work_id, recording_id);

CREATE TABLE recording_isbns (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, isbn TEXT NOT NULL);
CREATE INDEX idx_recording_isbns_isbn ON recording_isbns(isbn);
CREATE INDEX idx_recording_isbns_recording ON recording_isbns(work_id, recording_id);

CREATE TABLE chapters (
  work_id      TEXT NOT NULL,
  recording_id TEXT NOT NULL,
  idx          INTEGER NOT NULL,
  title        TEXT NOT NULL,
  start_ms     INTEGER NOT NULL,
  length_ms    INTEGER NOT NULL,
  -- schema_version 8: the section's own audio file (a LibriVox chapter).
  audio_url    TEXT,
  -- schema_version 9: the source's own number for the section where it differs
  -- from the 1-based position (idx + 1), else NULL.
  section_number INTEGER,
  PRIMARY KEY (work_id, recording_id, idx)
);
-- schema_version 9: who reads each chapter (chapter_idx is chapters.idx), for a
-- recording whose chapters are read by different people; no row for a
-- recording whose chapters are all read by its narrators (model.Chapter.Readers).
CREATE TABLE chapter_readers (work_id TEXT NOT NULL, recording_id TEXT NOT NULL, chapter_idx INTEGER NOT NULL, person_id TEXT NOT NULL, ord INTEGER NOT NULL);
-- (chapter_idx, ord) after the recording, so the feed reads a recording's
-- readers in section order straight off the index.
CREATE INDEX idx_chapter_readers_recording ON chapter_readers(work_id, recording_id, chapter_idx, ord);

CREATE TABLE people (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  sort_name   TEXT,
  description TEXT,
  wikidata    TEXT,
  openlibrary TEXT,
  audible     TEXT,
  license     TEXT NOT NULL,
  -- schema_version 8: LibriVox ids and the stated life years (signed, BC
  -- negative), NULL when the record states none.
  librivox_reader_id INTEGER,
  librivox_author_id INTEGER,
  birth_year         INTEGER,
  death_year         INTEGER
);

CREATE INDEX idx_people_name_nocase ON people(name COLLATE NOCASE, id);

-- schema_version 15: a person's portrait URLs (model.PersonPortraits), one row
-- per stated style. The URL is a reference to an image fanart.tv hosts and
-- licenses, not CC0 data of ours (LICENSING.md). The primary key IS the lookup
-- index: every read is a person's rows.
CREATE TABLE person_portraits (
  person_id TEXT NOT NULL,
  style     TEXT NOT NULL,
  url       TEXT NOT NULL,
  PRIMARY KEY (person_id, style)
) WITHOUT ROWID;

CREATE TABLE series (
  id       TEXT PRIMARY KEY,
  name     TEXT NOT NULL,
  wikidata TEXT,
  goodreads TEXT,
  license  TEXT NOT NULL,
  -- DERIVED at build (model.SeriesLanguage: the strict PLURALITY of the members'
  -- primary subtags, which need not be over half), NULL on a tie or when no member's language is known. A
  -- series states no language in the data; this is the one place it is written.
  language    TEXT,
  -- Which reading order this series' positions state; NULL when unstated.
  ordering    TEXT,
  -- The franchise's PRIMARY ordering, set only on a variant; NULL for a primary.
  ordering_of TEXT
);
-- A series page lists its whole ordering family: the primary plus every series
-- whose ordering_of names it, which is this index.
CREATE INDEX idx_series_ordering_of ON series(ordering_of);
CREATE INDEX idx_series_name_nocase ON series(name COLLATE NOCASE, id);
CREATE TABLE series_works (series_id TEXT NOT NULL, work_id TEXT NOT NULL, position TEXT NOT NULL);
CREATE INDEX idx_series_works_work ON series_works(work_id);
-- GET /series/{id} reads both of these by series_id; measurement found the same
-- full scans the scale report reported for the recording tables, so they get the
-- same treatment.
CREATE INDEX idx_series_works_series ON series_works(series_id);
CREATE INDEX idx_series_works_position ON series_works(series_id, CAST(position AS REAL), position, work_id);
CREATE TABLE series_authors (series_id TEXT NOT NULL, person_id TEXT NOT NULL, ord INTEGER NOT NULL);
CREATE INDEX idx_series_authors_series ON series_authors(series_id);

CREATE TABLE characters (
  work_id        TEXT NOT NULL,
  id             TEXT NOT NULL,
  name           TEXT NOT NULL,
  role           TEXT,
  reveal_chapter INTEGER NOT NULL,
  description    TEXT,
  wikidata       TEXT,
  goodreads      TEXT,
  ord            INTEGER NOT NULL,
  license        TEXT NOT NULL,
  PRIMARY KEY (work_id, id)
);
CREATE INDEX idx_characters_work ON characters(work_id);
CREATE TABLE character_aliases (
  work_id      TEXT NOT NULL,
  character_id TEXT NOT NULL,
  alias        TEXT NOT NULL,
  ord          INTEGER NOT NULL
);
-- charactersOf reads the aliases of one work per GET /works/{id}; unindexed that
-- is a scan of every alias in the catalogue.
CREATE INDEX idx_character_aliases_work ON character_aliases(work_id);

CREATE TABLE recaps (
  work_id         TEXT NOT NULL,
  through_chapter INTEGER NOT NULL,
  scope           TEXT,
  text            TEXT NOT NULL,
  license         TEXT NOT NULL,
  PRIMARY KEY (work_id, through_chapter)
);
CREATE INDEX idx_recaps_work ON recaps(work_id);

CREATE TABLE recap_summaries (
  work_id  TEXT PRIMARY KEY,
  in_short TEXT,
  ending   TEXT,
  license  TEXT NOT NULL
);

-- The community SPOILER-FREE description: one row per work whose
-- works-community entry carries a description member. One work has ONE
-- description, so work_id is the primary key and IS the lookup index - every
-- read is the point query the work page and the ABS facade make.
--
-- Deliberately a table of its own rather than a column on works: works is the
-- CC0 core (and carries its own, unwritten, description column), and this text
-- is CC BY-SA, which is why the row carries the license the sidecar states - a
-- source can then be retracted wholesale, as for every other sidecar table.
CREATE TABLE work_descriptions (
  work_id TEXT PRIMARY KEY,
  text    TEXT NOT NULL,
  license TEXT NOT NULL
);

-- The community POSITION SCALE: one row per work whose works-community entry
-- states the ruler its sidecars are numbered on (model.PositionScale). work_id is
-- the primary key and IS the lookup index, the point query the work page makes.
CREATE TABLE position_scales (
  work_id TEXT PRIMARY KEY,
  length  INTEGER NOT NULL,
  unit    TEXT NOT NULL,
  partial INTEGER NOT NULL
);

-- The slug tombstone table (data/redirects.json, see model.Redirects): which
-- retired slug now stands for which live record. kind is the id NAMESPACE,
-- spelled as the family and route segment it addresses (model.RedirectKind).
--
-- The primary key IS the lookup index: every read is the point query
-- (kind, old_slug), so no separate index is needed.
CREATE TABLE redirects (
  kind     TEXT NOT NULL,
  old_slug TEXT NOT NULL,
  new_slug TEXT NOT NULL,
  PRIMARY KEY (kind, old_slug)
);

-- The translation_of links of works AND series, one row per (translation,
-- original) pair. kind is the FAMILY spelling ('works' | 'series'), exactly as
-- redirects.kind, and id is always the TRANSLATION: the primary key answers "what
-- does this translate" and idx_translations_target the reverse, "what translates
-- this". The reverse index carries id as well, so it COVERS that read: with no
-- sqlite_stat1 in a built artifact the planner otherwise prefers the primary key
-- as a covering index on its kind prefix alone, which walks every link of the
-- family to answer for one record.
CREATE TABLE translations (
  kind   TEXT NOT NULL,
  id     TEXT NOT NULL,
  target TEXT NOT NULL,
  PRIMARY KEY (kind, id, target)
);
CREATE INDEX idx_translations_target ON translations(kind, target, id);

-- schema_version 14: the REVISION layer. One row per PAGE whose last
-- meaningful content change is known: kind is the page family as the sitemaps
-- spell it (query.PageFamily: works, people, series, recaps, characters) and
-- revised_at an RFC 3339 UTC timestamp. Build creates it EMPTY - an artifact
-- built from data alone knows no page's history - and internal/revision fills it
-- at release time by comparing every page's content digest with the previous
-- release's, writing meta(revisions_at) and meta(revisions_base) beside it. The
-- primary key is the lookup index: every read is the point query (kind, id).
CREATE TABLE page_revisions (
  kind       TEXT NOT NULL,
  id         TEXT NOT NULL,
  revised_at TEXT NOT NULL,
  PRIMARY KEY (kind, id)
) WITHOUT ROWID;

-- language is the LAST column so no existing column index moves: a work row
-- carries its language, a series row its derived language (or ''), a person ''.
CREATE VIRTUAL TABLE search_fts USING fts5(kind UNINDEXED, id UNINDEXED, title, names, language UNINDEXED);
`

// Build writes the SQLite artifact for cat to outPath. builtAt is recorded in
// meta(built_at); pass the zero time to use the current UTC time. A work's
// added_at comes from the record itself (see addedAt), which is why this takes
// no date map: the pack layout moved that value into the data, where the
// importer and the intake bot stamp it and the migration backfilled it.
func Build(cat *model.Catalog, outPath string, builtAt time.Time) (err error) {
	if builtAt.IsZero() {
		builtAt = time.Now().UTC()
	}
	if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove existing %s: %w", outPath, err)
	}

	db, err := sql.Open("sqlite", outPath)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := db.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	if _, err := db.Exec(ddl); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	st, closeStmts, err := prepareStmts(tx)
	if err != nil {
		return err
	}
	defer closeStmts()

	people := append([]*model.Person(nil), cat.People...)
	sort.Slice(people, func(i, j int) bool { return people[i].ID < people[j].ID })
	nameByID := map[string]string{}
	for _, p := range people {
		nameByID[p.ID] = p.Name
	}

	works := append([]*model.Work(nil), cat.Works...)
	sort.Slice(works, func(i, j int) bool { return works[i].ID < works[j].ID })

	series := append([]*model.Series(nil), cat.Series...)
	sort.Slice(series, func(i, j int) bool { return series[i].ID < series[j].ID })

	// Map work id -> series names, for the work FTS row.
	seriesNamesByWork := map[string][]string{}
	for _, s := range series {
		for _, sw := range s.Works {
			seriesNamesByWork[sw.Work] = append(seriesNamesByWork[sw.Work], s.Name)
		}
	}

	if err = insertPeople(st, people); err != nil {
		return err
	}
	if err = insertWorks(st, works, nameByID, seriesNamesByWork); err != nil {
		return err
	}
	workByID := make(map[string]*model.Work, len(works))
	for _, w := range works {
		workByID[w.ID] = w
	}
	if err = insertSeries(st, series, workByID); err != nil {
		return err
	}
	if err = insertTranslations(st, works, series); err != nil {
		return err
	}

	characters := append([]*model.Characters(nil), cat.Characters...)
	sort.Slice(characters, func(i, j int) bool { return characters[i].Work < characters[j].Work })
	recaps := append([]*model.Recaps(nil), cat.Recaps...)
	sort.Slice(recaps, func(i, j int) bool { return recaps[i].Work < recaps[j].Work })
	descriptions := append([]*model.Description(nil), cat.Descriptions...)
	sort.Slice(descriptions, func(i, j int) bool { return descriptions[i].Work < descriptions[j].Work })
	scales := append([]*model.PositionScale(nil), cat.PositionScales...)
	sort.Slice(scales, func(i, j int) bool { return scales[i].Work < scales[j].Work })
	nChar := 0
	for _, c := range characters {
		nChar += len(c.Characters)
	}
	nRecap := 0
	for _, rc := range recaps {
		nRecap += len(rc.Recaps)
	}
	if err = insertCharacters(st, characters); err != nil {
		return err
	}
	if err = insertRecaps(st, recaps); err != nil {
		return err
	}
	if err = insertRecapSummaries(st, recaps); err != nil {
		return err
	}
	if err = insertWorkDescriptions(st, descriptions); err != nil {
		return err
	}
	if err = insertPositionScales(st, scales); err != nil {
		return err
	}
	if err = insertRedirects(st, cat.Redirects); err != nil {
		return err
	}

	nRec := 0
	for _, w := range works {
		nRec += len(w.Recordings)
	}

	metaRows := [][2]string{
		{"schema_version", strconv.Itoa(SchemaVersion)},
		{"built_at", builtAt.UTC().Format(time.RFC3339)},
		{"count_works", strconv.Itoa(len(works))},
		{"count_recordings", strconv.Itoa(nRec)},
		{"count_people", strconv.Itoa(len(people))},
		{"count_series", strconv.Itoa(len(series))},
		{"count_characters", strconv.Itoa(nChar)},
		{"count_recaps", strconv.Itoa(nRecap)},
		{"count_descriptions", strconv.Itoa(len(descriptions))},
		{"count_position_scales", strconv.Itoa(len(scales))},
	}
	for _, kv := range metaRows {
		if _, err = tx.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)`, kv[0], kv[1]); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// stmts holds every per-row INSERT statement the build writes through, prepared
// once for the whole transaction. database/sql re-parses the SQL text on every
// tx.Exec, which at catalogue scale dominates the build, so every row loop goes
// through a statement prepared once instead. The handful of meta rows stay on a
// plain tx.Exec - preparing for it would cost more than it saves.
type stmts struct {
	person         *sql.Stmt
	personFTS      *sql.Stmt
	personPortrait *sql.Stmt

	work       *sql.Stmt
	workAuthor *sql.Stmt
	workISBN   *sql.Stmt
	workGenre  *sql.Stmt
	workCredit *sql.Stmt
	workAltT   *sql.Stmt
	workFTS    *sql.Stmt

	recording   *sql.Stmt
	recNarrator *sql.Stmt
	recASIN     *sql.Stmt
	recISBN     *sql.Stmt
	recSource   *sql.Stmt
	recCredit   *sql.Stmt
	recGenre    *sql.Stmt
	chapter     *sql.Stmt
	// chapterReader is a chapter's readers (schema_version 9).
	chapterReader *sql.Stmt

	series       *sql.Stmt
	seriesWork   *sql.Stmt
	seriesAuthor *sql.Stmt
	seriesFTS    *sql.Stmt

	character      *sql.Stmt
	characterAlias *sql.Stmt

	recap        *sql.Stmt
	recapSummary *sql.Stmt

	workDescription *sql.Stmt
	positionScale   *sql.Stmt

	redirect *sql.Stmt

	translation *sql.Stmt
}

// prepareStmts prepares every insert statement on tx and returns the set plus a
// func releasing them all. The first failure returns immediately (closing what
// was already prepared), so a caller can never be handed a set holding a nil
// statement. Build owns the transaction, so it is the single prepare and close
// site for the whole build.
func prepareStmts(tx *sql.Tx) (*stmts, func(), error) {
	var prepared []*sql.Stmt
	closeAll := func() {
		for _, st := range prepared {
			_ = st.Close()
		}
	}

	s := &stmts{}
	for _, spec := range []struct {
		dst   **sql.Stmt
		query string
	}{
		{&s.person, `INSERT INTO people(id, name, sort_name, description, wikidata, openlibrary, audible, license, librivox_reader_id, librivox_author_id, birth_year, death_year) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`},
		{&s.personFTS, `INSERT INTO search_fts(kind, id, title, names, language) VALUES('person', ?, ?, '', '')`},
		{&s.personPortrait, `INSERT INTO person_portraits(person_id, style, url) VALUES(?,?,?)`},

		{&s.work, `INSERT INTO works(id, title, subtitle, language, first_published, description, added_at, wikidata, openlibrary, goodreads, license) VALUES(?,?,?,?,?,?,?,?,?,?,?)`},
		{&s.workAuthor, `INSERT INTO work_authors(work_id, person_id, ord) VALUES(?,?,?)`},
		{&s.workISBN, `INSERT INTO work_isbns(work_id, isbn) VALUES(?,?)`},
		{&s.workGenre, `INSERT INTO work_genres(work_id, genre) VALUES(?,?)`},
		{&s.workCredit, `INSERT INTO work_credits(work_id, person_id, role, ord) VALUES(?,?,?,?)`},
		{&s.workAltT, `INSERT INTO work_alternate_titles(work_id, title, ord) VALUES(?,?,?)`},
		{&s.workFTS, `INSERT INTO search_fts(kind, id, title, names, language) VALUES('work', ?, ?, ?, ?)`},

		{&s.recording, `INSERT INTO recordings(work_id, id, abridged, language, runtime_min, release_date, publisher, cover_url, license, librivox_id, archive_id, link_librivox, link_zip, link_rss, link_text, copyright_year, added_at, librivox_title, link_audiobookguild, link_graphicaudio, abridgement) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`},
		{&s.recCredit, `INSERT INTO recording_credits(work_id, recording_id, person_id, role, ord) VALUES(?,?,?,?,?)`},
		{&s.recGenre, `INSERT INTO recording_librivox_genres(work_id, recording_id, genre, ord) VALUES(?,?,?,?)`},
		{&s.chapterReader, `INSERT INTO chapter_readers(work_id, recording_id, chapter_idx, person_id, ord) VALUES(?,?,?,?,?)`},
		{&s.recSource, `INSERT INTO recording_sources(work_id, recording_id, type, added_at) VALUES(?,?,?,?)`},
		{&s.recNarrator, `INSERT INTO recording_narrators(work_id, recording_id, person_id, ord) VALUES(?,?,?,?)`},
		{&s.recASIN, `INSERT INTO recording_asins(region, asin, work_id, recording_id) VALUES(?,?,?,?)`},
		{&s.recISBN, `INSERT INTO recording_isbns(work_id, recording_id, isbn) VALUES(?,?,?)`},
		{&s.chapter, `INSERT INTO chapters(work_id, recording_id, idx, title, start_ms, length_ms, audio_url, section_number) VALUES(?,?,?,?,?,?,?,?)`},

		{&s.series, `INSERT INTO series(id, name, wikidata, goodreads, license, language, ordering, ordering_of) VALUES(?,?,?,?,?,?,?,?)`},
		{&s.seriesWork, `INSERT INTO series_works(series_id, work_id, position) VALUES(?,?,?)`},
		{&s.seriesAuthor, `INSERT INTO series_authors(series_id, person_id, ord) VALUES(?,?,?)`},
		{&s.seriesFTS, `INSERT INTO search_fts(kind, id, title, names, language) VALUES('series', ?, ?, '', ?)`},

		{&s.character, `INSERT INTO characters(work_id, id, name, role, reveal_chapter, description, wikidata, goodreads, ord, license) VALUES(?,?,?,?,?,?,?,?,?,?)`},
		{&s.characterAlias, `INSERT INTO character_aliases(work_id, character_id, alias, ord) VALUES(?,?,?,?)`},

		{&s.recap, `INSERT INTO recaps(work_id, through_chapter, scope, text, license) VALUES(?,?,?,?,?)`},
		{&s.recapSummary, `INSERT INTO recap_summaries(work_id, in_short, ending, license) VALUES(?,?,?,?)`},

		{&s.workDescription, `INSERT INTO work_descriptions(work_id, text, license) VALUES(?,?,?)`},
		{&s.positionScale, `INSERT INTO position_scales(work_id, length, unit, partial) VALUES(?,?,?,?)`},

		{&s.redirect, `INSERT INTO redirects(kind, old_slug, new_slug) VALUES(?,?,?)`},

		{&s.translation, `INSERT INTO translations(kind, id, target) VALUES(?,?,?)`},
	} {
		st, err := tx.Prepare(spec.query)
		if err != nil {
			closeAll()
			return nil, nil, fmt.Errorf("prepare %q: %w", spec.query, err)
		}
		prepared = append(prepared, st)
		*spec.dst = st
	}
	return s, closeAll, nil
}

func insertPeople(st *stmts, people []*model.Person) error {
	for _, p := range people {
		var wiki, ol, aud string
		if p.Xref != nil {
			wiki, ol, aud = p.Xref.Wikidata, p.Xref.Openlibrary, p.Xref.Audible
		}
		if _, err := st.person.Exec(
			p.ID, p.Name, nullStr(p.SortName), nullStr(p.Description), nullStr(wiki), nullStr(ol), nullStr(aud), p.License,
			nullInt(p.LibrivoxReaderID), nullInt(p.LibrivoxAuthorID), nullInt(p.BirthYear), nullInt(p.DeathYear),
		); err != nil {
			return err
		}
		if _, err := st.personFTS.Exec(p.ID, p.Name); err != nil {
			return err
		}
		for style, url := range p.Portraits.All() {
			if _, err := st.personPortrait.Exec(p.ID, style, url); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertWorks(st *stmts, works []*model.Work, nameByID map[string]string, seriesNamesByWork map[string][]string) error {
	for _, w := range works {
		var wiki, ol, gr string
		var isbns []string
		if w.Xref != nil {
			wiki, ol, gr, isbns = w.Xref.Wikidata, w.Xref.Openlibrary, w.Xref.Goodreads, w.Xref.ISBN
		}
		if _, err := st.work.Exec(
			w.ID, w.Title, nullStr(w.Subtitle), w.Language, nullStr(w.FirstPublished), nullStr(w.Description), addedAt(w), nullStr(wiki), nullStr(ol), nullStr(gr), w.License,
		); err != nil {
			return err
		}
		for i, a := range w.Authors {
			if _, err := st.workAuthor.Exec(w.ID, a, i); err != nil {
				return err
			}
		}
		for _, isbn := range isbns {
			if _, err := st.workISBN.Exec(w.ID, isbn); err != nil {
				return err
			}
		}
		// Genres are a SET, like work_isbns: no order column, because checkGenresSorted
		// already pins the file order to ascending, so the rows are deterministic and
		// a reader just orders by genre.
		for _, g := range w.Genres {
			if _, err := st.workGenre.Exec(w.ID, g); err != nil {
				return err
			}
		}
		for i, c := range w.Credits {
			if _, err := st.workCredit.Exec(w.ID, c.Person, c.Role, i); err != nil {
				return err
			}
		}

		var names []string
		for _, a := range w.Authors {
			names = appendName(names, nameByID[a])
		}

		recs := append([]*model.Recording(nil), w.Recordings...)
		sort.Slice(recs, func(i, j int) bool { return recs[i].ID < recs[j].ID })
		for _, r := range recs {
			if err := insertRecording(st, w.ID, r); err != nil {
				return err
			}
			for _, n := range r.Narrators {
				names = appendName(names, nameByID[n])
			}
		}
		for _, sn := range seriesNamesByWork[w.ID] {
			names = appendName(names, sn)
		}
		// An alternate title is searched as one of the row's NAMES, not its title:
		// the title column is what the exact-title and series-position probes filter
		// on and order by, and both compare against the work's own title, so a
		// second title there would only crowd their windows. Here a search for the
		// book's other title still finds it.
		for i, alt := range w.AlternateTitles {
			if _, err := st.workAltT.Exec(w.ID, alt, i); err != nil {
				return err
			}
			names = appendName(names, alt)
		}

		ftsTitle := strings.TrimSpace(w.Title + " " + w.Subtitle)
		if _, err := st.workFTS.Exec(w.ID, ftsTitle, strings.Join(names, " "), w.Language); err != nil {
			return err
		}
	}
	return nil
}

func insertRecording(st *stmts, workID string, r *model.Recording) error {
	var links model.RecordingLinks
	if r.Links != nil {
		links = *r.Links
	}
	if _, err := st.recording.Exec(
		workID, r.ID, boolInt(r.Abridged), r.Language, nullInt(r.RuntimeMin), nullStr(r.ReleaseDate), nullStr(r.Publisher), nullStr(r.CoverURL), r.License,
		nullInt(r.LibrivoxID), nullStr(r.ArchiveID), nullStr(links.Librivox), nullStr(links.Zip), nullStr(links.RSS), nullStr(links.Text),
		nullInt(r.CopyrightYear), addedAtOf(r.AddedAt, r.Sources), nullStr(r.LibrivoxTitle),
		nullStr(links.AudiobookGuild), nullStr(links.GraphicAudio),
		nullStr(r.Abridgement()),
	); err != nil {
		return err
	}
	for i, c := range r.Credits {
		if _, err := st.recCredit.Exec(workID, r.ID, c.Person, c.Role, i); err != nil {
			return err
		}
	}
	for i, g := range r.LibrivoxGenres {
		if _, err := st.recGenre.Exec(workID, r.ID, g, i); err != nil {
			return err
		}
	}
	// The source types, each once and in sorted order (sources[] may name one
	// type twice: two imports of one record), so the rows are deterministic.
	types := make([]string, 0, len(r.Sources))
	for _, src := range r.Sources {
		types = append(types, src.Type)
	}
	slices.Sort(types)
	added := addedAtOf(r.AddedAt, r.Sources)
	for _, t := range slices.Compact(types) {
		if _, err := st.recSource.Exec(workID, r.ID, t, added); err != nil {
			return err
		}
	}
	for i, n := range r.Narrators {
		if _, err := st.recNarrator.Exec(workID, r.ID, n, i); err != nil {
			return err
		}
	}
	for _, a := range r.ASIN {
		if _, err := st.recASIN.Exec(a.Region, a.ASIN, workID, r.ID); err != nil {
			return err
		}
	}
	// The ISBN VALUE is what the artifact indexes and what /lookup?isbn= reads;
	// a region-scoped entry flattens to the same row as a bare one, so the
	// artifact's shape is unchanged and SchemaVersion does not move.
	//
	// The CONSEQUENCE is deliberate and worth stating: unlike an ASIN, whose
	// region the artifact carries, a stated ISBN region is DROPPED here. Neither
	// /lookup?isbn= nor /abs/search can say which marketplace an ISBN belongs
	// to - they answer "which recording", which the value alone settles. The day
	// a reader needs the region, adding the column is a schema_version change.
	for _, isbn := range r.ISBN {
		if _, err := st.recISBN.Exec(workID, r.ID, isbn.ISBN); err != nil {
			return err
		}
	}
	// r.Publishers is deliberately NOT built into the artifact yet: the data
	// accrues ahead of its readers, as work credits did until schema_version 8
	// gave them work_credits. Adding a table for it is a later change, with the
	// SchemaVersion bump that implies.
	for i, ch := range r.Chapters {
		var number any
		if ch.SectionNumber != nil {
			number = *ch.SectionNumber
		}
		if _, err := st.chapter.Exec(workID, r.ID, i, ch.Title, ch.StartMS, ch.LengthMS, nullStr(ch.AudioURL), number); err != nil {
			return err
		}
		for j, p := range ch.Readers {
			if _, err := st.chapterReader.Exec(workID, r.ID, i, p, j); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertSeries writes the series rows. workByID is the catalogue the series'
// DERIVED language is computed over (model.SeriesLanguageOf, the one definition
// pkg/check's link rules, internal/repair, internal/issueform and internal/audit
// read too) - a series states no language of its own, so the artifact is where
// the derivation is written down for a reader. A tie, or no member whose
// language is known, is NULL in the table and the empty string in the search
// row.
func insertSeries(st *stmts, series []*model.Series, workByID map[string]*model.Work) error {
	for _, s := range series {
		var wiki, gr string
		if s.Xref != nil {
			wiki, gr = s.Xref.Wikidata, s.Xref.Goodreads
		}
		lang := model.SeriesLanguageOf(s.Works, workByID)
		if _, err := st.series.Exec(
			s.ID, s.Name, nullStr(wiki), nullStr(gr), s.License, nullStr(lang), nullStr(s.Ordering), nullStr(s.OrderingOf),
		); err != nil {
			return err
		}
		for _, sw := range s.Works {
			if _, err := st.seriesWork.Exec(s.ID, sw.Work, sw.Position); err != nil {
				return err
			}
		}
		for i, a := range s.Authors {
			if _, err := st.seriesAuthor.Exec(s.ID, a, i); err != nil {
				return err
			}
		}
		if _, err := st.seriesFTS.Exec(s.ID, s.Name, lang); err != nil {
			return err
		}
	}
	return nil
}

// insertCharacters writes the per-work character sidecars. Each file's entries
// keep their authored order (ord); characters is pre-sorted by work id for a
// deterministic build.
func insertCharacters(st *stmts, characters []*model.Characters) error {
	for _, cf := range characters {
		for i, ch := range cf.Characters {
			var wiki, gr string
			if ch.Xref != nil {
				wiki, gr = ch.Xref.Wikidata, ch.Xref.Goodreads
			}
			if _, err := st.character.Exec(
				cf.Work, ch.ID, ch.Name, nullStr(ch.Role), ch.Reveal.Chapter, nullStr(ch.Description), nullStr(wiki), nullStr(gr), i, cf.License,
			); err != nil {
				return err
			}
			for j, alias := range ch.Aliases {
				if _, err := st.characterAlias.Exec(cf.Work, ch.ID, alias, j); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// insertRecaps writes the per-work recap sidecars. No stored order column is
// needed: recaps are keyed (and served) by their unique through-chapter, so
// recapsOf orders by it directly.
func insertRecaps(st *stmts, recaps []*model.Recaps) error {
	for _, rf := range recaps {
		for _, r := range rf.Recaps {
			if _, err := st.recap.Exec(rf.Work, r.Through.Chapter, nullStr(r.Scope), r.Text, rf.License); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertRecapSummaries writes one recap_summaries row per work whose recaps
// sidecar carries a whole-book summary (in_short and/or ending). recaps is
// pre-sorted by work id, so rows land in a deterministic order; an empty field
// is stored as NULL and a sidecar with neither field yields no row. The row's
// license mirrors the sidecar's so a source can be retracted wholesale.
func insertRecapSummaries(st *stmts, recaps []*model.Recaps) error {
	for _, rf := range recaps {
		if rf.InShort == "" && rf.Ending == "" {
			continue
		}
		if _, err := st.recapSummary.Exec(rf.Work, nullStr(rf.InShort), nullStr(rf.Ending), rf.License); err != nil {
			return err
		}
	}
	return nil
}

// insertWorkDescriptions writes one work_descriptions row per work whose
// works-community entry carries a description member. descriptions is pre-sorted
// by work id, so rows land in a deterministic order; the row's license mirrors
// the sidecar's so a source can be retracted wholesale.
//
// Unlike its recap_summaries neighbour there is no "states nothing" case to skip:
// the schema requires the text and caps it at 200 characters minimum, so a
// description that exists says something.
func insertWorkDescriptions(st *stmts, descriptions []*model.Description) error {
	for _, d := range descriptions {
		if _, err := st.workDescription.Exec(d.Work, d.Text, d.License); err != nil {
			return err
		}
	}
	return nil
}

// insertPositionScales writes one position_scales row per work stating one. scales
// is pre-sorted by work id, so rows land in a deterministic order.
func insertPositionScales(st *stmts, scales []*model.PositionScale) error {
	for _, ps := range scales {
		if _, err := st.positionScale.Exec(ps.Work, ps.Length, ps.Unit, boolInt(ps.Partial)); err != nil {
			return err
		}
	}
	return nil
}

// insertRedirects writes the slug tombstone table. Rows go in namespace order
// (model.RedirectKinds is sorted) and, within a namespace, in retired-slug
// order, so an unchanged table yields byte-identical rows however the map was
// walked - the same determinism rule every other insert here follows.
//
// It writes what the table SAYS and nothing more: what must HOLD of it is
// pkg/check's checkRedirects, and metabuild refuses to build data that failed
// validation, so the artifact can only ever hold a table one lookup resolves.
func insertRedirects(st *stmts, reds model.Redirects) error {
	for _, kind := range model.RedirectKinds() {
		table := reds[kind]
		for _, old := range slices.Sorted(maps.Keys(table)) {
			if _, err := st.redirect.Exec(string(kind), old, table[old]); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertTranslations writes the translation_of links of both families, one row
// per (translation, original) pair, in primary-key order: namespace, then the
// translation's id (both slices arrive sorted by id), then the target. The
// targets are sorted here rather than trusted to the file order pkg/check pins,
// so the rows are deterministic even for a catalogue that was never checked.
//
// Like insertRedirects it writes what the data SAYS: that a target is live, in
// another language and not itself a translation are pkg/check's rules, and
// metabuild refuses to build data that failed them.
func insertTranslations(st *stmts, works []*model.Work, series []*model.Series) error {
	write := func(kind model.RedirectKind, id string, targets []string) error {
		for _, target := range slices.Sorted(slices.Values(targets)) {
			if _, err := st.translation.Exec(string(kind), id, target); err != nil {
				return err
			}
		}
		return nil
	}
	// "series" sorts before "works", so this is the primary key's own order.
	for _, s := range series {
		if err := write(model.RedirectSeries, s.ID, s.TranslationOf); err != nil {
			return err
		}
	}
	for _, w := range works {
		if err := write(model.RedirectWorks, w.ID, w.TranslationOf); err != nil {
			return err
		}
	}
	return nil
}

func appendName(names []string, n string) []string {
	if n == "" {
		return names
	}
	return append(names, n)
}

// addedAt resolves a work's added_at value: the record's own added_at when it
// has one, else the newest sources[].imported_at on it (ordered chronologically
// by model.TimeKey), else NULL.
//
// The field is the primary source because a pack file cannot be dated from git
// history the way one file per work could (a pack's add-date is not its
// entries'): the importer and the intake bot stamp added_at at creation, and the
// storage migration backfilled it from that history one final time. The
// imported_at fallback stays for records that carry neither.
func addedAt(w *model.Work) any { return addedAtOf(w.AddedAt, w.Sources) }

// addedAtOf is addedAt's rule over any record's added_at and sources: a
// recording's column is resolved by it too.
func addedAtOf(stated string, sources []model.Source) any {
	if stated != "" {
		return stated
	}
	newest, newestKey := "", ""
	for _, s := range sources {
		if s.ImportedAt == "" {
			continue
		}
		if key := model.TimeKey(s.ImportedAt); newestKey == "" || key > newestKey {
			newest, newestKey = s.ImportedAt, key
		}
	}
	if newest != "" {
		return newest
	}
	return nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
