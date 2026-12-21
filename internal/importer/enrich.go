package importer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// enrich.go implements the ASIN-matched ENRICHMENT mode (ModeEnrich), the
// second of the three import shapes LICENSING.md's import posture accepts:
// "filling absent facts on catalogued works/recordings, matched by identifier,
// from a source whose operator permits it".
//
// It is the exact complement of the create mode in importer.go, and the two are
// deliberately disjoint:
//
//   - create: a row whose ASIN is already catalogued is SKIPPED; an unknown ASIN
//     creates a work/recording/people/series.
//   - enrich: a row whose ASIN is UNKNOWN is counted (Summary.NotInCatalog) and
//     ignored; a KNOWN ASIN fills only facts the catalogued records do not have.
//
// Enrichment NEVER creates a work, a recording or a series, and never
// overwrites a fact already recorded - the existing value always wins. The one
// person it may create is a narrator it fills onto a recording catalogued
// without any (a preorder whose listing named none: fillNarrators, preorder.go),
// resolved exactly as the create path resolves one. That is
// what bounds a run by THIS catalogue rather than by the source's: only the rows
// matching records already here do anything at all. The bound is on what a run
// WRITES, though, not on what it reads - a source's parse layer still reads its
// whole input into memory before any of this runs (see libex.go), so a
// pre-filtered row set is still the recommended input.
//
// The field-application core below (applyToRecording / applyToWork) is shared
// with the trust-tier attestation the create and ASIN-merge paths perform, so
// "the existing value always wins" has exactly two documented exceptions, each
// in one place: a USER-library run meeting a record that is still
// bulk-mirror-only overwrites it (attest.go, LICENSING.md), and a released row
// of a PREORDER-ERA recording's own ASIN refreshes the facts a preorder listing
// only estimated - runtime, cover, chapters, release date (refresh.go).
// Enrichment itself is a libex mode, so it never takes the first branch -
// p.userTier is false for the whole run.
//
// Every changed record gets one provenance stamp (appendSourceUnique, so a
// second pass never double-stamps), and a record whose facts were all already
// present is not rewritten - so an unchanged input queues zero writes and a
// second identical run is a full no-op.

// RecRef locates a recording by its work and recording slugs (the pack entry it
// sits in is derived from the pair on demand, never stored).
//
// It is exported so internal/issueform can share it rather than redeclare the
// same pair: both writers address a recording the same way, because a recording
// has no identity of its own - it is a key inside its work's composite entry.
type RecRef struct {
	Work string
	Rec  string
}

// planEnrich is the enrichment planning pass: each row is matched to a
// catalogued recording by ASIN and fills absent facts on it, on its work, and
// on the series it claims, stamped with the planner's run provenance.
func (p *planner) planEnrich(books []sourceBook) {
	p.forEachMatchedRow(books, p.enrichBook)
}

// forEachMatchedRow is the row loop of the two passes matched by identifier
// (enrichment and the genre regeneration): each row's ASIN located through the
// catalogue's ASIN index - a LibriVox row's PROJECT ID through the recordings
// carrying it (librivoxState.held), since it has no ASIN - a row whose
// identifier the catalogue does not hold (including one with no well-formed
// ASIN, which can never match) counted and ignored, and fn called with the
// recording a matched row sits on, under the row's provenance stamp. It stops
// at the first fatal error.
func (p *planner) forEachMatchedRow(books []sourceBook, fn func(b sourceBook, ref RecRef)) {
	for _, b := range books {
		asin := NormalizeASIN(b.str("asin"))
		p.setSource(asin, b) // a LibriVox row's ref is its project id (setSource)
		ref, matched := p.asinLoc[asin]
		if b.lv != nil {
			ref, matched = p.lv.held[b.lv.id]
		}
		if !matched {
			p.summary.NotInCatalog++
			continue
		}
		p.summary.Matched++
		fn(b, ref)
		if p.fatal != nil {
			return
		}
	}
}

// enrichBook fills absent facts from one row onto the recording ref its ASIN
// matched (forEachMatchedRow has counted and dropped the rows that match none),
// its work and the series it claims.
//
// A row the matched recording CONTRADICTS is dropped whole (see
// recordingContradicts): the contradiction is the code's own evidence that this
// ASIN sits on a different production than the row describes, so the row's
// genres and series claim are no more trustworthy than its runtime.
func (p *planner) enrichBook(b sourceBook, ref RecRef) {
	warn := p.bookWarn(b)
	if !p.applyToRecording(b, ref, warn, scopeFill) {
		return
	}
	p.applyToWork(b, ref, scopeFill)
	p.enrichSeries(b, ref.Work, warn)
}

// applyScope is how much authority a row has over the record it matched, on top
// of the trust-tier decision. It exists because three call paths share one
// core for applying fields while differing in what they may do when the tier
// does NOT grant overwrite - and each of those three answers is deliberate.
type applyScope int

