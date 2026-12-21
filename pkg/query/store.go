package query

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/kodestar/audiosilo-meta/internal/sqlitedsn"
)

// DB is one loaded, read-only view of the SQLite artifact (metaserve calls it
// a snapshot). It is immutable once opened; a server swaps the whole pointer to
// adopt a newer artifact, so in-flight requests keep reading the handle they
// started with (see NewHandler's current func).
type DB struct {
	db            *sql.DB
	tag           string // release tag this artifact came from ("" for a local --db)
	path          string // on-disk path of the artifact
	stats         Stats  // precomputed once, at load
	schemaVersion int    // meta(schema_version); characters/recaps arrived in v2, recap_summaries in v3, work_genres in v4, redirects in v5, work_descriptions in v6, translations + the series ordering columns in v7, the LibriVox layer in v8, the LibriVox recording layer in v9, position_scales in v10

	// The GUIDE PAGE counts, settled at load (see loadStats). They are what the
	// two guide sitemap families are sharded and windowed by, and they are
	// deliberately NOT on Stats: they count PAGES (works carrying a sidecar)
	// rather than catalogue records, and /api/v1/stats is a published payload this
	// change does not move. Zero on an artifact older than the sidecar tables,
	// which is honest - such a release advertises no guide shards and every guide
	// shard URL 404s before a query runs.
	//
	// The recap count is taken from recapSitemapSQL, the same derivation the
	// family's shard query comes from, so the count and the listing can never be
	// computed against different tables.
	recapWorks     int
	characterWorks int

	// hasRedirects is whether the artifact's tombstone table holds anything at
	// all, asked once at load. Until the first duplicate-merge lands it is empty
	// in every published release, and the redirect probe sits on paths that are
	// not failures - the chapters route consults it whenever a recording's list
	// comes back empty - so without this an ordinary 200 would pay a SQL round
	// trip to learn there is nothing to find.
	hasRedirects bool

	// hasDescriptions is whether the artifact's work_descriptions table holds
	// anything at all, asked once at load for the reason hasRedirects is: the
	// table is EMPTY in every release until the first description lands, and the
	// read sits on ordinary 200 paths - every work page, every guide page and up
	// to ten candidates per /abs/search - so without it those all pay a SQL round
	// trip to learn there is nothing to find.
	hasDescriptions bool
	// hasPositionScales is its twin for the position_scales table.
	hasPositionScales bool
	// hasRevisions is its twin for the page_revisions table
	// (revisionsSchemaVersion), which is empty in an artifact built without a
	// previous release and read on every entity page (DB.PageRevision).
	hasRevisions bool

	// hasTranslations and orderingPrimaries are the LANGUAGES layer's twins of
	// the two memos above, settled once at load for both of their reasons: the
	// translations table and the series ordering_of column are EMPTY in every
	// release until the first link lands, and the reads sit on ordinary 200 paths
	// (every work page and every series page), so without them each of those
	// would pay a round trip to learn there is nothing there. orderingPrimaries is
	// the set of series some variant names as its primary - a series in it, or
	// one naming a primary itself, is the only kind with an ordering family, so
	// every other series page skips the family query; and the set being empty is
	// "no orderings at all" (hasOrderings).
	hasTranslations   bool
	orderingPrimaries map[string]bool
	// seriesTranslators narrows hasTranslations to the series family, for the
	// one read that asks of series alone on every search page holding a series
	// row (seriesTranslationOfByID): the set of series that state a
	// translation_of, so a page none of whose series rows translates anything -
	// almost every page, and every page of an artifact holding work links alone -
	// pays no query there.
	seriesTranslators map[string]bool

	// librivoxRecordingFilled is whether a version 9 artifact's LIBRIVOX
	// RECORDING layer holds anything (librivoxRecordingFilledSQL), asked once at
	// load. The feed falls back PER RECORDING anyway (lvRestatedExpr: a
	// recording the backfill has not reached answers as version 8 did), so this
	// is a saving, not the correctness: a release cut before any backfill data
	// lands answers from the plain version 8 queries, without the layer's
	// per-page reads and the per-row restated arm of ?genre= (librivoxFeedLayer).
	librivoxRecordingFilled bool

	// log is the injected logger (SetLogger), for the query layer's degradation
	// notices (a request that serves a lesser answer rather than failing).
	// metaserve sets it when it adopts the artifact; a DB opened without one - a
	// test, or any other caller - logs to the standard logger instead, never
	// panics.
	log *log.Logger

	// The series-gap set is derived from the whole series table, so it is
	// computed lazily and kept: the artifact behind a snapshot never changes.
	gapsMu   sync.Mutex
	gaps     []seriesGap
	gapsDone bool
}

