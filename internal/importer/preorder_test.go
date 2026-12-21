package importer

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/testpack"
	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

// Narrator-less PREORDERS (preorder.go). testImportDate is 2026-07-11, so a
// release in 2027 is a preorder on the run day and one in January 2026 is not.

const (
	preorderRelease = "2027-03-16"
	releasedRelease = "2026-01-05"
	runeboundWork   = "return-of-the-runebound-professor-10"
)

// runeboundRow is a libex row for Return of the Runebound Professor 10, as
// Audible listed it months ahead of its release: narrators is the row's
// narrator array as JSON ("" leaves the key out).
func runeboundRow(asin, region, release, narrators string) string {
	row := `{"asin":"` + asin + `","title":"Return of the Runebound Professor 10","region":"` + region +
		`","language":"english","authors":[{"name":"Ada Mapmaker"}],"releaseDate":"` + release +
		`","lengthMinutes":600,"publisher":"Podium Audio"`
	if narrators != "" {
		row += `,"narrators":` + narrators
	}
	return row + `}`
}

// workRecordings decodes every recording of work slug, keyed by recording id,
// as raw JSON maps (so an ABSENT field can be told from an empty one).
func workRecordings(t *testing.T, dataDir, slug string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, rec := range testpack.Recordings(t, dataDir, slug) {
		var raw map[string]any
		if err := json.Unmarshal(rawEntity(t, dataDir, recAddr(slug, rec)), &raw); err != nil {
			t.Fatal(err)
		}
		out[rec] = raw
	}
	return out
}

// A preorder whose listing names no narrator is catalogued: one recording with
// the ASIN and release date, NO narrators field (never an empty list), under
// unknown-narrator-<year>, and a note saying so. Before this it panicked at
// addRecording's narratorSlugs[0] once admitted, and was refused before that.
func TestPreorderWithoutNarratorIsCatalogued(t *testing.T) {
	for name, narrators := range map[string]string{"no key": "", "empty list": `[]`} {
		t.Run(name, func(t *testing.T) {
			sum, dataDir := runLibex(t, runeboundRow("B0HLR5RWLZ", "us", preorderRelease, narrators), false)
			if sum.NewWorks != 1 || sum.NewRecordings != 1 || sum.NarratorlessPreorders != 1 {
				t.Fatalf("NewWorks/NewRecordings/NarratorlessPreorders = %d/%d/%d, want 1/1/1; warnings %v",
					sum.NewWorks, sum.NewRecordings, sum.NarratorlessPreorders, sum.Warnings)
			}
			recs := workRecordings(t, dataDir, runeboundWork)
			rec, ok := recs["unknown-narrator-2027"]
			if !ok || len(recs) != 1 {
				t.Fatalf("recordings = %v, want exactly unknown-narrator-2027", recs)
			}
			if _, has := rec["narrators"]; has {
				t.Errorf("narrators = %v, want the field absent", rec["narrators"])
			}
			if rec["release_date"] != preorderRelease || !strings.Contains(string(rawEntity(t, dataDir, recAddr(runeboundWork, "unknown-narrator-2027"))), "B0HLR5RWLZ") {
				t.Errorf("recording = %v, want the ASIN and release date", rec)
			}
			if !hasNote(sum.Notes, "catalogued 1 preorder recording whose listing names no narrator yet") {
				t.Errorf("notes = %q, want the narrator-less preorder note", sum.Notes)
			}
			if res := check.Load(dataDir); !res.OK() {
				t.Errorf("the tree does not validate: %v", res.Problems)
			}
		})
	}
}

// A RELEASED row with no narrator is still refused, with the long-standing
// warning and code; a row released on the run day itself is released.
func TestReleasedRowWithoutNarratorIsStillRefused(t *testing.T) {
	for _, release := range []string{releasedRelease, testImportDate, ""} {
		sum, dataDir := runLibex(t, runeboundRow("B0HLR5RWLZ", "us", release, `[]`), false)
		if sum.NewRecordings != 0 || sum.NewWorks != 0 {
			t.Errorf("release %q: NewWorks/NewRecordings = %d/%d, want nothing", release, sum.NewWorks, sum.NewRecordings)
		}
		if !hasNote(sum.Warnings, "no narrator; a recording requires narrators") {
			t.Errorf("release %q: warnings = %q, want the no-narrator refusal", release, sum.Warnings)
		}
		if want := []RowSkip{{ASIN: "B0HLR5RWLZ", Reason: RefusalMissingNarrator}}; !reflect.DeepEqual(sum.Skips, want) {
			t.Errorf("release %q: skips = %+v, want %+v", release, sum.Skips, want)
		}
		if len(testpack.Slugs(t, dataDir, pack.FamilyWorks)) != 0 {
			t.Errorf("release %q: a work was written", release)
		}
	}
}