const (
	// scopeFill is the ENRICHMENT pass: fill facts the record does not carry
	// (and overwrite when the tier grants it). It is the only scope that writes
	// to a record the run may not overwrite.
	scopeFill applyScope = iota
	// scopeAttestExact is an EXACT-ASIN attestation from the create/
	// recordings-only dedup skip. It overwrites when the tier grants it and
	// otherwise writes nothing at all - a skip stays a skip, so a re-import of an
	// already-attested library is unchanged. The contradiction guard still runs,
	// because two people stating different facts about the SAME edition is the
	// case the policy asks to flag for review.
	scopeAttestExact
	// scopeAttestMerged is the ASIN-MERGE path, where the record was matched by
	// work and narrator set rather than by identifier and the row is a different
	// (usually regional) edition. It overwrites when the tier grants it and is
	// otherwise completely silent: a re-release's own release date differing from
	// the recorded one is expected, not a disagreement to flag.
	//
	// Because the edition differs, the release-date half of the contradiction
	// guard does not apply in this scope AT ALL (see recordingContradicts): the
	// merge stamps the run's provenance either way, so refusing the row over a
	// legitimately different regional date would end the record's
	// bulk-mirror-only status while leaving the mirror's facts frozen in place
	// and the user's unreachable forever. The runtime half is what distinguishes
	// a re-release from a different production, and it is already applied
	// upstream (runtimesCompatible, addRecording) before a merge is even
	// considered.
	scopeAttestMerged
)

// applyToRecording applies one row's stated facts to the recording its ASIN
// matched, reporting whether the row was usable at all - false means nothing
// was applied from it here OR anywhere else, because it contradicted the record
// (or the record would not load, which has already set p.fatal).
//
// Which values win is the TRUST TIER's decision, made once for this record (see
// attest.go):
//
//   - the ordinary posture: only facts the record does not carry are filled;
//     a recorded value always wins.
//   - the overwrite posture (a user-library run against a bulk-mirror-only
//     record): a fact the row STATES replaces the recorded one, and the record
//     is written even when no field changed, because the run's source entry is
//     itself the attestation that ends the record's bulk-mirror-only status.
//
// scope narrows what a caller that is NOT enriching may do; see applyScope.
//
// Deliberately never touched in either posture: abridged (a tri-state whose
// absence the model cannot distinguish from a stated false, so a write could
// invent a fact), a recorded narrator list (a differing credit list means a
// different production, not a fact to reconcile), asin[] (the row's own ASIN is
// by definition already recorded - that is how we found this record) and
// added_at (a creation stamp, not a fact an export states). An ABSENT narrator
// list - a preorder catalogued before its listing named one - is filled from
// the row in every scope but the merge's (fillNarrators): the row is that
// recording's own listing, matched by its ASIN.
func (p *planner) applyToRecording(b sourceBook, ref RecRef, warn func(string, ...any), scope applyScope) (usable bool) {
	entry, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw == nil {
		return false
	}
	overwrite, awaiting := p.recordingPosture(raw, scope)
	// A merged-in row is a DIFFERENT edition of the same production, so on a
	// record it may not overwrite it has nothing to say: its regional release
	// date legitimately differs, and reporting that as a conflict would flag an
	// expected fact as a disagreement.
	if scope == scopeAttestMerged && !overwrite {
		return true
	}
	// A preorder-era record meeting a released row of its FIRST ASIN (redate,
	// the listing it was catalogued from) is REFRESHED (refresh.go): the
	// overwrite posture for runtime, cover, chapters and release date,
	// written by the fill block below, with the contradiction guard skipped - a
	// corrected runtime and a moved date are what the refresh is for, and it has
	// judged the runtime itself. The record is written whatever changed, since
	// the refresh's stamp is what ends its preorder era.
	var refresh, withheld, redate bool
	var against runtimeEvidence
	if awaiting {
		redate = p.redates(raw, b)
		refresh, withheld, against = p.judgeRefresh(raw, b, redate)
	}
	if !refresh && p.rowNamesAnotherBook(b, ref, entry, scope) {
		return false
	}
	// The narrators of a recording catalogued without them are the listing's
	// own, read off the row its ASIN matched. On a PREORDER-ERA record
	// (awaiting) the fill is independent of the runtime judgement (preorder.go):
	// the runtime and date the guard below reads are the preorder listing's
	// estimates, and a released row the guard refuses against them still names
	// the cast. On any other record a contradiction is the guard's evidence that
	// the ASIN sits on another production, and a narrator list is identity, never
	// replaced, so it fills only after the guard - as an attestation does, whose
	// conflict refuses the submission whole.
	narrated := false
	if scope == scopeFill && awaiting {
		narrated = p.fillNarrators(b, ref, raw, warn)
	}
	if !refresh && p.recordingContradicts(b, ref, raw, redate, scope) {
		if narrated {
			p.commitRecording(ref, entry, raw)
			p.summary.EnrichedRecordings++
		}
		return false
	}
	if scope == scopeAttestExact || scope == scopeFill && !awaiting {
		narrated = p.fillNarrators(b, ref, raw, warn)
	}
	// A refresh whose runtime the judgement withheld is reported as a kept
	// estimate only for a row the guard let through: a refused row is already
	// reported as the contradiction it is.
	if withheld {
		recorded, _ := coerceInt(raw["runtime_min"])
		p.noteKeptEstimate(ref, int(recorded), b.runtimeMin, against)
	}
	// An exact-ASIN row about a record it may not overwrite has already had its
	// say: a disagreement was flagged just above, and its agreeing facts are
	// what the record states. The create path's skip stays a skip.
	//
	// This return is also what makes re-running an import a full no-op, and it is
	// the TIER that gets it there rather than any field comparison: the first run's
	// attestation ended the record's bulk-mirror-only status, so every later run
	// finds overwrite false and stops here without inspecting a single fact. The
	// ISBNs are the one exception, because they are only ever appended, in every
	// tier: a second library naming this ASIN may hold an identifier the first did
	// not state, and a re-run finds its own ISBNs already there and writes nothing.
	if scope == scopeAttestExact && !overwrite {
		if narrated {
			p.commitRecording(ref, entry, raw)
		}
		p.addRowISBNs(ref, entry, raw, b.isbns, warn)
		return true
	}
	var before refreshFields
	if awaiting {
		before = readRefreshFields(raw)
	}
	p.curRefresh = refresh // per row: setSource resets it (importer.go)
	replace := overwrite || refresh
	changed := refresh || narrated

	// The runtime reaches here only in agreement (recordingContradicts refused
	// the row otherwise), so an overwrite is a precision improvement - 601
	// minutes for a recorded 600 - never a re-statement of a different
	// production; a refresh's has been judged by judgeOwnASINRuntime instead. The
	// release date is NOT always in agreement here (the merge scope skips its
	// guard), which is why fillReleaseDate takes only a value extending it - and
	// a preorder-era record's date is estimate evidence, which a full date of the
	// listing it came from replaces (redates, refresh.go).
	if b.runtimeMin > 0 {
		if cur, known := coerceInt(raw["runtime_min"]); !known || cur <= 0 || replace {
			setDecoded(raw, "runtime_min", b.runtimeMin)
			changed = true
		}
	}

	if rd := b.str("release_date"); redate && isFullDate(rd) {
		if coerceStr(raw["release_date"]) != rd {
			raw["release_date"] = rd
			changed = true
		}
	} else if datePattern.MatchString(rd) && fillReleaseDate(raw, rd, overwrite) {
		changed = true
	}

	// Publisher names are spelled a dozen ways across marketplaces and imprints,
	// so a differing one is noise rather than a conflict worth reporting - in the
	// ordinary posture the recorded spelling simply wins, silently.
	if fillStr(raw, "publisher", b.str("publisher"), overwrite) {
		changed = true
	}

	if img := b.str("image_url"); strings.HasPrefix(img, "https://") && fillStr(raw, "cover_url", img, replace) {
		changed = true
	}

	// Chapters are all-or-nothing: a recording's chapter list is one coherent
	// timeline, so it is written only when the record has none (or the tier
	// grants overwrite, or the row refreshes it) AND the row's own chapter rows
	// build cleanly. Merging two sources' chapter tables would produce a timeline
	// neither source states. A refresh never trades a recorded table for a
	// THINNER one (thinnerChapters): the row's other fields still refresh.
	if existing, _ := raw["chapters"].([]any); len(existing) == 0 || replace {
		if chs := buildChapters(b.chapterRows(), warn); len(chs) > 0 && (overwrite || !thinnerChapters(len(chs), len(existing))) {
			setDecoded(raw, "chapters", chs)
			changed = true
		}
	}

	// ISBNs are only ever APPENDED, in every tier: they are identifiers, and
	// checkUniqueness makes them globally unique, so an overwrite would be a
	// retraction of someone else's identifier rather than a better value. The two
	// early returns above are not exceptions: an exact-ASIN row appends there, and
	// a merged-in row's ISBNs ride its ASIN (mergeRecordingASIN).
	if p.enrichISBNs(raw, b.isbns, warn) {
		changed = true
	}

	if awaiting {
		p.countRefresh(ref, before, raw, refresh)
	}
	if !changed && !overwrite {
		return true
	}
	p.commitRecording(ref, entry, raw)
	// A later row of the run compares with what the record now says: a filled or
	// replaced runtime, a chapter list, the stamp that ends an estimate.
	if ws := p.works[ref.Work]; ws != nil {
		syncRecInfo(ws.recs[ref.Rec], raw)
	}
	if overwrite {
		p.summary.AttestedRecordings++
	} else {
		p.summary.EnrichedRecordings++
	}
	return true
}

