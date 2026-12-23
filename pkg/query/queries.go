package query

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// scalarInt runs a query expected to return a single integer (COUNT, etc.).
func (s *DB) scalarInt(query string, args ...any) (int, error) {
	var n int
	err := s.db.QueryRow(query, args...).Scan(&n)
	return n, err
}

// scanIDs collects a single string column into a slice.
func scanIDs(rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// latestOrderSQL is works/latest's phase-one order and window, the one spelling
// both phase-one texts below are composed from.
const latestOrderSQL = ` ORDER BY (added_at IS NULL) ASC, added_at DESC, title ASC, id ASC LIMIT ?`

// latestCandidatesSQL is works/latest's phase one: every work, newest first. It
// reads the whole works table and sorts it - (added_at IS NULL) is no index
// column's to serve, measured at ~88ms over the 281k-work artifact - so it is
// deliberately NOT in TestServeLookupsAreIndexed; its filtered twin is.
const latestCandidatesSQL = `SELECT id FROM works` + latestOrderSQL

// latestCandidatesQuery is phase one for a (live) language filter: the constant
// above unchanged with none, else the same query over the works the filter
// admits - through idx_works_language for a minority language, so it sorts only
// its own rows, and by one read of the table for a majority (worksPredicate has
// the measurement).
//
// src is a source filter (librivox.go; "" for none): the works with a recording
// of that source type, reached through idx_recording_sources_type, then each
// recording and work by primary key - and ORDERED BY THAT SOURCE'S RECORDINGS
// (latestSourceHeadSQL), not by the work.
func (s *DB) latestCandidatesQuery(lang langFilter, src string, fetch int) (string, []any) {
	if src == "" {
		if len(lang) == 0 {
			return latestCandidatesSQL, []any{fetch}
		}
		pred, args := s.worksPredicate(lang, "language")
		return `SELECT id FROM works WHERE ` + pred + latestOrderSQL, append(args, fetch)
	}
	head, tail := latestSourceHeadSQL, latestSourceTailSQL
	if s.hasLibrivoxRecordingLayer() {
		head, tail = latestSourceHeadV9SQL, latestSourceTailV9SQL
	}
	query, args := head, []any{src}
	if len(lang) > 0 {
		pred, predArgs := lang.predicate("w.language", false)
		query += ` AND ` + pred
		args = append(args, predArgs...)
	}
	return query + tail, append(args, fetch)
}

// latestSourceHeadSQL and latestSourceTailSQL are works/latest's phase one
// under a source filter: the works with a recording of the source type, newest
// SOURCE RECORDING first. A filtered list answers "what is new from LibriVox",
// and the work's own added_at cannot say: a LibriVox reading attached to a
// classic the catalogue held for months (Pride and Prejudice, Candide) is new
// while its work is not, and ordered by the work it would never surface - which
// is what the LibriVox lane (meta-sync, L4) and a player's "new on LibriVox"
// shelf (L5) are planned to read it for. So the date is the newest added_at among the work's recordings OF
// THAT SOURCE (a recording's added_at is addedAt's rule: its own, else its
// newest imported_at), falling back to the work's added_at when none of them
// carries one, with the unfiltered order's NULLS LAST and title, id tie-break.
// The unfiltered list, and a language filter alone, keep ordering by the work
// (latestOrderSQL).
//
// Two halves so a language predicate (over w.language - the recordings table
// has a language column too) sits between them. The GROUP BY is on rs.work_id,
// which idx_recording_sources_type already yields in order under type = ?, so
// the grouping needs no temp b-tree; only the ORDER BY sorts.
const (
	latestSourceHeadSQL = `SELECT w.id FROM recording_sources rs` +
		` JOIN recordings r ON r.work_id = rs.work_id AND r.id = rs.recording_id` +
		` JOIN works w ON w.id = rs.work_id WHERE rs.type = ?`
	latestSourceTailSQL = ` GROUP BY rs.work_id` +
		` ORDER BY (COALESCE(MAX(r.added_at), w.added_at) IS NULL) ASC, COALESCE(MAX(r.added_at), w.added_at) DESC, w.title ASC, w.id ASC LIMIT ?`

	// The same order from artifact schema_version 9 on, where recording_sources
	// carries each recording's added_at and idx_recording_sources_type covers
	// it: the newest recording of the source is MAX(rs.added_at) off the index,
	// so no recording is read at all. The version 8 spelling above, one
	// recordings lookup per recording of the source, stays for an older
	// artifact.
	latestSourceHeadV9SQL = `SELECT w.id FROM recording_sources rs` +
		` JOIN works w ON w.id = rs.work_id WHERE rs.type = ?`
	latestSourceTailV9SQL = ` GROUP BY rs.work_id` +
		` ORDER BY (COALESCE(MAX(rs.added_at), w.added_at) IS NULL) ASC, COALESCE(MAX(rs.added_at), w.added_at) DESC, w.title ASC, w.id ASC LIMIT ?`
)

// latestSeriesCap is the per-series diversity cap for the latest-works list: a
// bulk import shares one added_at date, so without a cap the title tie-break
// clusters one series' volumes and fills the whole grid with them.
const latestSeriesCap = 2

// latestWorks returns up to limit work cards ordered by added_at DESC (NULLS
// LAST; under a source filter, the source's recordings' added_at), then title,
// with at most latestSeriesCap works from any one series
// (keyed by the work's first series membership, the one the card carries).
// The key is that membership's ordering FAMILY - its ordering_of where it is a
// variant, else its own id (model.Series.OrderingPrimary) - so two reading
// orders of one franchise count as ONE series: a prequel that sits only in the
// chronological variant shares the cap with the primary's volumes rather than
// opening a bucket of its own.
// Works with no series are each their own bucket and are never capped. It
// over-fetches candidate rows so capped skips still leave enough to fill the
// page; the SQL ordering (id as the final tie-break) keeps the walk
// deterministic.
//
// It runs in TWO phases because the cap only needs to know each candidate's
// series: phase one resolves just that over the ~200 candidates, phase two
// builds full cards for the <=limit survivors. Building cards for every
// candidate would mean authors, series and covers for 200 works to return 12 -
// on the home page, the most-hit endpoint there is.
//
// lang (already live) narrows phase one to the works in the languages it names,
// so the cap and the page are taken over those alone (latestCandidatesQuery).
//
// src narrows it to the works a source filter admits ("" for none), ordered by
// their newest recording from that source (latestSourceHeadSQL); an artifact
// with no recording_sources table answers a filtered request with no works.
func (s *DB) latestWorks(limit int, lang langFilter, src string) ([]*WorkCard, error) {
	if src != "" && !s.hasLibrivoxLayer() {
		return []*WorkCard{}, nil
	}
	fetch := limit * 4
	if fetch < 200 {
		fetch = 200
	}
	query, args := s.latestCandidatesQuery(lang, src, fetch)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	series, err := s.firstSeriesByWork(context.Background(), ids)
	if err != nil {
		return nil, err
	}
	winners := make([]string, 0, limit)
	perSeries := map[string]int{}
	for _, id := range ids {
		if len(winners) == limit {
			break
		}
		if sr := series[id]; sr != nil {
			family := (&model.Series{ID: sr.ID, OrderingOf: sr.OrderingOf}).OrderingPrimary()
			if perSeries[family] >= latestSeriesCap {
				continue
			}
			perSeries[family]++
		}
		winners = append(winners, id)
	}
	return s.cards(winners)
}

// cards builds work cards for the given ids, preserving order and skipping ids
// with no work. It resolves the whole set in a fixed number of queries
// (cardsByID) rather than four per id: the caller's list length is the size of a
// person's or series' credit list, which is unbounded.
func (s *DB) cards(ids []string) ([]*WorkCard, error) {
	byID, err := s.cardsByID(context.Background(), ids)
	if err != nil {
		return nil, err
	}
	out := make([]*WorkCard, 0, len(ids))
	for _, id := range ids {
		if wc := byID[id]; wc != nil {
			out = append(out, wc)
		}
	}
	return out, nil
}

// ---- work detail ------------------------------------------------------------

type WorkXref struct {
	Wikidata    string   `json:"wikidata,omitempty"`
	Openlibrary string   `json:"openlibrary,omitempty"`
	Goodreads   string   `json:"goodreads,omitempty"`
	ISBN        []string `json:"isbn,omitempty"`
}

type RecordingDetail struct {
	ID            string         `json:"id"`
	Narrators     []PersonRef    `json:"narrators"`
	Abridged      bool           `json:"abridged,omitempty"`
	Abridgement   string         `json:"abridgement,omitempty"`
	Language      string         `json:"language,omitempty"`
	RuntimeMin    int            `json:"runtime_min,omitempty"`
	ReleaseDate   string         `json:"release_date,omitempty"`
	Publisher     string         `json:"publisher,omitempty"`
	ASIN          []ASINRef      `json:"asin"`
	ISBN          []string       `json:"isbn"`
	PurchaseLinks []PurchaseLink `json:"purchase_links,omitempty"`
	CoverURL      string         `json:"cover_url,omitempty"`
	ChapterCount  int            `json:"chapter_count"`
	// The LibriVox layer (librivoxSchemaVersion), each omitted when the
	// recording states none - every recording but a LibriVox one today:
	// its project id, its Internet Archive item, where it is published (the
	// catalogue page, the zip, the podcast feed, the source text) and the
	// copyright year of the text it reads (signed, negative BC).
	LibrivoxID    int                   `json:"librivox_id,omitempty"`
	ArchiveID     string                `json:"archive_id,omitempty"`
	Links         *model.RecordingLinks `json:"links,omitempty"`
	CopyrightYear int                   `json:"copyright_year,omitempty"`
}

type ASINRef struct {
	Region string `json:"region"`
	ASIN   string `json:"asin"`
}

type PositionOut struct {
	Chapter int `json:"chapter"`
}

type CharacterXref struct {
	Wikidata  string `json:"wikidata,omitempty"`
	Goodreads string `json:"goodreads,omitempty"`
}

type CharacterOut struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Aliases     []string       `json:"aliases,omitempty"`
	Role        string         `json:"role,omitempty"`
	Reveal      PositionOut    `json:"reveal"`
	Description string         `json:"description,omitempty"`
	Xref        *CharacterXref `json:"xref,omitempty"`
}