// A placeholder narrator on a preorder states the same as no narrator: the row
// is admitted with none. On a released row it still refuses the row, and a
// placeholder AUTHOR refuses a preorder too.
func TestPreorderPlaceholderNarrator(t *testing.T) {
	tba := `[{"name":"To Be Announced"}]`
	sum, dataDir := runLibex(t, runeboundRow("B0HLR5RWLZ", "us", preorderRelease, tba), false)
	if sum.NarratorlessPreorders != 1 || len(sum.Skips) != 0 {
		t.Fatalf("NarratorlessPreorders = %d, skips %+v; want the preorder admitted", sum.NarratorlessPreorders, sum.Skips)
	}
	if rec := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2027"]; rec == nil || rec["narrators"] != nil {
		t.Errorf("recording = %v, want unknown-narrator-2027 with no narrators", rec)
	}
	if slices.Contains(testpack.Slugs(t, dataDir, pack.FamilyPeople), "to-be-announced") {
		t.Error("the placeholder was minted as a person")
	}

	sum, _ = runLibex(t, runeboundRow("B0HLR5RWLZ", "us", releasedRelease, tba), false)
	if want := []RowSkip{{ASIN: "B0HLR5RWLZ", Reason: RefusalCreditCastPlaceholder}}; sum.NewRecordings != 0 || !reflect.DeepEqual(sum.Skips, want) {
		t.Errorf("released: NewRecordings %d, skips %+v; want refused as %+v", sum.NewRecordings, sum.Skips, want)
	}

	author := strings.Replace(runeboundRow("B0HLR5RWLZ", "us", preorderRelease, ""), "Ada Mapmaker", "To Be Announced", 1)
	sum, _ = runLibex(t, author, false)
	if want := []RowSkip{{ASIN: "B0HLR5RWLZ", Reason: RefusalCreditCastPlaceholder}}; sum.NewRecordings != 0 || !reflect.DeepEqual(sum.Skips, want) {
		t.Errorf("placeholder author: NewRecordings %d, skips %+v; want refused as %+v", sum.NewRecordings, sum.Skips, want)
	}
}