// recordingContradicts reports whether the row disagrees with the recording its
// ASIN matched on a fact that is identity-adjacent: the runtime or the release
// date. Those two are how this code recognizes a DIFFERENT production, so a
// disagreement is not a value to reconcile - it is evidence the row is about
// another edition and must not be used to fill anything.
//
// Filling anyway is worse than it looks, because two of the fields are not
// repairable: chapters are all-or-nothing (a later, correct row finds them
// present and leaves them) and an ISBN is claimed GLOBALLY (a later row's
// identical ISBN is refused as a duplicate). Existing-value-wins means a wrong
// fill is permanent, so a contradicted row buys nothing and risks everything.
//
// It warns at most once - the first contradiction found is enough to disqualify
// the row, and a second line about the same row would only repeat that verdict.
// The same holds for the worklist row it writes: one refused row, one record.
//
// This guard holds in EVERY trust tier, which is what makes it the policy's
// "first wins, flag for review" rule as well as its safety net: when a second
// user's export disagrees with what a record already states, the recorded value
// stands, the row is refused whole, and the disagreement is counted
// (Summary.Conflicts) and warned about for a human to adjudicate. It is never
// resolved by letting the later writer win.
//
// The one scope it does not fully apply to is scopeAttestMerged, where the row
// is a DIFFERENT edition by construction: its release date is expected to
// differ, and refusing the row over that would be worse than useless, because
// the merge stamps this run's provenance regardless - the record would leave the
// bulk-mirror tier holding the mirror's facts, with the user's facts
// unreachable for good and the same unresolvable conflict recounted on every
// later run. The runtime half - the fact that actually distinguishes a
// re-release from a different production - is applied upstream by
// runtimesCompatible before a merge is considered at all, so nothing is lost.
//
// For a preorder-era record met by a row of the listing its date came from
// (redate, refresh.go) the recorded release date is estimate evidence, as its
// runtime is: the date half does not read it, and a full date the row states
// replaces it instead.
func (p *planner) recordingContradicts(b sourceBook, ref RecRef, raw map[string]any, redate bool, scope applyScope) bool {
	releaseDate := coerceStr(raw["release_date"])
	if redate {
		releaseDate = ""
	}
	c, contradicts := rowContradiction(b, rawKnownRuntime(raw), releaseDate, scope)
	if !contradicts {
		return false
	}
	// The CONFLICT tier, not the row sink: it ranks ahead of the ordinary
	// row lines (planner.result), so a bounded report keeps it.
	p.warnInto(b, &p.conflictWarnings)("%s", c.message)
	// The durable twin of that warning, and the run's ONLY machine-readable
	// account of the disagreement: one worklist row, written here rather than
	// re-derived from the prose above, so the values it reports are the ones
	// the comparison just made (conflicts.go). It is written in every tier -
	// the mirror's disagreements with the catalogue are exactly where a wrong
	// RECORDED value hides - and is a no-op for a run given no worklist.
	p.recordConflict(b, ref, c.field, c.recorded, c.stated)
	// Counted only for a user-library run: a bulk mirror disagreeing with the
	// catalogue is an expected data-quality artefact of the source, while a
	// person's own library disagreeing is the case a maintainer should look
	// at (and the intake bot reports). An inferred edition match (the merge
	// scope) is not a disagreement between two people about one edition, so
	// it is never counted either.
	if p.userTier && scope != scopeAttestMerged {
		p.summary.Conflicts++
	}
	return true
}