type RecapOut struct {
	Through PositionOut `json:"through"`
	Scope   string      `json:"scope,omitempty"`
	Text    string      `json:"text"`
}

// RecapSummaryOut is the per-work whole-book summary: a one-paragraph refresher
// and a plain statement of how the book ends. Both fields are optional.
type RecapSummaryOut struct {
	InShort string `json:"in_short,omitempty"`
	Ending  string `json:"ending,omitempty"`
}

// DescriptionOut is the community SPOILER-FREE description - the paragraph a
// stranger reads before deciding to listen.
//
// It is an OBJECT under its own key rather than a string in WorkDetail's
// `description`, and the two are deliberately not merged: `description` is the
// CC0 work record's own field, this text is CC BY-SA, and one JSON key carrying
// either would erase the license boundary the schema keeps structural - a
// consumer republishing the text has to know which one it got. The license rides
// with the text for the same reason (the guide pages otherwise hardcode it).
type DescriptionOut struct {
	Text    string `json:"text"`
	License string `json:"license,omitempty"`
}

type WorkDetail struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	// AlternateTitles are the other titles the book is published or known under,
	// in the record's order; omitted when it states none (or the artifact predates
	// alternateTitlesSchemaVersion).
	AlternateTitles []string    `json:"alternate_titles,omitempty"`
	Authors         []PersonRef `json:"authors"`
	Language        string      `json:"language"`
	FirstPublished  string      `json:"first_published,omitempty"`
	Description     string      `json:"description,omitempty"`
	Genres          []string    `json:"genres,omitempty"`
	Series          []SeriesRef `json:"series"`
	// TranslationOf is the work(s) this one translates, and Translations the
	// works that translate it - the two directions of the translations table,
	// each in work id order and omitted when empty (or the artifact predates
	// languagesSchemaVersion). A translated omnibus names every original it
	// collects, so TranslationOf is a list even though it almost always holds one.
	TranslationOf []WorkTranslation `json:"translation_of,omitempty"`
	Translations  []WorkTranslation `json:"translations,omitempty"`
	Xref          *WorkXref         `json:"xref,omitempty"`
	Recordings    []RecordingDetail `json:"recordings"`
	Characters    []CharacterOut    `json:"characters,omitempty"`
	Recaps        []RecapOut        `json:"recaps,omitempty"`
	RecapSummary  *RecapSummaryOut  `json:"recap_summary,omitempty"`
	// CommunityDescription is the CC BY-SA spoiler-free description. Named apart
	// from Description above, which is the CC0 work record's own field - see
	// descriptionOut.
	CommunityDescription *DescriptionOut `json:"community_description,omitempty"`
	// PositionScale is omitted when the work states none, or the artifact predates
	// positionScaleSchemaVersion.
	PositionScale *model.PositionScale `json:"position_scale,omitempty"`
}

// WorkDetail returns the full work document, or (nil, nil) when absent.
func (s *DB) WorkDetail(id string) (*WorkDetail, error) {
	return s.workDocument(context.Background(), id, true)
}