// libex-select keeps and refuses the rows the import does: a preorder's
// placeholder narrator does not refuse it, a released one's does.
func TestRefuseRowFactsReadsThePreorderPlaceholder(t *testing.T) {
	row := func(release string) rawBook {
		var e rawBook
		if err := jsonInto(runeboundRow("B0HLR5RWLZ", "us", release, `[{"name":"To Be Announced"}]`), &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	if r := refuseRowFacts(row(preorderRelease), testImportDate); r != (refusal{}) {
		t.Errorf("preorder: refused as %q", r.code)
	}
	if r := refuseRowFacts(row(releasedRelease), testImportDate); r != reasonPlaceholder {
		t.Errorf("released: %q, want %q", r.code, reasonPlaceholder.code)
	}
	if r := refuseRowFacts(row(preorderRelease), ""); r != reasonPlaceholder {
		t.Errorf("no run day: %q, want %q (nothing is a preorder)", r.code, reasonPlaceholder.code)
	}
}

// seedNarratorlessPreorder is a catalogue holding Runebound 10 as the importer
// catalogues a narrator-less preorder: one libex-sourced recording,
// unknown-narrator-2027, carrying asin (us) and no narrators. runtime is its
// runtime_min.
func seedNarratorlessPreorder(t *testing.T, asin string, runtime int) string {
	t.Helper()
	dataDir := t.TempDir()
	seedTree(t, dataDir, map[string]string{
		"people/ad/ada-mapmaker.json": `{"id":"ada-mapmaker","license":"CC0-1.0","name":"Ada Mapmaker","sources":[{"type":"user"}]}`,
		"people/ex/existing-reader.json": `{"id":"existing-reader","license":"CC0-1.0","name":"Existing Reader",` +
			`"sources":[{"type":"user"}]}`,
		workAddr(runeboundWork): `{"authors":["ada-mapmaker"],"id":"` + runeboundWork + `","language":"en","license":"CC0-1.0",` +
			`"sources":[{"type":"libex-import","ref":"` + asin + `","imported_at":"2026-07-01"}],"title":"Return of the Runebound Professor 10"}`,
		recAddr(runeboundWork, "unknown-narrator-2027"): `{"added_at":"2026-07-01","asin":[{"asin":"` + asin + `","region":"us"}],` +
			`"id":"unknown-narrator-2027","language":"en","license":"CC0-1.0","release_date":"` + preorderRelease + `",` +
			`"runtime_min":` + itoa(runtime) + `,"sources":[{"type":"libex-import","ref":"` + asin + `","imported_at":"2026-07-01"}],` +
			`"work":"` + runeboundWork + `"}`,
	})
	return dataDir
}

// An empty narrator set never matches on its own: a second narrator-less
// preorder of the work (another marketplace, no identifier joining them) and a
// narrated row with no shared ASIN are recordings of their own, and the
// catalogued preorder keeps no narrators.
func TestEmptyNarratorSetNeverMatchesAlone(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	sum := runLibexWith(t, dataDir, Options{Mode: ModeRecordingsOnly},
		runeboundRow("B0HLR5UK01", "uk", preorderRelease, ""),
		runeboundRow("B0HLR5AU01", "au", preorderRelease, `[{"name":"Jane Voice"}]`),
	)
	if sum.NewRecordings != 2 || sum.MergedASINs != 0 || sum.FilledNarrators != 0 {
		t.Fatalf("NewRecordings/MergedASINs/FilledNarrators = %d/%d/%d, want 2/0/0; warnings %v",
			sum.NewRecordings, sum.MergedASINs, sum.FilledNarrators, sum.Warnings)
	}
	recs := workRecordings(t, dataDir, runeboundWork)
	for _, id := range []string{"unknown-narrator-2027", "unknown-narrator-2027-2", "jane-voice-2027"} {
		if recs[id] == nil {
			t.Errorf("no recording %q in %v", id, recs)
		}
	}
	if recs["unknown-narrator-2027"]["narrators"] != nil || recs["unknown-narrator-2027-2"]["narrators"] != nil {
		t.Error("a narrator-less recording took narrators")
	}
}

// A preorder row with no narrator lands through --recordings-only on a work the
// catalogue holds, as it does through the create path.
func TestRecordingsOnlyAdmitsANarratorlessPreorder(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	sum := runLibexWith(t, dataDir, Options{Mode: ModeRecordingsOnly}, runeboundRow("B0HLR5CA01", "ca", "2027-04-01", ""))
	if sum.NewRecordings != 1 || sum.NarratorlessPreorders != 1 {
		t.Fatalf("NewRecordings/NarratorlessPreorders = %d/%d, want 1/1; warnings %v", sum.NewRecordings, sum.NarratorlessPreorders, sum.Warnings)
	}
	sum = runLibexWith(t, dataDir, Options{Mode: ModeRecordingsOnly}, runeboundRow("B0HLR5CA02", "ca", releasedRelease, ""))
	if sum.NewRecordings != 0 || !reflect.DeepEqual(sum.Skips, []RowSkip{{ASIN: "B0HLR5CA02", Reason: RefusalMissingNarrator}}) {
		t.Errorf("released: NewRecordings %d, skips %+v; want refused missing-narrator", sum.NewRecordings, sum.Skips)
	}
}

// Enrichment fills the narrators of a narrator-less recording from a row of its
// own ASIN, creating the people as the create path does, keeping the recording's
// id, and reporting it in a note of its own (the refresh's note is untouched).
// A recorded narrator list is never replaced.
func TestEnrichmentFillsNarratorsOnlyWhenEmpty(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	row := runeboundRow("B0HLR5RWLZ", "us", preorderRelease, `[{"name":"Jane Voice"},{"name":"Existing Reader"}]`)
	sum := runLibexWith(t, dataDir, Options{Mode: ModeEnrich}, row)
	if sum.FilledNarrators != 1 || sum.NewPeople != 1 || sum.EnrichedRecordings != 1 {
		t.Fatalf("FilledNarrators/NewPeople/EnrichedRecordings = %d/%d/%d, want 1/1/1; warnings %v",
			sum.FilledNarrators, sum.NewPeople, sum.EnrichedRecordings, sum.Warnings)
	}
	recs := workRecordings(t, dataDir, runeboundWork)
	rec := recs["unknown-narrator-2027"]
	if len(recs) != 1 || rec == nil {
		t.Fatalf("recordings = %v, want unknown-narrator-2027 kept", recs)
	}
	if got := rec["narrators"]; !reflect.DeepEqual(got, []any{"jane-voice", "existing-reader"}) {
		t.Errorf("narrators = %v, want [jane-voice existing-reader]", got)
	}
	if !entryExists(t, dataDir, "people/ja/jane-voice.json") {
		t.Error("the new narrator's person record was not created")
	}
	if !hasNote(sum.Notes, "filled the narrators of 1 recording catalogued without them") ||
		hasNote(sum.Notes, "refreshed ") {
		t.Errorf("notes = %q, want the narrator note and no refresh note", sum.Notes)
	}

	// The list is recorded now: another row of the ASIN never replaces it.
	sum = runLibexWith(t, dataDir, Options{Mode: ModeEnrich}, runeboundRow("B0HLR5RWLZ", "us", preorderRelease, `[{"name":"Someone Else"}]`))
	if sum.FilledNarrators != 0 || sum.NewPeople != 0 {
		t.Errorf("FilledNarrators/NewPeople = %d/%d on a narrated recording, want 0/0", sum.FilledNarrators, sum.NewPeople)
	}
	if got := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2027"]["narrators"]; !reflect.DeepEqual(got, []any{"jane-voice", "existing-reader"}) {
		t.Errorf("narrators = %v after a second row, want them unchanged", got)
	}
}

// The fill is independent of the runtime judgement: a row the contradiction
// guard refuses on its runtime still names the listing's cast, which is filled,
// while none of its other facts is.
func TestNarratorFillSurvivesARefusedRuntime(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	row := strings.Replace(runeboundRow("B0HLR5RWLZ", "us", preorderRelease, `[{"name":"Jane Voice"}]`),
		`"lengthMinutes":600`, `"lengthMinutes":1500,"imageUrl":"https://m.media-amazon.com/images/I/new.jpg"`, 1)
	sum := runLibexWith(t, dataDir, Options{Mode: ModeEnrich}, row)
	refused := slices.ContainsFunc(sum.Warnings, func(w string) bool { return strings.Contains(w, "the row was not used for enrichment") })
	if !refused || sum.FilledNarrators != 1 {
		t.Fatalf("refused/FilledNarrators = %v/%d, want the runtime refused and the narrators filled; warnings %v", refused, sum.FilledNarrators, sum.Warnings)
	}
	rec := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2027"]
	if !reflect.DeepEqual(rec["narrators"], []any{"jane-voice"}) || rec["cover_url"] != nil || rec["runtime_min"] != float64(600) {
		t.Errorf("recording = %v, want the narrators filled and nothing else", rec)
	}
}

// A copy the sync bot proved to share the preorder's skuGroup (--copies-of)
// joins it and fills its narrators; the recording keeps its id.
func TestCopyFillsTheNarratorsOfANarratorlessAnchor(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	sum := runCopies(t, dataDir, map[string]string{"B0HLR5UK01": "B0HLR5RWLZ"},
		runeboundRow("B0HLR5UK01", "uk", preorderRelease, `[{"name":"Jane Voice"}]`))
	if sum.CopiesAttached != 1 || sum.FilledNarrators != 1 {
		t.Fatalf("CopiesAttached/FilledNarrators = %d/%d, want 1/1; warnings %v", sum.CopiesAttached, sum.FilledNarrators, sum.Warnings)
	}
	recs := workRecordings(t, dataDir, runeboundWork)
	rec := recs["unknown-narrator-2027"]
	if len(recs) != 1 || rec == nil || !reflect.DeepEqual(rec["narrators"], []any{"jane-voice"}) {
		t.Fatalf("recordings = %v, want unknown-narrator-2027 holding both ASINs and narrated by jane-voice", recs)
	}
	if asins, _ := rec["asin"].([]any); len(asins) != 2 {
		t.Errorf("asin = %v, want both marketplaces", rec["asin"])
	}

	// A copy whose narrator credit names nobody identifiable fills nothing.
	dataDir = seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	sum = runCopies(t, dataDir, map[string]string{"B0HLR5UK01": "B0HLR5RWLZ"},
		runeboundRow("B0HLR5UK01", "uk", preorderRelease, `[{"name":"Jane Voice; John Voice"}]`))
	if sum.CopiesAttached != 1 || sum.FilledNarrators != 0 {
		t.Errorf("list credit: CopiesAttached/FilledNarrators = %d/%d, want 1/0", sum.CopiesAttached, sum.FilledNarrators)
	}
}

// A copy's narrators resolve through the run's credit decisions as a created
// row's do, so a narrator the catalogue already holds is reused, never minted
// again: by the same slug ("Existing Reader"), and by the initials decision
// ("A.B. Kovacs" is the catalogued "AB Kovacs", which a decision taken without
// the copy's names would have minted as a-b-kovacs).
func TestCopyFillReusesACataloguedNarrator(t *testing.T) {
	for name, tc := range map[string]struct{ credit, want string }{
		"same slug":     {"Existing Reader", "existing-reader"},
		"initials fold": {"A.B. Kovacs", "ab-kovacs"},
	} {
		t.Run(name, func(t *testing.T) {
			dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
			seedTree(t, dataDir, map[string]string{
				"people/ab/ab-kovacs.json": `{"id":"ab-kovacs","license":"CC0-1.0","name":"AB Kovacs","sources":[{"type":"user"}]}`,
			})
			sum := runCopies(t, dataDir, map[string]string{"B0HLR5UK01": "B0HLR5RWLZ"},
				runeboundRow("B0HLR5UK01", "uk", preorderRelease, `[{"name":"`+tc.credit+`"}]`))
			if sum.CopiesAttached != 1 || sum.FilledNarrators != 1 || sum.NewPeople != 0 {
				t.Fatalf("CopiesAttached/FilledNarrators/NewPeople = %d/%d/%d, want 1/1/0; warnings %v",
					sum.CopiesAttached, sum.FilledNarrators, sum.NewPeople, sum.Warnings)
			}
			rec := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2027"]
			if !reflect.DeepEqual(rec["narrators"], []any{tc.want}) {
				t.Errorf("narrators = %v, want [%s]", rec["narrators"], tc.want)
			}
		})
	}
}

// A copy attachCopy refuses whatever the row says (an unknown anchor, a copy of
// itself, a chain whose head is not catalogued) never fills, so its narrators
// stay out of the run's credit decisions: the list rule never reads them, and
// no merge of theirs is reported.
func TestRefusedCopyNarratorsStayOutOfTheCreditDecisions(t *testing.T) {
	cast := `[{"name":"Kenichi"},{"name":"Kenichi Kenichi"}]`
	for name, copies := range map[string]map[string]string{
		"unknown anchor": {"B0HLR5UK01": "B0HLR5ZZZZ"},
		"copy of itself": {"B0HLR5UK01": "B0HLR5UK01"},
		"unrooted chain": {"B0HLR5UK01": "B0HLR5AU01", "B0HLR5AU01": "B0HLR5ZZZZ"},
	} {
		t.Run(name, func(t *testing.T) {
			dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
			rows := []string{runeboundRow("B0HLR5UK01", "uk", preorderRelease, cast)}
			if _, chained := copies["B0HLR5AU01"]; chained {
				rows = append(rows, runeboundRow("B0HLR5AU01", "au", preorderRelease, cast))
			}
			sum := runCopies(t, dataDir, copies, rows...)
			if sum.CopiesAttached != 0 || sum.FilledNarrators != 0 || len(sum.DoubledCreditMerges) != 0 {
				t.Errorf("CopiesAttached/FilledNarrators/DoubledCreditMerges = %d/%d/%q, want 0/0/none",
					sum.CopiesAttached, sum.FilledNarrators, sum.DoubledCreditMerges)
			}
		})
	}
}

// --attach-editions lands a narrator-less preorder on the BARE work a
// contributor added at its series position (meta#3389), as the work's first
// recording; a released row with no narrator is not a candidate.
func TestAttachEditionsPutsAPreorderOnABareWork(t *testing.T) {
	seed := func() string {
		dataDir := t.TempDir()
		seedTree(t, dataDir, map[string]string{
			"people/ad/ada-mapmaker.json": `{"id":"ada-mapmaker","license":"CC0-1.0","name":"Ada Mapmaker","sources":[{"type":"user"}]}`,
			workAddr(runeboundWork): `{"authors":["ada-mapmaker"],"id":"` + runeboundWork + `","language":"en","license":"CC0-1.0",` +
				`"sources":[{"type":"user"}],"title":"Return of the Runebound Professor 10"}`,
			"series/re/return-of-the-runebound-professor.json": `{"id":"return-of-the-runebound-professor","license":"CC0-1.0",` +
				`"name":"Return of the Runebound Professor","sources":[{"type":"user"}],"works":[{"position":"10","work":"` + runeboundWork + `"}]}`,
		})
		return dataDir
	}
	row := func(release string) string {
		return strings.Replace(runeboundRow("B0HLR5RWLZ", "us", release, ""), `"publisher"`,
			`"series":[{"name":"Return of the Runebound Professor","position":"10"}],"publisher"`, 1)
	}
	dataDir := seed()
	sum := runLibexWith(t, dataDir, Options{ExistingSeriesOnly: true, AttachEditions: true}, row(preorderRelease))
	if sum.Attached != 1 || sum.NewWorks != 0 || sum.NarratorlessPreorders != 1 {
		t.Fatalf("Attached/NewWorks/NarratorlessPreorders = %d/%d/%d, want 1/0/1; warnings %v skips %+v",
			sum.Attached, sum.NewWorks, sum.NarratorlessPreorders, sum.Warnings, sum.Skips)
	}
	if recs := workRecordings(t, dataDir, runeboundWork); recs["unknown-narrator-2027"] == nil {
		t.Errorf("recordings = %v, want unknown-narrator-2027 on the bare work", recs)
	}

	dataDir = seed()
	sum = runLibexWith(t, dataDir, Options{ExistingSeriesOnly: true, AttachEditions: true}, row(releasedRelease))
	if sum.Attached != 0 || sum.NewRecordings != 0 || len(testpack.Recordings(t, dataDir, runeboundWork)) != 0 {
		t.Errorf("released: Attached/NewRecordings = %d/%d, want nothing attached; skips %+v", sum.Attached, sum.NewRecordings, sum.Skips)
	}
}

// libex-fill selects a recording with no narrators (NeedNarrators), and the
// default run's user-library bound holds for it like any other target: that run
// is the intake workflow's fill step, which writes into the contributor's pull
// request, so a mirror-tier preorder is left to the refresh and --all-tiers.
func TestFillTargetsSelectNarratorlessRecordings(t *testing.T) {
	libex := []model.Source{{Type: "libex-import"}}
	cat := &model.Catalog{Works: []*model.Work{
		{ID: "w1", Recordings: []*model.Recording{{ID: "unknown-narrator-2027", CoverURL: "https://x/c.jpg",
			Chapters: []model.Chapter{{Title: "1"}}, ASIN: []model.ASIN{{ASIN: "B0HLR5RWLZ", Region: "us"}}, Sources: libex}}},
		{ID: "w2", Recordings: []*model.Recording{{ID: "jane-voice-2026", Narrators: []string{"jane-voice"}, CoverURL: "https://x/c.jpg",
			Chapters: []model.Chapter{{Title: "1"}}, ASIN: []model.ASIN{{ASIN: "B0COMPLETE", Region: "us"}}, Sources: libex}}},
		{ID: "w3", Recordings: []*model.Recording{{ID: "jane-voice-2025", Narrators: []string{"jane-voice"},
			ASIN: []model.ASIN{{ASIN: "B0NOCOVER1", Region: "us"}}, Sources: libex}}},
	}}
	all := SelectFillTargets(cat)
	if len(all) != 2 || all[0].ASIN != "B0HLR5RWLZ" || !all[0].NeedNarrators || all[0].NeedCover || all[1].NeedNarrators {
		t.Fatalf("targets = %+v, want the narrator-less recording (NeedNarrators) and the coverless one", all)
	}
	if kept := UserLibraryOnly(all, cat); len(kept) != 0 {
		t.Errorf("UserLibraryOnly = %+v, want every libex-tier target dropped, the narrator-less one included", kept)
	}
	// A user-library recording with no narrators is the default run's to fill.
	cat.Works[0].Recordings[0].Sources = []model.Source{{Type: model.SourceAudiosiloBooksImport}}
	if kept := UserLibraryOnly(all, cat); len(kept) != 1 || kept[0].ASIN != "B0HLR5RWLZ" || !kept[0].NeedNarrators {
		t.Errorf("UserLibraryOnly = %+v, want the user-library narrator-less recording kept", kept)
	}
}

// A preorder whose every narrator slugs to nothing names a cast this catalogue
// cannot record, so admitRecordingFacts refuses it - and so must every door
// asking missingNarratorIn ahead of it (the series pre-pass, the attach rule,
// relocation), or they place a claim the writer never lands.
func TestMissingNarratorAgreesWithTheWriterOnAnUnsluggablePreorder(t *testing.T) {
	p := &planner{mode: ModeCreate, importDate: testImportDate}
	for _, tc := range []struct {
		release   string
		narrators []string
		missing   bool
	}{
		{preorderRelease, nil, false},
		{preorderRelease, []string{"Борис"}, true},
		{preorderRelease, []string{"Борис", "Jane Voice"}, false},
		{releasedRelease, nil, true},
		{releasedRelease, []string{"Jane Voice"}, false},
	} {
		var row map[string]any
		if err := json.Unmarshal([]byte(runeboundRow("B0HLR5RWLZ", "us", tc.release, "")), &row); err != nil {
			t.Fatal(err)
		}
		b := libexToBook(rawBook(row), "B0HLR5RWLZ", "us", []string{"Ada Mapmaker"}, tc.narrators, &libexParse{})
		if got := p.missingNarratorIn(p.credits, b); got != tc.missing {
			t.Errorf("release %s, narrators %q: missingNarratorIn = %v, want %v", tc.release, tc.narrators, got, tc.missing)
		}
		_, _, _, admitted := p.admitRecordingFacts(b, func(string, ...any) {})
		if admitted == tc.missing {
			t.Errorf("release %s, narrators %q: admitRecordingFacts admitted = %v, disagreeing with missingNarratorIn", tc.release, tc.narrators, admitted)
		}
	}
}

// A narrator fill reports a name it leaves off because it slugs to nothing, as
// the create path does, rather than dropping it silently. A libex row naming one
// is refused at parse, so the door is a user-library row of the ASIN.
func TestNarratorFillReportsUnsluggableNames(t *testing.T) {
	dataDir := seedNarratorlessPreorder(t, "B0HLR5RWLZ", 600)
	sum := runUserImport(t, dataDir, `[{
  "asin": "B0HLR5RWLZ",
  "title_short": "Return of the Runebound Professor 10",
  "author": "Ada Mapmaker",
  "narrated_by": "Jane Voice, Борис",
  "language": "english",
  "region": "us",
  "release_date": "`+preorderRelease+`",
  "seconds": 36000
}]`)
	if sum.FilledNarrators != 1 {
		t.Fatalf("FilledNarrators = %d, want 1; warnings %v", sum.FilledNarrators, sum.Warnings)
	}
	if got := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2027"]["narrators"]; !reflect.DeepEqual(got, []any{"jane-voice"}) {
		t.Errorf("narrators = %v, want [jane-voice]", got)
	}
	if len(sum.UnrecordedCredits) != 1 || sum.UnrecordedCredits[0].Name != "Борис" || sum.UnrecordedCredits[0].Reason != unsluggableReason {
		t.Errorf("UnrecordedCredits = %+v, want the unsluggable narrator reported", sum.UnrecordedCredits)
	}
}