// rowNamesAnotherBook refuses a row whose ASIN sits on a work the row itself says is
// a different book: no title word in common and no author who could be the same
// person. Such an ASIN was put there by a library export whose tool matched a retail
// listing by a fuzzy title (meta#256 filed Carson McCullers' Reflections in a Golden Eye
// on John Gardner's GoldenEye), and filling anything from the row writes the other
// book's runtime, chapters and series onto the record, which is what hid those for months.
//
// Both halves must hold because each alone is ordinary: an author's second spelling or
// an editor credit shares the title, and a series-titled retail listing ("Mistborn" for
// The Final Empire) shares the author. Measured over the 2026-07-29 libex dump: on the
// tree before the repair, 14 ASINs of 10 works refused, all wrong; after it, none in
// 52,263 rows. It does not find a chimera whose title shares a word, and the author half
// alone is not usable (49 of the 14,789 user-library ASINs, mostly spellings).
//
// A side with nothing to compare is no evidence (rowTitleApart, rowAuthorsApart): a hand
// attestation states neither. The ASIN merge is matched by work and narrators, so its row
// is never asked, and neither is a refresh (applyToRecording): a mirror row of the first
// ASIN, the listing the record was catalogued from. A pen name is the one known false
// refusal left: a retitled book under another name states nothing this can read, and no
// person record holds its other names, so the row is reported rather than lost silently.
func (p *planner) rowNamesAnotherBook(b sourceBook, ref RecRef, entry map[string]any, scope applyScope) bool {
	if scope == scopeAttestMerged {
		return false
	}
	workTitle := coerceStr(entry["title"])
	if !rowTitleApart(b, workTitle, coerceStr(entry["subtitle"]), coerceStr(entry["language"])) ||
		!p.rowAuthorsApart(b, entryPeople(entry)) {
		return false
	}
	stated := firstNonEmpty(b.str("title_short"), b.str("title"))
	p.warnInto(b, &p.conflictWarnings)("this row's ASIN names %q by %s, but it sits on %q; the row was not used",
		stated, strings.Join(rowAuthorNames(b), ", "), workTitle)
	p.recordConflict(b, ref, "work", workTitle, stated)
	if p.userTier {
		p.summary.Conflicts++
	}
	return true
}

// rowTitleApart reports whether the row's short title and a work's title and subtitle
// share no word, each stating some. The row is read without its subtitle: a retail
// subtitle restates the words the fuzzy match hit ("Indy Cars: Full Throttle" filed on
// Throttle). A row in another language than the work says nothing here, since a
// translated title shares no word with its original by being a translation.
func rowTitleApart(b sourceBook, title, subtitle, lang string) bool {
	rowWords, workWords := titleWords(firstNonEmpty(b.str("title_short"), b.str("title"))), titleWords(title, subtitle)
	if len(rowWords) == 0 || len(workWords) == 0 || intersects(rowWords, workWords) {
		return false
	}
	rowLang, known := b.language()
	return !known || lang == "" || model.PrimarySubtag(rowLang) == model.PrimarySubtag(lang)
}

// rowAuthorsApart reports whether no author the row states can be a person among
// workPeople (person ids), each side naming somebody comparable. nearPerson is the
// reading: the same surname with any suffix off, or one edit apart, which is what a
// transliteration usually is (Tolstoy, Tolstoi). It reads the row's names with no census,
// so it decides nothing about a credit and reports no fold, and the genre regeneration,
// which takes no credit decisions, can ask it too.
func (p *planner) rowAuthorsApart(b sourceBook, workPeople []string) bool {
	work := make([]string, 0, len(workPeople))
	for _, id := range workPeople {
		work = append(work, firstNonEmpty(p.people[id], strings.ReplaceAll(id, "-", " ")))
	}
	rowNames, workNames := comparableNames(rowAuthorNames(b)), comparableNames(work)
	if len(rowNames) == 0 || len(workNames) == 0 {
		return false
	}
	for _, r := range rowNames {
		for _, w := range workNames {
			if nearPerson(r, w) || reorderedName(r, w) {
				return false
			}
		}
	}
	return true
}

// rowAuthorNames is the row's author names as it states them, cleaned with no census.
func rowAuthorNames(b sourceBook) []string {
	return creditNamesOf(sourceCredits(b.authors, b.str("author"), creditCensus{}))
}