// workDocument is WorkDetail under ctx, which every read takes (works/match's
// expand, matchexpand.go, reads a work inside what is left of its budget), with
// the CC BY-SA sidecars (characters, recaps, the recap summary and their
// position scale) read only when sidecars says so: works/match's lean expansion
// leaves them, and their reads, out.
func (s *DB) workDocument(ctx context.Context, id string, sidecars bool) (*WorkDetail, error) {
	var d WorkDetail
	var subtitle, firstPub, desc, wiki, ol, gr sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, subtitle, language, first_published, description, wikidata, openlibrary, goodreads FROM works WHERE id=?`, id).
		Scan(&d.ID, &d.Title, &subtitle, &d.Language, &firstPub, &desc, &wiki, &ol, &gr)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Subtitle = subtitle.String
	d.FirstPublished = firstPub.String
	d.Description = desc.String

	if d.Authors, err = s.authorsOf(ctx, id); err != nil {
		return nil, err
	}
	if d.Genres, err = s.workGenres(ctx, id); err != nil {
		return nil, err
	}
	if d.AlternateTitles, err = s.workAlternateTitles(ctx, id); err != nil {
		return nil, err
	}
	if d.Series, err = s.seriesOf(ctx, id); err != nil {
		return nil, err
	}
	if d.TranslationOf, d.Translations, err = s.workTranslations(ctx, id); err != nil {
		return nil, err
	}

	isbns, err := s.workISBNs(ctx, id)
	if err != nil {
		return nil, err
	}
	if wiki.String != "" || ol.String != "" || gr.String != "" || len(isbns) > 0 {
		d.Xref = &WorkXref{Wikidata: wiki.String, Openlibrary: ol.String, Goodreads: gr.String, ISBN: isbns}
	}

	if d.Recordings, err = s.recordingsOf(ctx, id); err != nil {
		return nil, err
	}
	if sidecars {
		if d.Characters, err = s.charactersOf(ctx, id); err != nil {
			return nil, err
		}
		if d.Recaps, err = s.recapsOf(ctx, id); err != nil {
			return nil, err
		}
		if d.RecapSummary, err = s.recapSummaryOf(ctx, id); err != nil {
			return nil, err
		}
		// A scale is a statement about these members, and the schema refuses one without them.
		if len(d.Characters)+len(d.Recaps) > 0 {
			if d.PositionScale, err = s.positionScaleOf(ctx, id); err != nil {
				return nil, err
			}
		}
	}
	if d.CommunityDescription, err = s.communityDescriptionOf(ctx, id); err != nil {
		return nil, err
	}
	return &d, nil
}

// workForABS returns just the slice of a work absBooksFor consumes: the work
// row, authors, series, print ISBNs, recordings (with narrators/asins/isbns but
// NO chapter count) and the community DESCRIPTION - and none of the
// characters/recaps/recap-summary sidecars. absSearch calls it once per candidate
// on the public /abs/search hot path, so it deliberately skips DB.WorkDetail's ~100+
// discarded round-trips; the description is the one sidecar it carries at all,
// because ABS displays a description and ours is own-words rather than scraped.
//
// genresByWork and descriptionsByWork are the BATCHED maps absSearch resolves
// for the whole candidate set up front - one query each - so this runs no
// per-work query for either. That is the point of passing them: a point lookup
// per candidate is still up to absMaxMatches sequential round trips on an
// unauthenticated public endpoint.
// Returns (nil, nil) when the work is absent.
func (s *DB) workForABS(id string, genresByWork map[string][]string, descriptionsByWork map[string]*DescriptionOut) (*WorkDetail, error) {
	ctx := context.Background()
	var d WorkDetail
	var subtitle, firstPub, desc sql.NullString
	err := s.db.QueryRow(
		`SELECT id, title, subtitle, language, first_published, description FROM works WHERE id=?`, id).
		Scan(&d.ID, &d.Title, &subtitle, &d.Language, &firstPub, &desc)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Subtitle = subtitle.String
	d.FirstPublished = firstPub.String
	d.Description = desc.String

	if d.Authors, err = s.authorsOf(ctx, id); err != nil {
		return nil, err
	}
	d.Genres = genresByWork[id]
	if d.Series, err = s.seriesOf(ctx, id); err != nil {
		return nil, err
	}
	// absBooksFor only reads the work's print ISBN off Xref; skip the other xref
	// identifiers entirely.
	isbns, err := s.workISBNs(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(isbns) > 0 {
		d.Xref = &WorkXref{ISBN: isbns}
	}
	if d.Recordings, err = s.recordingsBase(ctx, id); err != nil {
		return nil, err
	}
	d.CommunityDescription = descriptionsByWork[id]
	return &d, nil
}

// sidecarSchemaVersion is the artifact schema_version that first carried the
// characters/recaps tables. A newer binary may briefly serve an older release,
// so the sidecar queries no-op below it rather than probing for the tables.
const sidecarSchemaVersion = 2

// summarySchemaVersion is the artifact schema_version that first carried the
// recap_summaries table (per-work in_short / ending). A newer binary serving an
// older (v2) release must degrade to "no summary", so the query no-ops below
// this version rather than probing for the table.
const summarySchemaVersion = 3

// genresSchemaVersion is the artifact schema_version that first carried the
// work_genres table. A newer binary serving an older (v3 or earlier) release
// must degrade to "no genres", so the query no-ops below this version rather
// than probing for the table.
const genresSchemaVersion = 4

// redirectSchemaVersion is the artifact schema_version that first carried the
// redirects table (the slug tombstones). A newer binary serving an older release
// must degrade to "no redirects" - a retired slug simply 404s as it did before
// the mechanism existed - so the gate is applied ONCE at load (see
// DB.loadStats, which only asks the table anything at or above this
// version) rather than by probing for the table per request.
const redirectSchemaVersion = 5

// descriptionSchemaVersion is the artifact schema_version that first carried the
// work_descriptions table (the community spoiler-free description). A newer
// binary serving an older release must degrade to "no description" - the pages
// then compose the fact sentence they always did - so the query no-ops below
// this version rather than probing for the table, and an artifact CLAIMING it
// without the table fails to open (loadStats, the redirects precedent).
const descriptionSchemaVersion = 6

// languagesSchemaVersion is the artifact schema_version that first carried the
// LANGUAGES layer: the translations table (translation_of links, works and
// series), the series table's derived language, ordering and ordering_of
// columns, and idx_works_language. A newer binary serving an older release must
// degrade to "no data" - no translation lists, no series language or ordering
// family, no stats census, series memberships in plain id order - so every read
// of those gates on this version, and an artifact CLAIMING it without the table
// or the columns fails to open (loadStats, the redirects precedent).
const languagesSchemaVersion = 7

// librivoxSchemaVersion is the artifact schema_version that first carried the
// LIBRIVOX layer: the recordings' librivox_id, archive_id, link_* (librivox,
// zip, rss, text), copyright_year and added_at columns, chapters.audio_url, the
// people's LibriVox ids and life years, and the work_credits and
// recording_sources tables. A newer binary serving an older release degrades to
// "no data" - no LibriVox fields on a recording, a ?source= filter that matches
// nothing, an empty LibriVox feed - and an artifact CLAIMING it without them
// fails to open (loadStats, the redirects precedent).
const librivoxSchemaVersion = 8

// librivoxRecordingSchemaVersion is the artifact schema_version that first
// carried the LIBRIVOX RECORDING layer: recordings.librivox_title,
// chapters.section_number and the recording_credits, chapter_readers and
// recording_librivox_genres tables - a LibriVox project's own title, section
// numbers, translators, section readers and genre names, which the
// LibriVox-shaped feed answers with. A newer binary serving an older release
// degrades to the feed's earlier answer (the work's title and translators, the
// vocabulary genres, positions as section numbers), and an artifact CLAIMING it
// without them fails to open (loadStats, the redirects precedent).
const librivoxRecordingSchemaVersion = 9

// positionScaleSchemaVersion is the artifact schema_version that first carried the
// position_scales table (the ruler a work's sidecars are numbered on). A newer
// binary serving an older release omits the field, which every consumer must read
// as "numbered on no stated ruler".
const positionScaleSchemaVersion = 10

// storeLinksSchemaVersion is the artifact schema_version that first carried the
// STORE LINKS: recordings.link_audiobookguild and recordings.link_graphicaudio
// (storelinks.go). A newer binary serving an older release states no store link
// on any recording, and an artifact CLAIMING it without the columns fails to
// open (loadStats, the redirects precedent).
const storeLinksSchemaVersion = 11

const (
	// anyRedirectSQL asks whether the tombstone table holds anything, once per
	// snapshot (see DB.hasRedirects).
	anyRedirectSQL = `SELECT EXISTS(SELECT 1 FROM redirects)`
	// anyDescriptionSQL is its twin for the community descriptions, asked once
	// per snapshot for the same two jobs: settle DB.hasDescriptions, and
	// prove the table a version 6 artifact claims actually exists.
	anyDescriptionSQL = `SELECT EXISTS(SELECT 1 FROM work_descriptions)`
	// anyPositionScaleSQL settles DB.hasPositionScales and proves a version 10 claim.
	anyPositionScaleSQL = `SELECT EXISTS(SELECT 1 FROM position_scales)`
	// positionScaleOfSQL reads ONE work's scale off the table's primary key.
	positionScaleOfSQL = `SELECT length, unit, partial FROM position_scales WHERE work_id=?`
	// descriptionOfSQL reads ONE work's description off the table's primary key.
	descriptionOfSQL = `SELECT text, license FROM work_descriptions WHERE work_id=?`
	// redirectTargetSQL resolves one retired slug in one namespace. It reads the
	// artifact's primary key, so it is a point lookup - which is what lets it sit
	// on the miss path of every id route without costing anything measurable.
	redirectTargetSQL = `SELECT new_slug FROM redirects WHERE kind=? AND old_slug=?`

	// anyTranslationSQL settles DB.hasTranslations once per snapshot and
	// proves the table a version 7 artifact claims.
	anyTranslationSQL = `SELECT EXISTS(SELECT 1 FROM translations)`
	// seriesTranslatorsSQL settles DB.seriesTranslators once per snapshot: every
	// series that states a translation_of, read off the translations table by its
	// kind prefix (TestSeriesTranslatorsReadIsIndexed).
	seriesTranslatorsSQL = `SELECT DISTINCT id FROM translations WHERE kind = 'series'`
	// seriesShapeSQL proves the three series columns a version 7 artifact claims -
	// every one the gated reads name - and reads no row (LIMIT 0): a column that is
	// missing fails the PREPARE, which is the whole check.
	seriesShapeSQL = `SELECT language, ordering, ordering_of FROM series LIMIT 0`
	// orderingPrimariesSQL is the set of series some variant names as its primary,
	// read once per snapshot (DB.orderingPrimaries) as a NOT NULL range over
	// idx_series_ordering_of, never a read of the series table.
	orderingPrimariesSQL = `SELECT DISTINCT ordering_of FROM series WHERE ordering_of IS NOT NULL`
	// languageCensusSQL is the stats languages census, read once per snapshot. It
	// walks idx_works_language as a covering index; only the handful of result
	// rows are sorted.
	languageCensusSQL = `SELECT language, COUNT(*) FROM works GROUP BY language ORDER BY COUNT(*) DESC, language`
)

// The translations reads, ONE query per record for both directions of its links:
// the first arm is "what does this translate" (direction 0) and walks the primary
// key (kind, id, target); the second is "what translates this" (direction 1) and
// walks idx_translations_target (kind, target, id), which COVERS it. kind is the
// family spelling, as in the redirects table, and ?1 is the record's id. Each arm
// joins the family it names, so a row pointing at a record the artifact does not
// carry (which pkg/check refuses, but an artifact is data) is dropped rather than
// served as a link to nothing.
//
// The second column is the OTHER record's id read off the translations row (t.target
// in the first arm, t.id in the second) rather than off the joined record, because
// that is what each arm's index is already ordered by: ORDER BY 2 then merges the
// two arms with no sort at all (MERGE (UNION ALL), pinned by
// TestReverseTranslationsUseTheTargetIndex), and each direction comes out in id
// order once translationLinks splits them. A series' derived language is NULL on a
// tie, so its arm COALESCEs it and both families scan three plain strings.
const (
	workTranslationsSQL = `SELECT 0, t.target, w.title, w.language FROM translations t JOIN works w ON w.id = t.target ` +
		`WHERE t.kind = 'works' AND t.id = ?1 ` +
		`UNION ALL SELECT 1, t.id, w.title, w.language FROM translations t JOIN works w ON w.id = t.id ` +
		`WHERE t.kind = 'works' AND t.target = ?1 ORDER BY 2`
	// seriesOriginalsSQL is the series "what does this translate" read with its
	// first column and its id predicate left to the caller: the direction here,
	// the translation's own id in the search page's batch
	// (seriesTranslationOfByIDSQL). One spelling, so the two reads cannot drift.
	seriesOriginalsSQL = `t.target, s.name, COALESCE(s.language, '') FROM translations t JOIN series s ON s.id = t.target ` +
		`WHERE t.kind = 'series' AND `
	seriesTranslationsSQL = `SELECT 0, ` + seriesOriginalsSQL + `t.id = ?1 ` +
		`UNION ALL SELECT 1, t.id, s.name, COALESCE(s.language, '') FROM translations t JOIN series s ON s.id = t.id ` +
		`WHERE t.kind = 'series' AND t.target = ?1 ORDER BY 2`
)

// WorkTranslation is one end of a work's translation link: the other work, its
// title and its language tag (always present - every work states one).
type WorkTranslation struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Language string `json:"language"`
}

// SeriesTranslation is one end of a series' translation link. Language is the
// other series' DERIVED language, omitted where its members tie.
type SeriesTranslation struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language,omitempty"`
}