// Version identifies the ARTIFACT behind this database for a cache validator:
// the release tag, or the build timestamp when there is no tag (a local file).
// One definition, because every surface that mints an ETag - the entity pages,
// the sitemaps and the watch feeds - is asking the same question, and a third
// spelling of it is a third thing to keep in step.
func (s *DB) Version() string {
	if s.tag != "" {
		return s.tag
	}
	return s.stats.BuiltAt
}

// Info describes an opened artifact.
type Info struct {
	// SchemaVersion is the artifact's meta(schema_version). It can be NEWER than
	// MaxSchemaVersion: such an artifact still opens (every optional read is
	// gated with >=), and a consumer shows the version and warns that this code
	// is older than its data.
	SchemaVersion int
	// BuiltAt is the artifact's meta(built_at); zero when it states none or one
	// that does not parse as RFC 3339.
	BuiltAt time.Time
	// Tag is the label Open was given: the release tag the copy came from, or ""
	// for a local file.
	Tag string
	// Version is Tag, or the raw built_at when there is no tag (DB.Version).
	Version string
	// Stats is the catalogue's counts, the /api/v1/stats payload.
	Stats Stats
}

// Info reports what this database is. It reads only what Open settled, so it
// costs no query.
func (s *DB) Info() Info {
	built, _ := time.Parse(time.RFC3339, s.stats.BuiltAt)
	return Info{
		SchemaVersion: s.schemaVersion,
		BuiltAt:       built,
		Tag:           s.tag,
		Version:       s.Version(),
		Stats:         s.Stats(),
	}
}

// Stats returns the catalogue's counts (the /api/v1/stats payload), computed
// once at Open.
func (s *DB) Stats() Stats {
	st := s.stats
	st.Languages = slices.Clone(st.Languages)
	return st
}

// Path is the file this database was opened from.
func (s *DB) Path() string { return s.path }

// SetLogger routes the query layer's degradation notices (a request that
// serves a lesser answer rather than failing) through l. Without one they go
// to the standard logger. Call it before the database is shared: it is not
// synchronized with the queries that read it.
func (s *DB) SetLogger(l *log.Logger) { s.log = l }

// SetMaxIdleConns keeps up to n idle connections open for reuse (database/sql
// keeps two by default). A caller reading from many goroutines at once - the
// release-time page digests (internal/revision) - sets it to its worker count:
// otherwise all but two connections are closed after every query and reopened
// for the next, and every reopen parses the artifact's whole schema again. Call
// it before the database is shared, like SetLogger.
func (s *DB) SetMaxIdleConns(n int) { s.db.SetMaxIdleConns(n) }