// entryPeople is every person a decoded work entry credits, authors and credits[] alike.
func entryPeople(entry map[string]any) []string {
	var out []string
	authors, _ := entry["authors"].([]any)
	for _, a := range authors {
		out = append(out, coerceStr(a))
	}
	credits, _ := entry["credits"].([]any)
	for _, c := range credits {
		if m, ok := c.(map[string]any); ok {
			out = append(out, coerceStr(m["person"]))
		}
	}
	return out
}

// comparableNames drops the names that identify nobody a surname can be read from: one
// the slug rule keeps only scraps of ("J.K.ローリング" slugs to `j-k`), and a collective
// statement ("Various", "Anonymous"), which names no author at all.
func comparableNames(names []string) []string {
	return slices.DeleteFunc(names, func(n string) bool {
		_, collective := collectiveCredits[foldCredit(n)]
		return collective || Slugify(n) == "" || mostlyNonLatinLetters(n)
	})
}

// reorderedName reports whether two names are the same words in another order, a family
// name written first ("Murakami Haruki", "Haruki Murakami").
func reorderedName(a, b string) bool {
	wa, wb := formOf("", a).words, formOf("", b).words
	return len(wa) > 1 && slices.Equal(slices.Sorted(slices.Values(wa)), slices.Sorted(slices.Values(wb)))
}

// titleWords is the set of words a title and its subtitle state, without the ones a
// series or format wording supplies to any title. It reads the whole slug (the cap would
// cut the tail a row may share) and passes over a title mostly in another script, of
// which the slug rule keeps only Latin and digit scraps ("Сборник стихов 001" is `001`).
func titleWords(titles ...string) map[string]bool {
	out := map[string]bool{}
	for _, t := range titles {
		if mostlyNonLatinLetters(t) {
			continue
		}
		for _, w := range strings.Split(model.SlugifyWhole(t), "-") {
			if w != "" && !titleNoiseWords[w] {
				out[w] = true
			}
		}
	}
	return out
}

var titleNoiseWords = map[string]bool{
	"a": true, "an": true, "and": true, "book": true, "books": true, "in": true, "novel": true, "of": true,
	"saga": true, "series": true, "stories": true, "story": true, "the": true, "to": true, "vol": true, "volume": true,
}