// translationLinks runs one family's translations query for id and splits it by
// direction: of is what id translates, by is what translates id, each in id order.
// mk builds the family's own shape from (id, title or name, language). It answers
// nil, nil without a query while the artifact holds no translation at all (which
// includes every artifact older than languagesSchemaVersion).
func translationLinks[T any](ctx context.Context, s *DB, query, id string, mk func(id, label, language string) T) (of, by []T, err error) {
	if !s.hasTranslations {
		return nil, nil, nil
	}
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var dir int
		var other, label, lang string
		if err := rows.Scan(&dir, &other, &label, &lang); err != nil {
			return nil, nil, err
		}
		if dir == 0 {
			of = append(of, mk(other, label, lang))
		} else {
			by = append(by, mk(other, label, lang))
		}
	}
	return of, by, rows.Err()
}

// workTranslations returns both directions of a work's translation links.
func (s *DB) workTranslations(ctx context.Context, workID string) (of, by []WorkTranslation, err error) {
	return translationLinks(ctx, s, workTranslationsSQL, workID, func(id, title, lang string) WorkTranslation {
		return WorkTranslation{ID: id, Title: title, Language: lang}
	})
}

// seriesTranslations is workTranslations for a series.
func (s *DB) seriesTranslations(seriesID string) (of, by []SeriesTranslation, err error) {
	return translationLinks(context.Background(), s, seriesTranslationsSQL, seriesID, func(id, name, lang string) SeriesTranslation {
		return SeriesTranslation{ID: id, Name: name, Language: lang}
	})
}

// redirectTarget returns the live slug that the retired slug id now stands for
// in namespace kind, or "" when nothing does - including on any artifact older
// than redirectSchemaVersion, and without a query at all while the table is
// empty, which it is in every release until the first duplicate-merge lands.
//
// ONE lookup is always enough: pkg/check refuses a table where a target is
// itself a source, and the writer collapses chains as they are recorded, so
// following the answer further could only ever return the same slug (see
// model.Redirects).
func (s *DB) redirectTarget(kind model.RedirectKind, id string) (string, error) {
	if !s.hasRedirects {
		return "", nil
	}
	var to string
	err := s.db.QueryRow(redirectTargetSQL, string(kind), id).Scan(&to)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return to, nil
}