// On a record whose release has been refreshed (no longer preorder-era), a row
// the contradiction guard refuses fills no narrators: the contradiction is the
// guard's evidence that the ASIN sits on another production, and a narrator list
// is never replaced. A preorder-era record's estimates are no such evidence
// (TestNarratorFillSurvivesARefusedRuntime).
func TestNarratorFillHonoursTheGuardOnAReleasedRecord(t *testing.T) {
	dataDir := t.TempDir()
	seedTree(t, dataDir, map[string]string{
		"people/ad/ada-mapmaker.json": `{"id":"ada-mapmaker","license":"CC0-1.0","name":"Ada Mapmaker","sources":[{"type":"user"}]}`,
		workAddr(runeboundWork): `{"authors":["ada-mapmaker"],"id":"` + runeboundWork + `","language":"en","license":"CC0-1.0",` +
			`"sources":[{"type":"libex-import","ref":"B0HLR5RWLZ","imported_at":"2026-01-01"}],"title":"Return of the Runebound Professor 10"}`,
		recAddr(runeboundWork, "unknown-narrator-2025"): `{"added_at":"2026-01-01","asin":[{"asin":"B0HLR5RWLZ","region":"us"}],` +
			`"id":"unknown-narrator-2025","language":"en","license":"CC0-1.0","release_date":"2025-06-01",` +
			`"runtime_min":600,"sources":[{"type":"libex-import","ref":"B0HLR5RWLZ","imported_at":"2026-01-01"}],` +
			`"work":"` + runeboundWork + `"}`,
	})
	row := strings.Replace(runeboundRow("B0HLR5RWLZ", "us", "2025-06-01", `[{"name":"Jane Voice"}]`),
		`"lengthMinutes":600`, `"lengthMinutes":1500`, 1)
	sum := runLibexWith(t, dataDir, Options{Mode: ModeEnrich}, row)
	if sum.FilledNarrators != 0 || sum.NewPeople != 0 {
		t.Fatalf("FilledNarrators/NewPeople = %d/%d, want 0/0 from a contradicted row; warnings %v", sum.FilledNarrators, sum.NewPeople, sum.Warnings)
	}
	if rec := workRecordings(t, dataDir, runeboundWork)["unknown-narrator-2025"]; rec["narrators"] != nil {
		t.Errorf("narrators = %v, want none", rec["narrators"])
	}

	// The same row agreeing with the record fills them.
	sum = runLibexWith(t, dataDir, Options{Mode: ModeEnrich}, runeboundRow("B0HLR5RWLZ", "us", "2025-06-01", `[{"name":"Jane Voice"}]`))
	if sum.FilledNarrators != 1 {
		t.Errorf("FilledNarrators = %d from an agreeing row, want 1; warnings %v", sum.FilledNarrators, sum.Warnings)
	}
}

