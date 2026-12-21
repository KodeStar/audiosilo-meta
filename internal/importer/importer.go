// Package importer converts external audiobook-library exports into
// audiosilo-meta records on disk. It maps one OpenAudible books.json entry to a
// work + recording (+ people, + series), deduplicating against the existing
// catalog so a contributor's upload lands as a reviewable diff. Only factual
// fields are imported (see LICENSING.md); publisher copy and covers-as-files are
// never touched.
package importer

import (
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/rawentry"
	"github.com/kodestar/audiosilo-meta/internal/titlerule"
	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

var (
	asinPattern = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	datePattern = model.DateFlexPattern
	// unabridgedMarkerRE / abridgedMarkerRE detect which edition a title's marker
	// states. unabridged is checked first because "(Unabridged)" contains the
	// substring "abridged" but never immediately after a bracket.
	unabridgedMarkerRE = regexp.MustCompile(`(?i)[([]unabridged[)\]]`)
	abridgedMarkerRE   = regexp.MustCompile(`(?i)[([]abridged[)\]]`)
)

// abridgedFromMarker derives the abridged tri-state from a title's edition
// marker: an "(Unabridged)"/"[Unabridged]" marker means false, an
// "(Abridged)"/"[Abridged]" marker means true, and no marker means nil. The
// title stating the edition is a factual statement printed on the release (it is
// on the cover), so reading the flag from it respects the facts-only rule - we
// are reading a fact the source published, not guessing. When both markers
// somehow appear the more common "unabridged" wins.
func abridgedFromMarker(title string) *bool {
	if unabridgedMarkerRE.MatchString(title) {
		f := false
		return &f
	}
	if abridgedMarkerRE.MatchString(title) {
		t := true
		return &t
	}
	return nil
}

// abridgedFromMarkers is abridgedFromMarker over several spellings of one
// title, in precedence order: the first that carries a marker decides.
func abridgedFromMarkers(titles ...string) *bool {
	for _, t := range titles {
		if a := abridgedFromMarker(t); a != nil {
			return a
		}
	}
	return nil
}

// cleanWorkTitle removes the decorations that are not part of a work's identity,
// so two listings of one book resolve to one work. Three rules, in this order
// because the first is a TRAILING marker and the second reads what the title
// ends with (the markers are stripped again after it, since a qualifier may
// stand AFTER one - "The Search (Unabridged), Read by Dee Reader"):
//
//  1. trailing (Unabridged)/(Abridged)/[Unabridged]/[Abridged] edition markers
//     (all stacked markers in one pass), so "Mageling" and "Mageling
//     (Unabridged)" resolve to one work;
//  2. the title QUALIFIERS (titlerule.StripTitleQualifiers, the function the
//     identity key cleans with), so a qualified row attaches to the catalogued work
//     and a row carrying the adaptation label founds no work titled with it: a
//     dramatization of a book is a recording of that book;
//  3. a mid-title NARRATOR qualifier in front of a volume marker
//     (stripTitleNarratorQualifier), so "... - gelesen von Andreas Lange, Band
//     11" and "... - gelesen von Peter Bocek, Band 11" resolve to the one work
//     the undecorated "..., Band 11" already names.
//
// It never returns an empty string: a title that is ONLY a marker or a
// qualifier (or trims to nothing) is returned unchanged.
//
// The edition-marker half is titlerule.StripEditionMarkers, the ONE definition of
// what such a marker is (see titlerule/edition.go for why it lives there).
func cleanWorkTitle(title string) string {
	return cleanWorkTitleWith(title, titlerule.StripTitleQualifiers)
}

// cleanWorkTitleWith is cleanWorkTitle through a given qualifier strip.
func cleanWorkTitleWith(title string, strip func(string) string) string {
	cleaned := strings.TrimSpace(title)
	stripped := titlerule.StripEditionMarkers(cleaned)
	if stripped == "" {
		return cleaned
	}
	if q := titlerule.StripEditionMarkers(strip(stripped)); q != "" {
		stripped = q
	}
	return stripTitleNarratorQualifier(stripped)
}

// rowStatesDramatization reports whether a row says of itself, outside its title, that
// it is a dramatized production, as a stored recording would (model.Recording.IsDramatization):
// GraphicAudio's imprint or a full-cast credit. Without either, an adaptation label is
// its one statement, so normalizeEditionMarkers keeps it on the title.
func rowStatesDramatization(b sourceBook) bool {
	return model.IsDramatizationPublisher(b.str("publisher")) ||
		slices.ContainsFunc(sourceNames(b.narrators, b.str("narrated_by")), titlerule.StatesDramatization)
}

// qualifiedWorkTitle is cleanWorkTitle WITHOUT the title qualifiers - the work title
// the importer derived before they were stripped, and therefore the title a work it
// created then still carries ("Lonely Book: International Edition"). resolveWork walks
// it as a merge target only (sourceBook.qualifiedTitles).
func qualifiedWorkTitle(title string) string {
	cleaned := strings.TrimSpace(title)
	stripped := titlerule.StripEditionMarkers(cleaned)
	if stripped == "" {
		return cleaned
	}
	return stripTitleNarratorQualifier(stripped)
}

// recInfo remembers enough about a recording under a work to detect a
// same-identity re-import (idempotency) versus a genuine slug collision, and to
// merge a re-release ASIN into an existing recording rather than minting a
// sibling work (see addRecording). Its storage location is the work's composite
// pack entry, reached on demand from the work + recording slugs, never stored.
type recInfo struct {
	narrators map[string]bool
	asins     map[string]bool
	// known is the recording's runtime as a same-production comparison reads
	// it: the recorded runtime, or for a preorder ESTIMATE its chapter
	// timeline's total, else the estimate marked as one. Set only through
	// knownRuntime (estimate.go), at every site that builds or refreshes a
	// recInfo.
	known runtimeEvidence
	// claims is every series position this recording is known to be at - the
	// per-recording half of the same-title serial guard: two volumes of a serial
	// published under one title have compatible runtimes and identical
	// narrators, so nothing else in the merge test can tell them apart. Empty is
	// "unknown", which never blocks - the same posture abridged takes.
	claims []posClaim
	// librivox reports that the recording is a LibriVox project (it carries a
	// librivox_id): a production of its own, so no other row's ASIN is ever
	// merged into it however alike the readers and runtime look - the rule
	// rawentry.SameProduction states for metarepair, here on the importer's
	// side. A LibriVox row never merges into a sibling either (addRecording).
	// Beside its ASINs it is the other identifier a genre regeneration's row can
	// reach the recording by (regenCovered).
	librivox bool
	// abridged is the recording's tri-state abridged flag as far as this run
	// knows it. For a recording created THIS run it carries the entry's tri-state
	// (nil = the source did not state it); for a recording loaded from disk it is
	// left nil (unknown) because model.Recording.Abridged is a plain bool that
	// cannot distinguish stated-false from absent - reading the raw JSON to tell
	// them apart is not worth it, so a disk incumbent never blocks a merge on
	// abridged grounds. See abridgedConflict.
	abridged *bool
}

// regenCovered is the genre regeneration's completeness test for one
// recording (regenerate.go): whether a run whose rows address recordings by
// LibriVox project id (lvRun) or else by ASIN holds the recording's whole
// account. A row can reach a recording by either identifier
// (forEachMatchedRow), so one carrying the identifier this run's rows address
// is covered only when a row met it (seen), and one carrying the OTHER kind -
// an ASIN in a LibriVox run, a project id in a libex one - never is, even when
// a row of this run's kind met it: the other source's rows, which this run did
// not read, are an account of it too. A recording carrying neither is evidence
// no row can give, so it never blocks a trim.
func (ri *recInfo) regenCovered(seen, lvRun bool) bool {
	if lvRun && len(ri.asins) > 0 || !lvRun && ri.librivox {
		return false
	}
	return seen || (len(ri.asins) == 0 && !ri.librivox)
}

// workState tracks a work's identity (slug + author set) and its recordings.
//
// authors is the IDENTITY author set, which is not the same list as the
// record's authors[]: a person whose only appearance carried a contributor-role
// qualifier is a credit rather than an author for matching purposes (see
// workidentity.go). For a work loaded from disk it is derived from the record's
// authors[] and credits[]; for one created this run, from the row's credits.
type workState struct {
	slug string
	// title is the work's stored title. A walk reads it only when it hits a
	// candidate the slug cap CUT (walkWorkChain), where the slug alone no longer
	// says which book it is.
	title string
	// subtitle is the work's stored subtitle, which the attach rule's product
	// vetoes read beside the title (attach.go): "Young Readers Edition" there is
	// as much a statement about the product as in the title.
	subtitle string
	// authors is the IDENTITY set; all is the record's whole credit list, which
	// the subsumption half of matchWork compares against. Keeping both is what
	// lets a work minted before the exclusion rule (no credits[], so its
	// identity IS its whole list) and a role-qualified row recognize each other.
	authors map[string]bool
	all     map[string]bool
	// storedCredits is a catalogued work's credits[] as loaded (a translator a
	// record lists there and not in its authors), read by names; nil for a work
	// this run created, whose credits are runCredits.
	storedCredits []model.Credit
	// lang is the work's language. A work is language-scoped: a translated
	// edition is a different work from its original, and merging them makes the
	// work's own language a lie for half its recordings. Empty = unknown, which
	// never blocks a merge (langCompatible).
	lang string
	// posSuffixed records that THIS RUN created the work on the
	// serial-disambiguation path, i.e. that its slug's "book-<position>" tail
	// means what the tail says. A work that merely HAPPENS to be stored under
	// such a slug - 258 of them are in the tree, titled "... Book 3" - is never
	// a merge target for a suffixed row. See getOrCreateWork.
	posSuffixed bool
	recs        map[string]*recInfo
	// runGenresOwned says THIS RUN wrote the work's genre set (created the work,
	// or filled an empty set), which is the permission for a later row of the
	// same run to add the genres it maps - several rows of one book in one run
	// are one account of it. runGenres is that set as written, sorted, kept in
	// memory so the common "nothing new" row is decided without a store read.
	runGenresOwned bool
	runGenres      []string
	// runRecGenres marks a work whose genre set is the RECORDING VOTE
	// (genrevote.go): a work a bulk-mirror create run created. It holds each of
	// the work's recordings' mapped genres (the union over the run's rows that
	// landed on it), and the work's set is the vote over them. nil for every
	// other work, whose genres follow the union rules above.
	runRecGenres map[string][]string
	// unlandedGenres holds, for a vote-governed work, the mapped genres of each
	// row of the run that landed on NO recording - each its own vote, beside the
	// recordings', so the next row cannot silently replace what it seeded.
	unlandedGenres [][]string
	// genres and userSourced are a work's genre set and whether any source on
	// it OR ON ANY OF ITS RECORDINGS is user-library tier (a user-library ASIN
	// merge stamps only the recording), as the catalogue was LOADED - what the
	// genre regeneration decides by (regenerate.go). Empty for a work this run
	// created.
	genres      []string
	userSourced bool
	// runAttested says a user-library row of THIS RUN attested the work. A later
	// row of the run meeting it is part of the same account, so it stamps its
	// provenance too even when it changes nothing - otherwise which rows a
	// work's sources name would depend on which row came first.
	runAttested bool
	// volumeTotals is the volume totals (librivoxVolumeTotals) each LibriVox
	// recording on the work states in its own project title, by recording id -
	// a catalogued recording's librivox_title, replaced by its project's title
	// when this run's snapshot holds the project (the title the recording pass
	// restates, so one run reads what the next would), or the title of a row
	// of this run that landed here - kept only when one states a total: a work
	// titled "Volume 1" that holds "Vol. 1 of 3" is volume 1 of a three-volume
	// set, and the spelling-variant lookup reads it so (librivoxTitleWorks).
	volumeTotals map[string][]int
}

// noteVolumeTotals records the volume totals recording rec's own project
// title states on the work it sits on (workState.volumeTotals); a title
// stating none clears the recording's.
func (ws *workState) noteVolumeTotals(rec, projectTitle string) {
	t := librivoxVolumeTotals(projectTitle)
	if !librivoxStatesTotal(t) {
		delete(ws.volumeTotals, rec)
		return
	}
	if ws.volumeTotals == nil {
		ws.volumeTotals = map[string][]int{}
	}
	ws.volumeTotals[rec] = t
}

// seriesState tracks a series' membership so works dedupe and positions never
// collide. Existing series carry their full raw JSON so extending one preserves
// every field the importer does not manage.
type seriesState struct {
	slug      string
	name      string
	isNew     bool
	dirty     bool
	out       *OutSeries        // populated for a newly created series
	raw       map[string]any    // populated lazily for an existing series
	members   map[string]string // work slug -> position
	positions map[string]string // position -> work slug
	// loaded is the series' positions as the catalogue was LOADED, in the
	// canonical spelling a claim arrives in (a stored "1.0" is "1"), each naming
	// the work there. Unlike positions it never grows during the run: the attach
	// rule (attach.go) and libex-select's position test read "occupied in the
	// catalogue" off it, never "placed by this run".
	loaded map[string]string
	// announce says, once a NEW series' slug is final (settleNewSeriesSlugs), why
	// it was minted where it was; chain is where its slug sits on its name's chain.
	// Every planning-time message names a series by its NAME, so this is the only
	// one that names the slug.
	announce func(slug string)
	chain    int
	// claimed is every position a work has CLAIMED in this series this run,
	// whether or not the claim became a membership. members only records the
	// claims that landed, and a dropped claim used to make a work look absent
	// from the series - which trivially satisfied the same-position merge test
	// (seriesClaim.compatible), so the next volume of the serial merged into it.
	// First claim wins, exactly as members does.
	claimed map[string]string // work slug -> position it claimed
}

// planner accumulates the writes and warnings for a run.
type planner struct {
	relocation *relocationPlan

	dataDir string
	// people maps every known person slug to the NAME its record carries. The
	// slug is the normalized identity (two names that slug the same are the same
	// person); the name is what the initials probe re-checks a candidate against
	// before it merges two spellings - see getOrCreatePerson and initials.go.
	people map[string]string
	works  map[string]*workState
	series map[string]*seriesState
	// attachEditions turns the attach rule on (Options.AttachEditions,
	// attach.go); attachProducts caches each incumbent's product statements per
	// series for it, built on first use. loadedPositions says the load builds
	// seriesState.loaded, which only the attach rule and libex-select read.
	attachEditions  bool
	attachProducts  map[string]product
	loadedPositions bool
	// heldByAuthor is the catalogue's works by identity author, built on first
	// use by `libex-select --reported`'s standalone guard (reportedguard.go).
	heldByAuthor map[string][]string
	// heldForms memoizes each held work's identity forms for that guard: every
	// standalone by a prolific author, on every fixpoint pass, reads them again.
	heldForms map[string]titleForms
	// heldPositions is the catalogue's single series positions by work (spans left
	// out), built on first use by the same guard's volume veto (heldAtPosition).
	heldPositions map[string][]float64
	// seriesIndex is the catalogue's series evidence (seriesauthors.go) the batch
	// resolution judges every claim against, built on first use from catalog, the
	// catalogue load, which resolveSeriesTargets then lets go.
	seriesIndex *SeriesAuthorIndex
	catalog     *model.Catalog
	// loadProblems counts the validation problems the catalogue load reported,
	// for a reader that selects against it best-effort (libex-select).
	loadProblems int
	asins        map[string]bool
	// isbns is the set of ISBNs already recorded on some recording (seeded from
	// disk in loadExisting, then extended as recordings are emitted), so an
	// emitted tree can never violate checkUniqueness's global ISBN rule. Keys are
	// uppercased to match the rule's normISBN comparison.
	isbns map[string]bool
	// printISBNs is the set of ISBNs the catalogue holds as a work's print ISBN
	// (Work.PrintISBNKeys, both spellings). No recording may claim one: claimISBNs
	// refuses it, as checkUniqueness would fail the tree. It is apart from isbns
	// because it is a different refusal with a different message.
	printISBNs map[string]bool
	// runASINLoc is where each ASIN this run landed sits (registerASIN), which
	// asinLoc, seeded from disk, does not say. Kept for a user-library run only,
	// the one kind addSiblingRowISBNs serves.
	runASINLoc map[string]RecRef
	// isbnGained is the recordings Summary.ISBNRecordings has counted, so one that
	// gains ISBNs from two rows counts once.
	isbnGained map[RecRef]bool
	// store is the run's write layer: every record lands as a pack entry through
	// it, and its queued-write-first reads are what let several rows compose one
	// record within a run (see write.go).
	store *pack.Store
	// asinLoc locates the recording each already-catalogued ASIN sits on. It is
	// allocated only for the runs that need to REACH a record an ASIN already
	// sits on: an enrichment pass, and any user-tier run (whose ASIN-matched
	// rows attest the record they matched - see attest.go). A libex create or
	// recordings-only run needs the p.asins membership test alone and pays
	// nothing, so a nil map is still "this run never looks a record up".
	asinLoc map[string]RecRef
	// sharedASINs is every ASIN loadExisting found on two different recordings
	// (locateASIN's collision): asinLoc names the first, which an identifier
	// match may use, but a --copies-of anchor may not (attachCopy).
	sharedASINs map[string]bool
	// copiesOf is Options.CopiesOf: copy ASIN -> anchor ASIN, the rows a
	// recordings-only run attaches directly to the anchor's recording
	// (copies.go); nil otherwise.
	copiesOf map[string]string
	// userTier reports whether THIS run's source type carries user-library trust
	// (model.TierUserLibrary): a person's own library export, as opposed to the
	// libex bulk mirror. It is the run-wide half of the overwrite decision; the
	// per-record half is whether the record the row matched is still
	// bulk-mirror-only. See attest.go and LICENSING.md's trust tiers.
	userTier bool
	// mirrorTier reports whether THIS run's source type is the bulk mirror
	// (model.TierBulkMirror) - the run-wide half of the preorder-estimate rule's
	// row test (estimate.go) and of the genre vote (genrevote.go).
	mirrorTier bool
	// credits is the run's batch credit decisions (creditContext): the two
	// censuses and the initials decision, taken once before planning. Every
	// planning step reads them through here; libex-select, which judges several
	// batches against one planner, passes its own creditContext explicitly
	// instead of setting this.
	credits creditContext
	// authorPeople / narratorPeople are the catalogue's own answer to "which
	// side is this person credited on": every person some catalogued work names
	// as an author (or role credit), and every person some catalogued recording
	// names as a narrator. They seed the side-scoped censuses above.
	authorPeople   map[string]bool
	narratorPeople map[string]bool
	// honorificMerges is every credit name the honorific rule resolved onto a
	// bare twin this run, mapped to that twin. A merge of two person records is
	// the least reversible thing an import does, so the wave's list is reported
	// (Summary.HonorificMerges) rather than left to be discovered in a diff.
	honorificMerges map[string]string
	// credentialMerges is the same record for the credential fold
	// (credential.go, Summary.CredentialMerges): the same kind of decision -
	// two spellings are one human - made at the other end of the name.
	credentialMerges map[string]string
	// listDoubleMerges is the same record for the list-scoped doubled-name drop
	// (dropListDoubles, Summary.DoubledCreditMerges).
	listDoubleMerges map[string]string
	// redirects is the catalogue's slug TOMBSTONE table, off the same load as the
	// identity maps, and tombstoneRides every retired slug this run resolved onto
	// its survivor rather than minting there (tombstone.go).
	redirects      model.Redirects
	tombstoneRides map[string]string
	// distinct is Options.Distinct as given, and apart its people half resolved
	// through redirects (loadExisting): the reviewed pairs no fold may merge
	// (peopleKeptApart) and the series same-person rule never reads as one
	// author (PeopleApart).
	distinct []check.ReviewedDistinct
	apart    *PeopleApart
	// seriesNameJoins is every claim this run JOINED to a catalogued series stored
	// under another name than the claim gave (reportSeriesNameJoins).
	seriesNameJoins map[SeriesNameJoin]bool
	// genres is the source-genre-string -> vocabulary mapping table (one
	// embedded table, looked up once per run rather than once per book).
	genres genreTable
	// unmappedGenres collects every distinct source genre string that has no
	// vocabulary mapping, reported once per run rather than once per book.
	unmappedGenres map[string]bool
	// noWorkExamples labels a FEW of the rows a RECORDINGS-ONLY run could not
	// place because their work is not in the catalogue, for the aggregate warning
	// at the end of the pass (see reportUnmatchedWorks). It is capped at
	// maxWarnExamples as it fills: the mode's natural input is the unfiltered
	// dump, where nearly every row lands here, and only a handful are ever
	// printed - the COUNT comes from Summary.SkippedNoWork. Empty in every other
	// mode.
	noWorkExamples []string
	// titleNoMatchExamples is noWorkExamples' twin for the rows whose TITLE was
	// catalogued but whose credits matched no work under it
	// (Summary.SkippedTitleNoMatch), capped the same way. Kept apart because the
	// two buckets are read for different reasons and mixing the examples would
	// bury the handful that are worth looking at.
	titleNoMatchExamples []string
	// unnamedCredits counts the role-qualified credits refused (noteUnnamedCredit)
	// because the person's name does not resolve to an identity of their own,
	// and unnamedCreditNames keeps a few distinct spellings for the aggregate
	// warning (capped at maxWarnExamples as it fills). Aggregated because the
	// cause is one property of Slugify, not of any individual row: the seed wave
	// hit it 38 times and 38 identical per-row lines would say no more than one
	// counted line does.
	unnamedCredits     int
	unnamedCreditNames []string
	// unaddressableSeries counts the series claims getOrCreateSeries refused
	// because the series NAME has no addressable slug, and
	// unaddressableSeriesNames keeps a few distinct spellings for the aggregate
	// warning. Aggregated for the same reason as unnamedCredits: the cause is one
	// property of Slugify, and one counted line says everything 32 identical
	// per-row lines would.
	unaddressableSeries      int
	unaddressableSeriesNames []string
	// existingSeriesOnly is Options.ExistingSeriesOnly: getOrCreateSeries drops
	// a claim that would found a series instead of creating it, and
	// droppedSeriesExamples names a few for the aggregate warning (the COUNT is
	// Summary.SeriesClaimsDropped).
	existingSeriesOnly    bool
	droppedSeriesExamples []string
	// lostSeriesClaims counts the valid series placements that died with the ROW
	// that claimed them (an unknown language, no narrator, no author, no title),
	// and lostSeriesNames keeps a few series for the aggregate warning. See
	// noteLostSeriesClaims for why this was worth its own counter.
	lostSeriesClaims int
	lostSeriesNames  []string
	// runCredits is the set of contributor credits THIS RUN has written onto
	// each work it created or filled, keyed by work slug. Its PRESENCE is the
	// permission: a work the run itself put credits on (or created) accretes the
	// pairs later rows of the same run state, while a work whose credits came
	// from disk keeps the documented cross-run rule (fill only what is absent).
	// Without it a second row naming a new (person, role) pair on a work the run
	// already touched would be dropped silently.
	runCredits map[string]map[model.Credit]bool
	// landedRec is the recording the last addRecording call landed its row on (a
	// new recording, or the one its ASIN merged onto or already sat on, or the
	// one production it was matched to when its ASIN could not be recorded), ""
	// otherwise - what the recording vote attributes the row's genres to.
	landedRec string
	// rowsAsOf is Options.RowsAsOf, the genre regeneration's cut-off day.
	rowsAsOf string
	// regenRecs is the genre regeneration's evidence (regenerate.go): each
	// recording a row reached, with the union of its rows' mapped genres. nil in
	// every other mode.
	regenRecs map[RecRef][]string
	// sourceType / importDate are the run-wide halves of every provenance stamp
	// (the per-row half is the book's ASIN); setSource composes the three.
	sourceType string
	importDate string
	// intake is Options.Intake: the ref is the ASIN behind IntakeRefPrefix.
	intake    bool
	curSource OutSource
	// curRefresh reports whether the row curSource stamps REFRESHED the
	// recording it matched: only that stamp is let past the source
	// deduplication (restates, refresh.go). It is PER ROW - setSource resets it
	// for every row - and one row reaches one recording (its ASIN's, through
	// applyToRecording), so it can never leak onto another; the work and series
	// the same row stamps carry no release date, which restates also checks.
	curRefresh bool
	// identity is the run's NORMALIZED WORK IDENTITY index over the catalogue as
	// loaded - the create path's duplicate guard (dupidentity.go). nil in every
	// other mode, which is what makes the guard a create-only rule and costs the
	// other two passes nothing (building it cleans every catalogued title once).
	identity *check.WorkIdentity
	// qualifiedByClean indexes every catalogued work title that cleanWorkTitle
	// CHANGES by what it cleans to (cleaned title -> the stored titles, sorted and
	// distinct), so resolveWork and the recordings-only matcher can find a work
	// catalogued under a qualified title from a row naming another qualifier
	// (qualifiedCatalogueTitles). Built on first use, in every mode - an exact
	// title lookup, so it needs neither the identity index nor a series name. It is
	// never invalidated, and needs no run-created work: a work this run creates
	// carries a CLEANED title, so a later qualified row cleans to it and meets it on
	// the ordinary slug chain (TestARunCreatedWorkIsReachedByAQualifiedRowOfTheSameRun).
	qualifiedByClean map[string][]string
	// runIdentity and runIdentified are the same index over the works THIS RUN has
	// created or merged into: normalized identity key -> work slugs, and slug -> the
	// title and series name that key was derived from. The disk index cannot hold
	// them, and a wave arrives in batches, so without these two rows of ONE batch
	// carrying two spellings of one title would both create.
	runIdentity   map[string][]string
	runIdentified map[string]runWorkIdentity
	// dupIdentityExamples labels a FEW of the rows the duplicate-identity guard
	// refused, for the run's one aggregated warning (reportDuplicateIdentities);
	// the COUNT is Summary.SkippedDuplicateIdentity. Capped as it fills, like every
	// other example list here.
	dupIdentityExamples []string
	// seriesLookup answers "where does this ASIN sit in its series" for a row
	// whose own source stated no position (Options.SeriesLookup, seriespos.go).
	// nil for every run that was not given one - which is every existing caller,
	// every offline run and the default CLI - and nil is also what makes the rule
	// OFF rather than merely unused.
	seriesLookup SeriesPositionLookup
	// seriesLookupLeft is the lookups this run may still perform, counted down
	// only by a row that actually needs one. -1 is "no cap" (a caller asking for
	// it explicitly); 0 stops the pass.
	seriesLookupLeft int
	// seriesPositionsFilled counts the positions the lookup supplied, and
	// seriesPositionExamples names a few for the run's one aggregated note
	// (reportSeriesPositionLookups). Aggregated for the reason every bulk fact is:
	// the news is "this wave's files carry a series tag and no part number", and a
	// personal library states that 97 times in 123 rows.
	seriesPositionsFilled  int
	seriesPositionExamples []string
	// seriesLookupFailed counts the lookups that did not answer, with a few
	// messages for the same aggregated report. A lookup never fails the run - the
	// service is external and free - so this line is the only thing that tells a
	// run whose lookups were all refused from a run that needed none.
	seriesLookupFailed   int
	seriesLookupFailures []string
	// estimates holds the preorder-estimate runtimes a chapter timeline kept and
	// the examples of both outcomes, for the aggregated notes (estimate.go,
	// reportEstimates; the replacements are counted on the summary).
	estimates struct {
		kept                           int
		replacedExamples, keptExamples []string
	}
	// refreshed names a few of the post-release refreshes and the moved
	// preorder dates for the aggregated notes (refresh.go, reportRefreshes; the
	// counts are on the summary).
	refreshed struct {
		examples, movedExamples []string
	}
	// narratorlessExamples and narratorFills name a few of the preorders
	// catalogued with no narrator and of the narrator fills, for the aggregated
	// notes (preorder.go, reportPreorderNarrators).
	narratorlessExamples, narratorFills []string
	// mode is the planning pass this run was asked for. It is kept only so a
	// conflict worklist row can name the run that wrote it; the pass itself is
	// selected once, by runBooks' switch.
	mode Mode
	// conflicts is the run's optional conflict worklist (Options.Conflicts), the
	// durable, machine-readable twin of the contradiction WARNINGS. nil for a run
	// that was not given one, which is every existing caller - see conflicts.go.
	conflicts io.Writer
	fatal     error
	summary   Summary
	// conflictWarnings and rowWarnings are the per-row lines, kept apart from
	// summary.Warnings (the run-level lines) so result() can order the three
	// tiers: conflicts are what recordingContradicts raised, rows everything
	// else bookWarn did.
	conflictWarnings []string
	rowWarnings      []string
	// lv is a LibriVox run's state (librivox.go): the project ids the catalogue
	// holds, the people keyed by LibriVox id, the credits of the rows that
	// landed. The zero value is every other run's.
	lv librivoxState
	// storeLinks holds every store page the catalogue and this run's recordings
	// state, keyed by model.StoreLinkKey: the store-listing import's dedup set
	// (store.go).
	storeLinks map[string]bool
}

// setSource points the planner's provenance stamp at the row being planned. Every
// record a row creates or changes carries it (see stampSource).
func (p *planner) setSource(asin string, b sourceBook) {
	ref := asin
	if p.intake && asin != "" {
		ref = IntakeRefPrefix + asin
	}
	if b.lv != nil {
		// A LibriVox row has no ASIN; its identity is the project id.
		ref = strconv.Itoa(b.lv.id)
	}
	if b.store != nil {
		// Nor has a store listing; its identity is the store's page.
		ref = b.store.url
	}
	p.curSource = OutSource{Type: p.sourceType, Ref: ref, ImportedAt: p.statementDay(b)}
	p.curRefresh = false
}

// stampSource appends this row's provenance to an existing record's raw sources[]
// array. It goes through appendSourceUnique, so a second pass over the same row
// never double-stamps - with the one exception of a REFRESH's stamp, which ENDS
// a recording's preorder era (restates, refresh.go): an enrichment row's ref is
// usually the ASIN the record was created under, so the deduplication would
// otherwise drop the one post-release statement the preorder-era and estimate
// rules read, and the record would await its refresh for good.
func (p *planner) stampSource(raw map[string]any) {
	srcArr, _ := raw["sources"].([]any)
	if p.restates(raw) {
		raw["sources"] = append(srcArr, sourceMap(p.curSource))
		return
	}
	raw["sources"] = appendSourceUnique(srcArr, p.curSource)
}

// commitRecording queues a recording's edit: the run's provenance stamp, then the
// composite entry it sits in.
func (p *planner) commitRecording(ref RecRef, entry, raw map[string]any) {
	p.stampSource(raw)
	p.putWorkEntry(ref.Work, entry)
}

// bookWarn returns the warning sink for one book: every line it records is
// prefixed with the book's label (its ASIN, else its title), so a warning always
// names the row it came from. Row lines are held apart from the run-level ones
// until result() puts them after them.
func (p *planner) bookWarn(b sourceBook) func(string, ...any) {
	return p.warnInto(b, &p.rowWarnings)
}

// warnInto is bookWarn over a chosen tier: the ordinary row lines, or the
// conflict lines recordingContradicts raises (see result).
func (p *planner) warnInto(b sourceBook, tier *[]string) func(string, ...any) {
	label := bookLabel(b)
	return func(format string, args ...any) {
		*tier = append(*tier, label+": "+fmt.Sprintf(format, args...))
	}
}

// result is the run's Summary with its warnings in REPORTING order, three tiers
// each in the order it was raised:
//
//   - the run-level lines (the aggregated refusals, the duplicate-identity
//     skips, the catalogue's own collisions, the per-class reports);
//   - the CONFLICT lines, one per row refused for contradicting a recorded
//     runtime or release date, or for naming another book - per-row, but the
//     ones the intake verdict's "disagreed ... see the warnings below" note
//     sends a maintainer to;
//   - every other per-row line, in row order.
//
// A run-level or conflict line is one a maintainer acts on, where a run over a
// large library can raise hundreds of ordinary row lines; a reader that shows
// only the head of the list (the intake bot's bounded verdict) must never lose
// them to the detail. Summary.RunLevelWarnings says where the first tier ends.
func (p *planner) result() Summary {
	sum := p.summary
	// A refused row whose ASIN the run recorded after all - a sibling row of the
	// same ASIN that did import, or one the catalogue already holds - is not a
	// refusal worth memoizing, so the --skipped worklist never names it; and the
	// printed count of rows refused at an occupied position is read off that
	// same list, so the line and the worklist cannot disagree.
	sum.Skips = dropRecorded(p.summary.Skips, func(asin string) bool { return p.asins[asin] })
	sum.SkippedOccupied = 0
	for _, s := range sum.Skips {
		if s.Reason == reasonPositionTaken.code {
			sum.SkippedOccupied++
		}
	}
	sum.RunLevelWarnings = len(p.summary.Warnings)
	sum.Warnings = slices.Concat(p.summary.Warnings, p.conflictWarnings, p.rowWarnings)
	return sum
}

// Run imports booksPath (an OpenAudible export) into opts.DataDir. On a dry run
// it only computes the plan. On a real run it writes the new/changed files and
// then validates the whole tree, returning an error if the post-write check
// fails. The Summary is always returned so the caller can print the plan.
func Run(booksPath string, opts Options) (Summary, error) {
	raw, err := os.ReadFile(booksPath)
	if err != nil {
		return Summary{}, fmt.Errorf("read %s: %w", booksPath, err)
	}
	books, err := parseOpenAudible(raw)
	if err != nil {
		return Summary{}, err
	}
	return runBooks(books, sourceOpenAud, opts, nil)
}

// sourceBook is the parsed, source-independent view of one export entry. raw
// carries only the shared-key passthrough fields the planner reads directly
// (asin, title, title_short, author, narrated_by, language, region,
// release_date, publisher, image_url, and a chapters array); any fact a source
// derives differently at parse time is promoted to a typed field here, never
// smuggled through raw in another source's key shape. Invariant: every
// seriesRef carries a non-empty name (the parsers skip empties and never emit
// one).
type sourceBook struct {
	raw        rawBook
	series     []seriesRef // the book's series claims (>1 only for Libation)
	runtimeMin int         // whole minutes; 0 = unknown
	// evidence is the runtime a same-production comparison reads: runtimeMin,
	// or for a bulk-mirror row captured before its release its chapter list's
	// total, else its runtime marked as an estimate. Resolved once at the row
	// doors (planner.setEvidenceRuntime, estimate.go).
	evidence runtimeEvidence
	// capturedAt is the UTC day the source captured the row (a libex row's
	// updatedAt), "" when it does not say; read through planner.rowDay.
	capturedAt string
	// productState is a libex row's productState ("AVAILABLE",
	// "AVAILABLE_FOR_PREORDER", ...), "" when it does not say; read by the
	// post-release refresh (refresh.go).
	productState string
	abridged     *bool        // tri-state: nil = the source did not state it
	genres       []genreClaim // raw genre claims, mapped onto our vocabulary on work creation
	// vocabGenres are genres ALREADY in this project's vocabulary, which no export
	// states: only a hand submission does (Attest - an issue form validates its
	// genres against the schema enum), so there is nothing to map. Read by
	// applyWorkGenres alone, beside the mapped claims.
	vocabGenres []string
	isbns       []string // well-formed ISBNs the source stated (validated at parse)
	// authors / narrators are the source's STRUCTURED credit lists, set when it
	// provides one name per element. They are used verbatim (each still passed
	// through CreditWithRoles, which cleans the name and keeps the roles its
	// trailing qualifier stated) instead of splitting raw's comma-joined
	// string, so a name that contains a comma ("Alexandre Dumas, pere") stays
	// one person. Empty means the source only has the joined string.
	authors   []string
	narrators []string
	// narratorSlugs are narrators already resolved to person ids, set only by an
	// attestation (AttestAt: the intake form resolved them and created any new
	// person itself); fillNarrators writes them as they are.
	narratorSlugs []string
	// authorCredits caches rowAuthorCredits once the series pre-pass has
	// computed it (the censuses it reads are fixed by then), and unslugAuthors
	// the credits it left off because their names slug to nothing
	// (rowAuthorCreditSplitIn); creditsCached says both are set.
	authorCredits []credit
	unslugAuthors []credit
	creditsCached bool
	// chapters is the source's chapter rows, typed at parse time (sourceChapter),
	// read when non-nil instead of raw's chapters array.
	chapters []sourceChapter
	// qualifiedTitles are the full title and the short title as the work identity
	// read them before the title qualifiers came off, kept by normalizeEditionMarkers
	// only when the strip changed them, full title first. resolveWork walks their
	// chains as merge targets, so a work catalogued under its qualified title alone
	// ("Lonely Book: International Edition", no plain twin) stays reachable, and so
	// does a labelled slug a repair retired: the short title reaches
	// "good-old-boys-dramatized-adaptation", the full one
	// "winter-kill-dramatized-adaptation-john-henry-cole-book-3".
	qualifiedTitles []string
	// lang is the row's language CODE when its parser resolved one itself (a
	// LibriVox row maps LibriVox's language names through its own table,
	// librivoxlang.go), read by language() ahead of raw's language word. ""
	// for every other source, which keeps mapLanguage's reading exactly.
	lang string
	// lv is a LibriVox row's identity and publication facts (librivox.go); nil
	// for every other source. Its presence is what switches on the LibriVox
	// rules: dedup on the project id, never a merge into a sibling recording.
	lv *librivoxFacts
	// store is a store-listing row's identity: the store and its page
	// (store.go); nil for every other source. Its presence switches on the
	// store rules: dedup on the page, the page written onto the recording.
	store *storeFacts
}

// language is the row's language code: the parser's own resolution when it made
// one (lang), else the raw word through mapLanguage. ok is false for a row whose
// language is unknown, which every caller treats as mapLanguage's refusal.
func (s sourceBook) language() (string, bool) {
	if s.lang != "" {
		return s.lang, true
	}
	return mapLanguage(s.str("language"))
}

// str is a convenience passthrough to the underlying raw entry.
func (s sourceBook) str(key string) string { return s.raw.str(key) }

// chapterRows returns the book's chapter rows: the typed field when the parser
// set one, else the raw entry's own chapters array.
func (s sourceBook) chapterRows() []sourceChapter {
	if s.chapters != nil {
		return s.chapters
	}
	return s.raw.chapters()
}

// primarySeriesClaim returns the book's first fully-valid series claim (a name
// with a valid position), for the work-title disambiguation pre-pass.
func (s sourceBook) primarySeriesClaim() (name, pos string, ok bool) {
	for _, r := range s.series {
		if r.seqOK {
			return r.name, r.seq, true
		}
	}
	return "", "", false
}

// RunLibation imports exportPath (a Libation "Export Library" JSON export) into
// opts.DataDir. Each Libation entry is normalized into the same internal
// sourceBook the OpenAudible path produces (factual fields only; see
// libation.go), so the two sources share every mapping/dedup rule. Behaviour is
// otherwise identical to Run.
func RunLibation(exportPath string, opts Options) (Summary, error) {
	raw, err := os.ReadFile(exportPath)
	if err != nil {
		return Summary{}, fmt.Errorf("read %s: %w", exportPath, err)
	}
	books, err := parseLibation(raw)
	if err != nil {
		return Summary{}, err
	}
	return runBooks(books, sourceLibation, opts, nil)
}

// runBooks is the shared import core: it plans every book into records against
// the existing catalog, then (on a real run) writes and re-validates the tree.
// sourceType is the provenance stamped on every created (or enriched) record.
//
// The planning modes are disjoint by design and selected by opts.Mode
// (see the Mode constants), so there is no combination to police here.
// Loading, emitting, flushing and post-run validation are shared.
//
// parseSkips are the source parse layer's refusals (RunLibex's), which join the
// planner's own on Summary.Skips so the run's end can drop any whose ASIN it
// imported after all; nil for every other source. The optional setup hook installs
// source-specific planner state before planning (relocation needs all libex rows,
// including parse refusals, as evidence).
func runBooks(books []sourceBook, sourceType string, opts Options, parseSkips []RowSkip, setup ...func(*planner)) (Summary, error) {
	if opts.Mode == ModeRelocate && (sourceType != sourceLibex || len(setup) == 0) {
		return Summary{}, fmt.Errorf("relocation requires libex rows; use RunLibex")
	}
	// The regeneration trims a mirror-derived set to what the mirror's own rows
	// vote for, so its rows must be the mirror's (regenerate.go).
	if opts.Mode == ModeRegenerateGenres && model.TierOfSource(sourceType) != model.TierBulkMirror {
		return Summary{}, fmt.Errorf("genre regeneration requires bulk-mirror (libex or LibriVox) rows; use RunLibex or RunLibrivox")
	}
	if err := ValidateRowsAsOf(opts.Mode, opts.RowsAsOf, time.Now().UTC()); err != nil {
		return Summary{}, err
	}
	// A listed copy is attached by the recordings-only pass of a libex run
	// (copies.go); anywhere else its rows would be set aside and never planned.
	if len(opts.CopiesOf) > 0 && (opts.Mode != ModeRecordingsOnly || sourceType != sourceLibex) {
		return Summary{}, fmt.Errorf("copies (--copies-of) attach in the recordings-only pass of a libex run alone")
	}
	// The reported-ASIN lane imports libex rows in the create pass; anywhere else
	// its stamp would mark records the lane never wrote.
	if opts.Intake && (opts.Mode != ModeCreate || sourceType != sourceLibex) {
		return Summary{}, fmt.Errorf("the intake stamp (--intake) marks a create run of libex rows alone")
	}
	// The run's trust tier, asked here as well as by newPlanner because the AI
	// gate below runs before the planner exists and needs the same answer: a person's own library (or a hand submission) may admit a
	// synthetic narration under the canonical record, the bulk mirror may not.
	// See the planner's userTier field and synthetic.go.
	userTier := model.TierOfSource(sourceType) == model.TierUserLibrary
	// The books' free text is decoded before anything else reads it - the AI
	// gate included - so no source's HTML character references reach a credit,
	// an identity comparison or a slug (entities.go).
	for i := range books {
		books[i].decodeText()
	}
	// Refused before ANYTHING reads the batch - before the censuses, before the
	// title pre-pass, before planning - so an AI credit cannot reach the person
	// table, the credit census or a title decision. See refuseAIBooks.
	books, aiRefused, synthetic := refuseAIBooks(books, userTier)
	// Opened before anything is planned (openPlanner).
	p, err := openPlanner(sourceType, opts)
	if err != nil {
		return Summary{}, err
	}
	// The series-position lookup is a USER-LIBRARY CREATE rule (seriespos.go),
	// and it is off unless the caller supplied one. The gap it fills belongs to a
	// personal library export - a file tagged with a series and no part number -
	// and only the create path places a work in a series at all, so a libex run
	// and the two catalogue-bounded modes never reach it even when a lookup is
	// passed.
	if opts.SeriesLookup != nil && p.userTier && opts.Mode == ModeCreate {
		p.seriesLookup = opts.SeriesLookup
		p.seriesLookupLeft = seriesLookupCap(opts.SeriesLookupLimit)
	}
	// Recorded on the summary before planning appends anything, so the AI line
	// is the run's FIRST warning and the summary carries it however run ends.
	// The synthetic-narration note rides along for the same reason: a run that
	// fails later still says what it admitted.
	p.summary.SkippedRows = aiRefused.n
	p.summary.Skips = append([]RowSkip(nil), parseSkips...)
	if line, warned := aiRefused.warning(); warned {
		p.summary.Warnings = append(p.summary.Warnings, line)
	}
	if line, noted := synthetic.note(); noted {
		p.summary.Notes = append(p.summary.Notes, line)
	}
	for _, configure := range setup {
		configure(p)
	}
	err = p.run(books, opts)
	return p.result(), err
}

// openPlanner opens opts.DataDir's store and returns a planner over it - the
// one setup every run shares. A tree still in the
// file-per-entity layout is refused here, having written nothing and read nothing
// it could misinterpret.
func openPlanner(sourceType string, opts Options) (*planner, error) {
	store, err := openStore(opts.DataDir, opts.Profile)
	if err != nil {
		return nil, err
	}
	return plannerOn(store, sourceType, opts), nil
}

// plannerOn is openPlanner over a store the caller already holds (AttestAt): the
// planner, plus the ASIN LOCATION index a run that can attest or enrich needs
// (the other runs never ask where an ASIN sits, so they never pay for it). A
// LibriVox run never does either: its rows carry no ASIN, and its regeneration
// locates them by project id (librivoxState.held), so building the index would
// only add the catalogue's ASIN-collision warnings to its summary.
func plannerOn(store *pack.Store, sourceType string, opts Options) *planner {
	p := newPlanner(store, sourceType, opts)
	if (opts.Mode.locatesASINs() || p.userTier || len(opts.CopiesOf) > 0) && sourceType != sourceLibrivox {
		p.asinLoc = map[string]RecRef{}
	}
	return p
}

// newPlanner returns an empty planner for a run of sourceType writing through
// store, before anything is loaded: the one place its maps are made, so a test
// that drives the planner directly builds it the way a run does.
func newPlanner(store *pack.Store, sourceType string, opts Options) *planner {
	return &planner{
		dataDir:            opts.DataDir,
		people:             map[string]string{},
		authorPeople:       map[string]bool{},
		narratorPeople:     map[string]bool{},
		works:              map[string]*workState{},
		series:             map[string]*seriesState{},
		asins:              map[string]bool{},
		isbns:              map[string]bool{},
		printISBNs:         map[string]bool{},
		runASINLoc:         map[string]RecRef{},
		isbnGained:         map[RecRef]bool{},
		store:              store,
		genres:             audibleGenreTable().withRunMemo(),
		unmappedGenres:     map[string]bool{},
		runCredits:         map[string]map[model.Credit]bool{},
		runIdentity:        map[string][]string{},
		runIdentified:      map[string]runWorkIdentity{},
		sourceType:         sourceType,
		importDate:         opts.ImportDate,
		mode:               opts.Mode,
		conflicts:          opts.Conflicts,
		userTier:           model.TierOfSource(sourceType) == model.TierUserLibrary,
		mirrorTier:         model.TierOfSource(sourceType) == model.TierBulkMirror,
		existingSeriesOnly: opts.ExistingSeriesOnly,
		copiesOf:           opts.CopiesOf,
		attachEditions:     opts.AttachEditions,
		intake:             opts.Intake,
		loadedPositions:    opts.AttachEditions,
		regenRecs:          regenRecsFor(opts.Mode),
		rowsAsOf:           opts.RowsAsOf,
		distinct:           opts.Distinct,
		lv:                 reviewedLibrivoxState(opts),
		storeLinks:         map[string]bool{},
	}
}

// regenRecsFor is the genre regeneration's evidence map, made only for that mode.
func regenRecsFor(m Mode) map[RecRef][]string {
	if m != ModeRegenerateGenres {
		return nil
	}
	return map[RecRef][]string{}
}

// run plans the batch, reports, and (unless a dry run) writes and validates the
// tree. It returns only the error: its one caller turns the planner into the
// Summary through result(), so every way out of a run reports its warnings in
// the same order.
func (p *planner) run(books []sourceBook, opts Options) error {
	// The row door of every run: each row's comparable runtime is resolved once,
	// against the run's date, before anything compares one (estimate.go).
	for i := range books {
		p.setEvidenceRuntime(&books[i])
	}
	p.loadExisting()
	p.settleLibrivoxInProgress()
	// A LibriVox row's credit names are decoded before any census reads them,
	// and its author credits are resolved by LibriVox id once the batch's
	// credit decisions are taken (librivox.go, librivoxpeople.go); no-ops for
	// every other source.
	p.decodeLibrivoxCredits(books)
	// A --copies-of row is attached by its anchor ASIN alone (copies.go): it is
	// kept out of every batch decision below, so its series claims and author
	// credits are never read and cannot sway another row's. Its NARRATORS join
	// the credit decisions when its fill may read them (copyCastRows), so the
	// fill resolves them against the same snapshot a created row's narrators
	// are resolved against.
	books, copies := p.splitCopies(books)
	if p.mode.plansRows() {
		// The genre regeneration reads no credit, so it takes no credit
		// decisions and runs no author rules over the unheld projects of its
		// selection, whose notes would describe a create run it is not.
		p.credits = p.creditContextOf(append(slices.Clip(books), p.copyCastRows(copies)...))
		p.resolveLibrivoxAuthors(books)
	}
	if p.mode == ModeRelocate {
		p.prepareRelocation()
		if p.fatal != nil {
			return p.fatal
		}
	}
	if p.mode.plansRows() {
		p.resolveSeriesTargets(books)
	}

	switch opts.Mode {
	case ModeRegenerateGenres:
		p.planRegenerateGenres(books)
	case ModeEnrich:
		p.planEnrich(books)
	case ModeRecordingsOnly:
		p.planRecordings(books)
		if p.fatal == nil {
			p.planCopies(copies)
		}
	case ModeCreate:
		p.planCreate(books)
	case ModeRelocate:
		p.planRelocate(books)
	}
	if p.fatal != nil {
		return p.fatal
	}
	p.finalizeSeries()
	p.reportCreditMerges()
	p.reportUnmappedGenres()
	p.reportUnnamedCredits()
	p.reportUnaddressableSeries()
	p.reportDroppedSeriesClaims()
	p.reportLostSeriesClaims()
	p.reportSeriesPositionLookups()
	p.reportEstimates()
	p.reportRefreshes()
	p.reportPreorderNarrators()
	p.reportDuplicateIdentities()
	p.finishLibrivoxHolds()
	p.reportLibrivoxVariants()
	p.reportLibrivoxReviewed()
	p.reportLibrivoxAuthorVariants()
	p.settleUnrecordedCredits()
	p.reportTombstoneRides()
	p.reportSeriesNameJoins()
	p.stampLibrivoxPeople()
	p.restateLibrivoxRecordings()
	// After the recording pass, which creates a held row's translator split
	// (librivoxTranslatorSlug), so that split is listed too.
	p.finishLibrivoxSplits()
	if p.fatal != nil {
		return p.fatal
	}
	return p.commit(opts)
}

// commit is every run's write tail: nothing on a dry run, otherwise the queued
// writes are flushed and the WHOLE tree re-validated, so a run can never leave a
// tree it did not check. Shared by run and Attest.
func (p *planner) commit(opts Options) error {
	if opts.DryRun {
		return nil
	}
	if err := p.flush(); err != nil {
		return err
	}
	if res := check.LoadProfile(opts.DataDir, opts.Profile); !res.OK() {
		return fmt.Errorf("post-import validation failed:\n%s", problemLines(res.Problems))
	}
	return nil
}

// ---------------------------------------------------------------------------
// The AI-credit gate
//
// An AI is not a person: crediting one as an AUTHOR mints a person record for a
// language model. libex refuses such a row at its own parse layer (libex.go),
// where the refusal also has to feed libex-select's exclusion reasons - so for a
// libex run this gate is a NO-OP, by construction and not by coincidence:
// firstAICredit has already rejected every row that would trip it.
//
// It lives HERE, in the shared core, because the gate is not a property of one
// source. All three user-library sources are Audible-sourced (pkg/model's trust
// tiers rank openaudible-import, libation-import and audiosilo-books-import
// together) and all three can carry a Virtual Voice title; gating only the
// envelope the site composes let four virtual-voice works into the catalogue.
//
// What it does with such a row DIFFERS BY TIER, which is the maintainer's
// decision recorded in synthetic.go:
//
//   - a USER-LIBRARY row whose NARRATION is synthetic is ADMITTED. The book is
//     in somebody's library, so it is a book this catalogue wants; the credit
//     folds onto the one canonical `virtual-voice` record and the run reports an
//     aggregated NOTE rather than a refusal. The fold itself happens in the
//     credit pipeline (creditWithRolesSided); all this gate does is decline to
//     refuse the row.
//   - an AUTHOR-side AI credit still refuses the row, on every source and in
//     either tier, and so does a generative SYSTEM credited as the narrator.
//   - a libex row still refuses whatever it credits, at the parse layer, exactly
//     as before.
//
// It reads the credit lists through sourceNames - the ONE place the typed-vs-
// comma-joined choice is made, and the exact list sourceCredits will credit. A
// per-source gate over the source's own array shape could not see an AI name
// INSIDE a comma-joined element ("Jane Doe, Virtual Voice" arrives as one
// element, and a projection may hand narrators over as a plain string), which
// the pipeline then splits into two people. Gate and credits now read the same
// names by construction, so they cannot disagree about what a row credits - and
// that is what makes "admitted" and "folded" the same set of credits rather than
// two rules that happen to agree today.
//
// Only the AI vocabulary crosses over. The unidentifiable-name rule stays
// libex-only as a whole-row refusal for the reason documented above
// firstUnnamedCredit (a user's own library keeps the book, with the credit left
// off and reported: unrecorded.go), and the junk/list/placeholder rules are
// shapes of a bulk scrape.

// aiRefusals is what a run refused for crediting an AI: every one is counted,
// and the first few are formatted for the aggregated warning. Building the
// example strings is capped at collection time (libex's warningLines does the
// same), so a library that AI-narrates in bulk costs one int per row.
type aiRefusals struct {
	n        int
	examples []string
}

// add records one refusal.
func (r *aiRefusals) add(book, role, name, why string) {
	r.n++
	if len(r.examples) >= maxWarnExamples {
		return
	}
	r.examples = append(r.examples, fmt.Sprintf("%q (%s %q is %s)", book, role, name, why))
}

// warning is the ONE aggregated line the refusals report, in the form every
// aggregated importer warning takes. One line rather than one per book because
// the vocabulary is settled: the news is "these books credit a synthetic voice",
// not which spelling each of them used.
func (r aiRefusals) warning() (string, bool) {
	if r.n == 0 {
		return "", false
	}
	return withExamples(
		fmt.Sprintf("%d books skipped: a credited name is an AI voice or system", r.n),
		r.examples), true
}

// refuseAIBooks drops every book whose credits name an AI the catalogue will not
// admit, and reports both what it dropped and what it let through under the
// synthetic-narration fold. The returned slice is the input itself when nothing
// was refused (the common case, and the only case for libex), so a million-row
// enrichment pays no copy.
//
// foldNarration is the run's trust tier: true for a user's own library or a hand
// submission, false for the bulk mirror. With it false the rule is exactly what
// it always was - any AI credit on either list refuses the row.
func refuseAIBooks(books []sourceBook, foldNarration bool) ([]sourceBook, aiRefusals, syntheticNarrations) {
	var refused aiRefusals
	var folded syntheticNarrations
	kept := books
	// keep / refuse are the two things this loop can do with a row, and they
	// share one piece of bookkeeping: the kept slice is the INPUT until the
	// first refusal, and a copy of everything before it afterwards.
	keep := func(b sourceBook) {
		if refused.n > 0 {
			kept = append(kept, b)
		}
	}
	refuse := func(i int, title, role, name, why string) {
		if refused.n == 0 {
			// The first refusal: keep everything before it, with the capacity
			// capped so keep's appends allocate rather than overwrite books[i:].
			kept = books[:i:i]
		}
		refused.add(title, role, name, why)
	}
	for i, b := range books {
		authors := sourceNames(b.authors, b.str("author"))
		narrators := sourceNames(b.narrators, b.str("narrated_by"))
		title := firstNonEmpty(b.str("title_short"), b.str("title"))

		// The bulk-mirror rule, unchanged: any AI credit on either list refuses.
		if !foldNarration {
			if role, name, why, isAI := firstAICredit(authors, narrators); isAI {
				refuse(i, title, role, name, why)
			} else {
				keep(b)
			}
			continue
		}

		// The user-library rule, in two halves. The AUTHOR side is judged first
		// and on its own terms - firstAICredit with an empty narrator list is the
		// same call the bulk rule makes, restricted to the side the decision did
		// not change - so a book written by a model is refused whoever read it.
		if role, name, why, isAI := firstAICredit(authors, nil); isAI {
			refuse(i, title, role, name, why)
			continue
		}
		// The NARRATOR side: a synthetic voice folds (and is noted), while a
		// generative system in the narrator column is not a narration credit at
		// all and still refuses. The system arm wins where a row states both,
		// because a refusal is a whole-row verdict.
		voice, system := firstSyntheticNarrator(narrators)
		if system != "" {
			refuse(i, title, "narrator", system, "an AI system, not a person")
			continue
		}
		if voice != "" {
			folded.add(title, voice)
		}
		keep(b)
	}
	return kept, refused, folded
}

// firstSyntheticNarrator splits a narrator list into the two AI verdicts the
// user-library rule needs: the first credit that names a synthetic VOICE (which
// folds) and the first that names a generative SYSTEM (which refuses the row).
// Both are returned because a row can state one, the other, or both, and the
// caller decides which verdict wins.
func firstSyntheticNarrator(narrators []string) (voice, system string) {
	for _, n := range narrators {
		switch {
		case namesSyntheticVoice(n):
			if voice == "" {
				voice = n
			}
		case namesAISystemCredit(n):
			if system == "" {
				system = n
			}
		}
	}
	return voice, system
}

// planCreate is the default (create) planning pass: every book that the
// catalogue does not already hold by ASIN becomes work/recording/person/series
// records, each stamped with the planner's run provenance.
func (p *planner) planCreate(books []sourceBook) {
	normalizeEditionMarkers(books)
	titles := resolveWorkTitles(books)
	// The second title pre-pass, which resolveWorkTitles cannot do on its own:
	// separating rows whose titles are identical even after the full-title
	// fallback and which differ only by series position (workidentity.go).
	suffixes := p.serialPositionSuffixes(books, titles)
	// A held project's title is its recording's before any row is routed.
	p.noteHeldLibrivoxTitles(books)
	// A LibriVox author id that is a catalogued author spelled with more or
	// fewer words is that person for the whole batch (librivoxauthors.go).
	p.keyLibrivoxAuthorVariants(books, titles, suffixes)
	// Only now does every author id land where it will: the readers, and the
	// rest that reads the authors' people, are decided against that.
	p.settleLibrivoxPeople(books)
	for _, i := range p.librivoxPlanOrder(books) {
		b := books[i]
		asin := NormalizeASIN(b.str("asin"))
		p.setSource(asin, b)
		p.addBook(b, asin, titles[i], suffixes[i])
		if p.fatal != nil {
			return
		}
	}
}

// normalizeEditionMarkers is the batch-boundary title pre-pass every planning
// mode that reads titles runs first. For every book it: (1) derives the abridged
// tri-state from the title's edition marker when the source did not state it (and,
// failing that, from the recording qualifiers its series claims were cleaned of -
// seriesClaimsAbridged), then (2) runs cleanWorkTitle over the raw title/title_short. This is the
// marker-derivation mechanism for every source but one (the audiosilo-books path
// cleans its titles locally to fix its subtitle split, so audiosiloBookToBook
// derives its flag from the raw strings first), so step 1 must run BEFORE the
// titles are mutated. Cleaning once
// here means downstream work-title resolution and full-title re-derivation read
// undecorated titles without re-cleaning.
//
// Step 2 is therefore the one place a title CHANGES on its way into identity,
// and cleanWorkTitle performs all of its rules there: the trailing
// (Unabridged)/(Abridged) edition marker, the title qualifiers
// (titlerule.StripTitleQualifiers: a marketplace edition, a narrator credit, an
// adaptation label), whose unstripped forms are kept as qualifiedTitles, and the
// mid-title narrator qualifier in front of a volume marker ("... - gelesen von
// Andreas Lange, Band 11" -> "..., Band 11", stripTitleNarratorQualifier). A reader
// chasing "why did this title change?" lands here, so the rules are named here
// rather than only at their definitions.
func normalizeEditionMarkers(books []sourceBook) {
	for i := range books {
		if books[i].abridged == nil {
			books[i].abridged = abridgedFromMarkers(books[i].str("title_short"), books[i].str("title"))
		}
		if books[i].abridged == nil {
			books[i].abridged = seriesClaimsAbridged(books[i].series)
		}
		strip := titlerule.StripTitleQualifiers
		if !rowStatesDramatization(books[i]) {
			strip = titlerule.StripTitleQualifiersKeepingLabel
		}
		for _, key := range []string{"title", "title_short"} {
			raw := books[i].str(key)
			if raw == "" {
				continue
			}
			cleaned := cleanWorkTitleWith(raw, strip)
			if q := qualifiedWorkTitle(raw); q != cleaned && !slices.Contains(books[i].qualifiedTitles, q) {
				books[i].qualifiedTitles = append(books[i].qualifiedTitles, q)
			}
			if cleaned != "" && cleaned != raw {
				books[i].raw[key] = cleaned
			}
		}
	}
}

// seriesClaimsAbridged is the abridgement a book's series claims stated through the
// recording qualifiers makeSeriesRef cleaned off their names, when every claim stating
// one agrees; nil when none states one or two disagree. It is the title marker's
// fallback in normalizeEditionMarkers: a series name printing the edition is the same
// kind of source statement a title printing it is.
func seriesClaimsAbridged(refs []seriesRef) *bool {
	var out *bool
	for _, r := range refs {
		if r.abridged == nil {
			continue
		}
		if out != nil && *out != *r.abridged {
			return nil
		}
		out = r.abridged
	}
	if out == nil {
		return nil
	}
	v := *out // the book's own value, never aliasing a claim's
	return &v
}

// loadExisting seeds the planner's identity maps from the current data tree so
// new records dedupe against what is already committed.
//
// It loads THROUGH the store, so the catalogue read and the run's own entry
// reads share one walk and one parse of each pack: the packs the planner then
// composes into are already in hand rather than read a second time.
func (p *planner) loadExisting() {
	// The reviewed pairs resolve through the tombstone table this load reads,
	// on every way out of it (an unreadable catalogue still has its batch).
	defer func() { p.apart = NewPeopleApart(p.distinct, p.redirects) }()
	res := check.LoadStore(p.store)
	p.loadProblems = len(res.Problems)
	// The create path's duplicate-identity index, off the load that is already
	// happening: it is the one index the guard probes per row (dupidentity.go), and
	// building it anywhere else would mean a second pass over the catalogue.
	p.identity = runWorkIdentityIndex(res, p.mode)
	cat := res.Catalog
	if cat == nil {
		return
	}
	p.redirects = cat.Redirects
	for _, person := range cat.People {
		p.people[person.ID] = person.Name
		p.loadLibrivoxPerson(person)
	}
	p.lv.ownWorks = LibrivoxOwnWorkHomes(cat.Works, p.lv.reviewed)
	for _, w := range cat.Works {
		ws := &workState{
			slug:     w.ID,
			title:    w.Title,
			subtitle: w.Subtitle,
			authors:  diskIdentityAuthors(w.Authors, w.Credits),
			all:      ToSet(w.Authors),
			lang:     w.Language,
			recs:     map[string]*recInfo{},
			genres:   w.Genres,

			storedCredits: w.Credits,
		}
		ws.userSourced = hasUserLibrarySource(w)
		for _, key := range w.PrintISBNKeys() {
			p.printISBNs[key] = true
		}
		for _, c := range w.Credits {
			p.authorPeople[c.Person] = true
		}
		for _, a := range w.Authors {
			p.authorPeople[a] = true
		}
		for _, r := range w.Recordings {
			for _, n := range r.Narrators {
				p.narratorPeople[n] = true
			}
			if r.LibrivoxID != 0 {
				p.lv.ids[r.LibrivoxID] = true
				p.lv.held[r.LibrivoxID] = RecRef{Work: w.ID, Rec: r.ID}
				ws.noteVolumeTotals(r.ID, r.LibrivoxTitle)
			}
			ri := &recInfo{
				narrators: ToSet(r.Narrators),
				asins:     map[string]bool{},
				librivox:  r.LibrivoxID != 0,
				known: knownRuntime(r.RuntimeMin, r.ReleaseDate, r.AddedAt, r.Sources,
					func() int { return chapterMinutes(r.Chapters) }),
				// abridged stays nil (unknown) for a disk incumbent: the model's
				// plain bool can't distinguish stated-false from absent, so we do
				// not let it block a merge. See recInfo.abridged.
				abridged: nil,
			}
			for _, a := range r.ASIN {
				// One ASIN listed under several regions is ONE identifier of this
				// recording: register it once, so locateASIN never sees the
				// recording collide with itself, and a collision with another
				// recording is reported once rather than once per region.
				if ri.asins[a.ASIN] {
					continue
				}
				ri.asins[a.ASIN] = true
				p.asins[a.ASIN] = true
				p.locateASIN(a.ASIN, w.ID, r.ID)
			}
			for _, isbn := range r.ISBN {
				// The VALUE is what has to be globally unique; whether the
				// record states a region for it is beside the point.
				p.isbns[strings.ToUpper(isbn.ISBN)] = true
			}
			p.noteStoreLinks(r.Links)
			ws.recs[r.ID] = ri
		}
		p.works[w.ID] = ws
	}
	// The series author index is built from this catalogue only if a claim needs
	// it (seriesAuthorIndex): a run with no series claims never pays for it.
	p.catalog = cat
	for _, s := range cat.Series {
		ss := &seriesState{
			slug:      s.ID,
			name:      s.Name,
			members:   map[string]string{},
			positions: map[string]string{},
			claimed:   map[string]string{},
		}
		if p.loadedPositions {
			ss.loaded = make(map[string]string, len(s.Works))
		}
		for _, sw := range s.Works {
			ss.members[sw.Work] = sw.Position
			ss.positions[sw.Position] = sw.Work
			if ss.loaded != nil {
				pos := sw.Position
				if norm, ok := NormalizeSequence(pos); ok {
					pos = norm
				}
				ss.loaded[pos] = sw.Work
			}
		}
		p.series[s.ID] = ss
	}
	p.seedDiskSeriesPositions(cat.Series)
}

// seedDiskSeriesPositions gives every recording loaded from disk the series
// positions its WORK sits at, so the same-title serial guard (seriesPosConflict)
// works across runs and not only within one.
//
// The guard needs to know which volume a recording is, and the row that created
// it is long gone by the next run. But the fact it needs did not go with the
// row: the work's membership in the series IS that volume number, recorded
// durably, and every recording of a work is a recording of that volume. Without
// this, importing a serial's volumes in two runs reproduced the original
// Bravelands defect exactly - run 2's volume 2 merged its ASIN onto run 1's
// volume 1 recording, because the incumbent stated no position at all.
//
// A disk claim carries the series SLUG it was read from, which is what a row's
// claim resolves to (rowSeriesClaims) - so a row stating a retired spelling meets
// the survivor's positions rather than none at all.
func (p *planner) seedDiskSeriesPositions(series []*model.Series) {
	byWork := map[string][]posClaim{}
	for _, s := range series {
		for _, sw := range s.Works {
			byWork[sw.Work] = append(byWork[sw.Work], posClaim{key: s.ID, pos: rowPosition{source: sw.Position}})
		}
	}
	for slug, claims := range byWork {
		ws, known := p.works[slug]
		if !known {
			continue
		}
		for _, ri := range ws.recs {
			ri.claims = claims
		}
	}
}

// locateASIN records which catalogued recording an ASIN sits on, for the
// identifier match of enrichment and of a user-tier run's attestation. It is a
// no-op unless asinLoc was allocated (any other run needs the p.asins
// membership test alone).
//
// Uniqueness upstream is (region, ASIN), so one ASIN STRING can appear more than
// once. On ONE recording, under several marketplaces, that is ordinary data, and
// the caller (loadExisting) passes each recording's DISTINCT ASINs once, so it
// never reaches here twice. On two DIFFERENT recordings it is a real collision -
// an export row states one bare ASIN and nothing that could pick between them -
// so the FIRST recording (in the catalogue's stable load order) keeps the match
// and the collision is reported, once per colliding recording, rather than
// silently decided by whichever file loaded last.
func (p *planner) locateASIN(asin, workSlug, recSlug string) {
	if p.asinLoc == nil {
		return
	}
	if prev, taken := p.asinLoc[asin]; taken {
		p.summary.Warnings = append(p.summary.Warnings, fmt.Sprintf(
			"catalogue: ASIN %s is recorded on both %s and %s; an export row naming it is matched to the first",
			asin, recLabel(prev.Work, prev.Rec), recLabel(workSlug, recSlug)))
		if p.sharedASINs == nil {
			p.sharedASINs = map[string]bool{}
		}
		p.sharedASINs[asin] = true
		return
	}
	p.asinLoc[asin] = RecRef{Work: workSlug, Rec: recSlug}
}

// resolveWorkTitles is the deterministic pre-pass over the parsed batch that
// picks each book's work title. The default is title_short (falling back to
// title). But series where every volume shares title_short ("Dragon Heart" for
// volumes whose full titles are "Dragon Heart - Book 10: Land of War", ...)
// would collapse into one work - so books are grouped by title slug ONLY (not
// by author set: Audible's author field varies per volume, listing extra
// translator/introduction credits on some, which would let a volume escape the
// group and squat the bare slug), and when a group carries more than one
// distinct (series, position) claim, EVERY book in the group derives its work
// title from the full title field verbatim, so the incumbent volume does not
// squat the ambiguous slug either. Renaming to full titles is harmless even
// when the group spans genuinely different books - full titles are still
// correct titles - and single-claim groups are never touched.
func resolveWorkTitles(books []sourceBook) []string {
	titles := make([]string, len(books))
	groups := map[string][]int{}
	for i, b := range books {
		titles[i] = firstNonEmpty(b.str("title_short"), b.str("title"))
		key := Slugify(titles[i])
		groups[key] = append(groups[key], i)
	}
	for _, idxs := range groups {
		claims := map[string]bool{}
		for _, i := range idxs {
			name, pos, ok := books[i].primarySeriesClaim()
			if !ok {
				continue
			}
			claims[titlerule.SeriesNameKey(name)+"\x00"+pos] = true
		}
		if len(claims) < 2 {
			continue
		}
		for _, i := range idxs {
			if full := books[i].str("title"); full != "" {
				titles[i] = full
			}
		}
	}
	return titles
}

// addBook maps one export entry to records. asin is the row's normalized ASIN
// (computed once by the caller), workTitle is the pre-pass-resolved title for
// the book's work and posSuffix is the serial-disambiguation tail its work slug
// must carry (empty for almost every row; see serialPositionSuffixes). It
// returns quietly (recording a warning or a skip) whenever the entry cannot be
// imported cleanly.
func (p *planner) addBook(b sourceBook, asin, workTitle, posSuffix string) {
	warn := p.bookWarn(b)

	// Dedup first: an already-present ASIN is a skip, not a warning. It is also
	// the one place a USER's own library meets a record the libex mirror seeded,
	// so the skip is where the trust-tier attestation happens (attest.go); for a
	// libex run attestExisting is a no-op and the skip is exactly what it was.
	// A LibriVox row has no ASIN: it dedups on its project id instead, and
	// never on its title (librivox.go).
	if p.dedupeByLibrivox(b, warn) {
		return
	}
	// A store listing has none either: it dedups on its page (store.go).
	if p.dedupeByStoreLink(b) {
		return
	}
	if p.dedupeByASIN(asin) {
		p.attestExisting(b, asin)
		return
	}

	lang, narratorNames, unslugNarrators, ok := p.admitRecordingFacts(b, warn)
	if !ok {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	// A credit whose name slugs to nothing is credited nowhere, never on the
	// shared catch-all person: rowAuthorCredits has left it off (unrecorded.go).
	// A row it leaves with no individual author is a LibriVox worklist row
	// (librivoxauthors.go rule 2) or, from any other source, a skip; a LibriVox
	// row with no title either is the no-title skip below.
	authorCredits, unslugAuthors := rowAuthorCreditSplitIn(p.credits, b)
	noAuthor := p.unsluggableLeftNoAuthor(authorCredits, unslugAuthors)
	switch {
	case noAuthor && b.lv == nil:
		warn("no individual author is left once the credits whose names slug to nothing (%s) are left off; a work requires an author; skipped",
			quotedNames(creditNamesOf(unslugAuthors)))
		p.noteSkip(b, reasonMissingAuthor)
		p.summary.SkippedUnsluggable++
		p.noteLostSeriesClaims(b, -1, nil)
		return
	case noAuthor && workTitle != "":
		reason := LibrivoxAuthorUnsluggable
		if p.librivoxSlotTakenCredit(b, unslugAuthors) {
			reason = LibrivoxAuthorSlotTaken
		}
		p.noteLibrivoxWorklist(b, workTitle, reason, candidatesOf(nil))
		p.noteLostSeriesClaims(b, -1, nil)
		return
	case !noAuthor && len(authorCredits) == 0:
		warn("no author; a work requires an author; skipped")
		p.noteSkip(b, reasonMissingAuthor)
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}

	if workTitle == "" {
		warn("no title; skipped")
		p.noteSkip(b, reasonMissingTitle)
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}

	// A row claiming a position the catalogue already fills (AttachEditions runs
	// only, attach.go) is ATTACHED to the work there when it is another edition
	// of it, and otherwise REFUSED: such a run never plans a sibling work at an
	// occupied position, whatever subset it was handed. Asked before anything
	// below can create a person or a work, resolve a title or place a claim; its
	// COMPLETION claim lost nothing (the position is the incumbent's), so only
	// the row's other claims are noted as lost.
	if ws, occupant := p.attachTarget(b, workTitle); ws != nil {
		p.attachRow(ws, b, workTitle, asin, lang, authorCredits, narratorNames, warn)
		p.reportUnsluggable(b, asin, ws.slug, unslugAuthors, unslugNarrators)
		_, at := completionClaim(b)
		p.noteLostSeriesClaims(b, at, ws)
		return
	} else if occupant != "" {
		p.noteSkip(b, reasonPositionTaken)
		warn("its series position is already held by %q, and it is not another edition of that work; skipped (--attach-editions never adds a second work at an occupied position)", occupant)
		_, at := completionClaim(b)
		p.noteLostSeriesClaims(b, at, nil)
		return
	}

	// A series claim the row states with NO position is filled from the lookup
	// here, before anything reads one (seriespos.go). It has to happen at this
	// point rather than at placement: a filled position is a membership, and the
	// claim below, the duplicate-identity guard and the placement at the end of
	// this function must all read the same one. It is also after every admission
	// test above, so a row that is about to be dropped never spends a lookup.
	p.fillSeriesPositions(b, asin, workTitle)

	// The book's series claims (one for OpenAudible, possibly several for
	// Libation). The first that resolves to an already-known series (on disk or
	// created earlier this run) is used to refuse merging into a same-titled work
	// that sits in that series at a different position.
	//
	// Resolved BEFORE the row's people are, which it can be because seriesFor only
	// reads: the duplicate-identity guard below needs the claim (it asks
	// resolveWork, as the create path does), and the guard has to run before
	// anything is created or a refused row would leave orphan person records behind.
	//
	// Every series lookup this row makes - the claim, the placement below, the
	// serial guard's keys - reads the one target the batch pre-pass decided
	// (resolveSeriesTargets), so a name the row's authors cannot join (another
	// author's same-named series, seriesauthors.go) is never the claim.
	claim := p.rowSeriesClaim(b, workTitle, narratorNames)

	// The duplicate-identity guard: a row naming a book the catalogue already holds
	// under a differently-spelled title is dropped and reported rather than minting a
	// second work (dupidentity.go). It skips rather than merging, on purpose - a
	// refused row is re-importable, a wrong merge is not.
	//
	// A LibriVox row's work is decided by librivoxmatch.go first: an attach, a
	// `librivox-<id>` slug for a title that slugs to nothing, a worklist skip,
	// or the ordinary walk - which alone the guard still judges.
	if p.librivoxSameNameSkip(b, workTitle) {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	route := p.routeLibrivox(b, workTitle, b.str("title"), posSuffix, lang, authorCredits, claim)
	if route.skip {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	if route.moves != nil {
		authorCredits = p.moveLibrivoxAuthors(b, authorCredits, route.moves)
	}
	ident := p.rowIdentityOf(b, workTitle)
	if route.walk == nil && !route.reviewed &&
		p.refuseDuplicateIdentity(b, ident, workTitle, b.str("title"), posSuffix, lang, authorCredits, claim) {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}

	// The work is decided on the row's READ-ONLY author set (the same slugs the
	// create path mints, workidentity.go): its people are created only by
	// getOrCreateWork, once the work is decided (meta#2760).
	var walk workWalk
	if route.walk != nil {
		walk = *route.walk
	} else {
		walk = p.resolveWork(workTitle, b.str("title"), b.qualifiedTitles, posSuffix, p.rowWorkAuthorsRO(authorCredits), lang, claim)
	}

	// The book's genre claims are mapped from the source's own strings onto this
	// project's vocabulary (LICENSING.md: never a retailer's taxonomy verbatim)
	// inside getOrCreateWork, and ONLY when it creates the work - a work already
	// in the catalogue is not modified by a normal import, so mapping a row whose
	// genres could never be stored would only add noise to the unmapped report.
	// The contributor credits ride along on the same terms and for the same
	// reason: they are a work-creation fact here, and filling them onto a work
	// that already exists is the enrichment pass's job (applyToWork). They travel
	// raw for the same reason too - resolving them is wasted work on every row
	// that merges.
	facts := &workFacts{genres: b.genres, credits: authorCredits}
	// An own-work ruled apart from what the catalogue holds mints, or meets the home an
	// earlier project of its text founded. Any other work the walk reaches may be the very
	// one the decision rejected, and a recording landed there stays, held by its project
	// id: so the worklist's, as a decision that cannot apply always is.
	if route.reviewed && route.walk == nil && walk.ws != nil && !p.ownWorkHomeOf(walk.ws, authorCredits) {
		warn("the reviewed own-work decision walks onto the existing work %q; not placed", walk.ws.slug)
		p.noteLibrivoxWorklist(b, workTitle, LibrivoxReviewedOwnWorkTaken, candidatesOf([]*workState{walk.ws}))
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	ownWork := route.reviewed && walk.ws == nil
	// A store row the held work's recordings refuse (store.go) is refused HERE,
	// before getOrCreateWork creates its credited people: a refused row creates
	// nothing, so it neither founds a series nor adds a membership or a person.
	if b.store != nil && walk.ws != nil && p.refusedStoreRow(walk.ws, b, walk.title, narratorNames, warn) {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	ws, unrecorded := p.getOrCreateWork(walk, b, asin, lang, facts, warn)
	if ownWork && ws != nil {
		p.lv.ownWorks[ws.slug] = true
	}
	narratorSlugs := p.rowNarratorSlugs(b, narratorNames, warn)
	// The title the row was RESOLVED by - its own, or its full title when the
	// work was found or created on the full title's chain - is the one the
	// recording's serial guard and the series placement read a stated volume
	// from, so all three judge the row's volume off the same title: a row
	// "Towerbound" / "Towerbound, Book 6" that met volume 6 through its full title
	// is volume 6 to the recording guard and to placement too.
	resolvedTitle := walk.title
	// The row's normalized identity now names a work this run knows about, so a LATER
	// row of the same run carrying another spelling of this title meets it (see
	// dupidentity.go's identityMatch). Registered whether the work was created or
	// merged into: either way this row and that work are one book.
	if ws != nil {
		p.rememberIdentity(ident, ws.slug, workTitle)
	}
	p.addRecording(ws, b, resolvedTitle, asin, lang, narratorSlugs, warn)
	// A store row lands somewhere unless it was refused (no held recording is
	// provably its one production, or that one states another page for its
	// store: store.go): a refused row places nothing, so it neither founds a
	// series nor adds a membership. refusedStoreRow above has already turned
	// away every such row the held work refuses; this is the backstop.
	if b.store != nil && p.landedRec == "" {
		p.noteLostSeriesClaims(b, -1, nil)
		return
	}
	if p.landedRec != "" {
		p.noteLibrivoxLanded(b, route)
		p.summary.UnrecordedCredits = append(p.summary.UnrecordedCredits, unrecorded...)
		p.reportUnsluggable(b, asin, ws.slug, unslugAuthors, unslugNarrators)
	}
	// A row of this run landing on a work the run created adds what it states
	// (credits, genres - the recording vote reads the recording it landed on);
	// a no-op for a work loaded from disk, and for the row that created it.
	p.mergeCreatedWorkFacts(ws, p.landedRec, facts)
	if p.landedRec != "" && b.lv != nil {
		p.claimLibrivoxAuthors(b, ws.slug)
	}

	// addRecording registers the ASIN (p.asins) itself, and only once it landed.
	// What a merge carries is deliberately narrow: the ASIN, this run's
	// provenance stamp, and any globally-unclaimed ISBN. The incumbent
	// recording's cover, publisher, chapters and release date are left alone -
	// backfilling absent facts onto records already in the catalogue is the
	// separate enrichment mode's job, not a side effect of a new-books import.

	// EVERY claim with a usable position is placed, and getOrCreateSeries CREATES
	// the series it resolved to when the catalogue does not hold it. libex-select
	// mirrors those two gates by hand to keep a series-completion tranche from
	// minting a series (mintsSeries, libexselect.go), pinned end to end by
	// TestLibexSelectNeverCreatesASeries - so a change to WHICH claims this loop
	// places has to be made there too.
	for _, r := range b.series {
		// Asked FIRST, so a claim this run may not found is reported as exactly
		// that - not as a missing position, and not through placementPosition's
		// "placed at" line for a placement that never happens.
		if p.refusesToFound(r) {
			p.noteDroppedSeriesClaim(r)
			continue
		}
		if !r.seqOK {
			warn("series %q: missing or invalid position %q; not placed in series", r.name, r.rawSeq)
		} else {
			// placementPosition is the title-versus-source arbitration
			// (seriespos.go); it returns r.seq unchanged for every row whose title
			// states no volume or states the same one, which is almost all of them.
			p.addToSeries(r, ws.slug, p.placementPosition(r, ws.slug, resolvedTitle, warn), warn)
		}
	}
}

// rowSeriesClaim is the row's claim on the FIRST series it states (with a usable
// position) that resolves to a series the planner already knows, or nil. It only
// reads, so a caller may ask before anything is created. workTitle is the title
// the claim's title arm reads a stated volume from, and narratorNames the row's
// narrator credits the production it is corroborated by is resolved from.
// (The recordings-only matcher deliberately asks no work-level claim; see
// resolveExistingWork.)
func (p *planner) rowSeriesClaim(b sourceBook, workTitle string, narratorNames []string) *seriesClaim {
	for _, r := range b.series {
		if !r.seqOK {
			continue
		}
		if ss := p.seriesFor(r); ss != nil {
			return newSeriesClaim(ss, r, workTitle, p.rowProductionOf(b, narratorNames))
		}
	}
	return nil
}

// dedupeByASIN is the first gate of every planner that CREATES a recording: a
// row whose ASIN the catalogue already holds is a skip, not a warning. A row
// with no well-formed ASIN can never dedupe, so it always passes.
func (p *planner) dedupeByASIN(asin string) bool {
	if asin != "" && p.asins[asin] {
		p.summary.Skipped++
		return true
	}
	return false
}

// admitLanguage is the row's mapped language, or the unmapped-language refusal
// (warned and noted) every path that needs one gives: admitRecordingFacts and
// the --copies-of attachment (copies.go), which reads no narrator.
func (p *planner) admitLanguage(b sourceBook, warn func(string, ...any)) (string, bool) {
	lang, ok := b.language()
	if !ok {
		warn("unknown language %q; skipped", b.str("language"))
		p.noteSkip(b, reasonLanguage)
	}
	return lang, ok
}

// admitRecordingFacts validates the two things a RECORDING cannot be built
// without - a language the schema knows and at least one narrator, unless the
// row is a PREORDER whose listing names none yet (preorderRow: admitted with no
// narrator names, preorder.go) - and returns them, with the narrator names left
// off because they slug to nothing (unsluggable, reported once the row lands:
// reportUnsluggable). ok=false means the row was warned about and must be
// dropped. A preorder whose every narrator slugs to nothing is still refused:
// it does name a narrator, one this catalogue cannot record.
//
// It is shared by the create and recordings-only planners so the two can never
// drift on what a usable row is, or on how a rejected one is worded. They differ
// only in WHEN they call it: the create path validates before it resolves a
// work, while recordings-only resolves the work FIRST, so a row for a book the
// catalogue does not hold is never warned about at all.
func (p *planner) admitRecordingFacts(b sourceBook, warn func(string, ...any)) (lang string, narratorNames, unsluggable []string, ok bool) {
	lang, ok = p.admitLanguage(b, warn)
	if !ok {
		return "", nil, nil, false
	}
	// A narrator whose name slugs to nothing is left off the recording, never
	// credited to the shared catch-all person (unrecorded.go).
	narratorNames, unsluggable = rowNarratorSplitIn(p.credits, b)
	switch {
	case len(narratorNames) == 0 && len(unsluggable) > 0:
		warn("no narrator is left once those whose names slug to nothing (%s) are left off; a recording requires narrators; skipped",
			quotedNames(unsluggable))
		p.noteSkip(b, reasonMissingNarrator)
		p.summary.SkippedUnsluggable++
		return "", nil, nil, false
	case len(narratorNames) == 0 && p.preorderRow(b):
		return lang, nil, nil, true
	case len(narratorNames) == 0:
		warn("no narrator; a recording requires narrators (only a preorder may name none yet); skipped")
		p.noteSkip(b, reasonMissingNarrator)
		return "", nil, nil, false
	}
	if name, unfiled := p.librivoxUnfiledReader(b, narratorNames); unfiled {
		warn("reader %q slugs to nothing and has no librivox-reader-<reader id> record to be filed at (no reader id, or the id is another person's or a retired one); skipped, never credited to the catch-all person", name)
		p.noteSkip(b, reasonUnnamedCredit)
		return "", nil, nil, false
	}
	return lang, narratorNames, unsluggable, true
}

// rowAuthorCredits is a row's cleaned AUTHOR-side credit list, each entry
// carrying the roles its trailing qualifier stated. It is the author side only:
// a narrator-side qualifier is stripped exactly as before and states nothing.
//
// That asymmetry is deliberate, not an omission. A qualifier on a narrator
// credit sits on a RECORDING, and work.credits is a fact about the WORK, so
// promoting it would assert a work-level credit from edition-level evidence
// (the same book's other narration need not carry it). It is also negligible:
// measured over the full libex dump, 4.8% of author credits carry a trailing
// qualifier against 0.027% of narrator credits, and most of that 0.027% is the
// same scraping junk - production-company names and bio fragments - that the
// vocabulary refuses anyway. Recording-level credits stay unmodeled until
// there is evidence worth modeling.
func (p *planner) rowAuthorCredits(b sourceBook) []credit { return rowAuthorCreditsIn(p.credits, b) }

// rowAuthorCreditsIn is rowAuthorCredits under an explicit batch context.
func rowAuthorCreditsIn(ctx creditContext, b sourceBook) []credit {
	kept, _ := rowAuthorCreditSplitIn(ctx, b)
	return kept
}

// rowAuthorCreditSplitIn is the row's cleaned author-side credits split once
// into those it keeps and those left off because their names slug to nothing:
// the one place that drop is made, so every reader of a row's credits - the
// batch pre-passes, the work walk, the recordings-only match - sees the same
// author set the row lands with, never the catch-all person.
func rowAuthorCreditSplitIn(ctx creditContext, b sourceBook) (kept, dropped []credit) {
	if b.creditsCached {
		return b.authorCredits, b.unslugAuthors
	}
	return splitUnsluggableCredits(rawAuthorCreditsIn(ctx, b))
}

// rawAuthorCreditsIn is the row's cleaned author-side credits with nothing left
// off: for a reader that has to see the name as the source states it
// (librivoxCreditNames), never for one deciding who the row credits.
func rawAuthorCreditsIn(ctx creditContext, b sourceBook) []credit {
	if b.lv != nil {
		return librivoxAuthorCredits(ctx, b)
	}
	return sourceCredits(b.authors, b.str("author"), ctx.author)
}

// cacheAuthorCredits caches b's author-credit split (batchClaimsIn), recomputing
// it when it was cached already.
func cacheAuthorCredits(ctx creditContext, b *sourceBook) {
	b.creditsCached = false
	b.authorCredits, b.unslugAuthors = rowAuthorCreditSplitIn(ctx, *b)
	b.creditsCached = true
}

// rowNarratorNames is a row's cleaned narrator list, read from the source's
// structured list when it has one and from its comma-joined string otherwise
// (sourceCredits owns that choice). There is no author-side twin: every author
// path needs the ROLES too, so it goes through rowAuthorCredits.
func (p *planner) rowNarratorNames(b sourceBook) []string { return rowNarratorNamesIn(p.credits, b) }

// rowNarratorNamesIn is rowNarratorNames under an explicit batch context.
func rowNarratorNamesIn(ctx creditContext, b sourceBook) []string {
	kept, _ := rowNarratorSplitIn(ctx, b)
	return kept
}

// rowNarratorSplitIn is the row's cleaned narrator names split into those it
// keeps and those left off because they slug to nothing (unrecorded.go). A
// LibriVox row keeps every name: its readers line up with its reader credits by
// index (rowNarratorSlugs), and an unsluggable reader is a record of their own,
// addressed by reader id.
func rowNarratorSplitIn(ctx creditContext, b sourceBook) (kept, dropped []string) {
	names := rawNarratorNamesIn(ctx, b)
	if b.lv != nil {
		return names, nil
	}
	return splitUnsluggableNames(names)
}

// rawNarratorNamesIn is the row's cleaned narrator names with nothing left off
// (rawAuthorCreditsIn's narrator twin).
// A LibriVox row keeps one name per reader credit, by index
// (librivoxReaderCreditsByIndex): a reader is addressed by reader id, never by the
// list rule (rowCreditsIn).
func rawNarratorNamesIn(ctx creditContext, b sourceBook) []string {
	return creditNamesOf(rowCreditsIn(b, b.narrators, b.str("narrated_by"), ctx.narrator))
}

// creditContext is ONE batch's credit decisions, taken before any row of it is
// planned: the two credit censuses (the evidence universes the census-consulting
// cleaning rules read, one per CREDIT SIDE - the catalogue's person slugs plus
// every credit name the batch carries, the author and narrator sides differing
// only in the side-scoped universe the honorific rule reads, honorific.go) and
// the initials decision (initials.go: for every person slug whose initials group
// is written more than one way across the catalogue and the batch, the record
// that group resolves to). They are SNAPSHOTS so what a name cleans or resolves
// to cannot depend on the order rows arrive in - a decision against a map that
// grows during the run would mint different ids for the same rows reordered.
//
// It is a VALUE: the import takes one per run (planner.credits), and
// libex-select, which re-judges shrinking batches against one planner, computes
// one per batch and passes it explicitly, never by setting planner fields.
type creditContext struct {
	author, narrator creditCensus
	initials         initialsSurvivors
}

// creditContextOf takes a batch's credit decisions.
//
// A fold is refused for a reviewed pair (peopleKeptApart), judged by every slug
// the two spellings can land on rather than by the one this batch's initials
// decision puts them on. The veto is asked twice over, by the pre-pass while it
// cleans the names the decision is taken over and by the import after it, so an
// answer that read the decision would differ between the two: a titled spelling
// the decision moves onto a slug only the batch holds would fold at import after
// the pre-pass refused it, and a fold the pre-pass counted and reported would not
// happen. A run with no reviewed people pair asks no check at all.
func (p *planner) creditContextOf(books []sourceBook) creditContext {
	author, narrator := p.creditCensusesOf(books)
	if p.apart != nil {
		author.keptApart, narrator.keptApart = p.peopleKeptApart, p.peopleKeptApart
	}
	decided := p.decideInitialsOf(p.catalogueInitials(), books, author, narrator)
	return creditContext{author: author, narrator: narrator, initials: decided}
}

// creditCensusOf builds this run's credit census: the set of slugs a name must
// land on to count as "independently a credit somewhere", which is the evidence
// the studio-concatenation rule's third tier consults (studiotail.go).
//
// The report that specified that rule measured the question against the whole
// 1.13M-book libex dump, which the importer does not have and must never carry a
// copy of (LICENSING.md's import posture: a bounded source, never a mirror). The
// two things it DOES have are exactly the two the report names as the practical
// substitute, and both are evidence of the same kind - a name somebody actually
// credited:
//
//	the catalogue  every person record already committed, as loaded (14.9k after
//	               seed wave 1). This is where "Alex Hyde-White" and "Punch
//	               Audio" both come from: the studio has a record of its own,
//	               which is precisely what makes the concatenation visible.
//	the batch      a census of every credit name in the rows being imported,
//	               author and narrator alike, in the source's own spelling AND
//	               in its self-evidencing cleaned form (tiers 1-2, which need no
//	               census). The cleaned form is what lets one row's "<narrator>
//	               for HotGhost Productions" attest the narrator for a second row
//	               that spells the same credit bare.
//
// It is deliberately a SNAPSHOT, taken after loadExisting and before the first
// row is planned, rather than a live read of p.people: consulting a set that
// grows as records are created would make a name's cleaning depend on the order
// the rows happen to arrive in, and two runs over the same export could disagree.
// This is the same batch-pre-pass shape resolveWorkTitles uses, for the same
// reason.
//
// The universe being SMALLER than the dump only ever costs a missed cleanup
// (the name imports as the source spelled it, which is what happens today and is
// a maintainer PR away from fixed). It cannot cost a wrong one: every tier that
// consults it requires MORE evidence than the tiers that do not.
// The SIDE-scoped universes are built in the same walk and from the same names,
// and they are the honorific rule's evidence. Their catalogue half cannot come
// from p.people, which records only that a person exists: it comes from what the
// catalogue says each person DID (p.authorPeople / p.narratorPeople, collected
// in loadExisting), because that is the question the rule asks.
func (p *planner) creditCensusesOf(books []sourceBook) (author, narrator creditCensus) {
	// Most rows repeat an author and a narrator the catalogue or an earlier row
	// already carries, so the batch contributes far fewer new keys than it has
	// credits; a per-row hint over-allocates by ~90MB on a 1M-row dump.
	universe := make(map[string]bool, len(p.people)+len(books)/2)
	for slug := range p.people {
		universe[slug] = true
	}
	authorSide := make(map[string]bool, len(p.authorPeople)+len(books)/4)
	for slug := range p.authorPeople {
		authorSide[slug] = true
	}
	narratorSide := make(map[string]bool, len(p.narratorPeople)+len(books)/4)
	for slug := range p.narratorPeople {
		narratorSide[slug] = true
	}
	record := func(side map[string]bool, name string) {
		slug := Slugify(name)
		if slug == "" {
			return
		}
		universe[slug] = true
		side[slug] = true
	}
	recordSide := func(side map[string]bool, names []string) {
		for _, name := range names {
			record(side, name)
			// The name as the self-evidencing tiers would clean it. Passing a
			// zero census is what keeps this bootstrap honest: the census is
			// built from rules that never consult the census. The overwhelming
			// majority of names clean to themselves, and re-slugging those is
			// pure waste.
			if cleaned, _ := creditWithRoles(name, nil); cleaned != name {
				record(side, cleaned)
			}
		}
	}
	// The list rule applies here as in the import: a doubled spelling the import
	// drops onto the same list's entry ("XKarnation XKarnation" beside
	// "XKarnation") is no credit anybody made, so it is no evidence either.
	listed := func(b sourceBook, typed []string, joined string) []string {
		names := sourceNames(typed, joined)
		if b.lv != nil {
			return names
		}
		return withoutListDoubles(names)
	}
	for _, b := range books {
		recordSide(authorSide, listed(b, b.authors, b.str("author")))
		recordSide(narratorSide, listed(b, b.narrators, b.str("narrated_by")))
	}
	seenIn := func(set map[string]bool) creditSeenFunc {
		return func(name string) bool { return set[Slugify(name)] }
	}
	anySide := seenIn(universe)
	notify := func(sameSide creditSeenFunc, foldSynthetic bool) creditCensus {
		return creditCensus{
			anySide:            anySide,
			sameSide:           sameSide,
			foldSyntheticVoice: foldSynthetic,
			onHonorific:        p.noteHonorific,
			onCredential:       p.noteCredential,
			onListDouble:       p.noteListDouble,
		}
	}
	// The AI-narration fold is the NARRATOR side of a USER-LIBRARY run and
	// nothing else (synthetic.go). Setting it here rather than at the call sites
	// is what makes every reader of a narrator name fold identically: the import
	// itself (sourceCredits), the batch credit census and the initials pre-pass
	// all resolve a synthetic credit to the canonical, so a persona spelling
	// never becomes evidence of its own name.
	author = notify(seenIn(authorSide), false)
	narrator = notify(seenIn(narratorSide), p.userTier)
	if p.sourceType == sourceLibrivox {
		// A LibriVox credit's person is decided by its LibriVox id (an author's
		// by resolveLibrivoxAuthors, a known reader's by librivoxReaderSlug),
		// so whether a fold the cleaning makes is a merge the import performs
		// is known only there: noteLibrivoxFolds reports them.
		author.onHonorific, narrator.onHonorific = nil, nil
	}
	return author, narrator
}

// peopleKeptApart reports whether a reviewed merge-people rejection
// (Options.Distinct) recorded the persons credit names a and b spell as two
// people, so that no fold may resolve one onto the other: "Dr. Alex George" is
// not `alex-george`, the novelist. Each name is asked as every slug it can land on
// (creditSlugs), a retired one as its survivor (the decisions were resolved the
// same way): "Dr. AB Kovacs" spells `dr-ab-kovacs` and is `dr-a-b-kovacs` by the
// initials merge, so a review of `a-b-kovacs` / `dr-a-b-kovacs` keeps it off the
// bare "AB Kovacs" whether or not either record is committed yet.
func (p *planner) peopleKeptApart(a, b string) bool {
	slugsB := creditSlugs(b)
	return slices.ContainsFunc(creditSlugs(a), func(x string) bool {
		return slices.ContainsFunc(slugsB, func(y string) bool { return p.apart.Has(x, y) })
	})
}

// creditSlugs is every person slug a credit name can land on: its own, and the
// ones its initials respell to, which are the only others the initials merge
// accepts (respells). None for a name that slugs away to nothing, which is no
// record a review named.
func creditSlugs(name string) []string {
	slug, fellBack := personSlug(name)
	if fellBack {
		return nil
	}
	return append([]string{slug}, initialsVariantSlugs(name)...)
}

// noteHonorific records one honorific merge for the run's report. It is a SET
// of (credited spelling -> bare twin) pairs rather than a count: the same
// spelling is cleaned once per row it appears on, and what a maintainer audits
// is which merges happened, not how often each fired.
func (p *planner) noteHonorific(from, to string) {
	p.honorificMerges = noteMerge(p.honorificMerges, from, to)
}

// noteCredential records one academic-credential merge (credential.go), on the
// same terms and for the same reason - it is the same kind of decision made at
// the other end of the name.
func (p *planner) noteCredential(from, to string) {
	p.credentialMerges = noteMerge(p.credentialMerges, from, to)
}

// noteListDouble records one doubled spelling the list rule dropped onto the same
// list's entry (dropListDoubles), on the same terms: it too decides that two
// spellings are one human.
func (p *planner) noteListDouble(from, to string) {
	p.listDoubleMerges = noteMerge(p.listDoubleMerges, from, to)
}

// noteMerge adds one (from -> to) pair to a merge set, creating the set on first
// use.
func noteMerge(set map[string]string, from, to string) map[string]string {
	if set == nil {
		set = map[string]string{}
	}
	set[from] = to
	return set
}

// reportCreditMerges publishes the run's credit merges, sorted, as
// "<credited> -> <bare>" lines.
func (p *planner) reportCreditMerges() {
	p.summary.HonorificMerges = mergeLines(p.honorificMerges)
	p.summary.CredentialMerges = mergeLines(p.credentialMerges)
	p.summary.DoubledCreditMerges = mergeLines(p.listDoubleMerges)
}

// mergeLines renders one merge set as sorted "<credited> -> <bare>" lines, nil
// when the rule never fired.
func mergeLines(set map[string]string) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for from, to := range set {
		out = append(out, from+" -> "+to)
	}
	sort.Strings(out)
	return out
}

// decideInitialsOf is the initials rule's batch pre-pass (initials.go): which
// spelling each initials group resolves to, decided over the catalogue as loaded
// plus every credit name the batch carries, before a single row is planned.
//
// It runs AFTER creditCensusOf and cleans each name through the finished census,
// because the name getOrCreatePerson will be handed is the CLEANED one - a row
// spelling a narrator "<name> for HotGhost Productions" contributes that
// narrator's spelling, not the concatenation's. That is also why this cannot be
// folded into the census loop: the census has to be complete before a name can
// be cleaned through it.
//
// c is the census catalogueInitials seeded, which this adds the batch to.
func (p *planner) decideInitialsOf(c *initialsCensus, books []sourceBook, authorCensus, narratorCensus creditCensus) initialsSurvivors {
	for _, b := range books {
		// Each side is cleaned through ITS OWN census, exactly as the import
		// itself will clean it: the honorific rule is side-scoped, so a pre-pass
		// reading both sides through one census would decide an initials group
		// against a spelling the import never produces. The list rule runs too
		// (rowCreditsIn), so a doubled spelling the import drops is no spelling
		// of its group here either.
		for _, cr := range rowCreditsIn(b, b.authors, b.str("author"), authorCensus) {
			c.addBatch(cr.name)
		}
		for _, cr := range rowCreditsIn(b, b.narrators, b.str("narrated_by"), narratorCensus) {
			c.addBatch(cr.name)
		}
	}
	return c.decide()
}

// catalogueInitials is the initials census seeded with every committed person.
func (p *planner) catalogueInitials() *initialsCensus {
	c := newInitialsCensus()
	for slug, name := range p.people {
		c.addCatalogue(slug, name)
	}
	return c
}

// seriesRef is a book's claim to a position in a named series. name is always
// non-empty (the sourceBook invariant). seqOK reports whether seq passed
// position validation; rawSeq is the original text (for the "invalid position"
// warning). A book may carry several (Libation multi-series).
type seriesRef struct {
	name   string
	seq    string
	seqOK  bool
	rawSeq string
	// abridged is the abridgement a recording qualifier the name was cleaned of
	// stated ("(abridged)", "[gekürzt]", "(Unabridged)" - titlerule.SeriesAbridgement),
	// nil when none did. The qualifier is a statement about the RECORDING, so
	// normalizeEditionMarkers carries it there when the source stated nothing itself,
	// rather than losing it with the name it was cleaned off.
	abridged *bool
	// raw is the name as the source spelled it when CleanSeriesName changed it
	// ("Foo (abridged)" beside name "Foo"), "" otherwise. The resolution reaches a
	// series spelled by it too, after the cleaned name's candidates (tierRaw,
	// seriesresolve.go), so a catalogued recording-variant series the qualifier
	// index cannot hold (a tied derived language) is still found by its own name.
	raw string
	// target is where the claim lands, decided for the whole batch before any
	// row is planned (resolveSeriesTargets, seriesresolve.go). The zero value is
	// an unresolved or unaddressable claim, which places nothing.
	target seriesTarget
}

// makeSeriesRef builds a book's claim to a position in a named series,
// validating the raw position token through the shared rules. Every source
// builds its refs here so one spelling of a position ("1.0") can never become a
// different position from another ("1"), and it normalizes a trailing narrator
// qualifier out of the NAME (CleanSeriesName) so one serial cannot fork into a
// series per narrator.
func makeSeriesRef(name, rawSeq string) seriesRef {
	pos, ok := NormalizeSequence(rawSeq)
	name = DecodeHTMLEntities(name)
	ref := seriesRef{seq: pos, seqOK: ok, rawSeq: rawSeq}
	ref.name, ref.raw = CleanSeriesName(name)
	if a, stated := titlerule.SeriesAbridgement(name); stated {
		ref.abridged = &a
	}
	return ref
}

// sourceCredits resolves one credit list (authors or narrators). A source that
// parsed structured credits passes them in typed, and they are used verbatim
// (trimmed, credit-cleaned, empties dropped) - splitting them on commas
// would tear "Alexandre Dumas, pere" into two people. A source that only has the
// retailer's comma-joined string passes it as joined and it is split.
//
// Either way each entry keeps the roles its qualifier stated, so the two shapes
// a source can hand credits over in produce the same facts, and a doubled
// spelling of a name the same list states ("XKarnation XKarnation" beside
// "XKarnation") is dropped onto it (dropListDoubles), so every import path
// reads one person there.
func sourceCredits(typed []string, joined string, c creditCensus) []credit {
	return dropListDoubles(cleanedCredits(typed, joined, c), c.onListDouble)
}

// rowCreditsIn is one side of a row's cleaned credits as the batch pre-passes read
// them: through the list rule (sourceCredits) for every row but a LibriVox one,
// whose entries are addressed one by one and never folded (cleanedCredits).
func rowCreditsIn(b sourceBook, typed []string, joined string, c creditCensus) []credit {
	if b.lv != nil {
		return cleanedCredits(typed, joined, c)
	}
	return sourceCredits(typed, joined, c)
}

// cleanedCredits is sourceCredits without the list rule: one credit per source
// name, in the source's order, for the lists whose entries are addressed one by
// one - a LibriVox row's readers, which keep their index (rawNarratorNamesIn),
// and its authors, each an author id's (librivoxAuthorCredits).
func cleanedCredits(typed []string, joined string, c creditCensus) []credit {
	names := sourceNames(typed, joined)
	if len(names) == 0 {
		return nil
	}
	out := make([]credit, 0, len(names))
	for _, name := range names {
		cleaned, roles := creditWithRolesSided(name, c)
		out = append(out, credit{name: cleaned, roles: roles})
	}
	return out
}

// sourceNames is the raw name list a source states for one credit side, in the
// SOURCE's own spelling: the structured list when the source parsed one, else
// its comma-joined string split on commas. Either way the names are trimmed and
// empties dropped.
//
// It is the ONE place that typed-vs-joined choice is made. Both the credit
// pipeline (sourceCredits) and the batch census (creditCensusOf) read a row
// through it, so the census can never be built from a different set of names
// than the import itself reads.
func sourceNames(typed []string, joined string) []string {
	if len(typed) == 0 {
		return SplitRawNames(joined)
	}
	out := make([]string, 0, len(typed))
	for _, name := range typed {
		if n := strings.TrimSpace(name); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// workCredits turns a row's author-side credits into the work's credits list:
// one (person, role) entry per stated role, in sorted, deduplicated order.
//
// It filters to people the planner KNOWS - already on disk or created earlier
// this run - which is what makes the emitted list satisfy metacheck's
// credit-integrity rule by construction. On the create path every author has
// just been created, so nothing is dropped; on the enrichment path, which
// creates nothing, an unknown person is silently skipped rather than written as
// a dangling reference.
//
// A name that slugs away to nothing is dropped too, and that one is a FACTS
// rule rather than a referential one. personSlug substitutes the shared
// catch-all "person" record for a name written entirely in a script Slugify
// folds (Korean, Cyrillic, CJK), and writing {person: "person", role:
// "translator"} would assert that one shared record translated every such book.
// An unidentifiable person cannot be credited. No caller hands workCredits such
// a credit any more - a row's credits are split before anything reads them
// (rowAuthorCreditSplitIn), and the credit is reported as not recorded
// (unrecorded.go), or on the enrichment path, where no row lands, counted into
// the aggregate warning below (applyToWork) - so this is a guard: should one
// arrive, the drop is reported in aggregate (reportUnnamedCredits) rather than
// silently.
//
// The person keeps their ordinary membership in authors: a credit ADDS the role
// the source stated, it never replaces the credit list the identity model is
// built on.
func (p *planner) workCredits(credits []credit) []model.Credit {
	var out []model.Credit
	seen := map[model.Credit]bool{}
	for _, c := range credits {
		if len(c.roles) == 0 {
			continue
		}
		// resolveCredit, not personSlug: the person may have been created under
		// another spelling of their initials, which is a record this credit must
		// NAME rather than miss - resolving "A.B. Kovacs" straight through
		// personSlug lands on a slug nothing created, and the role credit was
		// silently dropped.
		r := p.resolveCredit(c)
		if r.fellBack {
			p.noteUnnamedCredit(c.name)
			continue
		}
		slug := r.slug
		if _, known := p.people[slug]; !known {
			continue
		}
		for _, role := range c.roles {
			entry := model.Credit{Person: slug, Role: role}
			if seen[entry] {
				continue
			}
			seen[entry] = true
			out = append(out, entry)
		}
	}
	sortCredits(out)
	return out
}

// creditSlugs resolves a credit list to person slugs, creating people as needed,
// and deduplicates BY SLUG in first-seen order. The slug is the identity, so two
// spellings of one person on the same book ("Ramon de Ocampo" and "Ramon De
// Ocampo") are one credit - listing the slug twice would emit a record whose
// narrators/authors array repeats itself.
func (p *planner) creditSlugs(names []string, warn func(string, ...any)) []string {
	return dedupeSlugs(names, func(_ int, name string) string { return p.getOrCreatePerson(name, warn) })
}

// dedupeSlugs is creditSlugs' loop over any per-credit resolver (i the name's
// index): every name resolved, each slug kept once, in first-seen order.
func dedupeSlugs(names []string, resolve func(i int, name string) string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for i, name := range names {
		slug := resolve(i, name)
		if seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}

// getOrCreatePerson returns the slug for name, creating the person record when
// it is new. The slug is the normalized identity: "B.V. Larson", "B. V. Larson"
// and "Ramón De Ocampo"/"Ramon de Ocampo" all slug the same, so they are the
// same person - the first record (existing catalog first, then batch order)
// wins and keeps its name; spelling variants never fork a numbered duplicate.
//
// The one identity Slugify cannot see is an initials group respelled across the
// separator boundary ("A.B. Kovacs" -> a-b-kovacs, "AB Kovacs" -> ab-kovacs).
// The run's pre-pass has already decided which spelling each such group resolves
// to (initials.go), and it is consulted only when the minted slug is about to
// become a NEW record: an id already in the catalogue or already created this
// run is returned untouched, so nothing on disk ever moves and nothing needs
// migrating.
//
// When the decision names a spelling that does not exist yet, the record is
// created under THAT spelling rather than the one this row happens to use.
// Otherwise the surviving name would be whichever row arrived first, which is
// the order dependence the pre-pass exists to remove.
func (p *planner) getOrCreatePerson(name string, warn func(string, ...any)) string {
	r, _ := p.getOrCreatePersonIf(name, warn, func(personResolution) bool { return true })
	return r.slug
}

// getOrCreatePersonIf resolves name and, only when keep accepts the resolution,
// acts on it as getOrCreatePerson does: it creates the record the resolution
// names, or notes the tombstone it rode. The resolution and the act are one
// call, so the act can never run on a stale answer (one resolved before
// another credit created the person), and a caller that has to look at who a
// credit names before deciding (attachRowAuthors) resolves it once. It returns
// the resolution and whether keep accepted it.
func (p *planner) getOrCreatePersonIf(name string, warn func(string, ...any), keep func(personResolution) bool) (personResolution, bool) {
	return p.getOrCreateCreditIf(credit{name: name}, warn, keep)
}

// getOrCreateCreditIf is getOrCreatePersonIf for one author-side credit: the
// resolution is the credit's (resolveCredit: its decided person when it
// carries one, a LibriVox author id's, else its name's), and a record it
// creates is created under the name that resolution gives.
func (p *planner) getOrCreateCreditIf(c credit, warn func(string, ...any), keep func(personResolution) bool) (personResolution, bool) {
	r := p.resolveCredit(c)
	if !keep(r) {
		return r, false
	}
	if r.fellBack {
		// A guard, not a path: a row's credits reach here with every name that
		// slugs to nothing already left off (rowAuthorCreditSplitIn,
		// rowNarratorSplitIn). The one credit that can still land here is a
		// LibriVox reader (whose names that split keeps) resolved by name
		// rather than by reader id: one whose own id slot is taken or retired,
		// or who carries no reader id (librivoxReaderSlug, rowNarratorSlugs),
		// whose catch-all the run's post-write validation then refuses
		// (pkg/check's checkUnslugFallback).
		warn("name %q produced an empty slug; using %q", c.name, r.slug)
	}
	if r.create {
		p.createPerson(r.slug, r.name)
	} else if r.from != r.slug {
		p.noteTombstone(model.RedirectPeople, r.from, r.slug)
	}
	return r, true
}

// personResolution is resolvePerson's answer: the slug a credit lands on, and
// whether getOrCreatePerson has to create the record there (under name) or found
// it live (reached from the slug from, which differs from slug when a tombstone
// was ridden).
type personResolution struct {
	slug     string
	create   bool
	name     string
	from     string
	fellBack bool
}

// resolvePerson is getOrCreatePerson's DECISION with none of its effects - the
// one resolution the creating path and every read-only resolver of a credit
// (rowWorkAuthorsRO, rowProductionOf, workCredits) go through, so a prediction of
// who a credit names cannot disagree with the record the create path mints.
//
// A read-only answer and the created one agree across a run: resolving a credit
// can only CREATE the very slug this function names for it, and any later credit
// reaching that slug resolves to it either way (live, or named as the one to
// create).
func (p *planner) resolvePerson(name string) personResolution {
	return p.resolvePersonIn(p.credits, name)
}

// resolveCredit is resolvePerson for one author-side credit: the person decided
// for it before planning when there is one (credit.person, a LibriVox author
// credit), resolved as resolvePerson resolves a name (live, or to be created
// under the decided name), else its name's resolution.
func (p *planner) resolveCredit(c credit) personResolution {
	return p.resolveCreditIn(p.credits, c)
}

// resolveCreditIn is resolveCredit under an explicit batch context.
func (p *planner) resolveCreditIn(ctx creditContext, c credit) personResolution {
	if c.person == nil {
		return p.resolvePersonIn(ctx, c.name)
	}
	if live, ok := p.livePerson(c.person.slug); ok {
		return personResolution{slug: live, from: c.person.from}
	}
	return personResolution{slug: c.person.slug, create: true, name: c.person.name}
}

// resolvePersonIn is resolvePerson under an explicit batch context (its initials
// decision).
func (p *planner) resolvePersonIn(ctx creditContext, name string) personResolution {
	slug, fellBack := personSlug(name)
	// livePerson also follows a retired slug to its survivor (tombstone.go): the
	// person is never re-created at the address a merge took them off.
	from := slug
	live, ok := p.livePerson(from)
	if !ok {
		survivor, merges := initialsMerge(ctx.initials, name, slug, fellBack)
		// A review speaks above the initials rule: two people it told apart stay
		// two, however alike their initials are spelled.
		if !merges || p.apart.Has(slug, survivor.slug) {
			return personResolution{slug: slug, create: true, name: name, fellBack: fellBack}
		}
		from = survivor.slug
		if live, ok = p.livePerson(from); !ok {
			return personResolution{slug: survivor.slug, create: true, name: survivor.name, fellBack: fellBack}
		}
	}
	return personResolution{slug: live, from: from, fellBack: fellBack}
}

// createPerson emits a new person record. The caller has already established
// that slug is free.
// The record carries a kind only when the NAME decides one (PersonKindFor): the
// canonical synthetic-voice record, and nothing else. Every other kind is a
// human classification made through the correct-data form, never an inference.
func (p *planner) createPerson(slug, name string) string {
	p.people[slug] = name
	p.putNewEntry(pack.FamilyPeople, slug, OutPerson{
		ID: slug, Name: name, Kind: PersonKindFor(name), License: licenseCC0, Sources: []OutSource{p.curSource},
	})
	p.summary.NewPeople++
	return slug
}

// personSlug derives a credit name's person identity, substituting the shared
// catch-all record when the name slugs away to nothing (a name in a script that
// folds entirely). fellBack reports that substitution so a caller that CREATES
// the record can warn about it, while a caller that only MATCHES
// (rowWorkAuthorsRO)
// stays silent. Both go through here so a name resolves to one identity
// everywhere.
//
// The rule itself is model.PersonSlug: pkg/check verifies committed ids against
// it (checkPersonSlug) and cannot import this package, so the minting and the
// checking share one definition rather than two that can drift.
func personSlug(name string) (slug string, fellBack bool) { return model.PersonSlug(name) }

// seriesClaim is a book's claim to a position in an already-known series.
type seriesClaim struct {
	ss *seriesState
	// pos is where the row puts its volume - the source's position and the
	// title's (rowPosition); a work placed at the title's is the same volume only
	// when the title is corroborated (holds).
	pos rowPosition
	// prod is what the row states about its production, which titleCorroborated
	// reads.
	prod *rowProduction
	// name is the series name the ROW states. It usually equals ss.name up to case,
	// but not after a tombstone ride (seriesCandidates): a retired base joins a survivor
	// whose name is a different spelling, and the position probe must be composed
	// from the spelling the serial pre-pass mints with, which is the row's.
	name string
	// ref is the row's own claim, kept so forTitle can read its position against
	// another title.
	ref seriesRef
}

// compatible reports whether merging the book into work ws is consistent with
// its series claim. No claim, a work that has neither taken nor claimed a
// position in the series, or the same position all merge; the same series at a
// DIFFERENT position means ws is a different volume that merely shares the
// title.
//
// It reads claimed as well as members because the two answer different
// questions. members is where the work ENDED UP, and a placement can be dropped
// (its position was already taken by a sibling edition) - which left the work
// looking absent from the series and made every later volume compatible with
// it. claimed is what the work ASKED for, which is the fact this test needs.
//
// One narrow exception (renumbers): a claim cleaned of a RECORDING qualifier
// (seriesRef.raw) may state the variant listing's own number for an in-between
// volume the series LISTS at another fraction of the same whole volume ("The
// Stormlight Archive [Dramatized Adaptation]" numbers Edgedancer 2.8, the series
// 2.5). Refusing the merge there minted a second work for a book the series lists.
// It is deliberately no wider: a narrator credit or an abridgement numbers a serial
// exactly as the plain listing does, so a qualified claim at another WHOLE volume is
// another volume (a serial sharing one short title would otherwise file volume 3 as
// a recording of volume 2), and a work that only CLAIMED a slot is not exempt (the
// merge would then place it at the variant's number). places, the positive half, is
// unchanged: silence still confirms nothing.
func (c *seriesClaim) compatible(ws *workState) bool {
	if c == nil {
		return true
	}
	if existing, in := c.ss.members[ws.slug]; in {
		return c.holds(ws, existing) || c.renumbers(existing)
	}
	if wanted, asked := c.ss.claimed[ws.slug]; asked {
		return c.holds(ws, wanted)
	}
	return true
}

// renumbers reports whether the row's source position can be a recording-variant
// listing's renumbering of listed, the slot the series holds the work at: the claim's
// name was cleaned of a recording qualifier, and both positions are single
// in-between volumes of the same whole volume (betweenSameVolumes).
func (c *seriesClaim) renumbers(listed string) bool {
	return c.ref.raw != "" && betweenSameVolumes(listed, c.pos.source)
}

// betweenSameVolumes reports whether a and b are both single, non-whole positions
// between the same two whole volumes ("2.5" and "2.8"). A whole volume, an omnibus
// range or a position the grammar rejects never is.
func betweenSameVolumes(a, b string) bool {
	sa, oka := PositionSpan(a)
	sb, okb := PositionSpan(b)
	if !oka || !okb || sa[0] != sa[1] || sb[0] != sb[1] {
		return false
	}
	x, y := sa[0], sb[0]
	return x != math.Trunc(x) && y != math.Trunc(y) && math.Floor(x) == math.Floor(y)
}

// holds reports whether ws recorded at pos is at the row's position: the
// source's outright, the title's only when titleCorroborated.
func (c *seriesClaim) holds(ws *workState, pos string) bool {
	return c.pos.names(pos, func() bool { return titleCorroborated(ws, c.prod) })
}

// newSeriesClaim is row r's claim on the known series ss, with the row's work
// title (which the title arm is read from) and its production (which that arm is
// corroborated by) - the one constructor, so no claim can be built without them.
func newSeriesClaim(ss *seriesState, r seriesRef, title string, prod *rowProduction) *seriesClaim {
	return &seriesClaim{ss: ss, pos: rowPositionOf(r, title), prod: prod, name: r.name, ref: r}
}

// forTitle is the same claim with its title arm read off another title - the
// FULL title, when resolveWork walks it. nil stays nil.
func (c *seriesClaim) forTitle(title string) *seriesClaim {
	if c == nil {
		return nil
	}
	return newSeriesClaim(c.ss, c.ref, title, c.prod)
}

// places is compatible's POSITIVE half: it reports whether the series says ws
// sits at exactly the position this row claims, rather than merely failing to
// contradict it. It reads the same two maps for the same reasons, and differs
// only in what it makes of silence: a work the series has never heard of is
// compatible with every row but placed by none.
//
// That distinction is what lets a suffixed slug be a merge target at all. A
// work stored as "<title>-book-3" is either volume 3 of the row's serial or an
// unrelated book whose TITLE ends "Book 3" (258 of them are in the tree), and
// the series record is the only thing that can tell them apart.
func (c *seriesClaim) places(ws *workState) bool {
	if c == nil {
		return false
	}
	if existing, in := c.ss.members[ws.slug]; in {
		return c.holds(ws, existing)
	}
	wanted, asked := c.ss.claimed[ws.slug]
	return asked && c.holds(ws, wanted)
}

// position reduces the claim to the (series, position) pair the suffix formulas
// need. The series NAME is the row's spelling, which is what the serial pre-pass
// (serialPositionSuffixes) mints a series-scoped suffix from, so the probe lands
// where the pre-pass mints. Without a tombstone ride it slugifies exactly as the
// catalogued name does (seriesCandidates matched the two case-insensitively); through
// one, the catalogued name is the SURVIVOR's other spelling and would probe a
// slug no pre-pass ever minted.
func (c *seriesClaim) position() positionClaim {
	if c == nil {
		return positionClaim{}
	}
	name := c.name
	if name == "" {
		name = c.ss.name
	}
	// The SOURCE position, which is what the serial pre-pass mints from.
	return positionClaim{series: name, pos: c.pos.source}
}

// workFacts are the facts a row contributes ONLY to a work it creates (or to a
// work this run created): the raw genre claims and the row's source credits.
// Both travel RAW and are resolved at the point of storage, at most ONCE per row
// (mappedGenres, workCredits), so a row that merges into an existing work pays
// for neither and the row that creates a work, which mergeCreatedWorkFacts sees
// too, neither maps its genres twice nor reports an unnamed credit twice. They
// travel as one value so the full-title retry below carries them through
// unchanged, and so adding a creation-only fact is one field rather than one
// more parameter on every hop.
type workFacts struct {
	genres  []genreClaim
	credits []credit

	mapped, resolved bool
	mappedSet        []string
	resolvedCredits  []model.Credit
}

// mappedGenres is the row's genre claims mapped onto the vocabulary, once.
func (f *workFacts) mappedGenres(p *planner) []string {
	if !f.mapped {
		f.mapped, f.mappedSet = true, p.genres.mapGenres(f.genres, p.unmappedGenres)
	}
	return f.mappedSet
}

// workCredits is the row's role credits resolved to people, once.
func (f *workFacts) workCredits(p *planner) []model.Credit {
	if !f.resolved {
		f.resolved, f.resolvedCredits = true, p.workCredits(f.credits)
	}
	return f.resolvedCredits
}

// getOrCreateWork acts on the decision resolveWork made for a row: it merges the
// row into the existing work the walk found, or creates the work on the walk's
// chain. facts are the creation-only facts (genres, credits); they are stored only
// on the branch that creates a work, which is the only place they can be stored.
// WHICH work a row belongs to, and why, is resolveWork's to say.
//
// It is also the ONE place a row's author-side people are created, which is why
// the caller hands it the row's raw credits (facts.credits) and never a resolved
// author set: a row creating its work mints every author (rowWorkAuthors), and
// a row merging into the work the walk found creates only the people that work
// credits, returning the rest as unrecorded credits (attachRowAuthors). A person
// created before the decision would be an orphan whenever the row merges into a
// work that does not name them (meta#2760). asin keys those credits for a
// non-LibriVox row.
func (p *planner) getOrCreateWork(walk workWalk, b sourceBook, asin, lang string, facts *workFacts, warn func(string, ...any)) (*workState, []UnrecordedCredit) {
	var authors workAuthors
	var unrecorded []UnrecordedCredit
	if walk.ws != nil {
		unrecorded = p.attachRowAuthors(b, asin, walk.ws, facts.credits, warn)
	} else {
		authors = p.rowWorkAuthors(facts.credits, warn)
	}
	ws := p.mergeOrCreate(walk, authors, lang, facts, warn)
	// Said after the decision so it names the slug the row actually landed on,
	// not the fallback base the chain composed for the unslugifiable title.
	if ws != nil && walk.untitled != "" {
		warn("title %q produced an empty slug; using %q", walk.untitled, ws.slug)
	}
	return ws, unrecorded
}

func (p *planner) mergeOrCreate(walk workWalk, authors workAuthors, lang string, facts *workFacts, warn func(string, ...any)) *workState {
	if ws := walk.ws; ws != nil {
		if walk.via != "" {
			p.noteTombstone(model.RedirectWorks, walk.via, ws.slug)
		}
		return ws
	}

	// Nothing answered: create on the chain resolveWork chose - the row's own
	// title's, or the full title's when the series claim blocked the short one
	// (then the work is also TITLED by the full title).
	title, base, slug := walk.title, walk.chain.base, walk.free
	if slug == "" {
		// Unreachable in practice: 50 numeric candidates never all collide.
		return nil
	}
	survivor, retired := p.redirects.Survivor(model.RedirectWorks, base)
	_, survivorHeld := p.works[survivor]
	switch {
	case model.IsReservedSlug(base):
		warn("work slug %q is reserved for an API route; using %q for %q", base, slug, title)
	case slug != base && retired && survivorHeld:
		warn("work slug %q is retired onto %q, which this row does not match; using %q for %q",
			base, survivor, slug, title)
	case slug != base && retired:
		warn("work slug %q is retired onto %q, which the catalogue does not hold; using %q for %q",
			base, survivor, slug, title)
	case slug != base:
		warn("work slug %q taken by a different book; using %q for %q", base, slug, title)
	}
	// The work's genre set is THIS run's from here on: a union of its rows', or
	// for a bulk-mirror create run the recording vote (genrevote.go), which
	// mergeCreatedWorkFacts feeds as rows land on its recordings.
	ws := &workState{
		slug: slug, title: title, authors: authors.set(), all: authors.allSet(), lang: lang,
		posSuffixed: walk.chain.suffixed, recs: map[string]*recInfo{},
		runGenresOwned: true, runGenres: facts.mappedGenres(p),
	}
	if p.votesGenres() {
		ws.runRecGenres = map[string][]string{}
	}
	p.works[slug] = ws
	p.indexLibrivoxWork(ws)
	// added_at is stamped here and only here for a work: this is the branch that
	// CREATES one. A merge onto an existing work, and every enrichment backfill,
	// leave the field as they found it.
	//
	// putNewEntry, not putEntry: p.works comes from a best-effort catalogue load,
	// so a work the loader could not decode looks free here, and a plain upsert
	// would replace its whole composite entry - every recording included.
	credits := facts.workCredits(p)
	p.putNewEntry(pack.FamilyWorks, slug, outWork{
		ID: slug, Title: title, Authors: authors.all, Language: lang,
		Credits: credits,
		Genres:  ws.runGenres,
		AddedAt: p.importDate,
		License: licenseCC0, Sources: []OutSource{p.curSource},
	})
	p.summary.NewWorks++
	p.summary.Credits += len(credits)
	p.recordRunCredits(slug, credits)
	return ws
}

// mergeCreatedWorkFacts is the create path's half of the in-run merge, and its
// ONE genre accretion point: a row that landed on recording rec of a work THIS
// RUN created contributes the (person, role) pairs the work does not carry yet,
// and its genres - unioned in, or for a vote-governed work (runRecGenres, a
// bulk-mirror create run) added to rec's set, the work's set becoming the
// recording vote (genrevote.go). Credits are never removed.
//
// Both questions are answered from what the run already holds in memory
// (runCredits, workState.runGenres), so it is a no-op - and costs no store read -
// for a work loaded from disk, for the row that created the work (its facts are
// already the work's, and workFacts resolves each fact once), and for a row that
// adds nothing, which is the overwhelming majority of rows. A row that does
// change something is written with one read and one put, and stamps its
// provenance on the work, because the work now records a fact that came from
// it. (A store read that fails is fatal to the whole run, so the tracked state
// having moved ahead of the record is never observable.)
func (p *planner) mergeCreatedWorkFacts(ws *workState, rec string, facts *workFacts) {
	if ws == nil {
		return
	}
	var credits []model.Credit
	added := 0
	if _, touched := p.runCredits[ws.slug]; touched {
		credits, added = p.addRunCredits(ws.slug, facts.workCredits(p))
	}
	genres := p.runGenresAfter(ws, rec, facts)
	if added == 0 && genres == nil {
		return
	}
	raw := p.workEntryRaw(ws.slug)
	if raw == nil {
		return
	}
	if added > 0 {
		raw["credits"] = credits
		p.summary.Credits += added
	}
	if genres != nil {
		ws.runGenres = genres
		raw["genres"] = genres
	}
	p.stampSource(raw)
	p.putWorkEntry(ws.slug, raw)
}

// runGenresAfter is the run-owned work's genre set once this row's genres are
// counted, or nil when it does not change (accrueRunGenres).
func (p *planner) runGenresAfter(ws *workState, rec string, facts *workFacts) []string {
	if !ws.runGenresOwned || len(facts.genres) == 0 {
		return nil
	}
	return p.accrueRunGenres(ws, rec, facts.mappedGenres(p))
}

// accrueRunGenres is THE in-run genre accretion rule, shared by the create path
// (runGenresAfter) and enrichment's fill (applyWorkGenres): a row's mapped
// genres, landed on recording rec of a work whose set THIS run owns, give the
// work's new set - the union, or for a vote-governed work (runRecGenres, a
// mirror-derived set) the vote over its recordings (the union of them when no
// genre reaches two votes, which keeps the outcome independent of row order).
// nil when the set does not change.
func (p *planner) accrueRunGenres(ws *workState, rec string, mapped []string) []string {
	var next []string
	if ws.runRecGenres == nil {
		next = UnionGenres(ws.runGenres, mapped)
	} else {
		// A row that landed on no recording is still evidence about the work (the
		// row that created it may have seeded runGenres this way), so it casts a
		// vote of its own.
		if rec == "" {
			ws.unlandedGenres = append(ws.unlandedGenres, mapped)
		} else {
			ws.runRecGenres[rec] = UnionGenres(ws.runRecGenres[rec], mapped)
		}
		next, _ = VoteGenres(append(slices.Collect(maps.Values(ws.runRecGenres)), ws.unlandedGenres...))
	}
	if slices.Equal(next, ws.runGenres) {
		return nil
	}
	return next
}

// unionRawGenres unions add into raw's genre set (UnionGenres, so it stays
// sorted and duplicate-free, and nothing is ever removed), and returns the new
// set, or nil when nothing was added.
func unionRawGenres(raw map[string]any, add []string) []string {
	var cur []string
	arr, _ := raw["genres"].([]any)
	for _, g := range arr {
		if s, ok := g.(string); ok {
			cur = append(cur, s)
		}
	}
	out := UnionGenres(cur, add)
	if len(out) == len(cur) {
		return nil
	}
	raw["genres"] = out
	return out
}

// workWalk is one walk of a title's candidate chain: the existing work it would
// merge into (ws, found at candidate hit, through the retired candidate via when
// that is non-empty), the first slug a new work could be created at (free, "" when
// none), and whether a same-author candidate was ruled out by the row's series
// claim (blocked). untitled is the row's title when it slugged to nothing, for the
// warning only the creating caller can give.
type workWalk struct {
	title    string
	chain    workChain
	hit      workCandidate
	ws       *workState
	via      string
	free     string
	blocked  bool
	untitled string
}

// walkWorkChain walks a title's candidate chain and grades every candidate
// against the row. It only READS p.works: deciding and creating are the caller's.
//
// The walk grades every candidate rather than taking the first that answers:
// two candidates can both reduce to the row's identity set (the-iliad and
// the-iliad-robert-fitzgerald both reduce to Homer) and only the whole credit
// list says which of the two the row is.
//
// Three tests can rule a candidate out even when its authors answer:
//
//   - the LANGUAGE test. A work is language-scoped, so a translation may not
//     merge into its original however identical their credits are
//     (langCompatible).
//   - the SERIES CLAIM test. A same-author work the row's series claim places at
//     a DIFFERENT position is a different volume sharing the title
//     (seriesClaim.compatible); the walk reports it as blocked.
//   - the SUFFIXED-SLUG test. A candidate carrying a serial-position tail - the
//     row's own suffixed base, or a position probe - is a merge target only when
//     something says its "book-<position>" tail means what it says: THIS run
//     created the work on the suffixed path (workState.posSuffixed), or the row's
//     series claim PLACES that work at exactly the position it claims
//     (seriesClaim.places). A work whose slug looks like "<something>-book-3"
//     because its TITLE ends that way is not volume 3 of the row's serial, and
//     neither test can reach it.
//
// A CUT candidate (workCandidate.shortened) is a hit only when the work there
// carries the walked title WHOLE (titlerule.CompareKeyWhole). The slug cap cuts a
// long retail title's TAIL, which is exactly where "..., Book 3)" and "..., Book
// 4)" differ, so two volumes by one author meet on one cut slug; a cut hit whose
// titles differ is some other book, and the walk steps past it like any occupied
// slug - a lower-ranked candidate can still answer, and a row nothing answers
// creates. On every walk: the create path's, the blocked retry, the full-title
// merge and the recordings-only matcher.
//
// A RETIRED candidate is judged as its survivor (workAt, tombstone.go): the row
// merges into it on exactly the rules a live record there would get, and
// otherwise the candidate is occupied and the walk steps past it - nothing is
// ever created at a tombstoned slug.
func (p *planner) walkWorkChain(title string, chain workChain, authors workAuthors, lang string, claim *seriesClaim) workWalk {
	w := workWalk{title: title, chain: chain}
	bestKind := matchNone
	wholeKey := "" // the walked title's CompareKeyWhole, computed on the first cut hit
	for i := 0; ; i++ {
		cand, ok := chain.at(i)
		if !ok {
			break
		}
		ws, via := p.workAt(cand.slug)
		if ws == nil {
			if via == "" && chain.takeFree(i, cand, &w.free) { // free: neither live nor retired
				break
			}
			continue
		}
		if cand.shortened {
			if wholeKey == "" {
				wholeKey = titlerule.CompareKeyWhole(title)
			}
			if titlerule.CompareKeyWhole(ws.title) != wholeKey {
				continue
			}
		}
		kind := matchWork(ws, authors)
		if kind == matchNone || !langCompatible(ws.lang, lang) {
			continue
		}
		if (chain.suffixed || cand.posSuffixed) && !ws.posSuffixed && !claim.places(ws) {
			continue
		}
		if !claim.compatible(ws) {
			w.blocked = true
			continue
		}
		if kind > bestKind {
			bestKind, w.hit, w.ws, w.via = kind, cand, ws, via
		}
		if bestKind == matchExact {
			break
		}
	}
	return w
}

// resolveWork is THE answer to "which existing work does this row belong to, and
// if none, on which chain is its work created" - read-only, so the create path and
// the duplicate-identity guard ask the one question the same way.
//
// That is the guard/create agreement, and it rests on two things: both call this
// function (the guard to learn whether the row would create a work, addBook to
// act), and both hand it the row's authors resolved the same way (resolvePerson,
// which getOrCreatePerson acts on and rowWorkAuthorsRO reads). addBook does not
// reuse the guard's walk: it resolves again, on the same read-only author set,
// and every row of every source mints its people only afterwards, inside
// getOrCreateWork (an attach creates only the people its work credits,
// meta#2760). That rests on resolvePerson's own guarantee that the read-only and
// the created resolution name one slug.
//
// The row's resolved title is walked first; that is where the overwhelming
// majority of works are. When it holds no match, the FULL title's chain is walked
// too, in one of two roles:
//
//   - as the CREATE chain, when the series claim BLOCKED a same-author candidate
//     on the short chain (a different volume that merely shares the short
//     title): the long-standing full-title retry.
//   - otherwise as a MERGE TARGET only (mergeOnlyWalk): a user-library export
//     titles a work by its short title ("Nightfall") where the bulk mirror
//     created the same production under its full retailer title ("Nightfall - A
//     Fantasy Adventure (Dragon Centurion, Book 4)"), and the short chain cannot
//     see that work. A miss leaves the row on its own title's chain; nothing is
//     ever created at a full-title slug by this role.
//
// Neither fires under a posSuffix, and that is structural rather than an
// omission: a row only carries a suffix when resolveWorkTitles left its resolved
// title equal to its full title (a suffix is minted precisely for the rows the
// full-title fallback could not separate), so the precondition - a full title
// that differs - can never hold. It is skipped explicitly so that reading the
// code says so.
func (p *planner) resolveWork(title, fullTitle string, qualifiedTitles []string, posSuffix string, authors workAuthors, lang string, claim *seriesClaim) workWalk {
	w := p.resolveWorkTitle(title, fullTitle, posSuffix, authors, lang, claim)
	if w.ws != nil || posSuffix != "" {
		return w
	}
	// The QUALIFIED titles, as merge targets only: a work catalogued under a
	// qualified title with no plain twin ("Lonely Book: International Edition") sits
	// on that title's chain, which the cleaned title no longer walks. Nothing is
	// created there - a miss leaves the row on the chain resolved above. The row's
	// own pre-qualifier title first, then every catalogued title that cleans to
	// exactly the row's (qualifiedCatalogueWalk). A qualified title walked is the
	// qualified form of one this row is walked under: a row of a same-titled serial was
	// moved off its short title (resolveWorkTitles) because that title cannot say which
	// volume it is, and that holds of the short title with a qualifier on it too.
	for _, q := range qualifiedTitles {
		if c := cleanWorkTitle(q); q == fullTitle || (c != title && c != fullTitle) {
			continue
		}
		if qw, ok := p.mergeOnlyWalk(q, slugOfTitle(q), authors, lang, claim.forTitle(q)); ok {
			return qw
		}
	}
	if qw, ok := p.qualifiedCatalogueWalk(title, qualifiedTitles, authors, lang, claim); ok {
		return qw
	}
	// A non-Latin title's LibriVox work at `librivox-<id>`, which no slug
	// chain reaches (librivoxmatch.go rule 4), as a merge target only.
	if sw, ok := p.librivoxScriptWalk(title, authors, lang, claim); ok {
		return sw
	}
	return w
}

// qualifiedCatalogueTitles are the stored titles of the catalogued works whose OWN
// title cleans to exactly title (cleanWorkTitle, the same rule, not merely the same
// key), sorted and distinct - what reaches "Jesus Listens (Narrated by Bill
// Russell)" from a row naming another narrator, whose qualified title spells a
// different slug.
func (p *planner) qualifiedCatalogueTitles(title string) []string {
	if p.qualifiedByClean == nil {
		idx := map[string][]string{}
		for _, ws := range p.works {
			if c := cleanWorkTitle(ws.title); c != ws.title {
				idx[c] = append(idx[c], ws.title)
			}
		}
		for c, ts := range idx {
			slices.Sort(ts)
			idx[c] = slices.Compact(ts)
		}
		p.qualifiedByClean = idx
	}
	return p.qualifiedByClean[title]
}

// qualifiedCatalogueWalk walks, as merge targets only, the chain of every catalogued
// title that cleans to title (skipping skip, the titles already walked), and reports a
// walk only when exactly ONE work clears the full walk (authors, language, series
// claim): several matching works decide nothing - the duplicate guard's own
// ambiguity rule, which is likewise asked of the works that MATCH, not of every work
// a title names - so the row falls through to the guard as before.
func (p *planner) qualifiedCatalogueWalk(title string, skip []string, authors workAuthors, lang string, claim *seriesClaim) (workWalk, bool) {
	var found workWalk
	for _, q := range p.qualifiedCatalogueTitles(title) {
		if slices.Contains(skip, q) {
			continue
		}
		qw, ok := p.mergeOnlyWalk(q, slugOfTitle(q), authors, lang, claim.forTitle(q))
		if !ok {
			continue
		}
		if found.ws != nil && found.ws != qw.ws {
			return workWalk{}, false
		}
		found = qw
	}
	return found, found.ws != nil
}

// resolveWorkTitle is resolveWork over the row's own and full titles.
func (p *planner) resolveWorkTitle(title, fullTitle, posSuffix string, authors workAuthors, lang string, claim *seriesClaim) workWalk {
	ts := slugOfTitle(title)
	short := p.walkWorkChain(title, newWorkChain(ts, posSuffix, authors, claim.position()), authors, lang, claim)
	if ts.fellBack {
		// Only the short walk can be on the "untitled" fallback, so only it
		// carries the warning; a full-title walk is on a real slug.
		short.untitled = title
	}
	if short.ws != nil || posSuffix != "" || fullTitle == title {
		return short
	}
	fs := slugOfTitle(fullTitle)
	if fs.fellBack || fs.slug == short.chain.base {
		return short
	}
	// A walk of the FULL title is judged by a claim read off the full title, so
	// the title arm (rowPositionOf) sees the volume the full title states: a row
	// titled "Towerbound" / "Towerbound, Book 6" at the retailer's position 8 is
	// volume 6, which only the full title says.
	fullClaim := claim.forTitle(fullTitle)
	if short.blocked {
		return p.walkWorkChain(fullTitle, newWorkChain(fs, "", authors, fullClaim.position()), authors, lang, fullClaim)
	}
	if long, ok := p.mergeOnlyWalk(fullTitle, fs, authors, lang, fullClaim); ok {
		return long
	}
	return short
}

// mergeOnlyWalk walks a title's chain as a place to LOOK, never to create: the
// full-title merge (resolveWork) and every title candidate of the recordings-only
// matcher (resolveExistingWork) go through it. It reports a walk only when the
// walk found a work.
//
// The hit must clear every test walkWorkChain applies. Beyond those it is
// narrower than a create walk in two ways:
//
//   - NO POSITION PROBES. A place to look is looked for under its own title;
//     probing the serial pre-pass's "<title>-book-<n>" slugs on top of a title
//     that already spells its volume addresses "...-book-4-book-4" shapes nothing
//     ever created.
//   - ONLY WHEN THE BARE SLUG IS OCCUPIED (bareSlugOccupied). A work sits on a
//     suffixed candidate only because the bare one was taken when it was
//     created, so a free bare slug means the chain holds nothing - and the gate
//     keeps the walk off the overwhelming majority of titles, which name nothing
//     we hold.
//
// A cut slug is judged as on every walk: a hit there counts only when the work
// carries the walked title whole (walkWorkChain).
//
// It notes no tombstone ride: it is asked read-only (the guard asks resolveWork
// without importing the row), so the ride is recorded by whoever acts on the walk.
func (p *planner) mergeOnlyWalk(title string, ts titleSlug, authors workAuthors, lang string, claim *seriesClaim) (workWalk, bool) {
	if ts.fellBack || !p.bareSlugOccupied(ts.slug) {
		return workWalk{}, false
	}
	w := p.walkWorkChain(title, newWorkChain(ts, "", authors, positionClaim{}), authors, lang, claim)
	return w, w.ws != nil
}

// bareSlugOccupied reports whether a title's bare slug is taken - by a live work,
// by a tombstone, or by being an API route literal nothing may be created at (the
// work then sits on the author-suffixed candidate while the bare slug stays
// free). It is mergeOnlyWalk's gate and the recordings-only matcher's cheap
// pre-check before it resolves a row's credits.
func (p *planner) bareSlugOccupied(slug string) bool {
	ws, via := p.workAt(slug)
	return ws != nil || via != "" || model.IsReservedSlug(slug)
}

// seriesFor is the series a claim resolved to (seriesRef.target) when it already
// exists - catalogued, or created earlier this run - and nil otherwise. It never
// creates; getOrCreateSeries does.
func (p *planner) seriesFor(r seriesRef) *seriesState {
	if r.target.slug == "" {
		return nil
	}
	return p.series[r.target.slug]
}

// resolveSeriesTargets decides, before any row is planned, which series every
// series claim of the batch lands in (seriesresolve.go), and records it on the
// claim. It reads the CATALOGUE's evidence plus a census of the batch's own rows
// - never a placement the run has made - so no row's series depends on the order
// the rows arrive in. Every later reader of a claim (the claim the duplicate
// guard reads, the serial guard's keys, placement, enrichment) reads that one
// answer, so one row can never key a series name to two slugs.
func (p *planner) resolveSeriesTargets(books []sourceBook) {
	defer func() { p.catalog = nil }()
	claims, where := p.batchClaims(books)
	if len(claims) == 0 {
		return
	}
	for k, t := range resolveSeriesClaims(p.seriesCatalogue(), claims) {
		books[where[k].book].series[where[k].ref].target = t
	}
}

// claimAt locates a batch claim: the book and the series ref it came from.
type claimAt struct{ book, ref int }

// batchClaims is every series claim of a batch as the resolution reads it,
// parallel to where each came from. It is the one construction the import's
// pre-pass and libex-select's batch re-check share, so the two judge one batch
// by the same evidence. It also caches every row's cleaned author credits
// (rowAuthorCredits) for the planning that follows: the censuses they read are
// fixed by now.
func (p *planner) batchClaims(books []sourceBook) ([]nameClaim, []claimAt) {
	return p.batchClaimsIn(p.credits, books)
}

// batchClaimsIn is batchClaims under an explicit batch context.
func (p *planner) batchClaimsIn(ctx creditContext, books []sourceBook) ([]nameClaim, []claimAt) {
	var claims []nameClaim
	var where []claimAt
	for i := range books {
		b := &books[i]
		cacheAuthorCredits(ctx, b)
		if len(b.series) == 0 {
			continue
		}
		asin := NormalizeASIN(b.str("asin"))
		// The row's language as the create path maps it: a word the importer
		// does not know is an unknown language, which the resolution never judges.
		lang, _ := b.language()
		row := SeriesRowFor(creditNamesOf(b.authorCredits), []string{b.str("title"), b.str("title_short")}, b.str("publisher"), lang,
			func(name string) string { return p.resolvePersonIn(ctx, name).slug })
		row.keepApart(p.apart)
		places, work := p.claimPlacesIn(ctx, *b, asin)
		// A claim with no usable position is placed only if a lookup later fills
		// one, so claimsOf does not count it on as evidence.
		for j, c := range claimsOf(b.series, row, asin, places, work) {
			claims = append(claims, c)
			where = append(where, claimAt{i, j})
		}
	}
	return claims, where
}

// seriesAuthorIndex is the catalogue's series evidence, built on first use.
func (p *planner) seriesAuthorIndex() *SeriesAuthorIndex {
	if p.seriesIndex == nil && p.catalog != nil {
		p.seriesIndex = newSeriesAuthorIndex(p.catalog, p.people, p.apart)
	}
	return p.seriesIndex
}

// seriesCatalogue is the planner's series as the resolution reads them: the
// names, the tombstone table and each series' catalogue evidence.
func (p *planner) seriesCatalogue() seriesCatalogue {
	stored := func(slug string) (string, bool) {
		ss, exists := p.series[slug]
		if !exists {
			return "", false
		}
		return ss.name, true
	}
	return p.seriesAuthorIndex().catalogue(stored, p.redirects)
}

// claimPlaces reports whether a row's series claims will place a member this
// run, which is what makes them evidence for the batch, and names the book when
// the catalogue already holds it ("" lets claimsOf read it off the row). A create
// row is written only if it survives addBook's admission tests - an ASIN (or a
// store page) the catalogue already holds, a language the schema does not know, no narrator
// on a released row (missingNarratorIn), no
// author (or no individual one once the names that slug to nothing are left
// off, unsluggableLeftNoAuthor), no title - and those are asked here, before
// anything is planned; an enrichment row places only the work its ASIN matched,
// and the recordings-only pass places nothing. The one drop this cannot foresee
// (the duplicate-identity guard, which reads the resolved claim) can leave a
// founded series unwritten, and settleNewSeriesSlugs closes the gap that would
// leave in the chain.
func (p *planner) claimPlacesIn(ctx creditContext, b sourceBook, asin string) (places bool, work string) {
	switch p.mode {
	case ModeCreate:
		// A held ASIN, or a store row's held page (dedupeByStoreLink), is a skip.
		if asin != "" && p.asins[asin] || b.store != nil && p.hasStoreLink(b.store.url) {
			return false, ""
		}
		lang, ok := b.language()
		if !ok || p.missingNarratorIn(ctx, b) || len(b.authorCredits) == 0 ||
			p.unsluggableLeftNoAuthor(b.authorCredits, b.unslugAuthors) {
			return false, ""
		}
		title := firstNonEmpty(b.str("title_short"), b.str("title"))
		if title == "" {
			return false, ""
		}
		return true, p.rowWorkKeyIn(ctx, b, title, lang)
	case ModeEnrich:
		if asin == "" || !p.asins[asin] {
			return false, ""
		}
		if loc, ok := p.asinLoc[asin]; ok {
			return true, loc.Work
		}
		return true, ""
	default:
		return false, ""
	}
}

// rowWorkKey is the book a create row is for, as the series evidence counts it:
// the catalogued work the row merges into when the create path's own resolution
// (resolveWork, asked read-only and without a series claim) finds one - which is
// how the catalogue's evidence names that member - else the row's cleaned work
// title (cleanWorkTitle, the title the create path resolves by) and its
// identity authors, which a title's per-region sibling rows share.
func (p *planner) rowWorkKeyIn(ctx creditContext, b sourceBook, title, lang string) string {
	title = cleanWorkTitle(title)
	authors := p.rowWorkAuthorsROIn(ctx, b.authorCredits)
	if walk := p.resolveWork(title, cleanWorkTitle(b.str("title")), b.qualifiedTitles, "", authors, lang, nil); walk.ws != nil {
		return walk.ws.slug
	}
	ids := slices.Clone(authors.identity)
	sort.Strings(ids)
	return "row:" + Slugify(title) + "\x00" + strings.Join(ids, ",")
}

// addRecording builds and emits the recording for a book under work ws. When an
// identical recording (same narrator set) already exists, a re-release ASIN on
// this entry is merged into it (runtime-guarded) rather than dropped or minted
// as a sibling work; a genuinely different production (both runtimes known and
// diverging beyond 10 percent) becomes a distinct recording under the same work.
//
// It is the single owner of the global ASIN registry for what it writes: asin is
// registered (p.asins) whenever it ends up on a recording - newly attached,
// merged, or already there - and never when the region check rejected it, so a
// later, well-formed row for the same book does not dedupe against an ASIN that
// is nowhere in the tree. The outcome says what it did (recOutcome).
//
// title is the row's work title, the one placement arbitrates a stated volume
// against (rowPositionOf), so the serial guard reads the row's position as
// placement does.
func (p *planner) addRecording(ws *workState, b sourceBook, title, asin, lang string, narratorSlugs []string, warn func(string, ...any)) recOutcome {
	p.landedRec = ""
	// A PREORDER whose listing names no narrator yet arrives with none
	// (admitRecordingFacts, preorder.go) and is minted "unknown-narrator-<year>",
	// an id it keeps when its narrators are filled later. An empty first slug is
	// defensive only: personSlug substitutes "person" for an unslugifiable name.
	// Checked before the year so the guard cannot produce "-2020".
	base := "unknown-narrator"
	if len(narratorSlugs) > 0 && narratorSlugs[0] != "" {
		base = narratorSlugs[0]
	}
	// The year is bounded onto the narrator slug, which Slugify already capped at
	// MaxSlugLen: a long full-cast or corporate credit would otherwise overrun
	// the cap before the collision chain adds a single suffix.
	if year := YearOf(b.str("release_date")); year != "" {
		base = BoundedSlugTail(base, "-"+year)
	}
	narrSet := ToSet(narratorSlugs)

	// Collect EVERY same-narrator recording along the base candidate chain (not
	// just the first), and the first free slug for a genuinely new recording. A
	// re-release ASIN can belong to any same-narrator sibling, so we consider all
	// of them before deciding to merge or to mint a distinct recording.
	matches, freeSlug := sameNarratorRecs(ws, base, narrSet)
	slug := freeSlug
	claims := rowSeriesClaims(b, title)
	// A store listing proven to be the ONE production the work already holds
	// with its narrators adds its page there, one that cannot be proven either
	// way is refused, and one with no retail same-narrator sibling is a recording
	// of its own (store.go) - so the ASIN-less branch below (which writes no
	// recording) never sees it.
	if b.store != nil && len(matches) > 0 {
		switch p.landStoreLink(ws, matches, b, claims, narrSet, warn) {
		case storeLinked:
			return recMerged
		case storeRefused:
			return recNone
		}
		matches = nil
	}
	// A LibriVox project is always a recording of its own: two projects are two
	// productions however alike their readers (a solo reader's version 1 and
	// version 3), and its identity is the project id it carries, never a
	// same-narrator sibling's.
	if len(matches) > 0 && b.lv == nil {
		if asin == "" {
			// No new ASIN to add. The row's genres are still that production's
			// tagging, so the vote counts them there rather than as a vote of
			// their own - when the production is one. Its ISBN is the one thing it
			// can add, under a stricter test than the ASIN merge below
			// (attachRowISBNs), and nothing else about the record changes.
			if len(matches) == 1 {
				p.landedRec = matches[0].slug
			}
			p.attachRowISBNs(ws, matches, b, claims, narrSet, warn)
			return recNone
		}
		for _, m := range matches {
			if m.info.asins[asin] {
				p.registerASIN(asin, RecRef{Work: ws.slug, Rec: m.slug})
				p.landedRec = m.slug
				return recAlready // idempotent: this ASIN is already recorded
			}
		}
		// A new ASIN on this entry is a re-release of an existing production when
		// a sibling is merge-compatible (same narrators - already true here -
		// compatible runtimes, and no abridged conflict). Merge into the FIRST
		// compatible sibling. If none is compatible it is a genuinely different
		// production (a distinct runtime, or a known-abridged edition), so fall
		// through to a distinct slug under the same work.
		prod := resolvedRowProduction(b, narrSet)
		for _, m := range matches {
			// A LibriVox project is a production of its own: a retail row read by
			// the same volunteer at a compatible runtime is still another
			// production, and merging its ASIN would attest the project over
			// with retail facts (attestOnMerge).
			if m.info.librivox {
				continue
			}
			// A sibling recording whose row claimed a DIFFERENT position in a
			// series this row also claims is a different volume, however alike the
			// two productions look. Checked before the runtime and abridged guards
			// because it is the only one that can tell two volumes of a serial
			// apart.
			if series, incumbent, want, conflict := p.seriesPosConflict(m.info, ws, claims, prod); conflict {
				warn("recording %q is at position %q of series %q; this row claims %q - not merging its ASIN",
					m.slug, incumbent, series, want)
				continue
			}
			// The runtime half reads both sides' comparable runtimes
			// (estimate.go): a runtime the mirror stated before release is held
			// to the estimate bound, so a corrected regional row of a
			// preorder-catalogued production merges instead of minting a twin.
			if sameRuntime(m.info.known, b.evidence) && !abridgedConflict(m.info.abridged, b.abridged) {
				region, ok := p.resolveASINRegion(b, warn)
				if !ok {
					// The ASIN is not recorded, but the row IS this production's
					// (a regional ASIN of it): its genres join that recording's
					// vote rather than casting a second one for one tagging.
					p.landedRec = m.slug
					return recNone
				}
				// A user import merging into a BULK-MIRROR-ONLY recording attests
				// it, and must do so BEFORE the merge stamps this run's source on
				// the record: that stamp is what ends the record's
				// bulk-mirror-only status, so reading the tier afterwards would
				// see a user-attested record and apply nothing - the row's facts
				// would be lost in the very act that claims a user attested them.
				// On any other record this is a no-op, so the merge stays as
				// narrow as it has always been (see addBook's note above).
				p.attestOnMerge(b, RecRef{Work: ws.slug, Rec: m.slug}, warn)
				// The entry's ISBNs ride along with the ASIN: they are the same
				// edition's identifiers, and dropping them silently (as an
				// earlier version did) loses a fact no later run would restore.
				// The claim happens INSIDE the merge, which is where the target
				// record's own isbn[] can be read - see claimISBNsFor.
				if !p.mergeRecordingASIN(m.info, b, RecRef{Work: ws.slug, Rec: m.slug}, region, asin, warn) {
					return recNone
				}
				p.registerASIN(asin, RecRef{Work: ws.slug, Rec: m.slug})
				p.landedRec = m.slug
				return recMerged
			}
		}
	}

	rec := outRecording{
		ID: slug, Work: ws.slug, Narrators: narratorSlugs, Language: lang,
		License: licenseCC0, Sources: []OutSource{p.curSource},
	}
	rec.Abridged = b.abridged
	if b.runtimeMin > 0 {
		rec.RuntimeMin = b.runtimeMin
	}
	if rd := b.str("release_date"); datePattern.MatchString(rd) {
		rec.ReleaseDate = rd
	}
	if pub := b.str("publisher"); pub != "" {
		rec.Publisher = pub
	}
	if img := b.str("image_url"); strings.HasPrefix(img, "https://") {
		rec.CoverURL = img
	}
	if asin != "" {
		if region, ok := p.resolveASINRegion(b, warn); ok {
			rec.ASIN = []OutASIN{{Region: region, ASIN: asin}}
			p.registerASIN(asin, RecRef{Work: ws.slug, Rec: slug})
		}
	}
	rec.ISBN = p.claimISBNs(b.isbns, warn)
	if chs := buildChapters(b.chapterRows(), warn); chs != nil {
		rec.Chapters = chs
	}
	p.applyLibrivoxRecording(&rec, b)
	p.applyStoreLink(&rec, b)
	// Stamped only on this branch, which is the one that CREATES a recording;
	// the ASIN merge above returns before reaching it.
	rec.AddedAt = p.importDate

	ri := &recInfo{
		narrators: narrSet, asins: map[string]bool{}, abridged: b.abridged, claims: claims, librivox: rec.LibrivoxID != 0,
		known: knownRuntime(rec.RuntimeMin, rec.ReleaseDate, rec.AddedAt, []model.Source{model.Source(p.curSource)},
			func() int { return chapterMinutes(rec.Chapters) }),
	}
	for _, a := range rec.ASIN {
		ri.asins[a.ASIN] = true
	}
	ws.recs[slug] = ri
	p.putRecording(ws.slug, slug, rec)
	p.summary.NewRecordings++
	if len(narratorSlugs) == 0 {
		p.summary.NarratorlessPreorders++
		if len(p.narratorlessExamples) < maxWarnExamples {
			p.narratorlessExamples = append(p.narratorlessExamples, ws.slug+"/"+slug)
		}
	}
	p.landedRec = slug
	return recNew
}

// registerASIN is addRecording's one write to the global ASIN registry: asin is on
// ref now, so a later row naming it is a dedup skip (and, on a user-library run, may
// still append its ISBNs: addSiblingRowISBNs).
func (p *planner) registerASIN(asin string, ref RecRef) {
	p.asins[asin] = true
	if p.userTier {
		p.runASINLoc[asin] = ref
	}
}

// recOutcome is what addRecording did with a row. The recording it landed on is
// planner.landedRec.
type recOutcome int

const (
	recNone    recOutcome = iota // no recording or ASIN written (no new ASIN, a refused region, a merge that could not be read); an ASIN-less row may still have added an ISBN
	recAlready                   // the ASIN was already on a same-narrator recording
	recMerged                    // the ASIN was merged onto a same-narrator recording
	recNew                       // a new recording was written
)

// resolveASINRegion maps the book's marketplace region to a canonical region
// code, warning (and returning ok=false) when it is not a known marketplace so
// the caller drops the ASIN rather than record a bogus region. Shared by
// addRecording's merge and new-recording branches.
func (p *planner) resolveASINRegion(b sourceBook, warn func(string, ...any)) (string, bool) {
	region, ok := mapRegion(b.str("region"))
	if !ok {
		warn("region %q is not a known marketplace; ASIN not recorded", b.str("region"))
	}
	return region, ok
}

// claimISBNs registers the book's ISBNs against the run's global ISBN set and
// returns the ones this recording may carry. An ISBN already recorded elsewhere
// (on disk or emitted earlier this run) is dropped with a warning rather than
// emitted: checkUniqueness requires ISBNs to be globally unique, so a duplicate
// would fail the post-import validation of the whole tree. Values are already
// well-formed (the parsers validate against the schema pattern); the set key is
// uppercased to match the rule's case-insensitive comparison.
//
// An ISBN the catalogue holds as a work's print ISBN is refused the same way:
// it identifies a printed book, so no recording may carry it (planner.printISBNs).
func (p *planner) claimISBNs(isbns []string, warn func(string, ...any)) []string {
	var out []string
	for _, isbn := range isbns {
		key := strings.ToUpper(isbn)
		if p.printISBNs[key] {
			warn("ISBN %s is a work's print ISBN (xref.isbn); not added to a recording", isbn)
			continue
		}
		if p.isbns[key] {
			warn("ISBN %s is already recorded on another recording; not added", isbn)
			continue
		}
		p.isbns[key] = true
		out = append(out, isbn)
	}
	return out
}

// isbnClaimable reports whether claimISBNs would take isbn, without claiming it. A
// record's own ISBN is in p.isbns too, so it answers false for one.
func (p *planner) isbnClaimable(isbn string) bool {
	key := strings.ToUpper(isbn)
	return !p.printISBNs[key] && !p.isbns[key]
}

// claimISBNsFor is claimISBNs against an EXISTING record: it drops the ISBNs raw
// already carries before claiming the rest.
//
// The filter is what makes the claim mean what its warning says. p.isbns is
// seeded from the whole catalogue, so a record's own ISBN is already in the set
// - hand it straight to claimISBNs and the run reports "already recorded on
// another recording" about the very record it is writing to. Both paths that
// add an ISBN to a record already on disk (the enrichment fill and the ASIN
// merge) go through here for that reason. Reading the record's isbn[] goes
// through model.ISBNRefOf - the one reader of the on-disk spellings - so a
// region-scoped entry counts as present too.
func (p *planner) claimISBNsFor(raw map[string]any, isbns []string, warn func(string, ...any)) []string {
	if len(isbns) == 0 {
		return nil
	}
	existing, _ := raw["isbn"].([]any)
	have := make(map[string]bool, len(existing))
	for _, v := range existing {
		if entry, ok := model.ISBNRefOf(v); ok {
			have[strings.ToUpper(entry.ISBN)] = true
		}
	}
	var candidates []string
	for _, isbn := range isbns {
		if !have[strings.ToUpper(isbn)] {
			candidates = append(candidates, isbn)
		}
	}
	return p.claimISBNs(candidates, warn)
}

// reportUnmappedGenres appends one run-level warning naming every distinct
// source genre string that had no vocabulary mapping (sorted, so the line is
// deterministic). Unmapped strings are DROPPED by design - LICENSING.md forbids
// storing a retailer's genre strings verbatim - and this warning is how a
// maintainer learns the vocabulary or the mapping table needs extending.
func (p *planner) reportUnmappedGenres() {
	if len(p.unmappedGenres) == 0 {
		return
	}
	names := make([]string, 0, len(p.unmappedGenres))
	for name := range p.unmappedGenres {
		names = append(names, name)
	}
	sort.Strings(names)
	p.summary.Warnings = append(p.summary.Warnings,
		fmt.Sprintf("unmapped genre strings: %s", strings.Join(names, ", ")))
}

// noteUnnamedCredit records one role credit refused because the name has no
// identity of its own (applyToWork's left-off credits, and workCredits'
// fell-back guard). Distinct spellings only, capped, so the aggregate line names
// examples without listing a run's worth of them; the COUNT is what says how
// much was dropped.
func (p *planner) noteUnnamedCredit(name string) {
	p.unnamedCredits++
	if len(p.unnamedCreditNames) >= maxWarnExamples || slices.Contains(p.unnamedCreditNames, name) {
		return
	}
	p.unnamedCreditNames = append(p.unnamedCreditNames, name)
}

// reportUnnamedCredits appends one run-level warning for the credits dropped
// because their person could not be identified. It is deliberately a warning
// and not a silent drop: the names are real contributors the catalogue is
// failing to represent, and the line is the standing evidence for fixing
// Slugify's handling of non-Latin scripts (which would let those names be
// credited at all: today they are left off every work and recording).
func (p *planner) reportUnnamedCredits() {
	if p.unnamedCredits == 0 {
		return
	}
	p.summary.Warnings = append(p.summary.Warnings, withExamples(
		fmt.Sprintf("%d role-qualified credits dropped: the credited name does not resolve to an identifiable person",
			p.unnamedCredits),
		p.unnamedCreditNames))
}

// noteUnaddressableSeries records one series claim refused because the name has
// no addressable slug (see getOrCreateSeries). Distinct spellings only, capped,
// on the same terms as noteUnnamedCredit.
func (p *planner) noteUnaddressableSeries(name string) {
	p.unaddressableSeries++
	if len(p.unaddressableSeriesNames) >= maxWarnExamples || slices.Contains(p.unaddressableSeriesNames, name) {
		return
	}
	p.unaddressableSeriesNames = append(p.unaddressableSeriesNames, name)
}

// noteLostSeriesClaims records the series memberships a row takes down with it
// when the row itself cannot be imported. It is the one series-drop path that
// used to be entirely invisible: the row's own warning says why the ROW was
// dropped, and nothing at all said that a series lost a volume.
//
// Measured over seed wave 5, 388 refused rows carried 389 valid positioned
// claims that vanished this way - and 241 of those rows were refused only for a
// language the map did not carry, which is exactly the kind of fixable cause an
// aggregate count surfaces and a per-row silence hides.
//
// It is deliberately a COUNT with examples rather than a line per claim: the
// cause is never the series, it is always the row, which has already been
// reported on its own terms.
//
// skip is the index of a claim that lost nothing (-1: none) - an attach-rule
// row's completion claim, whose position is the incumbent's - and held, when
// non-nil, the work an attached row landed on: a claim that work already
// answers (the same series at the same slot) lost nothing either, so a clean
// attachment adds no warning.
func (p *planner) noteLostSeriesClaims(b sourceBook, skip int, held *workState) {
	for i, r := range b.series {
		if i == skip || (held != nil && p.workHolds(held, r)) {
			continue
		}
		// A claim an ExistingSeriesOnly run would drop anyway lost nothing here.
		if !r.seqOK || p.refusesToFound(r) {
			continue
		}
		p.lostSeriesClaims++
		if len(p.lostSeriesNames) >= maxWarnExamples || slices.Contains(p.lostSeriesNames, r.name) {
			continue
		}
		p.lostSeriesNames = append(p.lostSeriesNames, r.name)
	}
}

// workHolds reports whether ws already sits in the series claim r resolved to,
// at r's slot (SameSlot).
func (p *planner) workHolds(ws *workState, r seriesRef) bool {
	ss := p.series[r.target.slug]
	if ss == nil || !r.seqOK {
		return false
	}
	pos, ok := ss.members[ws.slug]
	return ok && SameSlot(pos, r.seq)
}

// reportLostSeriesClaims appends one run-level warning for those claims.
func (p *planner) reportLostSeriesClaims() {
	if p.lostSeriesClaims == 0 {
		return
	}
	p.summary.Warnings = append(p.summary.Warnings, withExamples(
		fmt.Sprintf("%d series placements lost: the row claiming the position could not be imported",
			p.lostSeriesClaims),
		p.lostSeriesNames))
}

// refusesToFound reports whether placing claim r would FOUND a series in a run
// that may not (Options.ExistingSeriesOnly): an addressable name whose resolved
// target the planner does not hold. It is getOrCreateSeries's own create test,
// asked before placement so nothing downstream of it (the position lookup, the
// title arbitration, the lost-claim count) acts on a claim that will be dropped.
// Under the option no series is created, so the planner's series ARE the
// catalogue's.
func (p *planner) refusesToFound(r seriesRef) bool {
	if !p.existingSeriesOnly || r.target.slug == "" || Slugify(r.name) == "" {
		return false
	}
	_, exists := p.series[r.target.slug]
	return !exists
}

// noteDroppedSeriesClaim records one series claim an ExistingSeriesOnly run
// refused to found. The example names the series and the row (the ASIN the
// provenance stamp carries), since the same series name can arrive on several
// rows and a maintainer reading the line wants to find the row - and says when a
// same-named series IS catalogued but belongs to other authors, since "not in the
// catalogue" would then send the maintainer looking for a series that is there.
func (p *planner) noteDroppedSeriesClaim(r seriesRef) {
	p.summary.SeriesClaimsDropped++
	if len(p.droppedSeriesExamples) >= maxWarnExamples {
		return
	}
	ex := fmt.Sprintf("%q", r.name)
	if ref := sourceASIN(p.curSource.Ref); ref != "" {
		ex += " (" + ref + ")"
	}
	if len(r.target.stepped) > 0 {
		ex += " [" + describeStepped(r.target.stepped) + "]"
	}
	if !slices.Contains(p.droppedSeriesExamples, ex) {
		p.droppedSeriesExamples = append(p.droppedSeriesExamples, ex)
	}
}

// reportDroppedSeriesClaims appends one run-level warning for those claims. A
// warning rather than a note: each is a series membership a source stated and
// the catalogue does not record, which is a gap a maintainer may want to close
// by hand (founding the series deliberately), not something the run did.
func (p *planner) reportDroppedSeriesClaims() {
	if p.summary.SeriesClaimsDropped == 0 {
		return
	}
	p.summary.Warnings = append(p.summary.Warnings, withExamples(
		fmt.Sprintf("%d series claims dropped: no catalogued series fits the claim and this run founds none (existing-series-only)",
			p.summary.SeriesClaimsDropped),
		p.droppedSeriesExamples))
}

// reportUnaddressableSeries appends one run-level warning for the series claims
// dropped because their name has no addressable slug. Like reportUnnamedCredits
// it is a warning and not a silent drop: these are real series the catalogue is
// failing to represent, and the line is the standing evidence for teaching
// Slugify to transliterate.
func (p *planner) reportUnaddressableSeries() {
	if p.unaddressableSeries == 0 {
		return
	}
	p.summary.Warnings = append(p.summary.Warnings, withExamples(
		fmt.Sprintf("%d series claims dropped: the series name does not resolve to an addressable slug",
			p.unaddressableSeries),
		p.unaddressableSeriesNames))
}

// recordRunCredits remembers what this run wrote onto a work, and is what a
// later row of the same run merges into (see runCredits). Called on the branch
// that CREATES a work - with an empty list when the row stated no role, because
// the permission to accrete comes from the run having created the work, not
// from the first row happening to carry a credit.
func (p *planner) recordRunCredits(workSlug string, credits []model.Credit) {
	set := make(map[model.Credit]bool, len(credits))
	for _, c := range credits {
		set[c] = true
	}
	p.runCredits[workSlug] = set
}

// addRunCredits merges the (person, role) pairs a later row of the SAME run
// states onto a work this run already wrote, and reports how many were new.
//
// It exists because the two planning paths both resolve several rows onto one
// work - the create path merges every same-author row into it, and an
// enrichment run matches every ASIN of one book to it - and the first row was
// the only one whose credits were kept: every later row met a non-empty list
// and the fill-absent rule dropped it. Within a run that rule is the wrong one.
// It says an EXISTING description of a work is not to be spliced together from
// two sources, and a work this run is itself writing has no such description to
// protect.
//
// Cross-run semantics are untouched: p.runCredits starts empty every run, so a
// work whose credits are on disk is never merged into, and a re-run of an
// identical import writes nothing.
//
// The merged list is built from the TRACKED set rather than from the record's
// decoded credits. They are the same list - the run wrote it, and every branch
// that writes updates the set in the same breath - and building it from what
// the run knows keeps the merge from depending on re-decoding a raw JSON array
// it just serialized. added is 0, and merged nil, when the row states nothing
// the work does not already carry, so the caller writes nothing.
func (p *planner) addRunCredits(workSlug string, stated []model.Credit) (merged []model.Credit, added int) {
	have, touched := p.runCredits[workSlug]
	if !touched {
		return nil, 0
	}
	for _, c := range stated {
		if have[c] {
			continue
		}
		have[c] = true
		added++
	}
	if added == 0 {
		return nil, 0
	}
	merged = make([]model.Credit, 0, len(have))
	for c := range have {
		merged = append(merged, c)
	}
	sortCredits(merged)
	return merged, added
}

// sortCredits orders credits by (person, role), which is the ONE byte-form a
// given set of credits ever has in an imported record. The list is not
// source-ordered like authors: an author list's order is the source's statement
// about billing, while a credit list is a set of independent (person, role)
// facts, so a total order is what keeps two runs that state the same facts in a
// different sequence from producing two different files.
func sortCredits(credits []model.Credit) { rawentry.SortCredits(credits) }

// abridgedConflict reports whether two recording abridged tri-states are
// incompatible enough to block a merge. An absent flag is read as "unabridged"
// (the audiobook default, and what an unmarked title implies), so an entry KNOWN
// to be abridged never silently merges into a recording that is unabridged or
// unstated - an abridged edition is a distinct production and earns its own
// recording. Two unknown/unabridged sides merge freely.
func abridgedConflict(a, b *bool) bool {
	return rawentry.AbridgedConflict(a, b)
}

// posClaim is one series position a recording sits at, for the serial guard. A
// disk membership carries its series slug as key; a row's claim carries the
// series name it stated and the slug the batch resolved it to (seriesRef.target),
// so both kinds carry their key from the start.
type posClaim struct {
	name, key string
	pos       rowPosition
}

// rowSeriesClaims is a row's valid series claims, in the order it states them,
// each at the positions rowPositionOf reads against title and keyed by the
// series the batch resolved it to - a retired spelling at its survivor - or, for
// a name with no addressable slug, the lowercased name in a form no slug can
// take, which keeps two such claims comparable.
func rowSeriesClaims(b sourceBook, title string) []posClaim {
	var out []posClaim
	for _, r := range b.series {
		if !r.seqOK {
			continue
		}
		key := r.target.slug
		if key == "" {
			key = "name:" + strings.ToLower(r.name)
		}
		out = append(out, posClaim{name: r.name, key: key, pos: rowPositionOf(r, title)})
	}
	return out
}

// seriesPosConflict reports whether a row (its claims, keyed as they are made) and an
// existing recording state DIFFERENT positions in the same series, which makes
// them different volumes however compatible their runtimes are. It names the
// series and both positions so the refusal to merge can say what it saw. The
// recording's first claim on a series is the one compared, and a recording with
// no known position never conflicts: the guard fires on evidence, never on
// absence. A match through a title arm counts only when titleCorroborated for
// the recording's work ws and the row's production - the same test
// seriesClaim's is - or when ws itself sits at the row's SOURCE position.
func (p *planner) seriesPosConflict(ri *recInfo, ws *workState, row []posClaim, prod *rowProduction) (series, incumbent, want string, conflict bool) {
	if len(row) == 0 || len(ri.claims) == 0 {
		return "", "", "", false
	}
	for _, r := range row {
		for _, c := range ri.claims {
			if c.key != r.key {
				continue
			}
			corroborated := func() bool {
				ss := p.series[r.key]
				// The work SITTING at the row's source position is the recorded fact
				// a disk claim carries (seedDiskSeriesPositions), so it agrees here
				// exactly as it would across two runs - a recording created this run
				// still carries its row's raw claim, whose title arm is what placed
				// the work there.
				if ss != nil && r.pos.source != "" {
					if at, in := ss.members[ws.slug]; in && SameSlot(at, r.pos.source) {
						return true
					}
				}
				return titleCorroborated(ws, prod)
			}
			if !c.pos.agrees(r.pos, corroborated) {
				return r.name, c.pos.source, r.pos.source, true
			}
			break
		}
	}
	return "", "", "", false
}

// mergeRecordingASIN appends {region, asin} (and whichever of the row's ISBNs
// this entry does not already carry) to an existing recording and re-queues it,
// preserving every other field byte-for-byte. The recording is read from inside
// its work's composite entry, queued-write-first (so a recording written earlier
// in the same run is the one edited), and the whole entry goes back. It never
// stamps added_at: the recording being merged into entered the database earlier.
// The caller has already checked that asin is not present on ri.
//
// The ISBNs arrive RAW rather than pre-claimed, because the claim has to see the
// target's own isbn[] to be honest - a row restating an ISBN the target already
// holds would otherwise be reported as a collision with "another recording"
// (claimISBNsFor). Nothing is claimed on the bail path below either, which is
// the right side to err on: an entry that could not be read was not written.
func (p *planner) mergeRecordingASIN(ri *recInfo, b sourceBook, ref RecRef, region, asin string, warn func(string, ...any)) bool {
	if p.fatal != nil {
		return false
	}
	entry, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw == nil {
		return false
	}
	arr, _ := raw["asin"].([]any)
	raw["asin"] = append(arr, map[string]any{"region": region, "asin": asin})
	appendISBNs(raw, p.claimISBNsFor(raw, b.isbns, warn))
	// A recorded preorder estimate is corrected by a released row's runtime
	// (estimate.go). Asked of the record BEFORE this merge's stamp, which is
	// what ends the estimate state when the run is dated after the release.
	p.correctEstimate(raw, ref, b)
	// Stamp provenance for the merged fact: the source ref is the incoming ASIN,
	// so the merge stays auditable and retractable per the sources[] contract.
	p.commitRecording(ref, entry, raw)
	ri.asins[asin] = true
	syncRecInfo(ri, raw)
	// p.asins is registered by addRecording, the one owner, once this returns.
	p.summary.MergedASINs++
	return true
}

// appendSourceUnique appends src to an existing record's raw sources[] array
// unless an entry with the same type+ref is already present. Re-importing an
// ASIN (or a second pass over the same library, like a cover backfill) must not
// double-stamp provenance: sources[] is meant to be a set of distinct,
// auditable/retractable refs, so an identical stamp carries no new information
// and only muddies which record to trust or retract.
func appendSourceUnique(srcArr []any, src OutSource) []any {
	for _, s := range srcArr {
		m, ok := s.(map[string]any)
		if !ok {
			continue
		}
		t, _ := m["type"].(string)
		r, _ := m["ref"].(string)
		if t == src.Type && r == src.Ref {
			return srcArr
		}
	}
	return append(srcArr, sourceMap(src))
}

// appendISBNs appends isbns to an existing record's raw isbn[] array. The caller
// has already checked that every value is globally unclaimed (claimISBNs) and not
// already on this record, so this is a plain append.
func appendISBNs(raw map[string]any, isbns []string) {
	if len(isbns) == 0 {
		return
	}
	existing, _ := raw["isbn"].([]any)
	for _, isbn := range isbns {
		existing = append(existing, isbn)
	}
	raw["isbn"] = existing
}

// fillStr records val at key on an existing record when the row states one,
// reporting whether it changed anything. It is the one place the "existing value
// wins" rule lives for a plain string field - and, with overwrite, the one place
// the trust-tier exception to it lives:
//
//   - overwrite false (the default posture): the value is written only when the
//     record carries none. A recorded value always wins.
//   - overwrite true: the row's stated value REPLACES the recorded one. Only a
//     user-library run against a bulk-mirror-only record gets this (see
//     attest.go and LICENSING.md's trust tiers), and after that first
//     attestation the record is no longer bulk-mirror-only, so the next run is
//     back to the default posture. That is what makes the takeover a one-way
//     step rather than last-writer-wins churn.
//
// A row that states nothing (val == "") never clears a recorded value in either
// posture: overwriting is about a fact the row ASSERTS, and silence is not an
// assertion.
func fillStr(raw map[string]any, key, val string, overwrite bool) bool {
	if val == "" {
		return false
	}
	cur := coerceStr(raw[key])
	if cur != "" && !overwrite {
		return false
	}
	raw[key] = val
	return true
}

// sourceMap renders an OutSource as a JSON-object map for splicing into an
// existing record's raw sources[] array, honoring the same omitempty rules as
// the OutSource struct (canonical.Format sorts the keys, so order is irrelevant).
func sourceMap(s OutSource) map[string]any {
	m := map[string]any{"type": s.Type}
	if s.Ref != "" {
		m["ref"] = s.Ref
	}
	if s.ImportedAt != "" {
		m["imported_at"] = s.ImportedAt
	}
	return m
}

// addToSeries places work at position pos in the named series, creating the
// series when new. Duplicate memberships and position clashes warn and leave the
// existing entry. The series is the one the batch resolved the claim to
// (getOrCreateSeries).
func (p *planner) addToSeries(r seriesRef, work, pos string, warn func(string, ...any)) {
	name := r.name
	// Defense in depth: the parsers uphold the non-empty-name invariant, but a
	// future source (or a direct caller) must never mint a nameless series.
	if name == "" {
		warn("empty series name; not placed in series")
		return
	}
	ss := p.getOrCreateSeries(r, warn)
	if ss == nil {
		// The name has no addressable slug (see getOrCreateSeries). The row still
		// imports; the work is simply not placed in this series.
		return
	}
	// Recorded BEFORE the two drop tests, and for every claim: what a work asked
	// for is what seriesClaim.compatible needs to know, and a claim that is
	// dropped here is exactly the case where members cannot say (see
	// seriesState.claimed).
	if _, asked := ss.claimed[work]; !asked {
		ss.claimed[work] = pos
	}
	if existing, ok := ss.members[work]; ok {
		if existing != pos {
			warn("series %q already lists work %q at position %q; not re-adding at %q", name, work, existing, pos)
		}
		return
	}
	if other, ok := ss.positions[pos]; ok && other != work {
		warn("series %q position %q already taken by %q; %q not added", name, pos, other, work)
		return
	}
	ss.members[work] = pos
	ss.positions[pos] = work
	ss.dirty = true
	// A membership ADDED to a catalogued series stored under a name the claim did
	// not spell - by the series-name equality, so a case or bracket respell the
	// chain matches is no hidden join - is said in the run's Notes; a retired
	// slug's join is the tombstone note's. The claim spells a series by its cleaned
	// name or by its raw one (seriesRef.raw, the tierRaw reach), and a note names
	// the name the row stated.
	if !ss.isNew && r.target.via == "" && !titlerule.SameSeriesName(name, ss.name) &&
		(r.raw == "" || !titlerule.SameSeriesName(r.raw, ss.name)) {
		given := name
		if r.raw != "" {
			given = r.raw
		}
		p.noteSeriesNameJoin(SeriesNameJoin{Given: given, Slug: ss.slug, Stored: ss.name})
	}
	if ss.isNew {
		ss.out.Works = append(ss.out.Works, OutSeriesWork{Work: work, Position: pos})
	} else {
		p.loadSeriesRaw(ss)
		works, _ := ss.raw["works"].([]any)
		ss.raw["works"] = append(works, map[string]any{"work": work, "position": pos})
	}
}

// getOrCreateSeries returns the series the batch resolved a claim to, creating an
// in-memory record when new. Numeric suffixes resolve a collision with a
// differently-named series or a same-named one of other authors, and a name whose
// base slug a merge RETIRED joins the series it was merged into (seriesCandidates,
// tombstone.go) - it never re-creates the retired duplicate.
//
// It returns nil when the name has NO addressable slug - a name written entirely
// in a script Slugify keeps nothing of (Cyrillic, Japanese, Arabic; the same
// property behind the unidentifiable-credit refusal in libex.go). This used to
// fall back to the base "series", which is the one collision base that is
// guaranteed to collide: every such name in a run takes the next free
// series-2/series-3/... slug, so a series is addressed by WHEN it was seen rather
// than by what it is called. One wave minted 32 of them, and because the order
// rows arrive in is not stable, a re-run of the same input places different
// series at the same slugs - a degenerate, non-reproducible identity.
//
// Refusing the claim mirrors the unidentifiable-credit posture exactly: an
// identity this catalogue cannot address is not minted. The cost is bounded and
// honest - the work still imports, it is simply not placed in the series, which
// is true - and it is cheap to reverse the day Slugify learns to transliterate.
//
// WHICH series is the batch's decision, made before any row was planned
// (seriesRef.target, resolveSeriesTargets): a same-named series is JOINED only
// when it fits the row's authors (seriesauthors.go), a tombstoned base joins the
// series it was merged into, and anything else founds a new series at the chain
// slug the batch allocated it. This only carries the decision out.
func (p *planner) getOrCreateSeries(r seriesRef, warn func(string, ...any)) *seriesState {
	name, t := r.name, r.target
	base := Slugify(name)
	if base == "" || t.slug == "" {
		p.noteUnaddressableSeries(name)
		return nil
	}
	if ss, exists := p.series[t.slug]; exists {
		if t.via != "" {
			p.noteTombstone(model.RedirectSeries, t.via, t.slug)
		}
		return ss
	}
	// Past this point the claim FOUNDS a series. A run that may not found one
	// drops the claim here - the one place a series is created, so NewSeries
	// below is unreachable under the option by construction. The row is not
	// touched: its work is written and its other claims placed as usual.
	if p.existingSeriesOnly {
		p.noteDroppedSeriesClaim(r)
		return nil
	}
	if t.name != "" {
		name = t.name // the group's canonical spelling, whatever row placed first
	}
	slug := t.slug
	ss := &seriesState{
		slug:      slug,
		chain:     t.chain,
		name:      name,
		isNew:     true,
		out:       &OutSeries{ID: slug, Name: name, License: licenseCC0, Sources: []OutSource{p.curSource}},
		members:   map[string]string{},
		positions: map[string]string{},
		claimed:   map[string]string{},
		announce: func(slug string) {
			if len(t.stepped) > 0 {
				warn("series %q: %s; created %q", name, describeStepped(t.stepped), slug)
			}
			switch {
			case model.IsReservedSlug(base):
				warn("series slug %q is reserved for an API route; using %q for %q", base, slug, name)
			case len(t.stepped) == 0 && slug != base:
				warn("series slug %q taken by a different series; using %q for %q", base, slug, name)
			}
		},
	}
	p.series[slug] = ss
	p.summary.NewSeries++
	return ss
}

// settleNewSeriesSlugs gives every new series this run wrote its final slug. The
// batch pre-pass allocated each founded series a chain slug in founding order
// (seriesresolve.go), but a founded series none of whose rows survived planning
// is never written, and its slug would be a gap in the chain the next run fills
// with a second series of that name. So the series actually written take the
// chain's free slugs again, in the order they were allocated: with no series
// dropped this is the allocation exactly, and with one dropped the ones after it
// close up. Why each slug was chosen is announced here, once it is final.
func (p *planner) settleNewSeriesSlugs() {
	byBase := map[string][]*seriesState{}
	for _, ss := range p.series {
		if ss.isNew && ss.dirty {
			base := Slugify(ss.name)
			byBase[base] = append(byBase[base], ss)
		}
	}
	bases := make([]string, 0, len(byBase))
	for base := range byBase {
		bases = append(bases, base)
	}
	sort.Strings(bases)
	for _, base := range bases {
		list := byBase[base]
		sort.Slice(list, func(i, j int) bool { return list[i].chain < list[j].chain })
		for _, ss := range list {
			delete(p.series, ss.slug)
		}
		cat, allocated := p.seriesCatalogue(), map[string]map[string]bool{}
		for _, ss := range list {
			ss.slug, ss.chain = mintSlug(cat, base, allocated)
			ss.out.ID = ss.slug
			p.series[ss.slug] = ss
			if ss.announce != nil {
				ss.announce(ss.slug)
			}
		}
	}
}

// loadSeriesRaw reads an existing series entry into ss.raw the first time it is
// extended, so its non-managed fields (authors, xref, existing sources) survive.
// The read is queued-write-first, so a series two rows extend composes.
func (p *planner) loadSeriesRaw(ss *seriesState) {
	if ss.raw != nil || p.fatal != nil {
		return
	}
	ss.raw = p.entryRaw(pack.FamilySeries, ss.slug)
}

// finalizeSeries settles the new series' slugs and queues the entry for every
// new or extended series.
func (p *planner) finalizeSeries() {
	p.settleNewSeriesSlugs()
	for _, ss := range p.series {
		if !ss.dirty {
			continue
		}
		if ss.isNew {
			p.putNewEntry(pack.FamilySeries, ss.slug, ss.out)
		} else {
			p.putEntry(pack.FamilySeries, ss.slug, ss.raw)
		}
	}
}

// buildChapters maps a book's chapter rows (sourceBook.chapterRows), trimming
// titles and enforcing the same monotonic-from-zero rule metacheck applies. On
// any structural violation it warns and returns nil (the recording is emitted
// without chapters).
func buildChapters(rows []sourceChapter, warn func(string, ...any)) []outChapter {
	if len(rows) == 0 {
		return nil
	}
	out := make([]outChapter, 0, len(rows))
	for i, rc := range rows {
		start, length := rc.startMS, rc.lengthMS
		if !rc.hasStart || !rc.hasLength || length <= 0 || start < 0 {
			warn("chapter %d has invalid offsets; chapters omitted", i+1)
			return nil
		}
		title := strings.TrimSpace(rc.title)
		if title == "" {
			title = fmt.Sprintf("Chapter %d", i+1)
		}
		out = append(out, outChapter{Title: title, StartMS: start, LengthMS: length})
	}
	if out[0].StartMS != 0 {
		warn("chapters do not start at 0; chapters omitted")
		return nil
	}
	for i := 1; i < len(out); i++ {
		if out[i].StartMS <= out[i-1].StartMS {
			warn("chapter offsets are not strictly increasing; chapters omitted")
			return nil
		}
	}
	return out
}

// recCandidate pairs a recording slug with its recInfo for the same-narrator
// scan.
type recCandidate struct {
	slug string
	info *recInfo
}

// sameNarratorRecs returns EVERY recording under ws whose narrator set matches
// (in slug order, so a merge target is deterministic), together with the first
// free slug along base's candidate chain for a genuinely new recording.
//
// The match scan deliberately covers ALL of the work's recordings rather than
// just base's chain: the slug embeds the release YEAR, so the US (2019-12) and
// UK (2020-01) releases of one production sit on unrelated chains. Walking only
// the incoming chain minted a second recording for the sibling instead of
// merging its ASIN. The runtime and abridged guards in addRecording remain the
// correctness gate for what may merge.
func sameNarratorRecs(ws *workState, base string, narrators map[string]bool) (matches []recCandidate, freeSlug string) {
	matches = sameNarratorMatches(ws, narrators)
	// The recording candidate formula: base (narrator plus release year), then
	// base-2, base-3, ... - NumberedSlugAt keeps every one within MaxSlugLen.
	for i := 0; ; i++ {
		freeSlug = NumberedSlugAt(base, i)
		if _, taken := ws.recs[freeSlug]; !taken {
			return matches, freeSlug
		}
	}
}

// sameNarratorMatches is sameNarratorRecs' match scan alone: every recording
// under ws whose narrator set is narrators, in slug order. An EMPTY set matches
// nothing (SameNarrators): a narrator-less preorder is never the same production
// as another one on the narrators it does not state (preorder.go).
func sameNarratorMatches(ws *workState, narrators map[string]bool) []recCandidate {
	slugs := make([]string, 0, len(ws.recs))
	for slug, existing := range ws.recs {
		if SameNarrators(existing.narrators, narrators) {
			slugs = append(slugs, slug)
		}
	}
	sort.Strings(slugs)
	matches := make([]recCandidate, 0, len(slugs))
	for _, slug := range slugs {
		matches = append(matches, recCandidate{slug: slug, info: ws.recs[slug]})
	}
	return matches
}

// runtimesCompatible reports whether two recording runtimes (whole minutes; 0 or
// negative = unknown) are close enough to be the same production. An unknown on
// either side is compatible; two known runtimes must be within 10 percent of the
// larger.
func runtimesCompatible(a, b int) bool { return rawentry.RuntimesCompatible(a, b) }

// workCandidate is one slug a row's work may sit on. probeOnly marks a slug
// that is a place to LOOK but never a place to create: see primaryWorkCandidates.
// posSuffixed marks a slug that carries a serial-position tail, which is what
// makes it subject to walkWorkChain's suffixed-slug test. shortened marks a slug
// whose TITLE part was cut to fit MaxSlugLen - the chain's base was cut, or
// composing this candidate cut it - so two long titles agreeing up to the cut
// meet on it.
type workCandidate struct {
	slug        string
	probeOnly   bool
	posSuffixed bool
	shortened   bool
}

// titleSlug is a title's slug as a work chain is built on it: the slug, whether
// the MaxSlugLen cap cut it, and whether the title slugged to nothing (the slug is
// then the "untitled" fallback, which the creating caller warns about).
type titleSlug struct {
	slug     string
	cut      bool
	fellBack bool
}

// slugOfTitle slugs a work title once, for every chain built on it.
func slugOfTitle(title string) titleSlug {
	slug, cut := model.SlugifyCut(title)
	if slug == "" {
		return titleSlug{slug: "untitled", fellBack: true}
	}
	return titleSlug{slug: slug, cut: cut}
}

// workChain is the slug-candidate chain a row's work is looked up and created on:
// the PRIMARY candidates (primaryWorkCandidates), built eagerly, and the numbered
// collision candidates after them, composed on demand by at because a walk almost
// never reaches them.
//
// It is ONE type because every walk of a work chain goes through it - the create
// path, the duplicate-identity guard (through resolveWork) and the recordings-only
// matcher (through mergeOnlyWalk) - so "the same chain in the same order" is
// structural rather than a comment at three sites.
type workChain struct {
	base     string // the title's slug, with the serial-position tail when the row carries one
	cut      bool   // base was cut to fit MaxSlugLen
	suffixed bool   // base carries the serial-position tail
	first    string // the first identity author, the numbered candidates' credit
	primary  []workCandidate
}

// maxWorkCandidate is the last numbered collision suffix a chain composes.
const maxWorkCandidate = 50

// newWorkChain composes a chain over ts. posSuffix is the serial-disambiguation
// tail (workidentity.go): when the batch pre-pass found that this row shares its
// title with a sibling volume, the tail is appended to the title base BEFORE the
// collision chain, so each volume gets its own slug instead of the chain merging
// them. It is empty for almost every row.
//
// probe is the series position whose serial-suffixed slugs a row may LOOK at
// (the zero positionClaim for none), so a lone volume finds the work an earlier
// batch created there - but never for a row that is itself suffixed: its base
// already carries the tail, and probing a second one would address
// "<title>-book-1-book-1".
func newWorkChain(ts titleSlug, posSuffix string, authors workAuthors, probe positionClaim) workChain {
	c := workChain{base: ts.slug, cut: ts.cut, first: authors.first()}
	if posSuffix != "" {
		var cut bool
		c.base, cut = model.BoundedSlugTailCut(c.base, "-"+posSuffix)
		c.cut = c.cut || cut
		c.suffixed = true
		probe = positionClaim{}
	}
	c.primary = primaryWorkCandidates(c.base, c.cut, authors, probe)
	return c
}

// takeFree folds the i'th candidate, found FREE (neither live nor retired), into
// first - the first slug a new work may be created at, which a probe-only
// candidate never is - and reports whether the walk ends there: past the primaries
// the first free slug ends the chain (primaryWorkCandidates says why). Every walk
// that looks for the create slug asks it (walkWorkChain, WorkTitleAlias), so they
// stop where the create path stops.
func (c workChain) takeFree(i int, cand workCandidate, first *string) (stop bool) {
	if *first == "" && !cand.probeOnly {
		*first = cand.slug
	}
	return *first != "" && i >= len(c.primary)
}

// at is the chain's i'th candidate: a primary one, then the numbered collision
// candidates "<base>-<first author>-2" through "-50". ok is false past the end.
func (c workChain) at(i int) (workCandidate, bool) {
	if i < len(c.primary) {
		return c.primary[i], true
	}
	n := i - len(c.primary) + 2
	if n > maxWorkCandidate {
		return workCandidate{}, false
	}
	slug, cut := workSlugAt(c.base, c.first, n)
	return workCandidate{slug: slug, shortened: c.cut || cut}, true
}

// primaryWorkCandidates yields the chain's PRIMARY candidates, the ones every
// walk probes before it may create at the first free slug. Every candidate is a
// valid slug (workSlugAt bounds it to model.MaxSlugLen); the bare base already
// is, coming from Slugify. baseCut marks every candidate shortened when the base
// itself was cut.
//
// The chain is: the bare title slug, the title plus the first IDENTITY author,
// the title plus EVERY OTHER author the row credits, then the position probes.
// Only the first two are slugs a new work may be created at; the rest are probes,
// marked probeOnly. The numbered candidates follow (workChain.at).
//
// Probing every author is what makes the chain independent of the ORDER a
// source lists credits in. The suffix is built from the FIRST author, and two
// editions of one book routinely disagree about who that is: a German Sherlock
// Holmes audio drama credited "Arthur Conan Doyle, S. Pomej" on one release and
// "S. Pomej, Arthur Conan Doyle" on the next produced two works with byte-equal
// author SETS, because each row looked only where its own first author would
// have put it.
//
// The POSITION probes are the third kind, and pos is what turns them on: a row
// that states a series position looks at the slugs the serial pre-pass mints
// for that position (posSuffixSlugs) as well as at the bare base, so a lone
// volume of a serial finds the suffixed work an earlier BATCH created instead of
// creating a duplicate beside it. They sit after the author probes because the
// bare base is where the overwhelming majority of works are; a row that states
// no claim passes the zero positionClaim and gets no position probe at all.
//
// The other probe is the LEGACY one, and it is the same idea a generation
// earlier: every work created before the credited-contributor exclusion
// (workidentity.go) took its suffix from the first entry of the whole author
// list, so a book whose edition listed its translator first sits at
// "firstborn-julia-schwenk" while today's chain would only look at
// "firstborn-m-j-hastings". Not looking costs both halves of one defect: the
// create path creates a duplicate of a work it cannot see, and --recordings-only
// silently drops the alternate narration of one.
//
// A probe can only ever FIND a work; nothing is created at one, so the extra
// locations do not grow, and a probe that hits still has to satisfy every merge
// test (identity, language, series claim) before it is used.
//
// The PRIMARY count is what stops the walk from claiming a free slug too early:
// a work can sit on a probe candidate while the creatable one is free, so all of
// the primaries must be probed before a new work is created at the first free
// one. Past them, the first free slug ends the walk - the chain beyond it can
// only be empty, because the create path would have claimed exactly that slug.
func primaryWorkCandidates(base string, baseCut bool, authors workAuthors, pos positionClaim) []workCandidate {
	cands := make([]workCandidate, 0, 4)
	// A base that IS an API route literal ("search", "latest") is a place to
	// LOOK and never a place to create: a work stored there is unreachable
	// through /api/v1/works/{id} (pkg/check's checkReservedSlug refuses it), so
	// the row steps onto the author-suffixed candidate exactly as it would for a
	// slug another book had taken. Probing it still matters - the tree could hold
	// a record created before the rule, and merging into it beats forking beside
	// it.
	cands = append(cands, workCandidate{slug: base, probeOnly: model.IsReservedSlug(base), shortened: baseCut})
	mintable, cut := workSlugAt(base, authors.first(), 1)
	cands = append(cands, workCandidate{slug: mintable, shortened: baseCut || cut})
	seen := map[string]bool{base: true, mintable: true}
	// identity first, then the role-credited people the full list adds: a probe
	// order that reads from the most likely location to the least.
	for _, who := range append(append([]string{}, authors.identity...), authors.all...) {
		slug, cut := workSlugAt(base, who, 1)
		if seen[slug] {
			continue
		}
		seen[slug] = true
		cands = append(cands, workCandidate{slug: slug, probeOnly: true, shortened: baseCut || cut})
	}
	for _, probe := range posSuffixSlugs(base, pos) {
		if seen[probe.slug] {
			continue
		}
		seen[probe.slug] = true
		cands = append(cands, workCandidate{slug: probe.slug, probeOnly: true, posSuffixed: true, shortened: baseCut || probe.cut})
	}
	return cands
}

// workSlugAt builds the i'th disambiguated work-slug candidate (i >= 1):
// "<base>-<firstAuthor>" for i == 1, then "-2", "-3", ... appended for the
// later ones, bounded to model.MaxSlugLen by BoundedSlugTail - so the TITLE is
// what gets shortened, and cut says whether it was. The author credit tells two
// books sharing a title apart and the numeric suffix tells the candidates apart,
// so neither may be cut away.
//
// The work-specific policy sits on top: when no word boundary fits the pair, the
// credit takes at most half of what the numeric suffix leaves. Otherwise a
// cap-length author slug would swallow the title (every candidate collapsing
// onto the same author string) and a cap-length title would swallow the credit
// (the first candidate repeating the bare base).
//
// Like NumberedSlugAt's, the numbered candidates (i >= 2) are pairwise distinct
// because each ends in its own "-<i>"; candidates 0 and 1 carry no number, so a
// base or a digit-bearing author slug cut at just the wrong offset can make one
// of them equal a later candidate. A walk absorbs that as one wasted probe of a
// slug it has already tested.
func workSlugAt(base, firstAuthor string, i int) (slug string, cut bool) {
	numeric := ""
	if i > 1 {
		numeric = fmt.Sprintf("-%d", i)
	}
	credit := "-" + firstAuthor
	if slug, ok := model.WordBoundedSlugTail(base, credit+numeric); ok {
		return slug, len(base)+len(credit)+len(numeric) > model.MaxSlugLen
	}
	// TrimRight so a credit cut mid-hyphen cannot meet the numeric suffix as a
	// doubled hyphen; firstAuthor is a valid slug, so a leading run survives.
	if half := (model.MaxSlugLen - len(numeric)) / 2; len(credit) > half {
		credit = strings.TrimRight(credit[:half], "-")
	}
	return model.BoundedSlugTailCut(base, credit+numeric)
}

// AuthorSuffixedWorkSlug is the FIRST disambiguated work-slug candidate -
// "<base>-<firstAuthor>", bounded exactly as the bulk chain bounds it - exported
// for internal/issueform, which steps a reserved title slug off the route
// literal the same way this package does. One formula, so the two composers can
// never compose two different answers to "where does the work titled Search go".
func AuthorSuffixedWorkSlug(base, firstAuthor string) string {
	slug, _ := workSlugAt(base, firstAuthor, 1)
	return slug
}

func NormalizeASIN(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if asinPattern.MatchString(s) {
		return s
	}
	return ""
}

func bookLabel(b sourceBook) string {
	if b.lv != nil {
		return "librivox " + strconv.Itoa(b.lv.id)
	}
	if b.store != nil {
		return b.store.url
	}
	if a := strings.TrimSpace(b.str("asin")); a != "" {
		return a
	}
	if t := firstNonEmpty(b.str("title_short"), b.str("title")); t != "" {
		return t
	}
	return "(unknown book)"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ToSet builds a set from a string slice. Shared with internal/issueform so a
// form submission dedupes narrator/author sets exactly like a bulk import.
func ToSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

// SameSet reports whether two string sets have identical membership.
func SameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// SameNarrators is SameSet for two recordings' (or a row's and a recording's)
// narrator sets, where two EMPTY sets are not a match: a preorder catalogued
// with no narrators states nothing a comparison could agree with, so only an
// identifier joins it to another production (preorder.go). The intake's
// duplicate gate (issueform) asks it too.
func SameNarrators(a, b map[string]bool) bool {
	return len(a) > 0 && SameSet(a, b)
}

func problemLines(ps []check.Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString("  " + p.String() + "\n")
	}
	return b.String()
}