func intersects(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// contradiction is the first fact a row contradicts its recording on.
type contradiction struct {
	field            string
	recorded, stated any
	message          string
}

// rowContradiction is THE contradiction test (recordingContradicts' rule, and
// the genre regeneration's - a contradicted row casts no genre vote): does the
// row disagree with a recording recorded at runtime and release date on the
// runtime, or - outside scopeAttestMerged - on the release date. Both runtimes
// are the comparable ones (the recording's recInfo.known, the row's evidence),
// compared through sameRuntime, which is where a preorder estimate on either
// side is held to its own bound (estimate.go). It only answers; the caller
// decides what a contradiction costs.
func rowContradiction(b sourceBook, runtime runtimeEvidence, releaseDate string, scope applyScope) (contradiction, bool) {
	// Defense in depth in the merge scope: addRecording only reaches a merge for a
	// sibling whose runtime is already compatible, so this cannot fire there.
	if !sameRuntime(runtime, b.evidence) {
		return contradiction{"runtime_min", runtime.min, b.evidence.min, fmt.Sprintf(
			"runtime %d min conflicts with the recorded %d min; the row was not used for enrichment", b.evidence.min, runtime.min)}, true
	}
	if scope == scopeAttestMerged {
		return contradiction{}, false
	}
	if rd := b.str("release_date"); datePattern.MatchString(rd) && releaseDate != "" && datesConflict(releaseDate, rd) {
		return contradiction{"release_date", releaseDate, rd, fmt.Sprintf(
			"release date %s conflicts with the recorded %s; the row was not used for enrichment", rd, releaseDate)}, true
	}
	return contradiction{}, false
}

// fillReleaseDate is fillStr for release_date plus the PRECISION rule the field
// needs, and it is where the overwrite posture stops short of a plain
// replacement: a recorded date is only ever replaced by one that EXTENDS it.
//
// A release date is recorded at whatever precision its source stated ("2015",
// "2015-03", "2015-03-24"), and datesConflict deliberately reads a prefix as
// agreement rather than a contradiction - so without this a user's year-only
// "2019" would silently REPLACE a recorded "2019-05-04" and destroy a fact
// nobody disputed. A full date over a recorded year it extends is a precision
// improvement and still applies, which is exactly what the overwrite posture is
// for. In the merge scope a date that does not extend the recorded one reaches
// here unrefused, and it is another edition's date, never a correction of this
// one's (#2518).
func fillReleaseDate(raw map[string]any, val string, overwrite bool) bool {
	if cur := coerceStr(raw["release_date"]); cur != "" && (cur == val || !strings.HasPrefix(val, cur)) {
		return false
	}
	return fillStr(raw, "release_date", val, overwrite)
}

// datesConflict reports whether two release dates genuinely disagree. A release
// date is recorded at whatever precision its source stated ("2015", "2015-03",
// "2015-03-24"), so a value that is a PREFIX of the other is the same date at a
// different precision, not a contradiction - the recorded one still wins (a
// re-dating is a correction, not an enrichment), but it is not worth a warning.
// Without this the year-only dates already in the catalogue would each produce a
// warning per matched row, drowning the real disagreements.
func datesConflict(recorded, incoming string) bool {
	return !strings.HasPrefix(incoming, recorded) && !strings.HasPrefix(recorded, incoming)
}

// enrichISBNs appends the row's ISBNs that this recording does not already
// carry, reporting whether it changed the record. An ISBN already on THIS
// record is a silent no-op (it is the same edition's identifier, not a
// collision); one recorded on ANOTHER recording is refused with a warning by
// claimISBNs, since checkUniqueness requires ISBNs to be globally unique.
func (p *planner) enrichISBNs(raw map[string]any, isbns []string, warn func(string, ...any)) bool {
	fresh := p.claimISBNsFor(raw, isbns, warn)
	if len(fresh) == 0 {
		return false
	}
	appendISBNs(raw, fresh)
	return true
}

// addRowISBNs writes a row's ISBNs onto a record the row has nothing else to say
// about, stamping the run's source only when one was actually added, so a row
// restating what the record holds changes nothing.
//
// A row with no ASIN has no ref of its own (setSource), and a stamp without one
// names nothing to retract and folds onto any earlier ref-less stamp of the run's
// type (appendSourceUnique), so its stamp names the value it added.
func (p *planner) addRowISBNs(ref RecRef, entry, raw map[string]any, isbns []string, warn func(string, ...any)) {
	fresh := p.claimISBNsFor(raw, isbns, warn)
	if len(fresh) == 0 {
		return
	}
	appendISBNs(raw, fresh)
	row := p.curSource
	if row.Ref == "" {
		p.curSource.Ref = "isbn:" + fresh[0]
	}
	p.commitRecording(ref, entry, raw)
	p.curSource = row
	if !p.isbnGained[ref] {
		p.isbnGained[ref] = true
		p.summary.ISBNRecordings++
	}
}

// addSiblingRowISBNs is attestExisting for an ASIN this run landed itself: the
// record carries the run's own provenance, so there is nothing to attest, but the
// row's ISBNs are still appended as they are on a record from disk. Otherwise the
// first run drops one a sibling row of the same ASIN states and the next run, which
// finds that ASIN on disk, adds it. A row contradicting the record adds nothing, the
// answer the next run would give, and is not counted: the disagreement is within
// one export and the record is not yet anyone else's.
func (p *planner) addSiblingRowISBNs(b sourceBook, asin string) {
	ref, landed := p.runASINLoc[asin]
	if !landed || len(b.isbns) == 0 {
		return
	}
	entry, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw == nil {
		return
	}
	if _, contradicts := rowContradiction(b, rawKnownRuntime(raw), coerceStr(raw["release_date"]), scopeAttestExact); contradicts {
		return
	}
	p.addRowISBNs(ref, entry, raw, b.isbns, p.bookWarn(b))
}

// attachRowISBNs is what an ASIN-LESS row may add to the same-narrator recording
// it met: its ISBNs, and only under the test below. Such a row names the recording
// by title, author and narrator alone, and an ISBN is claimed globally, so a wrong
// one also blocks the right recording from ever holding it. The test was set against
// the 2026-10-30 abs-agg export (meta#2827). Publisher is deliberately not part of
// it: the rows whose publisher disagreed were regional imprints of one production,
// each carrying that imprint's audiobook ISBN (The Seven Year Slip: HQ against
// Penguin Audio), which is what a recording's isbn[] is for.
//
// It holds when:
//
//   - the row met exactly ONE same-narrator recording, and not a LibriVox project,
//     which is a production of its own and carries no retail identifier;
//   - both sides state a runtime, within the same-production window. The runtime is
//     the only corroboration beyond the names;
//   - the abridged and series-position guards of the ASIN merge pass;
//   - the row's year does not predate the recording's by more than a year. A library
//     row matched to a print edition carries that edition's year (a Conan paperback
//     of 1982 on a later narration), while a row describing the audio states the
//     recording's own year or a later relisting;
//   - the recording is NOT bulk-mirror-only. The source stamp below would end that
//     status on a match that identifies nothing, leaving the mirror's facts frozen
//     in place and a later user's unreachable: the defect scopeAttestMerged's comment
//     names. Asked last among the record's tests, and only of a row stating a value
//     the claim would take, so Summary.ISBNsMirrorOnly counts the rows this rule
//     alone held back: a value the record already holds or the claim refuses reaches
//     the claim, which adds nothing and so stamps nothing. A later row with the ASIN
//     attests the record and carries the ISBN then;
//   - and the value survives the claim: no recording holds it and no work holds it
//     as a print ISBN (claimISBNs).
//
// It is NOT an attestation: no other fact of the row is applied, because the match
// carries no identifier (LICENSING.md, rule 2 takes over a record named by ASIN).
func (p *planner) attachRowISBNs(ws *workState, matches []recCandidate, b sourceBook, claims []posClaim, narrators map[string]bool, warn func(string, ...any)) {
	if len(b.isbns) == 0 {
		return
	}
	if len(matches) != 1 {
		warn("%d same-narrator recordings could be this row's; its ISBN is not attached", len(matches))
		return
	}
	m := matches[0]
	if m.info.librivox {
		return
	}
	if doubt := p.productionDoubt(m, b, ws, claims, resolvedRowProduction(b, narrators)); doubt != "" {
		warn("%s; its ISBN is not attached", doubt)
		return
	}
	ref := RecRef{Work: ws.slug, Rec: m.slug}
	entry, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw == nil {
		return
	}
	rowDate, recDate := b.str("release_date"), coerceStr(raw["release_date"])
	if yearPredates(rowDate, recDate) {
		warn("this row's year %s is well before recording %q's %s, as a print edition's is; its ISBN is not attached",
			YearOf(rowDate), m.slug, YearOf(recDate))
		return
	}
	if model.BulkMirrorOnly(rawSources(raw)) && slices.ContainsFunc(b.isbns, p.isbnClaimable) {
		p.summary.ISBNsMirrorOnly++
		warn("isbn-not-attached: mirror-only: recording %q is bulk-mirror-only and this row names no ASIN; a row with the ASIN carries the ISBN", m.slug)
		return
	}
	p.addRowISBNs(ref, entry, raw, b.isbns, warn)
}

// productionDoubt is why held recording m (same narrators as row b) is not
// proven to be b's production, or "" when it is: both sides state a runtime,
// the runtimes are compatible (sameRuntime), the abridged flags do not conflict
// and no series position contradicts the row's claims. A row carrying no
// identifier adds a fact to a held recording only past this test: the ISBN
// attach (attachRowISBNs) and the store-listing page (landStoreLink).
func (p *planner) productionDoubt(m recCandidate, b sourceBook, ws *workState, claims []posClaim, prod *rowProduction) string {
	known, row := m.info.known, b.evidence
	switch {
	case known.min <= 0 || row.min <= 0:
		return fmt.Sprintf("recording %q and this row do not both state a runtime", m.slug)
	case !sameRuntime(known, row):
		return fmt.Sprintf("recording %q runs %d minutes and this row %d", m.slug, known.min, row.min)
	case abridgedConflict(m.info.abridged, b.abridged):
		return fmt.Sprintf("recording %q and this row disagree on abridged", m.slug)
	}
	if series, incumbent, want, conflict := p.seriesPosConflict(m.info, ws, claims, prod); conflict {
		return fmt.Sprintf("recording %q is at position %q of series %q and this row claims %q", m.slug, incumbent, series, want)
	}
	return ""
}

// yearPredates reports whether date's year is more than a year before other's.
// An unstated year on either side is no evidence either way.
func yearPredates(date, other string) bool {
	a, b := leadingYear(date), leadingYear(other)
	return a != 0 && b != 0 && a < b-1
}

// applyToWork applies a row's stated facts to the work the matched recording
// belongs to: its genres, mapped from the source's own strings onto this
// project's vocabulary (LICENSING.md forbids storing a retailer's taxonomy
// verbatim), and its contributor credits, read from the role qualifiers on the
// row's author names. The genre rule is applyWorkGenres'; credits fill-absent
// ACROSS runs and accrete within one (addRunCredits).
//
// Which fields a source can actually reach here differs by source, and neither
// tier is inert: a libex row states genres and credits both; an OpenAudible
// export states its genre ladder (openAudibleToBook) and a credit whenever one of
// its credit names carries a role qualifier; a Libation or audiosilo-books export
// states only the credits.
//
// A user-library run attests a bulk-mirror-only work even when it changes no
// field: the source entry is the attestation. That is also why the early return
// for a row with nothing to say is conditional on the run's tier - a libex
// enrichment run still pays no read at all for a row with neither genres nor
// credits.
//
// Deliberately never touched: title and authors (identity - a change is a
// correction, not an import), first_published and xref (facts a retailer row
// does not state), description (community-written, never imported), subtitle (an
// Audible subtitle is marketing or series copy, not the edition's own subtitle -
// see libexToBook), and added_at (a creation stamp).
func (p *planner) applyToWork(b sourceBook, ref RecRef, scope applyScope) {
	workSlug := ref.Work
	// The credits the row STATES, restricted to people the catalogue already
	// holds - enrichment creates nothing, so a role qualifier naming a person we
	// do not have states a credit we cannot reference (metacheck's credit
	// integrity rule) and is dropped rather than written dangling. A role
	// credit whose name slugs to nothing was left off the row's credits
	// (rowAuthorCreditSplitIn) and no row lands here to report it as a credit
	// not recorded, so it is counted into the run's aggregate warning instead
	// (reportUnnamedCredits) rather than dropped silently.
	kept, dropped := rowAuthorCreditSplitIn(p.credits, b)
	for _, c := range dropped {
		if len(c.roles) > 0 {
			p.noteUnnamedCredit(c.name)
		}
	}
	credits := p.workCredits(kept)
	if len(b.genres) == 0 && len(credits) == 0 && !p.userTier {
		return
	}
	raw := p.workEntryRaw(workSlug)
	if raw == nil {
		return
	}
	ws := p.works[workSlug]
	if ws == nil {
		ws = &workState{slug: workSlug}
	}
	overwrite := p.overwrites(raw)
	// Only the enrichment scope may write to a work this run cannot overwrite,
	// because an attestation's "a skip stays a skip" promise covers the work as
	// well as the recording. This is live on the credits field: any user-library
	// export states a credit whenever a credit name carries a role qualifier
	// ("Rosa Vidal - Translator" in an OpenAudible row), so an attest-scope call
	// really can arrive with something to write - on a bulk-mirror-only work the
	// attestation records it, and on a work someone has already attested nothing
	// is written: first writer wins. Genres are the one exception, and
	// applyWorkGenres states it.
	writable := scope == scopeFill || overwrite
	changed := p.applyWorkGenres(raw, b, ws, ref.Rec, writable)
	// Credits are written whole, and only onto a work that carries none: a work
	// that already lists credits has been described by someone, and splicing a
	// second source's roles into that list would mix two accounts of who did what
	// with no way to tell them apart afterwards. Within ONE run a list this run
	// itself wrote is not somebody else's account, so a later row of the run -
	// the other ASIN of the same book, typically a second region - adds the pairs
	// it states (addRunCredits). The run-touched case is tested FIRST so the run
	// can never overwrite its own earlier rows on an attestation.
	existingCredits, _ := raw["credits"].([]any)
	if writable && len(credits) > 0 {
		if merged, added := p.addRunCredits(workSlug, credits); added > 0 {
			raw["credits"] = merged
			p.summary.Credits += added
			changed = true
		} else if _, touched := p.runCredits[workSlug]; !touched && (len(existingCredits) == 0 || overwrite) {
			raw["credits"] = credits
			p.summary.Credits += len(credits)
			p.recordRunCredits(workSlug, credits)
			changed = true
		}
	}
	// ONE write tail; the branch picks the counter. An attestation writes even
	// when nothing changed (the stamp IS the attestation); a later row of the run
	// meeting a work an earlier row attested stamps too (workState.runAttested);
	// otherwise only a change is written.
	var counter *int
	switch {
	case overwrite:
		counter = &p.summary.AttestedWorks
		ws.runAttested = true
	case writable:
		if !changed {
			return
		}
		counter = &p.summary.EnrichedWorks
	default:
		if !changed && !ws.runAttested {
			return
		}
		if changed && !ws.runAttested {
			counter = &p.summary.GenreWorks
		}
	}
	p.stampSource(raw)
	// The read-modify-write is on the whole composite, so the work's recordings
	// ride along untouched; added_at is left as found (nothing here creates).
	p.putWorkEntry(workSlug, raw)
	if counter != nil {
		*counter++
	}
}

// applyWorkGenres is THE genre rule for a matched work, and reports whether it
// changed raw's set. Nothing here ever removes a RECORDED genre:
//
//   - a user-library row's mapped genres are UNIONED into the set, whatever the
//     work's attestation state and whatever the scope: a user export states ONE
//     category ladder per book (OpenAudible's genre field is the book's primary
//     category) where the mirror states every ladder, so replacing the recorded
//     set with it would throw away labels nothing could bring back once the work
//     is attested - and because the union needs no overwrite permission, a row
//     that maps no genre cannot block a later row's, so row order changes nothing;
//   - a bulk-mirror row writes only where the work is writable, and then only
//     onto a work that has no genres or whose set THIS RUN wrote, and what it
//     writes is the RECORDING VOTE over the recordings the run's rows matched
//     (accrueRunGenres, the create path's own rule; ref.Rec is the recording) -
//     a mirror-derived set, so a later row of the run can outvote what an
//     earlier one stated, but never anything the work carried at load.
//
// A row whose genres map to nothing never touches a recorded set - silence is not
// an assertion. The genres are mapped only on the branch that can store them, so
// a row whose genres could never be recorded adds nothing to the unmapped report.
func (p *planner) applyWorkGenres(raw map[string]any, b sourceBook, ws *workState, rec string, writable bool) bool {
	if len(b.genres) == 0 && len(b.vocabGenres) == 0 {
		return false
	}
	if !p.userTier {
		existing, _ := raw["genres"].([]any)
		if !writable || (len(existing) > 0 && !ws.runGenresOwned) {
			return false
		}
		// The bulk mirror filling a set: what it writes is a MIRROR-derived set,
		// so it is the recording vote (genrevote.go) over the recordings this
		// run's rows matched - the same accretion rule the create path uses, so
		// the daily enrichment and --regenerate-genres agree on the same rows.
		if !ws.runGenresOwned {
			ws.runGenresOwned, ws.runRecGenres = true, map[string][]string{}
		}
		next := p.accrueRunGenres(ws, rec, p.genres.mapGenres(b.genres, p.unmappedGenres))
		if next == nil {
			return false
		}
		ws.runGenres, raw["genres"] = next, next
		return true
	}
	// A hand submission's genres are already vocabulary values
	// (sourceBook.vocabGenres) and join the mapped claims unchanged: one union,
	// one rule, whichever door the book came in by.
	out := unionRawGenres(raw, UnionGenres(p.genres.mapGenres(b.genres, p.unmappedGenres), b.vocabGenres))
	if out == nil {
		return false
	}
	if ws.runGenresOwned {
		ws.runGenres = out
	}
	return true
}

// enrichSeries places the matched work into the series it claims - but only
// into series the catalogue ALREADY holds (enrichment never creates one) and
// only when the work is not a member yet. A membership that already exists is
// left exactly as it is, at whatever position it records: re-positioning a
// catalogued work is a correction, not an enrichment. A same-named series the
// work's authors cannot join (seriesauthors.go) is not the series it claims, so
// a claim that finds only another author's series places nothing.
func (p *planner) enrichSeries(b sourceBook, workSlug string, warn func(string, ...any)) {
	for _, r := range b.series {
		// The series the batch resolved the claim to, and only if it already
		// exists: enrichment never creates one.
		ss := p.seriesFor(r)
		if ss == nil || ss.isNew {
			continue
		}
		if _, member := ss.members[workSlug]; member {
			continue
		}
		if !r.seqOK {
			warn("series %q: missing or invalid position %q; not placed in series", r.name, r.rawSeq)
			continue
		}
		before := len(ss.members)
		p.addToSeries(r, workSlug, r.seq, warn)
		if len(ss.members) == before {
			continue // a position clash; addToSeries already warned
		}
		p.summary.SeriesPlacements++
		// finalizeSeries emits the record; stamp provenance on the raw form
		// addToSeries loaded (a series created earlier this run carries its
		// stamp already, but enrichment never creates one).
		if !ss.isNew && ss.raw != nil {
			p.stampSource(ss.raw)
		}
	}
}
