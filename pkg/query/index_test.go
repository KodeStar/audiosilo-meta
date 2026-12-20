package query

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/artifacttest"
	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// queryPlan returns the EXPLAIN QUERY PLAN steps for query.
// sitemapShardURLs is the window metaserve pages a sitemap shard by (the
// protocol's per-file cap); the shard queries are EXPLAINed at it.
const sitemapShardURLs = 50000

func queryPlan(t *testing.T, snap *DB, query string, args ...any) []string {
	t.Helper()
	rows, err := snap.db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %s: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan
}

// assertNoFullScan fails when any step of the plan is a bare full table scan.
// Two shapes are NOT full scans and are allowed:
//   - "SCAN ... USING INDEX" walks an index, which is what an ORDER BY over a
//     covering index looks like.
//   - "SCAN <fts> VIRTUAL TABLE INDEX <n>:M..." is FTS5 being driven BY the
//     MATCH constraint (the "M" plan). Every FTS query reports as a SCAN of the
//     virtual table; that is the index lookup, not a scan of the catalogue.
func assertNoFullScan(t *testing.T, plan []string) {
	t.Helper()
	joined := strings.Join(plan, " | ")
	for _, step := range plan {
		if !strings.HasPrefix(step, "SCAN ") {
			continue
		}
		if strings.Contains(step, "USING") || strings.Contains(step, "VIRTUAL TABLE INDEX") {
			continue
		}
		t.Errorf("full table scan in plan: %s\nfull plan: %s", step, joined)
	}
	t.Logf("plan -> %s", joined)
}