// charactersOf returns the per-work character sidecar entries in authored order,
// or nil when the work has none (or the artifact predates the sidecar tables).
func (s *DB) charactersOf(ctx context.Context, workID string) ([]CharacterOut, error) {
	if s.schemaVersion < sidecarSchemaVersion {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, role, reveal_chapter, description, wikidata, goodreads FROM characters WHERE work_id=? ORDER BY ord`, workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []CharacterOut
	for rows.Next() {
		var c CharacterOut
		var role, desc, wiki, gr sql.NullString
		if err := rows.Scan(&c.ID, &c.Name, &role, &c.Reveal.Chapter, &desc, &wiki, &gr); err != nil {
			return nil, err
		}
		c.Role, c.Description = role.String, desc.String
		if wiki.String != "" || gr.String != "" {
			c.Xref = &CharacterXref{Wikidata: wiki.String, Goodreads: gr.String}
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	arows, err := s.db.QueryContext(ctx, characterAliasSQL, workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = arows.Close() }()
	aliases := map[string][]string{}
	for arows.Next() {
		var cid, alias string
		if err := arows.Scan(&cid, &alias); err != nil {
			return nil, err
		}
		aliases[cid] = append(aliases[cid], alias)
	}
	if err := arows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Aliases = aliases[out[i].ID]
	}
	return out, nil
}

// recapsOf returns the per-work recap sidecar entries ordered by position, or
// nil when the work has none (or the artifact predates the sidecar tables).
func (s *DB) recapsOf(ctx context.Context, workID string) ([]RecapOut, error) {
	if s.schemaVersion < sidecarSchemaVersion {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT through_chapter, scope, text FROM recaps WHERE work_id=? ORDER BY through_chapter`, workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RecapOut
	for rows.Next() {
		var r RecapOut
		var scope sql.NullString
		if err := rows.Scan(&r.Through.Chapter, &scope, &r.Text); err != nil {
			return nil, err
		}
		r.Scope = scope.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// recapSummaryOf returns the per-work whole-book summary (in_short / ending), or
// nil when the work has none (or the artifact predates the recap_summaries
// table). A row present with both fields empty is treated as no summary.
func (s *DB) recapSummaryOf(ctx context.Context, workID string) (*RecapSummaryOut, error) {
	if s.schemaVersion < summarySchemaVersion {
		return nil, nil
	}
	var inShort, ending sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT in_short, ending FROM recap_summaries WHERE work_id=?`, workID).
		Scan(&inShort, &ending)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if inShort.String == "" && ending.String == "" {
		return nil, nil
	}
	return &RecapSummaryOut{InShort: inShort.String, Ending: ending.String}, nil
}

// communityDescriptionOf returns the work's CC BY-SA spoiler-free description,
// or nil when it has none (or the artifact predates the work_descriptions
// table, or the table is empty). One point lookup on the table's primary key,
// which is why it needs no entry in TestServeLookupsAreIndexed - the same shape,
// and the same reason, as recapSummaryOf above.
//
// The hasDescriptions gate (settled once at load, DB.hasDescriptions) is
// what keeps it free until the layer has data: the work page, both guide pages
// and the ABS candidates all reach this on ORDINARY 200 paths, so an empty table
// would otherwise cost a round trip per request to learn there is nothing there.
//
// A non-nil result ALWAYS carries text: work_descriptions.text is NOT NULL and
// the schema puts a 200-character floor under it, so unlike its recap_summaries
// neighbour there is no "states nothing" row to filter out. That is the
// invariant the license boundary rests on - a CommunityDescription present means
// CC BY-SA prose is present - so a third state must not be invented here.
func (s *DB) communityDescriptionOf(ctx context.Context, workID string) (*DescriptionOut, error) {
	if !s.hasDescriptions {
		return nil, nil
	}
	var text, license string
	err := s.db.QueryRowContext(ctx, descriptionOfSQL, workID).Scan(&text, &license)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &DescriptionOut{Text: text, License: license}, nil
}

// positionScaleOf returns the work's stated scale, or nil when it has none. Gated
// by the load-time memo (DB.hasPositionScales), so an older artifact and an empty
// table cost no query.
func (s *DB) positionScaleOf(ctx context.Context, workID string) (*model.PositionScale, error) {
	if !s.hasPositionScales {
		return nil, nil
	}
	var out model.PositionScale
	var partial int
	err := s.db.QueryRowContext(ctx, positionScaleOfSQL, workID).Scan(&out.Length, &out.Unit, &partial)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.Partial = partial != 0
	return &out, nil
}

// descriptionsForWorks fetches the community description of every given work in
// ONE query, mirroring genresForWorks: /abs/search resolves the whole candidate
// set up front so workForABS makes no per-candidate read on the public hot path.
// Up to absMaxMatches sequential point lookups is exactly the N+1 the batched
// genre map two lines above it exists to avoid, and the two are resolved
// together. An empty input, an artifact predating the table, or an empty table
// yields an empty map.
func (s *DB) descriptionsForWorks(workIDs []string) (map[string]*DescriptionOut, error) {
	out := make(map[string]*DescriptionOut, len(workIDs))
	if len(workIDs) == 0 || !s.hasDescriptions {
		return out, nil
	}
	placeholders := make([]string, len(workIDs))
	args := make([]any, len(workIDs))
	for i, id := range workIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.Query(
		`SELECT work_id, text, license FROM work_descriptions WHERE work_id IN (`+
			strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var wid, text, license string
		if err := rows.Scan(&wid, &text, &license); err != nil {
			return nil, err
		}
		out[wid] = &DescriptionOut{Text: text, License: license}
	}
	return out, rows.Err()
}

// seriesOfSQL is a work's series memberships, for the work detail, in the order
// membershipColumns chooses - the order firstSeriesByWorkSQL cards by, so series[0]
// of the work page, its JSON-LD isPartOf and the card agree about which series a
// work is in.
func seriesOfSQL(orderings bool) string {
	orderingOf, order := membershipColumns(orderings)
	return `SELECT s.id, s.name, sw.position, ` + orderingOf + ` FROM series_works sw JOIN series s ON s.id = sw.series_id ` +
		`WHERE sw.work_id=? ORDER BY ` + order
}

func (s *DB) seriesOf(ctx context.Context, workID string) ([]SeriesRef, error) {
	rows, err := s.db.QueryContext(ctx, seriesOfSQL(s.hasOrderings()), workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SeriesRef{}
	for rows.Next() {
		var sr SeriesRef
		var orderingOf sql.NullString
		if err := rows.Scan(&sr.ID, &sr.Name, &sr.Position, &orderingOf); err != nil {
			return nil, err
		}
		sr.OrderingOf = orderingOf.String
		out = append(out, sr)
	}
	return out, rows.Err()
}

// workGenres returns a work's normalized genre slugs ascending, or nil when the
// work has none (or the artifact predates the work_genres table). Genres are a
// set, so genre is the order (checkGenresSorted pins the authored files to the
// same ascending order).
func (s *DB) workGenres(ctx context.Context, workID string) ([]string, error) {
	if s.schemaVersion < genresSchemaVersion {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT genre FROM work_genres WHERE work_id=? ORDER BY genre`, workID)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

func (s *DB) workISBNs(ctx context.Context, workID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT isbn FROM work_isbns WHERE work_id=? ORDER BY isbn`, workID)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// recordingsBase fetches a work's recordings with their narrators, ASINs,
// ISBNs and derived purchase links, but WITHOUT the per-recording chapter
// count. recordingsOf adds the count on top; the ABS path (workForABS) reuses
// this directly, since it never reads the count - a hot public endpoint should
// not run a COUNT(*) per recording it discards. The purchase links stay here
// even though ABS discards those too: they are pure in-memory derivation,
// nanoseconds beside this function's per-recording queries, and deriving at
// construction means no future recordingDetail surface can silently omit them
// (omitempty would hide the gap).
func (s *DB) recordingsBase(ctx context.Context, workID string) ([]RecordingDetail, error) {
	librivox, store := s.hasLibrivoxLayer(), s.hasStoreLinks()
	rows, err := s.db.QueryContext(ctx, recordingsOfSQL(librivox, store, s.hasAbridgement()), workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var recs []RecordingDetail
	for rows.Next() {
		var rd RecordingDetail
		var abridged int
		var runtime, lvID, copyright sql.NullInt64
		var release, publisher, cover, archive, lvLink, zip, rss, text, guild, graphic sql.NullString
		dst := []any{&rd.ID, &abridged, &rd.Language, &rd.Abridgement, &runtime, &release, &publisher, &cover}
		if librivox {
			dst = append(dst, &lvID, &archive, &lvLink, &zip, &rss, &text, &copyright)
		}
		if store {
			dst = append(dst, &guild, &graphic)
		}
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		rd.Abridged = abridged != 0
		rd.RuntimeMin = int(runtime.Int64)
		rd.ReleaseDate = release.String
		rd.Publisher = publisher.String
		rd.CoverURL = cover.String
		rd.LibrivoxID = int(lvID.Int64)
		rd.ArchiveID = archive.String
		rd.CopyrightYear = int(copyright.Int64)
		if links := (model.RecordingLinks{
			Librivox: lvLink.String, Zip: zip.String, RSS: rss.String, Text: text.String,
			AudiobookGuild: guild.String, GraphicAudio: graphic.String,
		}); links != (model.RecordingLinks{}) {
			rd.Links = &links
		}
		recs = append(recs, rd)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range recs {
		rid := recs[i].ID
		if recs[i].Narrators, err = s.narratorsOf(ctx, workID, rid); err != nil {
			return nil, err
		}
		if recs[i].ASIN, err = s.asinsOf(ctx, workID, rid); err != nil {
			return nil, err
		}
		if recs[i].ISBN, err = s.recordingISBNs(ctx, workID, rid); err != nil {
			return nil, err
		}
		recs[i].PurchaseLinks = slices.Concat(librivoxPurchaseLinks(recs[i]), storePurchaseLinks(recs[i].Links),
			derivedPurchaseLinks(recs[i].ASIN, recs[i].ISBN))
	}
	return recs, nil
}

func (s *DB) recordingsOf(ctx context.Context, workID string) ([]RecordingDetail, error) {
	recs, err := s.recordingsBase(ctx, workID)
	if err != nil {
		return nil, err
	}
	for i := range recs {
		if err = s.db.QueryRowContext(ctx, recordingCountSQL, workID, recs[i].ID).
			Scan(&recs[i].ChapterCount); err != nil {
			return nil, err
		}
	}
	return recs, nil
}

// recordingsOfSQL reads a work's recordings, with the LibriVox columns from
// librivoxSchemaVersion on and the store links from storeLinksSchemaVersion on
// (an older artifact has none of them to name).
func recordingsOfSQL(librivox, store, abridgement bool) string {
	cols := `id, abridged, language, ` + abridgementColumn("", abridgement) + `, runtime_min, release_date, publisher, cover_url`
	if librivox {
		cols += `, librivox_id, archive_id, link_librivox, link_zip, link_rss, link_text, copyright_year`
	}
	if store {
		cols += `, ` + storeLinkColumns
	}
	return `SELECT ` + cols + ` FROM recordings WHERE work_id=? ORDER BY id`
}

// The per-recording queries. GET /works/{id} runs all three once per recording,
// so their plans are the ones the covering indexes exist for; they are named
// constants so the index guard checks the real text.
const (
	narratorsOfSQL = `SELECT p.id, p.name FROM recording_narrators rn JOIN people p ON p.id = rn.person_id ` +
		`WHERE rn.work_id=? AND rn.recording_id=? ORDER BY rn.ord`
	asinsOfSQL        = `SELECT region, asin FROM recording_asins WHERE work_id=? AND recording_id=? ORDER BY region, asin`
	recordingISBNsSQL = `SELECT isbn FROM recording_isbns WHERE work_id=? AND recording_id=? ORDER BY isbn`
	characterAliasSQL = `SELECT character_id, alias FROM character_aliases WHERE work_id=? ORDER BY character_id, ord`
	recordingCountSQL = `SELECT COUNT(*) FROM chapters WHERE work_id=? AND recording_id=?`
)

func (s *DB) narratorsOf(ctx context.Context, workID, rid string) ([]PersonRef, error) {
	rows, err := s.db.QueryContext(ctx, narratorsOfSQL, workID, rid)
	if err != nil {
		return nil, err
	}
	return scanPersonRefs(rows)
}

func (s *DB) asinsOf(ctx context.Context, workID, rid string) ([]ASINRef, error) {
	rows, err := s.db.QueryContext(ctx, asinsOfSQL, workID, rid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ASINRef{}
	for rows.Next() {
		var a ASINRef
		if err := rows.Scan(&a.Region, &a.ASIN); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *DB) recordingISBNs(ctx context.Context, workID, rid string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, recordingISBNsSQL, workID, rid)
	if err != nil {
		return nil, err
	}
	out, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// ---- chapters ---------------------------------------------------------------

type ChapterOut struct {
	Title    string `json:"title"`
	StartMS  int64  `json:"start_ms"`
	LengthMS int64  `json:"length_ms"`
	// AudioURL is the chapter's own audio file, for a recording published one
	// file per section (a LibriVox chapter's archive.org MP3); omitted otherwise.
	AudioURL string `json:"audio_url,omitempty"`
}

// chaptersOfSQL reads one recording's chapters, with the audio_url column from
// librivoxSchemaVersion on.
func chaptersOfSQL(librivox bool) string {
	cols := `title, start_ms, length_ms`
	if librivox {
		cols += `, audio_url`
	}
	return `SELECT ` + cols + ` FROM chapters WHERE work_id=? AND recording_id=? ORDER BY idx`
}

// Chapters is one recording's whole chapter list in order - the
// GET /works/{id}/recordings/{rid}/chapters document - and an empty list for a
// pair the catalogue does not hold (a recording may legitimately have none).
// RecordingChapters is the bounded page of it that metaserve's chapters page
// renders, beside the work card and recording summary.
func (s *DB) Chapters(workID, rid string) ([]ChapterOut, error) {
	librivox := s.hasLibrivoxLayer()
	rows, err := s.db.Query(chaptersOfSQL(librivox), workID, rid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ChapterOut{}
	for rows.Next() {
		var c ChapterOut
		var audio sql.NullString
		dst := []any{&c.Title, &c.StartMS, &c.LengthMS}
		if librivox {
			dst = append(dst, &audio)
		}
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		c.AudioURL = audio.String
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- person -----------------------------------------------------------------

type NarratedEntry struct {
	Work        *WorkCard `json:"work"`
	RecordingID string    `json:"recording_id"`
}

// PersonDetail is one person plus a PAGE of each credit list. The totals are
// the unpaged counts, so a client can tell that it is seeing a slice and page
// through it; limit/offset echo the window that was applied. Both lists use the
// same window (a person page shows both side by side).
//
// The lists are paginated because a person's credits are unbounded: corporate
// credits ("Full Cast", "Audible Studios") already narrate ~2,000 works at 9.5k
// works and grow with the catalogue. The new fields are additive - existing
// consumers that read only authored/narrated keep working.
type PersonDetail struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SortName string `json:"sort_name,omitempty"`
	// Description says who the person is, in the project's own words (plain text,
	// CC0). Omitted when the record has none.
	Description string `json:"description,omitempty"`
	// Portraits are fanart.tv portrait URLs, one per stated style (artifact
	// portraitsSchemaVersion). Omitted when the person states none, and on an
	// older artifact. The image is fanart.tv's, referenced by URL.
	Portraits     *model.PersonPortraits `json:"portraits,omitempty"`
	Authored      []*WorkCard            `json:"authored"`
	Narrated      []NarratedEntry        `json:"narrated"`
	AuthoredTotal int                    `json:"authored_total"`
	NarratedTotal int                    `json:"narrated_total"`
	// Translated is the recordings this person is credited on as translator in
	// the recording's own credits (a LibriVox project's translator, the
	// LIBRIVOX RECORDING layer), paged like Narrated. Omitted, with its total,
	// when there are none - and on an artifact older than
	// librivoxRecordingSchemaVersion; a page past the list's end omits
	// Translated alone (its total still says how many there are). A translator a work credits is in Authored
	// already (the work's authors carry its translators).
	Translated      []NarratedEntry `json:"translated,omitempty"`
	TranslatedTotal int             `json:"translated_total,omitempty"`
	Limit           int             `json:"limit"`
	Offset          int             `json:"offset"`
}

// The person page's queries, a total and a page per list. Each total counts over exactly the join its
// page query pages, so the total and the list can never disagree; they are named
// constants so the index guard EXPLAINs what actually runs. Every list is
// ordered by work title under the browse directories' NOCASE collation, then
// its ids, as the recording credits are (personRecordingOrderSQL), so all of a
// person's lists agree; each is reached through the person index and sorted in
// a temp b-tree either way, so the collation costs no index.
const (
	authoredTotalSQL = `SELECT COUNT(*) FROM work_authors wa JOIN works w ON w.id = wa.work_id WHERE wa.person_id=?`
	narratedTotalSQL = `SELECT COUNT(*) FROM recording_narrators rn JOIN works w ON w.id = rn.work_id WHERE rn.person_id=?`

	authoredPageSQL = `SELECT wa.work_id FROM work_authors wa JOIN works w ON w.id = wa.work_id WHERE wa.person_id=? ` +
		`ORDER BY w.title COLLATE NOCASE, wa.work_id LIMIT ? OFFSET ?`
	narratedPageSQL = `SELECT rn.work_id, rn.recording_id FROM recording_narrators rn JOIN works w ON w.id = rn.work_id ` +
		`WHERE rn.person_id=?` + personRecordingOrderSQL + ` LIMIT ? OFFSET ?`

	// The translated list (librivoxRecordingSchemaVersion): a recording's own
	// translator credits, through idx_recording_credits_person.
	translatedTotalSQL = `SELECT COUNT(*) FROM recording_credits rc JOIN works w ON w.id = rc.work_id ` +
		`WHERE rc.person_id=? AND rc.role = '` + model.RoleTranslator + `'`
	translatedPageSQL = `SELECT rc.work_id, rc.recording_id FROM recording_credits rc JOIN works w ON w.id = rc.work_id ` +
		`WHERE rc.person_id=? AND rc.role = '` + model.RoleTranslator + `' ORDER BY w.title COLLATE NOCASE, rc.work_id, rc.recording_id LIMIT ? OFFSET ?`
)

// Person returns one page of a Person's authored, narrated and (version 9)
// recording-translated credits. limit and offset are applied to each list
// independently (each is ordered by work title, then id, so the window is
// stable across requests on one artifact).
func (s *DB) Person(id string, limit, offset int) (*PersonDetail, error) {
	var d PersonDetail
	var sortName, description sql.NullString
	err := s.db.QueryRow(`SELECT id, name, sort_name, description FROM people WHERE id=?`, id).Scan(&d.ID, &d.Name, &sortName, &description)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.SortName, d.Description = sortName.String, description.String
	d.Limit, d.Offset = limit, offset
	if d.Portraits, err = s.personPortraits(id); err != nil {
		return nil, err
	}

	// The totals count over the SAME join as the page queries, so "showing 4 of
	// 5" can never be reported when the 5th row references a work the artifact
	// does not carry: such a row is dropped from the page and must not be counted
	// in the total either.
	if d.AuthoredTotal, err = s.scalarInt(authoredTotalSQL, id); err != nil {
		return nil, err
	}
	if d.NarratedTotal, err = s.scalarInt(narratedTotalSQL, id); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(authoredPageSQL, id, limit, offset)
	if err != nil {
		return nil, err
	}
	authoredIDs, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	if d.Authored, err = s.cards(authoredIDs); err != nil {
		return nil, err
	}
	if d.Authored == nil {
		d.Authored = []*WorkCard{}
	}

	if d.Narrated, err = s.recordingEntries(narratedPageSQL, id, limit, offset); err != nil {
		return nil, err
	}
	if s.hasLibrivoxRecordingLayer() {
		if d.TranslatedTotal, err = s.scalarInt(translatedTotalSQL, id); err != nil {
			return nil, err
		}
		if d.TranslatedTotal > 0 {
			if d.Translated, err = s.recordingEntries(translatedPageSQL, id, limit, offset); err != nil {
				return nil, err
			}
		}
	}
	return &d, nil
}

// recordingEntries runs one of the person page's (work, recording) page queries
// and resolves each row's work card, dropping a row whose work the artifact does
// not carry; never nil.
func (s *DB) recordingEntries(query, id string, limit, offset int) ([]NarratedEntry, error) {
	rows, err := s.db.Query(query, id, limit, offset)
	if err != nil {
		return nil, err
	}
	credits, err := scanPairs(rows, func(workID, rid string) narratedCredit {
		return narratedCredit{workID: workID, recordingID: rid}
	})
	if err != nil {
		return nil, err
	}
	workIDs := make([]string, len(credits))
	for i, c := range credits {
		workIDs[i] = c.workID
	}
	byID, err := s.cardsByID(context.Background(), workIDs)
	if err != nil {
		return nil, err
	}
	out := []NarratedEntry{}
	for _, c := range credits {
		if card := byID[c.workID]; card != nil {
			out = append(out, NarratedEntry{Work: card, RecordingID: c.recordingID})
		}
	}
	return out, nil
}

// narratedCredit is one row of a narrator's credit list: which recording of
// which work. The same work appears once per recording the person narrated.
type narratedCredit struct{ workID, recordingID string }

// seriesMember is one row of a series' membership: a work and its position
// string ("2", "2.5", "1-3.5").
type seriesMember struct{ workID, position string }

// scanPairs collects two-column rows through mk and closes rows. The membership
// lists it reads are resolved to work cards in one batch afterwards, so the row
// set is materialized first rather than built card-by-card inside the scan.
func scanPairs[T any](rows *sql.Rows, mk func(first, second string) T) ([]T, error) {
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, mk(a, b))
	}
	return out, rows.Err()
}

// ---- series -----------------------------------------------------------------

type SeriesEntry struct {
	Position string    `json:"position"`
	Work     *WorkCard `json:"work"`
}

// SeriesDetail is a series plus its member works in position order. WorksTotal
// is the unpaged membership count and Limit/Offset echo the window that was
// applied (Limit 0 = the whole series, the default - see DB.Series). The
// three fields are additive; a consumer reading only works is unaffected.
//
// The LANGUAGES fields are additive and all omitempty, and every one is absent on
// an artifact older than languagesSchemaVersion: Language is DERIVED at build
// (the strict plurality of the members' primary subtags, absent on a tie), Ordering and
// OrderingOf are what the record states, TranslationOf/Translations are the two
// directions of the series' translation links, and Orderings is the whole
// ordering FAMILY this series belongs to - the primary first, then its variants
// in id order - present on the primary and on every variant alike, and omitted
// when the series has no variant ordering at all.
type SeriesDetail struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Language      string              `json:"language,omitempty"`
	Ordering      string              `json:"ordering,omitempty"`
	OrderingOf    string              `json:"ordering_of,omitempty"`
	Authors       []PersonRef         `json:"authors"`
	Works         []SeriesEntry       `json:"works"`
	WorksTotal    int                 `json:"works_total"`
	Limit         int                 `json:"limit"`
	Offset        int                 `json:"offset"`
	TranslationOf []SeriesTranslation `json:"translation_of,omitempty"`
	Translations  []SeriesTranslation `json:"translations,omitempty"`
	Orderings     []SeriesOrdering    `json:"orderings,omitempty"`
}

// SeriesOrdering is one member of a series' ordering family: the series and the
// reading order its positions state (omitted where the record states none - a
// primary need not say it is the publication order).
type SeriesOrdering struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Ordering string `json:"ordering,omitempty"`
}

// The series detail queries. seriesMembersPageSQL and seriesMembersTotalSQL join
// works so WorksTotal counts exactly the members that can be rendered: a
// membership row pointing at a work the artifact does not carry is dropped from
// the list, so counting it in the total would report a page shorter than it
// claims.
const (
	// seriesNameSQL is the header without the id, for the caller that already
	// holds it (see seriesName). Reading a column back to discard it is a scan
	// target a reader has to stop and account for.
	seriesNameSQL    = `SELECT name FROM series WHERE id=?`
	seriesAuthorsSQL = `SELECT p.id, p.name FROM series_authors sa JOIN people p ON p.id = sa.person_id ` +
		`WHERE sa.series_id=? ORDER BY sa.ord`
	// seriesPositionStartSQL is the numeric start of a member's position, the
	// first key of seriesMemberOrderSQL: SQLite's CAST reads the longest numeric
	// prefix, so "2.5" is 2.5 and the range "1-3.5" starts at 1. The watch feed
	// selects it rather than parsing the position in Go, so the one cross-series
	// order computed outside SQL still keys on this expression.
	seriesPositionStartSQL = `CAST(sw.position AS REAL)`
	// seriesMemberOrderSQL is THE series member order, the one DB.Series, the
	// listening guide (both through seriesMembersPageSQL) and the coverage
	// browser's gap list read: the series, then the numeric start of the position,
	// then the position string, then the work id, so ties are stable. The series
	// key is a no-op under a single-series WHERE; it is there so the whole-table
	// read (positionsBySeries) has the index's own key order and walks it with no
	// sort. Every reader walks idx_series_works_position, whose key is exactly
	// these columns; an artifact without that index sorts the same rows in a temp
	// b-tree, with the same answer.
	seriesMemberOrderSQL = ` ORDER BY sw.series_id, ` + seriesPositionStartSQL + `, sw.position, sw.work_id`
	// seriesMembersPageSQL is one window of the membership in that order
	// (DB.seriesMemberPage); a negative LIMIT reads to the end.
	seriesMembersPageSQL = `SELECT sw.work_id, sw.position FROM series_works sw JOIN works w ON w.id = sw.work_id ` +
		`WHERE sw.series_id=?` + seriesMemberOrderSQL + ` LIMIT ? OFFSET ?`
	// seriesMembersTotalSQL counts the members seriesMembersPageSQL can return.
	seriesMembersTotalSQL = `SELECT COUNT(*) FROM series_works sw JOIN works w ON w.id=sw.work_id WHERE sw.series_id=?`
	// seriesOrderingFamilySQL reads a whole ordering family from its PRIMARY's id
	// (?1): the primary by its primary key and every variant naming it through
	// idx_series_ordering_of, the primary first (its ordering_of is NULL -
	// pkg/check keeps a family one hop deep), then the variants in id order.
	seriesOrderingFamilySQL = `SELECT id, name, ordering FROM series WHERE id = ?1 OR ordering_of = ?1 ` +
		`ORDER BY (ordering_of IS NOT NULL), id`
)

// seriesHeaderSQL is the series page's header row. A languages-era artifact
// carries three more columns on the same primary-key row (seriesLayerCols).
func seriesHeaderSQL(languages bool) string {
	return `SELECT id, name, ` + seriesLayerCols(languages, "", "language", "ordering", "ordering_of") + ` FROM series WHERE id=?`
}

// seriesLayerCols spells the series columns that arrived with the languages layer
// (language, ordering, ordering_of), each behind alias, for a text that reads them.
// An artifact older than languagesSchemaVersion has none of them, so there each
// is NULL instead and the text scans into the same shape either way.
func seriesLayerCols(languages bool, alias string, cols ...string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = "NULL"
		if languages {
			out[i] = alias + c
		}
	}
	return strings.Join(out, ", ")
}

// seriesName reads a series' name and nothing else, reporting whether the series
// exists at all. It is what a caller that does not want the MEMBERSHIP asks (the
// watch feed, which then selects the few members that can be news):
// DB.Series materializes a card per member, which is the right answer for
// the series page and a whole catalogue read for a feed that keeps a handful of
// them.
//
// It hands back the name rather than a SeriesDetail because a SeriesDetail with
// two of its fields filled is a lie about the other four - a caller has no way
// to tell an empty membership from an unread one.
func (s *DB) seriesName(id string) (name string, ok bool, err error) {
	switch err := s.db.QueryRow(seriesNameSQL, id).Scan(&name); {
	case err == sql.ErrNoRows:
		return "", false, nil
	case err != nil:
		return "", false, err
	}
	return name, true, nil
}

// watchMember is one series membership the watch feed may report: the series it
// is reported under, the work, its position and the two facts the feed's rule
// turns on, with no card built. seriesID and seriesName are filled by the
// caller - the query reads one series at a time and already knows which - and
// the name is what the emitted item is titled under when a work belongs to
// several watched series.
type watchMember struct {
	seriesID   string // a sort key; see DB.watchFeed
	seriesName string
	workID     string
	position   string
	// start is seriesPositionStartSQL's reading of position, which the feed's
	// cross-series sort keys on (see DB.watchFeed).
	start   float64
	addedAt sql.NullString
}

// watchMembersSQL reads a series' membership WITHOUT resolving a card per
// member: the work id, the position, its numeric start and works.added_at, which is one of the two
// facts watchItem judges a member by (the other, the release date, is read for
// every watched series at once - see DB.selectWatchCandidates).
//
// It exists because the feed reads up to 200 series and keeps only what falls
// inside a rolling window (90 days by default). DB.Series builds a card,
// its authors, its first series membership and its recordings' facts for every
// member, which for a 200-slug request materialized a large part of the
// catalogue and then threw nearly all of it away.
const watchMembersSQL = `SELECT sw.work_id, sw.position, ` + seriesPositionStartSQL + `, w.added_at ` +
	`FROM series_works sw JOIN works w ON w.id = sw.work_id WHERE sw.series_id = ?`

// watchMembers returns one series' membership with the cards unresolved, each
// member stamped with the series id and the name it is reported under (the
// caller resolved the name to reach this id, so nothing re-reads it).
func (s *DB) watchMembers(seriesID, seriesName string) ([]watchMember, error) {
	rows, err := s.db.Query(watchMembersSQL, seriesID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []watchMember
	for rows.Next() {
		m := watchMember{seriesID: seriesID, seriesName: seriesName}
		if err := rows.Scan(&m.workID, &m.position, &m.start, &m.addedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Series returns a Series with its member works. limit 0 means "all works",
// which is the endpoint's DEFAULT: unlike a person's credit list, Series
// membership is bounded by what a Series is (175 works at the top of the
// catalogue today), and audiosilo-server's /libraries/{id}/meta composes the
// player's Series rail from the full list (workspace CROSS-REPO.md section 17) -
// truncating it by default would silently shorten that rail. Pagination is
// available for a client that wants it, and the member cards are resolved in a
// fixed number of queries either way.
//
// The window is read in SQL, in seriesMemberOrderSQL's order, through the same
// seriesMemberPage the listening guide pages with, so the two lists cannot
// disagree on a member's place.
func (s *DB) Series(id string, limit, offset int) (*SeriesDetail, error) {
	var d SeriesDetail
	var lang, ordering, orderingOf sql.NullString
	err := s.db.QueryRow(seriesHeaderSQL(s.schemaVersion >= languagesSchemaVersion), id).
		Scan(&d.ID, &d.Name, &lang, &ordering, &orderingOf)
	d.Language, d.Ordering, d.OrderingOf = lang.String, ordering.String, orderingOf.String
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Limit, d.Offset = limit, offset
	if d.TranslationOf, d.Translations, err = s.seriesTranslations(id); err != nil {
		return nil, err
	}
	if d.Orderings, err = s.orderingFamily(&d); err != nil {
		return nil, err
	}

	arows, err := s.db.Query(seriesAuthorsSQL, id)
	if err != nil {
		return nil, err
	}
	if d.Authors, err = scanPersonRefs(arows); err != nil {
		return nil, err
	}

	members, total, err := s.seriesMemberPage(context.Background(), id, limit, offset)
	if err != nil {
		return nil, err
	}
	d.WorksTotal = total

	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.workID
	}
	byID, err := s.cardsByID(context.Background(), ids)
	if err != nil {
		return nil, err
	}
	d.Works = []SeriesEntry{}
	for _, m := range members {
		if card := byID[m.workID]; card != nil {
			d.Works = append(d.Works, SeriesEntry{Position: m.position, Work: card})
		}
	}
	return &d, nil
}

// seriesMemberPage reads one window of a series' members in seriesMemberOrderSQL's
// order, and the member total: the read DB.Series and the listening guide share.
// A limit of 0 or less reads to the end (DB.Series' "all") and a negative offset
// reads from the start.
func (s *DB) seriesMemberPage(ctx context.Context, id string, limit, offset int) ([]seriesMember, int, error) {
	sqlLimit := limit
	if sqlLimit <= 0 {
		sqlLimit = -1 // SQLite reads a negative LIMIT as no limit
	}
	offset = max(offset, 0)
	rows, err := s.db.QueryContext(ctx, seriesMembersPageSQL, id, sqlLimit, offset)
	if err != nil {
		return nil, 0, err
	}
	members, err := scanPairs(rows, func(workID, pos string) seriesMember {
		return seriesMember{workID: workID, position: pos}
	})
	if err != nil {
		return nil, 0, err
	}
	if (limit <= 0 || len(members) < limit) && (offset == 0 || len(members) > 0) {
		// The window ended before its limit, so it reached the last member: the
		// total is the offset plus what it read, and the count would read the
		// same rows again. That covers the default request (the player's rail
		// asks for every member) and any tail page. Only an empty window past
		// offset 0 cannot tell where the membership ended, so that one counts.
		return members, offset + len(members), nil
	}
	var total int
	if err := s.db.QueryRowContext(ctx, seriesMembersTotalSQL, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	return members, total, nil
}

// orderingFamily returns the ordering family d belongs to (see SeriesDetail), or
// nil when it has none. Only a variant (one naming a primary) or a series some
// variant names (DB.orderingPrimaries) HAS a family, so every other series -
// all of them on an artifact carrying no ordering, and on every artifact older than
// languagesSchemaVersion - is answered without a query.
func (s *DB) orderingFamily(d *SeriesDetail) ([]SeriesOrdering, error) {
	if d.OrderingOf == "" && !s.orderingPrimaries[d.ID] {
		return nil, nil
	}
	// The family's primary is model.Series.OrderingPrimary's answer, asked of the
	// two fields the header read, so "which series heads the family" has one
	// definition across check, repair and serve.
	primary := (&model.Series{ID: d.ID, OrderingOf: d.OrderingOf}).OrderingPrimary()
	rows, err := s.db.Query(seriesOrderingFamilySQL, primary)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SeriesOrdering
	for rows.Next() {
		var o SeriesOrdering
		var ordering sql.NullString
		if err := rows.Scan(&o.ID, &o.Name, &ordering); err != nil {
			return nil, err
		}
		o.Ordering = ordering.String
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// A primary alone is no family: the list exists to offer another order.
	if len(out) < 2 {
		return nil, nil
	}
	return out, nil
}

// parsePositionRange reads a series position's numeric span. It is
// model.ParsePositionRange, aliased here under the name this package's callers
// (the coverage browser's gap set, seriespos.go's positionsEqual) already read.
//
// The implementation MOVED to pkg/model, beside the schema's position rules, when
// the consumer this comment used to anticipate turned up: internal/audit judges
// range bounds and slot identity with the same grammar, and pkg/model is the leaf
// both packages can reach. The alias stays so there is one call shape in here and
// still exactly one definition anywhere.
var parsePositionRange = model.ParsePositionRange

// ---- lookup -----------------------------------------------------------------

type lookupResult struct {
	Work        *WorkCard `json:"work"`
	RecordingID string    `json:"recording_id"`
}

func (s *DB) lookup(ctx context.Context, asin, isbn string) (*lookupResult, error) {
	workID, rid, found, err := s.lookupIDs(ctx, asin, isbn)
	if err != nil || !found {
		return nil, err
	}
	card, err := s.workCard(ctx, workID)
	if err != nil {
		return nil, err
	}
	if card == nil {
		return nil, nil
	}
	return &lookupResult{Work: card, RecordingID: rid}, nil
}

// knownASINsSQL is KnownASINs' batch, rendered as the index guard EXPLAINs it.
func knownASINsSQL(ph string) string {
	return `SELECT asin FROM recording_asins WHERE asin IN (` + ph + `)`
}

// KnownASINs answers which of asins this artifact holds: the subset some
// recording carries, in any marketplace region, as a set. It is the read
// metaserve's intake queue drops known ASINs with, so "known" means what
// lookup?asin= would answer 200 for, redirects and works/match aside. An ASIN the
// set does not name is unknown to this artifact, nothing more. The comparison is
// exact: the catalogue's ASINs are upper case by schema, so a lower-case spelling
// is simply not held.
func (s *DB) KnownASINs(ctx context.Context, asins []string) (map[string]bool, error) {
	known := make(map[string]bool)
	err := eachChunk(asins, func(ph string, args []any) error {
		rows, err := s.db.QueryContext(ctx, knownASINsSQL(ph), args...)
		if err != nil {
			return err
		}
		held, err := scanIDs(rows)
		if err != nil {
			return err
		}
		for _, asin := range held {
			known[asin] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return known, nil
}

// lookupIDs resolves an identifier to the work and recording it names, without
// building the work's card: the ASIN when both are given, else the ISBN (a
// recording's, then a work's print ISBN, which points at its first recording).
// lookup composes the card from it and the ABS facade needs only the ids. found is
// false when the identifier names nothing.
func (s *DB) lookupIDs(ctx context.Context, asin, isbn string) (workID, rid string, found bool, err error) {
	workID, rid, found, err = s.identifiedIDs(ctx, asin, isbn)
	if found && rid == "" {
		// A print ISBN names no recording: point at the work's first, if it has one.
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM recordings WHERE work_id=? ORDER BY id LIMIT 1`, workID).Scan(&rid)
	}
	return workID, rid, found, err
}

// identifiedIDs is lookupIDs without its stand-in recording: rid is the recording
// the identifier is ON, and "" for a work's print ISBN, which no recording carries.
// works/match reads it so, as a print ISBN says which book and nothing about which
// edition: the recording is then the one the request's runtime and narrators pick,
// not whichever sorts first.
func (s *DB) identifiedIDs(ctx context.Context, asin, isbn string) (workID, rid string, found bool, err error) {
	find := func(query, arg string) (bool, error) {
		err := s.db.QueryRowContext(ctx, query, arg).Scan(&workID, &rid)
		if err == sql.ErrNoRows {
			return false, nil
		}
		return err == nil, err
	}
	switch {
	case asin != "":
		found, err = find(`SELECT work_id, recording_id FROM recording_asins WHERE asin=? ORDER BY region LIMIT 1`, asin)
	case isbn != "":
		if found, err = find(`SELECT work_id, recording_id FROM recording_isbns WHERE isbn=? LIMIT 1`, isbn); err == nil && !found {
			// Fall back to a print ISBN on the work, which names no recording.
			var wid string
			e := s.db.QueryRowContext(ctx, `SELECT work_id FROM work_isbns WHERE isbn=? LIMIT 1`, isbn).Scan(&wid)
			if e == nil {
				workID, rid, found = wid, "", true
			} else if e != sql.ErrNoRows {
				err = e
			}
		}
	}
	if err != nil {
		return "", "", false, err
	}
	return workID, rid, found, nil
}