// The series pre-pass counts a narrator-less preorder's series claim as placing
// a member, as addBook writes it; a released row with no narrator places none.
func TestNarratorlessPreorderClaimPlaces(t *testing.T) {
	p := &planner{mode: ModeCreate, importDate: testImportDate}
	for _, tc := range []struct {
		release string
		want    bool
	}{{preorderRelease, true}, {releasedRelease, false}} {
		var row map[string]any
		if err := json.Unmarshal([]byte(runeboundRow("B0HLR5RWLZ", "us", tc.release, "")), &row); err != nil {
			t.Fatal(err)
		}
		b := libexToBook(rawBook(row), "B0HLR5RWLZ", "us", []string{"Ada Mapmaker"}, nil, &libexParse{})
		b.authorCredits = p.rowAuthorCredits(b)
		if places, _ := p.claimPlacesIn(p.credits, b, "B0HLR5RWLZ"); places != tc.want {
			t.Errorf("release %s: claimPlacesIn = %v, want %v", tc.release, places, tc.want)
		}
	}
}

// A narrator-less preorder must carry its listing's identifier: a library row
// with no ASIN (audiosilo-books) and no narrator would dedupe on nothing, so
// every run reading it would mint another unknown-narrator recording. It is
// refused as a released row is; the same row with an ASIN is catalogued.
func TestAnIdentifierlessRowIsNoNarratorlessPreorder(t *testing.T) {
	row := func(asin string) string {
		r := `"title":"Return of the Runebound Professor 10","authors":["Ada Mapmaker"],"language":"en","release_date":"` + preorderRelease + `"`
		if asin != "" {
			r += `,"asin":"` + asin + `"`
		}
		return `{"format":"audiosilo-books","version":1,"books":[{` + r + `}]}`
	}
	for _, tc := range []struct {
		asin string
		want int
	}{{"", 0}, {"B0HLR5RWLZ", 1}} {
		dataDir := t.TempDir()
		for run := 0; run < 2; run++ {
			sum := runGapRow(t, dataDir, row(tc.asin))
			if run == 0 && (sum.NewRecordings != tc.want || sum.NarratorlessPreorders != tc.want) {
				t.Errorf("asin %q: NewRecordings/NarratorlessPreorders = %d/%d, want %d/%d; warnings %v",
					tc.asin, sum.NewRecordings, sum.NarratorlessPreorders, tc.want, tc.want, sum.Warnings)
			}
			if run == 1 && sum.NewRecordings != 0 {
				t.Errorf("asin %q: a second run minted %d more recordings", tc.asin, sum.NewRecordings)
			}
		}
	}
}