// TestServeLookupsAreIndexed is the regression guard for the serving indexes. It
// lives HERE, in the package that issues the queries, and runs each one from the
// very constant the request path uses - so a query that is edited without its
// index is caught, which a hand-copied lookalike in the builder's tests could
// not do.
//
// Every one of these was a measured full scan before the covering indexes were
// added, on the hottest paths in the API: GET /works/{id} runs the per-recording
// three once per recording, so the cost was multiplied by the catalogue size on
// every hit.
func TestServeLookupsAreIndexed(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	// Minority languages of an all-English fixture, so worksPredicate takes the
	// index form - the majority form is a deliberate scan (see its comment).
	latestOne, latestOneArgs := snap.latestCandidatesQuery(langFilter{"de"}, "", 200)
	latestTwo, latestTwoArgs := snap.latestCandidatesQuery(langFilter{"de", "fr"}, "", 200)
	latestSrc, latestSrcArgs := snap.latestCandidatesQuery(nil, model.SourceLibrivox, 200)
	latestSrcLang, latestSrcLangArgs := snap.latestCandidatesQuery(langFilter{"de"}, model.SourceLibrivox, 200)
	searchSrc, searchSrcArgs := ftsSearchQuery(kindAny, `"kafka"*`, 20, nil, model.SourceLibrivox)
	feedAll, feedAllArgs := librivoxFeedQuery(librivoxFeedParams{limit: 50}, true)
	filtered := librivoxFeedParams{limit: 50, id: 527, since: 1, hasSince: true,
		title: textMatch{value: "Metamorphosis"}, author: textMatch{value: "Kafka"}, genre: textMatch{value: "Short Stories"}, desc: true}
	prefixes := librivoxFeedParams{limit: 500, offset: 10,
		title: textMatch{value: "meta", prefix: true}, author: textMatch{value: "kaf", prefix: true}, genre: textMatch{value: "short", prefix: true}}
	feedFiltered, feedFilteredArgs := librivoxFeedQuery(filtered, true)
	feedPrefix, feedPrefixArgs := librivoxFeedQuery(prefixes, true)
	// The schema_version 8 spellings (the work's title, the vocabulary genres),
	// which a newer binary still issues against an older release.
	feedFilteredV8, feedFilteredV8Args := librivoxFeedQuery(filtered, false)
	feedPrefixV8, feedPrefixV8Args := librivoxFeedQuery(prefixes, false)

	const (
		work      = "project-hail-mary"
		recording = "ray-porter-2021"
		wok       = "the-way-of-kings"
		series    = "the-stormlight-archive"
		person    = "brandon-sanderson"
	)

	cases := []struct {
		name  string
		query string
		args  []any
	}{
		// Per-recording reads, once per recording of every work detail.
		{"narrators of a recording", narratorsOfSQL, []any{work, recording}},
		{"asins of a recording", asinsOfSQL, []any{work, recording}},
		{"isbns of a recording", recordingISBNsSQL, []any{wok, "kramer-reading-2010"}},
		{"chapter count of a recording", recordingCountSQL, []any{work, recording}},
		// Per-work reads. (A work's narrators and a series' work count are read in
		// batches now - see TestBatchLookupsAreIndexed.)
		{"authors of a work", authorsOfSQL, []any{work}},
		{"character aliases of a work", characterAliasSQL, []any{work}},
		// Series detail.
		{"series header", seriesHeaderSQL(false), []any{series}},
		{"series header, v7", seriesHeaderSQL(true), []any{series}},
		{"series name", seriesNameSQL, []any{series}},
		{"works of a series", seriesMembersPageSQL, []any{series, -1, 0}},
		{"authors of a series", seriesAuthorsSQL, []any{series}},
		// The watch feed's membership read, issued once per watched series - up to
		// 200 of them on one request, which is what makes an unindexed step here
		// 200 table reads rather than one.
		{"watch feed members", watchMembersSQL, []any{series}},
		// Person detail: the paged lists AND the totals that must agree with them.
		{"authored total", authoredTotalSQL, []any{person}},
		{"narrated total", narratedTotalSQL, []any{person}},
		{"authored page", authoredPageSQL, []any{person, 100, 0}},
		{"narrated page", narratedPageSQL, []any{person, 100, 0}},
		{"translated total", translatedTotalSQL, []any{person}},
		{"translated page", translatedPageSQL, []any{person, 100, 0}},
		{"portraits of a person", personPortraitsSQL, []any{person}},
		// The sitemap shards. Each pages a whole family, so an ORDER BY that did
		// not walk the primary key would sort the entire catalogue in a temp
		// b-tree once per shard - six times over for works, on a route a crawler
		// re-fetches on its own schedule.
		{"works sitemap shard", worksSitemapSQL, []any{sitemapShardURLs, 0}},
		{"people sitemap shard", peopleSitemapSQL, []any{sitemapShardURLs, 0}},
		{"series sitemap shard", seriesSitemapSQL, []any{sitemapShardURLs, 0}},
		// The guide shards, and BOTH spellings of the recap family's set - the
		// union it uses on a current artifact and the recaps-only form it falls
		// back to below schema_version 3. The union is written as a compound
		// select precisely so each arm still walks its own index; wrapped in a
		// subquery the outer step is an unindexed scan of a co-routine, which is
		// what this case would catch.
		{"recaps sitemap shard", recapsSitemapSQL, []any{sitemapShardURLs, 0}},
		{"recaps sitemap shard, pre-summaries", recapsOnlySitemapSQL, []any{sitemapShardURLs, 0}},
		{"characters sitemap shard", charactersSitemapSQL, []any{sitemapShardURLs, 0}},
		// The guide counts, run once per snapshot at load rather than per request,
		// but over the same tables - an unindexed count of the sidecar tables on
		// every artifact swap is a cost nothing asks for. (recapWorksCountSQL
		// cannot go through this guard: it counts a UNION, whose one honest
		// spelling wraps the compound in a FROM, and the outer step then reads as
		// a scan of the co-routine. TestRecapPageCountWalksItsIndexes pins the two
		// steps that matter instead.)
		{"recap page count, pre-summaries", recapWorksOnlyCountSQL, nil},
		{"character page count", characterWorksCountSQL, nil},
		// The languages layer (schema_version 7). A work's series memberships in
		// BOTH texts membershipColumns can choose - the plain id order and the
		// primary-first one - then each family's translation links (both
		// directions in one query; TestReverseTranslationsUseTheTargetIndex pins
		// the plan positively too), the ordering-family read, which must reach the
		// variants through idx_series_ordering_of rather than a scan of every
		// series, and the two reads run once per snapshot: the primaries set (a
		// range over idx_series_ordering_of) and the census (a walk of
		// idx_works_language), neither of which may read its table on every
		// artifact swap. Not here, like anyRedirectSQL and anyDescriptionSQL before
		// them: anyTranslationSQL, an EXISTS that stops at the first row whatever
		// it walks, and seriesShapeSQL, whose "SCAN series" reads no row at all
		// (LIMIT 0 - its whole job is to fail the prepare on a missing column).
		// seriesTranslatorsSQL is here AND pinned positively
		// (TestSeriesTranslatorsReadIsIndexed): a walk of a whole covering index
		// passes this guard, and would read every work link to find the series
		// ones.
		{"series of a work", seriesOfSQL(false), []any{wok}},
		{"series of a work, primary first", seriesOfSQL(true), []any{wok}},
		{"translations of a work", workTranslationsSQL, []any{work}},
		{"translations of a series", seriesTranslationsSQL, []any{series}},
		{"ordering family", seriesOrderingFamilySQL, []any{series}},
		{"ordering primaries", orderingPrimariesSQL, nil},
		{"series translators", seriesTranslatorsSQL, nil},
		{"languages census", languageCensusSQL, nil},
		// works/latest's phase one under a minority language filter, one language
		// and two: the RANGE predicate reaches works through idx_works_language
		// rather than reading every row (TestLanguageFilteredQueriesUseTheLanguageIndex
		// pins the index by name, and the majority form's deliberate scan). The UNFILTERED phase one (latestCandidatesSQL) is
		// deliberately not here: it reads and sorts the whole table, which no
		// index serves - see its comment.
		{"latest candidates, one language", latestOne, latestOneArgs},
		{"latest candidates, two languages", latestTwo, latestTwoArgs},
		// The LibriVox layer (schema_version 8): works/latest under ?source=
		// (through idx_recording_sources_type, then the works primary key), the
		// source arm on a search, lookup?librivox_id= and the LibriVox feed's page
		// in each of its filter shapes - each a walk of idx_recordings_librivox
		// with per-row probes through a work's own indexes, never a scan of the
		// people, genre or works tables.
		{"latest candidates, source", latestSrc, latestSrcArgs},
		{"latest candidates, source and language", latestSrcLang, latestSrcLangArgs},
		{"search, source", searchSrc, searchSrcArgs},
		{"lookup by librivox_id", librivoxLookupSQL, []any{527}},
		{"librivox feed page", feedAll, feedAllArgs},
		{"librivox feed page, filtered", feedFiltered, feedFilteredArgs},
		{"librivox feed page, prefixes", feedPrefix, feedPrefixArgs},
		{"librivox feed page, filtered, v8", feedFilteredV8, feedFilteredV8Args},
		{"librivox feed page, prefixes, v8", feedPrefixV8, feedPrefixV8Args},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertNoFullScan(t, queryPlan(t, snap, tc.query, tc.args...))
		})
	}
}