// logf writes a degradation notice through the injected logger when there is
// one.
func (s *DB) logf(format string, args ...any) {
	if s.log != nil {
		s.log.Printf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// Stats is the /api/v1/stats payload; it is cached per snapshot.
type Stats struct {
	Works           int    `json:"works"`
	Recordings      int    `json:"recordings"`
	People          int    `json:"people"`
	Series          int    `json:"series"`
	TotalRuntimeMin int    `json:"total_runtime_min"`
	TotalChapters   int    `json:"total_chapters"`
	BuiltAt         string `json:"built_at"`
	// Languages is the works census by language, most works first (ties by tag),
	// read once at load. Omitted on an artifact older than languagesSchemaVersion,
	// whose index the census walks - the same "absent means the server cannot
	// say" every other version-gated field keeps.
	Languages []LanguageCount `json:"languages,omitempty"`
}

// LanguageCount is one row of the stats languages census: a BCP 47 tag exactly as
// the works carry it, and how many works do.
type LanguageCount struct {
	Language string `json:"language"`
	Works    int    `json:"works"`
}

// MaxSchemaVersion is the newest artifact schema_version this code understands:
// internal/build.SchemaVersion, which TestMaxSchemaVersionIsTheBuilders pins it
// to, and the newest of the version gates below (portraitsSchemaVersion). An
// artifact NEWER than it still opens and serves (every optional read is gated
// with >=); the consumer that embeds this package (a mirror-mode AudioSilo
// server) shows that its copy is newer than it understands. Artifact schema
// changes must therefore stay ADDITIVE - new tables and columns - because such
// consumers lag.
const MaxSchemaVersion = 15

// Open opens the artifact at path read-only and runs the load-time integrity
// checks (loadStats: a schema_version claim without the tables it implies is a
// corrupt artifact, refused here rather than 500ing per request). tag labels
// the copy - the release tag it came from, or "" for a local file, in which case
// Version falls back to built_at.
//
// The DSN is built by internal/sqlitedsn rather than spliced: --db and --cache
// are operator-supplied paths, and a '?' or '#' in one ends the file name in a
// `file:` URI - dropping mode=ro, so the artifact is opened read-WRITE and a
// path that names nothing is CREATED rather than refused.
func Open(path, tag string) (*DB, error) {
	dsn, err := sqlitedsn.ReadOnly(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	s := &DB{db: db, tag: tag, path: path}
	if err := s.loadStats(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database. A nil DB closes as a no-op.
func (s *DB) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *DB) loadStats() error {
	st := Stats{}
	q := func(dst *int, query string) error {
		return s.db.QueryRow(query).Scan(dst)
	}
	if err := q(&st.Works, `SELECT COUNT(*) FROM works`); err != nil {
		return err
	}
	// The recording count and the runtime total in ONE walk: the SUM has to
	// read every row anyway, so a separate COUNT(*) was a second pass for nothing.
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(runtime_min), 0) FROM recordings`).
		Scan(&st.Recordings, &st.TotalRuntimeMin); err != nil {
		return err
	}
	if err := q(&st.People, `SELECT COUNT(*) FROM people`); err != nil {
		return err
	}
	if err := q(&st.Series, `SELECT COUNT(*) FROM series`); err != nil {
		return err
	}
	if err := q(&st.TotalChapters, `SELECT COUNT(*) FROM chapters`); err != nil {
		return err
	}
	if err := s.db.QueryRow(`SELECT value FROM meta WHERE key='built_at'`).Scan(&st.BuiltAt); err != nil && err != sql.ErrNoRows {
		return err
	}
	// schema_version tells us which optional tables exist. The characters/recaps
	// tables arrived in v2; a newer binary may briefly serve an older artifact,
	// so the query methods gate on this rather than probing for the tables.
	var sv string
	if err := s.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&sv); err != nil && err != sql.ErrNoRows {
		return err
	}
	s.schemaVersion, _ = strconv.Atoi(sv)
	// The guide families' page counts, behind the same version gate as the tables
	// they read: below sidecarSchemaVersion there are no sidecars to count, the
	// counts stay zero, and the sitemap advertises no guide shards at all rather
	// than promising URLs the artifact cannot support. As with the redirects
	// below, a version CLAIM without the table is a corrupt artifact rather than
	// an old one, so the failure names the claim being enforced.
	if s.schemaVersion >= sidecarSchemaVersion {
		recapCountSQL, _ := recapSitemapSQL(s.schemaVersion)
		counts := []struct {
			dst   *int
			query string
		}{
			{&s.recapWorks, recapCountSQL},
			{&s.characterWorks, characterWorksCountSQL},
		}
		for _, c := range counts {
			if err := q(c.dst, c.query); err != nil {
				return fmt.Errorf("%s: artifact schema_version %d requires the sidecar tables: %w",
					s.path, s.schemaVersion, err)
			}
		}
	}
	// Asked here, behind the version gate, so a newer binary serving an older
	// release never touches the table at all. An artifact that CLAIMS version 5
	// and has no such table fails the load, exactly as it does for the tables
	// counted above: the builder writes the version and the table together, so
	// that combination is a corrupt artifact, not an old one - and the error says
	// which claim was being enforced, because "no such table: redirects" on its own
	// reads as a bug in the server rather than as a broken file.
	if s.schemaVersion >= redirectSchemaVersion {
		if err := s.db.QueryRow(anyRedirectSQL).Scan(&s.hasRedirects); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the redirects table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The community description gate, on exactly the redirect precedent above and
	// for both of its reasons. It settles the per-request memo (an empty table -
	// every release until the first description lands - then costs no query at
	// all), and it is the INTEGRITY check: a version 6 claim with no
	// work_descriptions table fails the LOAD, naming the claim, rather than
	// 500ing per request on every works/{id} and every /abs/search candidate. The
	// builder writes the version and the table together, so that combination is a
	// corrupt artifact, not an old one.
	if s.schemaVersion >= descriptionSchemaVersion {
		if err := s.db.QueryRow(anyDescriptionSQL).Scan(&s.hasDescriptions); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the work_descriptions table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The position scale gate, on the same precedent and for the same two jobs.
	if s.schemaVersion >= positionScaleSchemaVersion {
		if err := s.db.QueryRow(anyPositionScaleSQL).Scan(&s.hasPositionScales); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the position_scales table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The LANGUAGES layer, on the same precedent and for the same two jobs: settle
	// the per-request memos (an empty translations table and a catalogue with no
	// variant ordering then cost no query at all) and prove the claim - a version
	// 7 artifact without the translations table or the series ordering columns is
	// a corrupt file, and failing the LOAD names that claim instead of 500ing
	// every work and series page. The languages census rides the same gate: it is
	// the one stats read that walks idx_works_language, which arrived with it.
	if s.schemaVersion >= languagesSchemaVersion {
		if err := s.db.QueryRow(anyTranslationSQL).Scan(&s.hasTranslations); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the translations table: %w",
				s.path, s.schemaVersion, err)
		}
		if s.hasTranslations {
			if err := s.loadSeriesTranslators(); err != nil {
				return fmt.Errorf("%s: series translations: %w", s.path, err)
			}
		}
		if err := s.loadOrderingPrimaries(); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the series ordering columns: %w",
				s.path, s.schemaVersion, err)
		}
		langs, err := s.languageCensus()
		if err != nil {
			return fmt.Errorf("%s: languages census: %w", s.path, err)
		}
		st.Languages = langs
	}
	// The LIBRIVOX layer, on the same precedent: a version 8 claim without the
	// columns and tables it names fails the LOAD, naming the claim, rather than
	// 500ing every work page (whose recordings read the new columns).
	if s.hasLibrivoxLayer() {
		for _, shape := range librivoxShapeSQL {
			if _, err := s.db.Exec(shape); err != nil {
				return fmt.Errorf("%s: artifact schema_version %d requires the LibriVox layer: %w",
					s.path, s.schemaVersion, err)
			}
		}
	}
	// The LIBRIVOX RECORDING layer (version 9), the same way: the feed's every
	// extended page reads its tables.
	if s.hasLibrivoxRecordingLayer() {
		for _, shape := range librivoxRecordingShapeSQL {
			if _, err := s.db.Exec(shape); err != nil {
				return fmt.Errorf("%s: artifact schema_version %d requires the LibriVox recording layer: %w",
					s.path, s.schemaVersion, err)
			}
		}
		if err := s.db.QueryRow(librivoxRecordingFilledSQL).Scan(&s.librivoxRecordingFilled); err != nil {
			return fmt.Errorf("%s: LibriVox recording layer: %w", s.path, err)
		}
	}
	// The STORE LINKS (version 11), the same way: every work page's recordings
	// read the columns.
	if s.hasStoreLinks() {
		if _, err := s.db.Exec(storeLinksShapeSQL); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the store link columns: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The ALTERNATE TITLES (version 12), the same way: every work page reads them.
	if s.hasAlternateTitles() {
		if _, err := s.db.Exec(alternateTitlesShapeSQL); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the work_alternate_titles table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The ABRIDGEMENT column (version 13), the same way: every work page's
	// recordings read it.
	if s.hasAbridgement() {
		if _, err := s.db.Exec(abridgementShapeSQL); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the abridgement column: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The REVISION layer (version 14), on the description precedent: settle the
	// per-request memo (an artifact built without a previous release carries an
	// empty table, and every entity page asks it) and prove the claim.
	if s.hasRevisionLayer() {
		if err := s.db.QueryRow(anyRevisionSQL).Scan(&s.hasRevisions); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the page_revisions table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	// The PORTRAITS (version 15), the store links way: every person page reads them.
	if s.hasPortraits() {
		if _, err := s.db.Exec(portraitsShapeSQL); err != nil {
			return fmt.Errorf("%s: artifact schema_version %d requires the person_portraits table: %w",
				s.path, s.schemaVersion, err)
		}
	}
	s.stats = st
	return nil
}

// loadOrderingPrimaries proves the series columns a version 7 artifact claims
// (seriesShapeSQL: every column the gated reads name, so a missing language or
// ordering fails here rather than on a series page) and settles
// DB.orderingPrimaries.
func (s *DB) loadOrderingPrimaries() error {
	shape, err := s.db.Query(seriesShapeSQL)
	if err != nil {
		return err
	}
	if err := shape.Close(); err != nil {
		return err
	}
	rows, err := s.db.Query(orderingPrimariesSQL)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	s.orderingPrimaries = make(map[string]bool, len(ids))
	for _, id := range ids {
		s.orderingPrimaries[id] = true
	}
	return nil
}

// loadSeriesTranslators settles DB.seriesTranslators (seriesTranslatorsSQL).
// Only loadStats calls it, once per snapshot, behind the version gate.
func (s *DB) loadSeriesTranslators() error {
	rows, err := s.db.Query(seriesTranslatorsSQL)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	s.seriesTranslators = make(map[string]bool, len(ids))
	for _, id := range ids {
		s.seriesTranslators[id] = true
	}
	return nil
}

// hasOrderings reports whether any series in the artifact names a primary
// ordering - false on every artifact older than languagesSchemaVersion.
func (s *DB) hasOrderings() bool { return len(s.orderingPrimaries) > 0 }

// languageCensus reads the stats languages census (languageCensusSQL). Only
// loadStats calls it, once per snapshot, behind the version gate.
func (s *DB) languageCensus() ([]LanguageCount, error) {
	rows, err := s.db.Query(languageCensusSQL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []LanguageCount
	for rows.Next() {
		var lc LanguageCount
		if err := rows.Scan(&lc.Language, &lc.Works); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}

// PersonRef is the {id,name} shape used everywhere a person is referenced.
type PersonRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SeriesRef is a work's membership summary: {id,name,position}, plus the
// primary ordering a VARIANT series names (ordering_of), so a consumer can tell a
// franchise's reading-order views from the series itself without a second read.
// OrderingOf is omitted for a primary and on any artifact older than
// languagesSchemaVersion.
type SeriesRef struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Position   string `json:"position"`
	OrderingOf string `json:"ordering_of,omitempty"`
}

// WorkCard is the compact work representation reused by lists and lookups.
//
// ReleaseDate is OMITTED rather than nulled, unlike the three pointer fields
// beside it. Those three predate it and are part of the shape every consumer
// already destructures; a new key is additive either way, and omitempty keeps
// the overwhelmingly common no-date card exactly as many bytes as it is today -
// which matters on a series list, a search page and works/latest alike.
type WorkCard struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Authors []PersonRef `json:"authors"`
	// Language is the work's BCP 47 language tag, ALWAYS present: every work
	// has one (the schema requires it and works.language is NOT NULL), so an
	// omitempty would only ever hide a corrupt artifact. It is what lets a
	// reader tell a work from its translations on a list - "Throne of Glass"
	// and its French and German editions otherwise read as one book three times.
	Language string     `json:"language"`
	Series   *SeriesRef `json:"series"`
	// ReleaseDate is the EARLIEST release date across the work's recordings -
	// `YYYY`, `YYYY-MM` or `YYYY-MM-DD`, the precision the source stated. See
	// cardFactsByWork for how the winner is chosen.
	ReleaseDate string  `json:"release_date,omitempty"`
	CoverURL    *string `json:"cover_url"`
	AddedAt     *string `json:"added_at"`
}

// workCard builds the card for a single work id, through the same batched
// implementation the lists use. It returns (nil, nil) when the work does not
// exist. Keeping ONE implementation is what stops the card's composition rules
// (which series membership wins, which cover wins) from being spelled twice and
// drifting apart.
func (s *DB) workCard(ctx context.Context, id string) (*WorkCard, error) {
	byID, err := s.cardsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	return byID[id], nil
}

// idChunkSize bounds one IN (...) list. SQLite's default bound-parameter limit
// is far higher, but a person's credit list is unbounded (a corporate credit
// like "Full Cast" already narrates ~2,000 works), so the batch queries chunk
// rather than assume the list is small.
const idChunkSize = 400

// eachChunk runs fn over each id chunk with the rendered placeholder list and
// bound args. It is the single place the chunking rule lives, so no batch query
// can forget it. An empty input runs fn zero times, so no caller can issue an
// empty IN ().
//
// The ids are DEDUPED first, in first-seen order. Callers legitimately repeat
// one - a narrator credited on two recordings of a work yields that work twice -
// and a repeat is not merely wasted: every helper here APPENDS its rows into a
// map keyed by id, so two chunks that both name a work would append its
// narrators twice. Doing it here rather than per helper is what makes that true
// of all of them at once.
func eachChunk(ids []string, fn func(placeholders string, args []any) error) error {
	for c := range slices.Chunk(dedupeIDs(ids), idChunkSize) {
		args := make([]any, len(c))
		for i, id := range c {
			args[i] = id
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(c)), ",")
		if err := fn(ph, args); err != nil {
			return err
		}
	}
	return nil
}

// dedupeIDs returns ids without repeats, in first-seen order. Order matters:
// cardsByID walks the deduped list to decide chunk boundaries, so a sort would
// make the queries depend on the ids' spelling rather than on the caller's page.
func dedupeIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// The batch queries' SQL, rendered around an IN placeholder list. They are
// functions rather than inline strings so the index guard in the tests can
// EXPLAIN exactly what runs instead of a hand-copied lookalike that silently
// drifts.
func worksByIDSQL(ph string) string {
	return `SELECT id, title, language, added_at FROM works WHERE id IN (` + ph + `)`
}

func authorsByWorkSQL(ph string) string {
	return `SELECT wa.work_id, p.id, p.name FROM work_authors wa JOIN people p ON p.id = wa.person_id ` +
		`WHERE wa.work_id IN (` + ph + `) ORDER BY wa.work_id, wa.ord`
}

// primaryFirst is the order a work's series memberships take once any series
// names a primary ordering: every series that is NOT a variant ordering before
// every variant ((ordering_of IS NOT NULL) is 0 for a non-variant, whichever
// family the variant belongs to), then series id - so a work
// listed in both "The Saga" and "The Saga (Chronological)" is carded under the
// series itself however the two ids happen to sort.
const primaryFirst = `(s.ordering_of IS NOT NULL), s.id`

// membershipColumns is the ONE choice between the two ways a work's series
// memberships are read, shared by firstSeriesByWorkSQL and seriesOfSQL: the
// ordering_of select expression and the ORDER BY. It is chosen by whether the
// artifact carries any ordering at all (DB.hasOrderings) rather than by its
// version, because ordering_of is the only value the primary-first text adds: an
// artifact whose layer is empty - every release until the first variant lands, and
// every artifact older than languagesSchemaVersion, which has no such column -
// reads the plain id order and selects NULL in its place, so both texts scan into
// one shape.
func membershipColumns(orderings bool) (orderingOf, order string) {
	if !orderings {
		return "NULL", "s.id"
	}
	return "s.ordering_of", primaryFirst
}

func firstSeriesByWorkSQL(ph string, orderings bool) string {
	orderingOf, order := membershipColumns(orderings)
	return `SELECT sw.work_id, s.id, s.name, sw.position, ` + orderingOf + ` FROM series_works sw JOIN series s ON s.id = sw.series_id ` +
		`WHERE sw.work_id IN (` + ph + `) ORDER BY sw.work_id, ` + order
}

// cardFactsByWorkSQL reads the two per-work RECORDING facts a card carries: the
// cover to show and the earliest release date. ONE query rather than two over
// the same table and the same id set - both walk the recordings primary key
// (work_id, id) by prefix, so the second was a whole extra round trip per page
// for rows the first already had in hand. The "which value wins" rules are
// applied in cardFactsByWork rather than in SQL: the cover's rule needs the
// row ORDER (first non-empty in recording-id order) and the date's does not
// (the minimum by string order), and no single GROUP BY expresses both.
func cardFactsByWorkSQL(ph string) string {
	return `SELECT work_id, cover_url, release_date FROM recordings WHERE work_id IN (` + ph + `) ` +
		`ORDER BY work_id, id`
}

// narratorsByWorkSQL reads the distinct narrators across each work's recordings.
// It rides the (work_id, recording_id) index by prefix. The GROUP BY carries the
// work id so ONE query serves a whole page of hits, and MIN(ord) keeps each
// work's narrators in credit order.
//
// The person id breaks ties in that order. Two narrators of a dual-narrator
// recording legitimately share a MIN(ord) across a work's recordings (each was
// first on one of them), and MIN(ord) alone would leave which one is listed
// first to the query planner - so the same artifact could answer the same
// request in two orders.
func narratorsByWorkSQL(ph string) string {
	return `SELECT rn.work_id, p.id, p.name FROM recording_narrators rn JOIN people p ON p.id = rn.person_id ` +
		`WHERE rn.work_id IN (` + ph + `) GROUP BY rn.work_id, p.id, p.name ORDER BY rn.work_id, MIN(rn.ord), p.id`
}

func namesByPersonIDSQL(ph string) string {
	return `SELECT id, name FROM people WHERE id IN (` + ph + `)`
}

// seriesSummariesByIDSQL reads each series' name AND its member count in one
// query. The count is the expensive half of a series search hit, and a scoped
// page is 100% series, so it is the join rather than a COUNT per row. The LEFT
// JOIN keeps a series with no member works on the page, with a count of zero,
// instead of dropping it.
//
// A languages-era artifact also hands back the series' derived language and the
// ordering it states from the same primary-key row; an older one has no such
// columns, so its text selects NULL in their place and every text scans into one
// shape (seriesLayerCols). Where the artifact carries any
// ordering at all (DB.hasOrderings) the text also reads a VARIANT's ordering_of
// and its primary's NAME through one more primary-key join, so a hit can say "the
// chronological order of Harry Potter" without a second read; where it carries
// none the join is not even spelled - the column is NULL for every series - so an
// empty layer costs a search page exactly what it did before the layer existed.
// orderings implies languages: hasOrderings is only ever settled on a
// languages-era artifact.
func seriesSummariesByIDSQL(ph string, languages, orderings bool) string {
	variant, join := "NULL, NULL", ""
	if orderings {
		variant, join = "s.ordering_of, p.name", " LEFT JOIN series p ON p.id = s.ordering_of"
	}
	return `SELECT s.id, s.name, ` + seriesLayerCols(languages, "s.", "language", "ordering") + `, ` + variant +
		`, COUNT(sw.series_id) FROM series s` + join +
		` LEFT JOIN series_works sw ON sw.series_id = s.id WHERE s.id IN (` + ph + `) GROUP BY s.id, s.name`
}

// seriesTranslationOfByIDSQL reads what each series of a search page TRANSLATES
// - the "what this translates" direction of the translations table - for a whole
// page in one query. It walks the table's primary key (kind, id, target) by its
// (kind, id) prefix and joins the original for its name and derived language, so
// a row naming a series the artifact does not carry is dropped exactly as the
// per-record read drops it: both are seriesOriginalsSQL.
func seriesTranslationOfByIDSQL(ph string) string {
	return `SELECT t.id, ` + seriesOriginalsSQL + `t.id IN (` + ph + `) ORDER BY t.id, t.target`
}

// cardsByID builds the work cards for a whole id set in a FIXED number of
// queries per chunk (works + authors + series + recording facts), instead of the four
// queries per work a workCard loop costs. That is what keeps a prolific
// narrator's page from issuing thousands of sequential round-trips. Ids absent
// from the catalogue are simply missing from the map.
func (s *DB) cardsByID(ctx context.Context, ids []string) (map[string]*WorkCard, error) {
	out := make(map[string]*WorkCard, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	// eachChunk dedupes too; this call is what gives `found` below a
	// repeat-free list to walk in a deterministic order.
	uniq := dedupeIDs(ids)

	err := eachChunk(uniq, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, worksByIDSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id, title, language string
			var addedAt sql.NullString
			if err := rows.Scan(&id, &title, &language, &addedAt); err != nil {
				return err
			}
			wc := &WorkCard{ID: id, Title: title, Language: language, Authors: []PersonRef{}}
			if addedAt.Valid {
				wc.AddedAt = &addedAt.String
			}
			out[id] = wc
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}

	// Only ids that actually exist need the follow-up queries. Walking uniq (not
	// the map) keeps the chunk boundaries deterministic without a sort.
	found := make([]string, 0, len(out))
	for _, id := range uniq {
		if _, ok := out[id]; ok {
			found = append(found, id)
		}
	}

	authors, err := s.authorsByWork(ctx, found)
	if err != nil {
		return nil, err
	}
	series, err := s.firstSeriesByWork(ctx, found)
	if err != nil {
		return nil, err
	}
	facts, err := s.cardFactsByWork(ctx, found)
	if err != nil {
		return nil, err
	}
	for id, wc := range out {
		if a := authors[id]; a != nil {
			wc.Authors = a
		}
		wc.Series = series[id]
		if f := facts[id]; f != nil {
			wc.CoverURL = f.cover
			wc.ReleaseDate = f.releaseDate
		}
	}
	return out, nil
}

// authorsByWork returns each work's authors in credit order, keyed by work id.
func (s *DB) authorsByWork(ctx context.Context, ids []string) (map[string][]PersonRef, error) {
	out := map[string][]PersonRef{}
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, authorsByWorkSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var workID string
			var p PersonRef
			if err := rows.Scan(&workID, &p.ID, &p.Name); err != nil {
				return err
			}
			out[workID] = append(out[workID], p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// firstSeriesByWork returns each work's FIRST series membership - any series
// that is not a variant ordering before every variant, then series id order - keyed by work id.
// Works with no series are absent from the map. This is the only definition of
// "the card's series" - workCard goes through it too, and so do works/latest's
// per-series cap and the coverage browser.
func (s *DB) firstSeriesByWork(ctx context.Context, ids []string) (map[string]*SeriesRef, error) {
	orderings := s.hasOrderings()
	out := map[string]*SeriesRef{}
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, firstSeriesByWorkSQL(ph, orderings), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var workID string
			var sr SeriesRef
			var orderingOf sql.NullString
			if err := rows.Scan(&workID, &sr.ID, &sr.Name, &sr.Position, &orderingOf); err != nil {
				return err
			}
			sr.OrderingOf = orderingOf.String
			if _, seen := out[workID]; !seen { // ORDER BY makes the first row the winner
				out[workID] = &sr
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// cardFacts is what a work's recordings contribute to its card.
type cardFacts struct {
	// cover is the first non-empty cover URL in recording id order, or nil.
	cover *string
	// releaseDate is the EARLIEST release date across the work's recordings, or
	// "" when none states one. See cardFactsByWork for the comparison rule.
	releaseDate string
}

// cardFactsByWork returns each work's card facts, keyed by work id. A work with
// no recordings is absent from the map. As with firstSeriesByWork, this is the
// only place the "which cover wins" and "which date wins" rules are written
// down.
//
// The DATE rule is the minimum by plain STRING order over the non-empty values.
// That is deliberately simple rather than clever: a release_date is `YYYY`,
// `YYYY-MM` or `YYYY-MM-DD`, and those sort chronologically as strings for any
// pair that differs in the part they share - so the earliest recording's date
// wins, and where two recordings state the same year at different precisions
// the SHORTER (less precise) value sorts first. Picking the more precise value
// there would need a second rule for no gain: both describe the same year, and
// the card's date is a "when did this book come out" hint, not an edition fact.
func (s *DB) cardFactsByWork(ctx context.Context, ids []string) (map[string]*cardFacts, error) {
	out := map[string]*cardFacts{}
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, cardFactsByWorkSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var workID string
			var cover, release sql.NullString
			if err := rows.Scan(&workID, &cover, &release); err != nil {
				return err
			}
			f := out[workID]
			if f == nil {
				f = &cardFacts{}
				out[workID] = f
			}
			if f.cover == nil && cover.Valid && cover.String != "" {
				c := cover.String
				f.cover = &c
			}
			if release.Valid && release.String != "" &&
				(f.releaseDate == "" || release.String < f.releaseDate) {
				f.releaseDate = release.String
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// narratorsByWork returns each work's distinct narrators in credit order, keyed
// by work id. A work with no narrators is absent from the map.
func (s *DB) narratorsByWork(ctx context.Context, ids []string) (map[string][]PersonRef, error) {
	out := map[string][]PersonRef{}
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, narratorsByWorkSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var workID string
			var p PersonRef
			if err := rows.Scan(&workID, &p.ID, &p.Name); err != nil {
				return err
			}
			out[workID] = append(out[workID], p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// namesByPersonID returns the display name of each person id. Ids absent from
// the catalogue are simply missing from the map.
func (s *DB) namesByPersonID(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, namesByPersonIDSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			out[id] = name
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// seriesResultsByID composes series ids into their search-result shape - the
// series half of results, as workResults is the work half - in a FIXED number of
// queries per chunk: the summary (name, member count and the languages facts the
// series row carries) and, only where the artifact holds any translation at all,
// what each series translates. Ids absent from the catalogue are missing from the
// map.
func (s *DB) seriesResultsByID(ctx context.Context, ids []string) (map[string]seriesResult, error) {
	out := map[string]seriesResult{}
	languages, orderings := s.schemaVersion >= languagesSchemaVersion, s.hasOrderings()
	err := eachChunk(ids, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, seriesSummariesByIDSQL(ph, languages, orderings), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			r := seriesResult{Kind: kindSeries}
			var lang, ordering, orderingOf, orderingOfName sql.NullString
			if err := rows.Scan(&r.ID, &r.Name, &lang, &ordering, &orderingOf, &orderingOfName, &r.Works); err != nil {
				return err
			}
			r.Language, r.Ordering = lang.String, ordering.String
			r.OrderingOf, r.OrderingOfName = orderingOf.String, orderingOfName.String
			out[r.ID] = r
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	translated, err := s.seriesTranslationOfByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, of := range translated {
		if r, ok := out[id]; ok {
			r.TranslationOf = of
			out[id] = r
		}
	}
	return out, nil
}

// seriesTranslationOfByID returns, for each series id that translates another,
// the series it translates, in target id order - one query per chunk over the
// page's series rows that state a link. It answers without a query when none of
// them does (DB.seriesTranslators, empty on every artifact older than
// languagesSchemaVersion), so a page of untranslated series - and an empty layer
// - costs a search page nothing.
func (s *DB) seriesTranslationOfByID(ctx context.Context, ids []string) (map[string][]SeriesTranslation, error) {
	out := map[string][]SeriesTranslation{}
	var linked []string
	for _, id := range ids {
		if s.seriesTranslators[id] {
			linked = append(linked, id)
		}
	}
	err := eachChunk(linked, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, seriesTranslationOfByIDSQL(ph), args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id string
			var t SeriesTranslation
			if err := rows.Scan(&id, &t.ID, &t.Name, &t.Language); err != nil {
				return err
			}
			out[id] = append(out[id], t)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// authorsOfSQL is the single-work author query (DB.WorkDetail and the ABS path read
// a work's authors on their own, without a card). Shared with the index guard.
const authorsOfSQL = `SELECT p.id, p.name FROM work_authors wa JOIN people p ON p.id = wa.person_id WHERE wa.work_id=? ORDER BY wa.ord`

func (s *DB) authorsOf(ctx context.Context, workID string) ([]PersonRef, error) {
	rows, err := s.db.QueryContext(ctx, authorsOfSQL, workID)
	if err != nil {
		return nil, err
	}
	return scanPersonRefs(rows)
}

func scanPersonRefs(rows *sql.Rows) ([]PersonRef, error) {
	defer func() { _ = rows.Close() }()
	out := []PersonRef{}
	for rows.Next() {
		var p PersonRef
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