// TestBatchLookupsAreIndexed covers the IN-batch queries cardsByID issues, the
// per-kind batches one search page needs, the series-position boost's batched
// membership read, and works/match's candidate reads - the author and series
// probes and the fact batches (the memberships are firstSeriesByWorkSQL's),
// which run over up to matchCandidatesMax ids per request. They carry a
// rendered placeholder list rather than a fixed argument count, so the guard
// drives them through the same eachChunk helper the real code uses.
func TestBatchLookupsAreIndexed(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	ids := []string{"project-hail-mary", "the-way-of-kings"}
	seriesIDs := []string{"the-stormlight-archive"}
	personIDs := []string{"brandon-sanderson", "andy-weir"}

	cases := []struct {
		name  string
		ids   []string
		sql   func(ph string) string
		extra []any // arguments after the IN list (a LIMIT)
	}{
		{"works by id", ids, worksByIDSQL, nil},
		// The intake queue's known-drop: on its POST path, and over a whole queue in a purge.
		{"known ASINs", ids, knownASINsSQL, nil},
		{"authors by work", ids, authorsByWorkSQL, nil},
		{"first series by work", ids, func(ph string) string { return firstSeriesByWorkSQL(ph, false) }, nil},
		{"first series by work, primary first", ids, func(ph string) string { return firstSeriesByWorkSQL(ph, true) }, nil},
		{"card facts by work", ids, cardFactsByWorkSQL, nil},
		// One search page's per-kind reads: a scoped page is 100% one kind, so a
		// per-hit query here would be a whole page of sequential round-trips.
		{"narrators by work", ids, narratorsByWorkSQL, nil},
		{"names by person id", personIDs, namesByPersonIDSQL, nil},
		{"summaries by series id", seriesIDs, func(ph string) string { return seriesSummariesByIDSQL(ph, false, false) }, nil},
		{"summaries by series id, v7", seriesIDs, func(ph string) string { return seriesSummariesByIDSQL(ph, true, false) }, nil},
		{"summaries by series id, v7 with orderings", seriesIDs, func(ph string) string { return seriesSummariesByIDSQL(ph, true, true) }, nil},
		{"what each series translates", seriesIDs, seriesTranslationOfByIDSQL, nil},
		// works/match?expand=work's series facts.
		{"series languages by id", seriesIDs, func(ph string) string { return seriesLanguagesByIDSQL(ph, true) }, nil},
		{"series languages by id, before v7", seriesIDs, func(ph string) string { return seriesLanguagesByIDSQL(ph, false) }, nil},
		{"members of the probed series", seriesIDs, seriesMembersSQL, nil},
		// works/match.
		{"works by the matched people", personIDs, worksByPeopleSQL, []any{matchCandidatesMax}},
		{"members of the matched series", seriesIDs, seriesMembersByIDSQL, []any{matchCandidatesMax}},
		{"match: titles", ids, matchWorksSQL, nil},
		{"match: recording runtimes", ids, matchRuntimesSQL, nil},
		{"match: recording narrators", ids, matchNarratorsSQL, nil},
		// The LibriVox layer: the boosts' source filter and the feed page's five
		// batches, each over up to a page (500) of works.
		{"works with a source", ids, func(ph string) string { return worksAdmittedSQL(ph, workHasSourceArm("works.id")) }, []any{model.SourceLibrivox}},
		{"librivox feed: authors", ids, lvAuthorsSQL, nil},
		{"librivox feed: translators", ids, lvTranslatorsSQL(true), nil},
		{"librivox feed: translators, v8", ids, lvTranslatorsSQL(false), nil},
		{"librivox feed: genres", ids, lvGenresSQL(true), nil},
		{"librivox feed: genres, v8", ids, lvGenresSQL(false), nil},
		{"librivox feed: chapters", ids, lvChaptersSQL(true), nil},
		{"librivox feed: chapters, v8", ids, lvChaptersSQL(false), nil},
		{"librivox feed: readers", ids, lvReadersSQL, nil},
		// The LibriVox recording layer (schema_version 9): the recording's own
		// translators, genre names and section readers.
		{"librivox feed: section readers", ids, lvSectionReadersSQL, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := eachChunk(tc.ids, func(ph string, args []any) error {
				assertNoFullScan(t, queryPlan(t, snap, tc.sql(ph), append(args, tc.extra...)...))
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// NOT guarded here: seriesMatchSQL and exactTitleSQL, the two search boosts'
// probes, and personMatchSQL and personInitialSQL, works/match's author probes. This test checks INDEX SELECTION, and an FTS5 MATCH selects no index a
// plan can name - every FTS query reports as "SCAN <fts> VIRTUAL TABLE INDEX
// n:M...", which assertNoFullScan deliberately allows, and the ORDER BY
// legitimately sorts in a temp b-tree. A case here would pass no matter how
// expensive the probe became, and a vacuous guard is worse than none: it reads
// as coverage. What actually bounds a probe's cost is the SIZE of its match set,
// and that is guarded behaviourally instead - TestSeriesPositionSkipsJunkResiduals
// and TestExactTitleSkipsJunkQueries pin the queries that are never probed, and
// ftsPhrase (no prefix-star) pins the match to whole tokens. Both are measured in
// the A/B on the real artifact.
//
// exactTitleSQL's second half - the works lookup that resolves each candidate's
// authoritative title - is NOT an FTS probe and so does not share the exemption:
// it is a join whose index use can regress silently (rewrite the join condition,
// or move the LIMIT out of the subquery, and it becomes a per-candidate or
// whole-match-set scan on a keystroke-hot path). It cannot go through
// assertNoFullScan as written, because the plan's "SCAN f" step is the benign
// 20-row co-routine the LIMIT bounds - so TestExactTitleWorksJoinIsIndexed pins
// it POSITIVELY instead: the works half must be a SEARCH through an index.

// TestRecapPageCountWalksItsIndexes pins recapWorksCountSQL POSITIVELY, for the
// same reason TestExactTitleWorksJoinIsIndexed pins its join that way: the query
// counts a UNION, and the only honest spelling of that wraps the compound in a
// FROM, so the plan's outer "SCAN (subquery-n)" is the co-routine's own output
// rather than a table read - which assertNoFullScan cannot tell apart from the
// real thing.
//
// What must hold is that each ARM walks its own index. Unindexed, this is two
// full sidecar-table reads on every artifact swap.
func TestRecapPageCountWalksItsIndexes(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	plan := queryPlan(t, snap, recapWorksCountSQL)
	joined := strings.Join(plan, " | ")
	for _, table := range []string{"recaps", "recap_summaries"} {
		found := false
		for _, step := range plan {
			if strings.HasPrefix(step, "SCAN "+table+" ") && strings.Contains(step, "INDEX") {
				found = true
			}
		}
		if !found {
			t.Errorf("the recap page count reads %s without an index: %s", table, joined)
		}
	}
	t.Logf("plan -> %s", joined)
}

// TestGuidePresenceProbesAreIndexed pins the two guide pages' presence probes
// POSITIVELY, for the same reason the recap count is pinned that way: an EXISTS
// clause plans as "SCAN CONSTANT ROW" plus a scalar subquery per table, and that
// first step is the one-row constant the subqueries feed, not a table read -
// which assertNoFullScan cannot tell apart from the real thing.
//
// What must hold is that every table the probe names is reached through an
// index. These sit in front of EVERY request to a guide route, and almost all of
// those are 404s (most works carry no sidecar), so an unindexed probe would turn
// the cheap path into a full sidecar-table read per crawl hit.
func TestGuidePresenceProbesAreIndexed(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	cases := []struct {
		name   string
		query  string
		tables []string
	}{
		{"recap page probe", recapGuideExistsSQL, []string{"recaps", "recap_summaries"}},
		{"recap page probe, pre-summaries", recapGuideExistsOnlySQL, []string{"recaps"}},
		{"character page probe", characterGuideExistsSQL, []string{"characters"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := queryPlan(t, snap, tc.query, "project-hail-mary")
			joined := strings.Join(plan, " | ")
			for _, table := range tc.tables {
				found := false
				for _, step := range plan {
					if strings.HasPrefix(step, "SEARCH "+table+" ") && strings.Contains(step, "INDEX") {
						found = true
					}
				}
				if !found {
					t.Errorf("the probe reads %s without an index: %s", table, joined)
				}
			}
			t.Logf("plan -> %s", joined)
		})
	}
}

// TestExactTitleWorksJoinIsIndexed asserts the works half of exactTitleSQL is a
// primary-key SEARCH, run from the very constant the request path uses. The FTS
// half reports as the usual VIRTUAL TABLE step and the LIMITed subquery as a
// co-routine SCAN; the step this pins is the join back to works, which must
// never read the table without an index. Every filter shape goes through
// exactTitleQuery, and a source-filtered one must also reach recording_sources
// through its index (the correlated workHasSourceArm, one probe per row). The
// plan names that table by its alias, rs, so the probe is pinned as an
// equality SEARCH on both leading columns: a SCAN of rs, even one walking the
// index, would read the source's whole range per matched title.
func TestExactTitleWorksJoinIsIndexed(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	for _, tc := range []struct {
		lang langFilter
		src  string
	}{
		{nil, ""},
		{langFilter{"de"}, ""},
		{nil, model.SourceLibrivox},
		{langFilter{"de"}, model.SourceLibrivox},
	} {
		t.Run(fmt.Sprintf("lang=%v source=%q", tc.lang, tc.src), func(t *testing.T) {
			query, args := exactTitleQuery("spare", tc.lang, tc.src)
			plan := queryPlan(t, snap, query, args...)
			joined := strings.Join(plan, " | ")
			if strings.Contains(joined, "SCAN rs") {
				t.Errorf("recording_sources scanned rather than probed: %s", joined)
			}
			if tc.src != "" && !strings.Contains(joined, "idx_recording_sources_type (type=? AND work_id=?)") {
				t.Errorf("source arm is not one idx_recording_sources_type probe per row: %s", joined)
			}
			for _, step := range plan {
				if strings.HasPrefix(step, "SEARCH w ") && strings.Contains(step, "USING") && strings.Contains(step, "INDEX") {
					t.Logf("plan -> %s", joined)
					return
				}
			}
			t.Errorf("no indexed SEARCH of works in the exact-title plan: %s", joined)
		})
	}
}

// TestReverseTranslationsUseTheTargetIndex pins the translation reads POSITIVELY.
// assertNoFullScan cannot see their failure mode: with idx_translations_target
// not covering the id, the planner (no sqlite_stat1 in a built artifact) reads
// the primary key as a covering index on its KIND prefix alone - a SEARCH, so the
// guard passes - which walks every translation link of the family to answer for
// one record. What must hold is that the reverse arm looks the target up in the
// covering index, and that the two arms MERGE in index order rather than sorting.
func TestReverseTranslationsUseTheTargetIndex(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Languages()))
	for name, query := range map[string]string{
		"translations of a work":   workTranslationsSQL,
		"translations of a series": seriesTranslationsSQL,
	} {
		t.Run(name, func(t *testing.T) {
			plan := queryPlan(t, snap, query, "book-one")
			joined := strings.Join(plan, " | ")
			if !strings.Contains(joined, "SEARCH t USING COVERING INDEX idx_translations_target (kind=? AND target=?)") {
				t.Errorf("the reverse translation arm does not look the target up in its covering index: %s", joined)
			}
			if !strings.Contains(joined, "MERGE (UNION ALL)") || strings.Contains(joined, "TEMP B-TREE") {
				t.Errorf("the two directions are sorted rather than merged in index order: %s", joined)
			}
			t.Logf("plan -> %s", joined)
		})
	}
}

// TestSeriesTranslatorsReadIsIndexed pins the load-time series-link read
// positively. It carries a kind predicate, so a walk of a whole index would read
// every work link to find the series ones - and TestServeLookupsAreIndexed passes
// any index walk, so it is this test that requires the kind prefix be SOUGHT.
func TestSeriesTranslatorsReadIsIndexed(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Languages()))
	plan := queryPlan(t, snap, seriesTranslatorsSQL)
	joined := strings.Join(plan, " | ")
	found := false
	for _, step := range plan {
		if strings.HasPrefix(step, "SEARCH translations ") && strings.Contains(step, "(kind=?)") {
			found = true
		}
	}
	if !found {
		t.Errorf("the probe does not seek the translations kind prefix: %s", joined)
	}
	t.Logf("plan -> %s", joined)
}

// TestLatestBySourceGroupsInIndexOrder pins works/latest's source-filtered phase
// one to group in idx_recording_sources_type's own work_id order: grouping by
// the works side (w.id) instead cost a temp b-tree over the source's whole range
// (about 21k rows for librivox) on top of the ORDER BY's.
func TestLatestBySourceGroupsInIndexOrder(t *testing.T) {
	snap := openTestDB(t, artifacttest.Build(t, artifacttest.Fixture()))
	for _, lang := range []langFilter{nil, {"de"}} {
		query, args := snap.latestCandidatesQuery(lang, model.SourceLibrivox, 200)
		joined := strings.Join(queryPlan(t, snap, query, args...), " | ")
		if strings.Contains(joined, "FOR GROUP BY") {
			t.Errorf("lang=%v: the grouping sorts: %s", lang, joined)
		}
		// From schema_version 9 the source's recordings' added_at is read off
		// the covering index: no recordings lookup at all.
		if !strings.Contains(joined, "USING COVERING INDEX idx_recording_sources_type") || strings.Contains(joined, "recordings") {
			t.Errorf("lang=%v: the v9 phase one reads past idx_recording_sources_type: %s", lang, joined)
		}
	}
}

// TestLatestBySourceKeepsTheV8SpellingOnAnOlderArtifact: an artifact older than
// librivoxRecordingSchemaVersion has no recording_sources.added_at, so the
// source-filtered phase one still joins recordings there.
func TestLatestBySourceKeepsTheV8SpellingOnAnOlderArtifact(t *testing.T) {
	for v, want := range map[int]string{8: latestSourceHeadSQL, 9: latestSourceHeadV9SQL} {
		if q, _ := (&DB{schemaVersion: v}).latestCandidatesQuery(nil, model.SourceLibrivox, 200); !strings.HasPrefix(q, want) {
			t.Errorf("schema_version %d: phase one = %s", v, q)
		}
	}
}
