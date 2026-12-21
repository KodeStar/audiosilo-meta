package importer

import (
	"io"
	"strings"

	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

// The out* types are the importer's own view of each entity's on-disk shape.
// They exist separately from pkg/model so the importer controls exactly
// which fields are emitted - notably abridged, which is a tri-state pointer here
// (omitted when unknown) rather than a plain bool. Field order is irrelevant:
// every file is run through pkg/canonical before it is written, which sorts
// keys.
//
// OutSource/OutPerson/OutASIN/OutSeriesWork/OutSeries are exported and reused by
// internal/issueform (whose composed records must be byte-identical to a
// hand-authored or imported one). The importer-private outWork/outRecording/
// outChapter stay unexported: issueform emits a richer work/recording shape of
// its own, so only the entities with an identical shape are shared.

// The source types this package stamps are the vocabulary pkg/model ranks - see
// model.TierOfSource. Aliasing rather than re-spelling is what keeps a stamp and
// its trust tier from drifting apart (a re-spelled literal here would silently
// become an unranked reference source).
const (
	licenseCC0     = "CC0-1.0"
	sourceOpenAud  = model.SourceOpenAudibleImport
	sourceLibation = model.SourceLibationImport
	sourceLibex    = model.SourceLibexImport
	sourceLibrivox = model.SourceLibrivox
)

// IntakeRefPrefix opens the ref of a reported-ASIN lane run's stamp
// (Options.Intake): "intake:B0..." is the row's ASIN, stated through the lane.
// sourceASIN reads the ASIN back, so the refresh rules, which compare a stamp's
// ref with a recording's first ASIN, read the lane's stamps as the feeds'.
const IntakeRefPrefix = "intake:"

// sourceASIN is the ASIN a libex stamp's ref names: the ref itself, a lane
// stamp's (IntakeRefPrefix) without its prefix.
func sourceASIN(ref string) string { return strings.TrimPrefix(ref, IntakeRefPrefix) }

// OutSource is a record's provenance stamp (type/ref/imported_at).
type OutSource struct {
	Type       string `json:"type"`
	Ref        string `json:"ref,omitempty"`
	ImportedAt string `json:"imported_at,omitempty"`
}

// OutPerson is the on-disk person record shape.
type OutPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is the entity kind (schema/person.schema.json, model.KindEntity*).
	// Omitted on every ordinary record: an absent kind means "an individual, or
	// unclassified", and nothing infers it. The one kind a writer sets by itself
	// is `synthetic`, on the canonical AI-narration record (synthetic.go).
	Kind    string      `json:"kind,omitempty"`
	License string      `json:"license"`
	Sources []OutSource `json:"sources"`
}

type outWork struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Authors []string `json:"authors"`
	// Credits are the role-qualified contributor credits a source STATED, as
	// (person, role) pairs from the schema's controlled vocabulary. Omitted
	// when the source stated no role - the overwhelming majority of rows.
	Credits  []model.Credit `json:"credits,omitempty"`
	Language string         `json:"language"`
	// Genres are the project's own vocabulary slugs, sorted ascending
	// (checkGenresSorted pins the order). Omitted when the source carried no
	// genre that maps - never a retailer's raw genre strings (LICENSING.md).
	Genres []string `json:"genres,omitempty"`
	// AddedAt is the date this work entered the database, stamped only on the
	// record a run CREATES (never on a merge or an enrichment backfill, which
	// touch records that entered earlier). Same value family as
	// sources[].imported_at: the run's import date, YYYY-MM-DD.
	AddedAt string      `json:"added_at,omitempty"`
	License string      `json:"license"`
	Sources []OutSource `json:"sources"`
}

// OutASIN is a region-scoped ASIN entry on a recording.
type OutASIN struct {
	Region string `json:"region"`
	ASIN   string `json:"asin"`
}

type outChapter struct {
	Title    string `json:"title"`
	StartMS  int64  `json:"start_ms"`
	LengthMS int64  `json:"length_ms"`
	// AudioURL is the section's own audio file (a LibriVox archive.org MP3);
	// only a LibriVox recording states one (pkg/check requires librivox_id).
	AudioURL string `json:"audio_url,omitempty"`
	// A LibriVox section's readers and number (model.Chapter's) are never on a
	// planned chapter: the LibriVox recording pass writes them onto the stored
	// recording after planning (librivoxrecording.go).
}

type outRecording struct {
	ID   string `json:"id"`
	Work string `json:"work"`
	// Narrators is empty only on a PREORDER whose listing names no narrator
	// (admitRecordingFacts), and omitted then: the schema refuses an empty list,
	// and absence is the catalogue's "unknown".
	Narrators   []string     `json:"narrators,omitempty"`
	Abridged    *bool        `json:"abridged,omitempty"`
	Language    string       `json:"language"`
	RuntimeMin  int          `json:"runtime_min,omitempty"`
	ReleaseDate string       `json:"release_date,omitempty"`
	Publisher   string       `json:"publisher,omitempty"`
	ASIN        []OutASIN    `json:"asin,omitempty"`
	ISBN        []string     `json:"isbn,omitempty"`
	CoverURL    string       `json:"cover_url,omitempty"`
	Chapters    []outChapter `json:"chapters,omitempty"`
	// LibrivoxID / ArchiveID / Links are a LibriVox recording's identity, its
	// Internet Archive item and where it is published (librivox.go); every other
	// source leaves them empty.
	LibrivoxID    int                   `json:"librivox_id,omitempty"`
	ArchiveID     string                `json:"archive_id,omitempty"`
	Links         *model.RecordingLinks `json:"links,omitempty"`
	CopyrightYear int                   `json:"copyright_year,omitempty"`
	// AddedAt is stamped only on a recording the run CREATES; see outWork.
	AddedAt string      `json:"added_at,omitempty"`
	License string      `json:"license"`
	Sources []OutSource `json:"sources"`
}

// OutSeriesWork is one (work, position) membership in a series record.
type OutSeriesWork struct {
	Work     string `json:"work"`
	Position string `json:"position"`
}

// OutSeries is the on-disk series record shape.
type OutSeries struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Works   []OutSeriesWork `json:"works"`
	License string          `json:"license"`
	Sources []OutSource     `json:"sources"`
}

// Mode selects a run's planning pass. The passes are disjoint by design,
// and making the choice ONE field is what makes that structural: a run cannot be
// asked for two of them, so there is no combination to police at each layer.
type Mode int

const (
	// ModeCreate is the default: books the catalogue does not have become
	// work/recording/person/series records. See importer.go.
	ModeCreate Mode = iota
	// ModeEnrich is the ASIN-matched enrichment pass: a row whose ASIN the
	// catalogue does not hold is counted and ignored, and a matched row only
	// fills facts the existing records do not have. Nothing is ever created.
	// See enrich.go.
	ModeEnrich
	// ModeRecordingsOnly is the alternate-narration pass: a row is added as a
	// recording under a work the catalogue already holds (or its ASIN merges
	// into a matching sibling recording), and a row whose work is not here is
	// counted and dropped. It never creates a work and never touches a series.
	// See recordings.go.
	ModeRecordingsOnly
	// ModeRelocate moves cross-language recordings using libex source evidence.
	ModeRelocate
	// ModeRegenerateGenres re-derives catalogued works' genre sets from the rows
	// of their own recordings: the recording vote under today's mapping, a trim
	// only where the trust tier and complete evidence allow it, an addition
	// otherwise. It touches no other field and creates nothing. See
	// regenerate.go.
	ModeRegenerateGenres
)

// boundedByCatalogue reports whether the mode's run is bounded by THIS
// catalogue rather than by the source's. These modes do nothing for a row
// the catalogue does not already match.
//
// It is why these modes report the parse layer's warnings in AGGREGATE:
// their natural input is a large export whose rows are overwhelmingly
// irrelevant here, so a per-row line for each of a million rows the run was
// never going to touch buries the output it exists to produce.
func (m Mode) boundedByCatalogue() bool {
	return m == ModeEnrich || m == ModeRecordingsOnly || m == ModeRelocate || m == ModeRegenerateGenres
}

// locatesASINs reports whether the mode reaches the catalogued recording a row's
// ASIN sits on (planner.asinLoc): the two passes matched by identifier.
func (m Mode) locatesASINs() bool {
	return m == ModeEnrich || m == ModeRegenerateGenres
}

// plansRows reports whether the mode plans rows as BOOKS - credits, people,
// series - and so needs the batch's credit decisions (a LibriVox batch's id
// keying among them) and series resolution. The genre regeneration reads a
// row's identifier (an ASIN, or a LibriVox project id), runtime and genres
// alone, and the whole-batch passes over a row set the size of the catalogue
// would be waste.
func (m Mode) plansRows() bool {
	return m != ModeRegenerateGenres
}

// runName is the mode's name in a conflict worklist row's "run" field
// (conflicts.go). It is spelled as the FLAG an operator passed rather than as
// the Go constant, so a worklist row says how to reproduce the run that wrote
// it. Deliberately not a String() method: Mode is printed with %v in a couple of
// test failures today, and a stringer would quietly change output that has
// nothing to do with the worklist.
func (m Mode) runName() string {
	switch m {
	case ModeRelocate:
		return "relocate"
	case ModeEnrich:
		return "enrich"
	case ModeRecordingsOnly:
		return "recordings-only"
	case ModeRegenerateGenres:
		return "regenerate-genres"
	default:
		return "create"
	}
}

// Options configures a run of the importer.
type Options struct {
	// DataDir is the data root (the Profile's family roots).
	DataDir string
	// Profile is the TREE PROFILE of DataDir (pack.Profile): which families that
	// root deliberately holds. The zero value is pack.ProfileAll - one root
	// holding the whole database - so every existing caller is byte-identical.
	//
	// It reaches the store the run writes through and the post-write validation,
	// which is the whole point: a SCOPED root must never be validated as
	// ProfileAll. The two readings differ in exactly one way that matters here -
	// ProfileAll accounts for data/works-community/ as a family root, so a core
	// tree that still holds a leftover community family reads as clean under it
	// and as an unrecognized location under ProfileCore. That leftover is the
	// very thing the profile mechanism exists to catch, so an import must not be
	// the one writer that cannot see it.
	//
	// It never NARROWS what a run writes: writeFamilies is the importer's own
	// answer to that and is unchanged. A profile that does not hold those
	// families is a caller error, refused by pack.OpenForProfile.
	Profile pack.Profile
	// ImportDate is the YYYY-MM-DD stamp written to every created record's
	// source.imported_at.
	ImportDate string
	// DryRun plans without writing any files.
	DryRun bool
	// Mode selects the planning pass; the zero value is ModeCreate.
	Mode Mode
	// Conflicts, when non-nil, receives the run's CONTRADICTION stream as
	// NDJSON: one Conflict per line, written where the guard refuses the row
	// (conflicts.go). Purely additive observability - a nil sink is the
	// long-standing behaviour exactly, warnings and counters included - so the
	// worklist can be collected on a real wave without changing what it lands.
	//
	// Each row is one Write, so the caller decides durability by what it passes:
	// an *os.File opened for append keeps every conflict a killed run had seen.
	Conflicts io.Writer

	// LibrivoxReviewed replaces the embedded reviewed decisions of a LibriVox
	// run (librivoxreviewed.go); nil reads the embedded file, which is what every
	// real run does. A test's own decisions go here.
	LibrivoxReviewed map[int]LibrivoxReview
	// SeriesLookup, when non-nil, lets a USER-LIBRARY CREATE run fill a series
	// position its source did not state, by asking the lookup about the row's
	// ASIN (seriespos.go). nil is the default and means the rule is off, so every
	// existing caller and every offline run is byte-for-byte what it was.
	//
	// It is an interface rather than a client so the network stays out of the
	// importer: cmd/metaimport and cmd/metaissue pass the real LibexClient behind
	// a flag, and a test passes a map. It is best-effort by contract - a lookup
	// that errors is counted and reported, never fatal.
	SeriesLookup SeriesPositionLookup
	// SeriesLookupLimit bounds how many lookups ONE run may perform, counting
	// only the rows that actually need one. 0 takes the default cap
	// (defaultSeriesLookupCap); a negative value is "no cap", which a caller has
	// to ask for deliberately because libex is a free public service.
	SeriesLookupLimit int
	// ExistingSeriesOnly forbids the run from FOUNDING a series. A series claim
	// the batch resolution sends to a series the catalogue does not already hold
	// - a name nothing carries, a same-named series closed to the row's authors
	// (the step to `<slug>-2`), a series another row of this batch would found -
	// is DROPPED instead of created: the row still imports (work, recording,
	// people) and is placed in every claim that lands in a catalogued series;
	// only the founding claim is discarded, counted as
	// Summary.SeriesClaimsDropped and named in one aggregated run-level warning.
	// Summary.NewSeries is therefore 0 by construction (getOrCreateSeries, the
	// one place a series is created, refuses before it counts one).
	//
	// It exists for the series-completion sync bot (audiosilo-meta-sync), whose
	// contract is that it never adds a series: libex-select keeps a row for ONE
	// catalogued claim, and a second, uncatalogued claim on the same row (a
	// translated edition's own series name, a sub-series) would otherwise found
	// a series on import. false is the default and the long-standing behaviour
	// exactly. Only the create path can found a series at all - enrichment and
	// the recordings-only pass never do - so the option changes nothing there.
	ExistingSeriesOnly bool
	// AttachEditions (`metaimport libex --attach-editions`, create mode) turns on
	// the attach rule (attach.go): a row whose completion claim names a position
	// the catalogue already fills is ATTACHED to the work there - a new recording,
	// or its ASIN merged onto the same-narrator recording - when the importer's
	// identity machinery resolves it to exactly that work, and is otherwise
	// REFUSED (Summary.SkippedOccupied, a position-claimed Summary.Skips entry)
	// rather than planned as a second work at that position. It never creates a
	// work or places one in a series. false is the default and the long-standing
	// behaviour exactly. The series-completion bot passes it, with
	// libex-select's own --attach-editions.
	AttachEditions bool
	// Intake (`metaimport libex --intake`) marks a run of the series-completion
	// bot's reported-ASIN lane (GOVERNANCE.md): every record it writes is stamped
	// `libex-import` as the feeds' are, with the ref IntakeRefPrefix + the row's
	// ASIN, so the lane's records can be found, and retracted, apart from the
	// feeds' (meta#2890). A create run of libex rows only (runBooks refuses it
	// anywhere else).
	Intake bool
	// CopiesOf (`metaimport libex --recordings-only --copies-of <file>`,
	// ReadCopiesOf) maps a row's ASIN to the catalogued ANCHOR ASIN whose
	// recording it is another marketplace's copy of, as the caller proved it
	// (the sync bot: one libex skuGroup). A listed row is merged onto the
	// anchor's recording under the physical guards alone, its credits and
	// series never read (copies.go); every other row of the run is planned as
	// usual. Valid with ModeRecordingsOnly only; nil is the default and the
	// long-standing behaviour exactly.
	CopiesOf map[string]string
	// RowsAsOf (`--rows-as-of`, REQUIRED by ModeRegenerateGenres) is the
	// YYYY-MM-DD snapshot date of the rows: a work whose newest provenance -
	// its added_at, every recording's, every sources[].imported_at on it and its
	// recordings - falls on a later day is not judged (regenerate.go).
	RowsAsOf string
	// Distinct are the reviewed "not one record" decisions
	// (internal/audit/reviewed.json's merge rejections, audit.ReviewedDistinct),
	// of which the run reads the PEOPLE namespace: a pair a merge-people
	// rejection names is two people, so the honorific fold never folds one onto
	// the other (honorific.go), in either direction and on the LibriVox paths
	// too (librivoxpeople.go rule 1). The ids resolve through the catalogue's
	// tombstone table, as the census's do. This package cannot import the audit
	// (the audit imports it), so the decisions arrive as data, supplied by every
	// caller that runs an import (cmd/metaimport, internal/issueform), which
	// TestEveryOptionsLiteralCarriesDistinct holds every literal to. nil folds
	// as the fold always has.
	Distinct []check.ReviewedDistinct
}

// Summary is the outcome counts of a run.
type Summary struct {
	RelocatedToExisting  int
	RelocatedToNewWork   int
	MergedIntoSibling    int
	MembershipsRepointed int
	// RelocationRefusals counts recordings, while RelocationSkips names their input rows.
	RelocationRefusals map[string]int
	Relocations        []Relocation

	NewWorks      int
	NewRecordings int
	NewPeople     int
	NewSeries     int
	// Skipped counts books skipped because their ASIN (for a LibriVox row, its
	// project id) already exists in the catalog (already-present).
	Skipped int
	// MergedASINs counts re-release ASINs merged into an existing recording (a
	// same-work, same-narrator entry whose only new fact was another ASIN),
	// rather than minting a sibling work or dropping the ASIN.
	MergedASINs int
	// StoreLinksAdded counts store pages a store-listing row added to a
	// recording the catalogue already held as its production (store.go).
	StoreLinksAdded int
	// EnrichedWorks / EnrichedRecordings count the existing records a run
	// changed by FILLING facts they did not carry (a record whose every fact was
	// already present is not counted - a run never rewrites a record it did not
	// change). A record the run took over from the bulk mirror is counted as
	// Attested* instead, so the two are disjoint.
	EnrichedWorks      int
	EnrichedRecordings int
	// EstimatesReplaced counts the recorded PREORDER-ESTIMATE runtimes a
	// released row replaced (estimate.go), on the ASIN merge or on enrichment.
	// It is not a disjoint counter: an enriched recording whose estimate was
	// replaced is also an EnrichedRecordings one, and a merge also a MergedASINs
	// one. The run's notes name a few, and those a chapter timeline kept.
	EstimatesReplaced int
	// RefreshedRecordings counts the PREORDER-ERA recordings a released row of
	// one of their own ASINs refreshed (refresh.go) - every one of them written,
	// since the refresh's stamp is what ends the state. RefreshedRuntimes,
	// RefreshedCovers, RefreshedChapters and RefreshedReleaseDates count the
	// fields it replaced; a refreshed recording is also an EnrichedRecordings
	// one, but a refreshed runtime is never an EstimatesReplaced one (that is
	// the ASIN merge's correction).
	RefreshedRecordings   int
	RefreshedRuntimes     int
	RefreshedCovers       int
	RefreshedChapters     int
	RefreshedReleaseDates int
	// MovedPreorderDates counts the preorder-era recordings whose release date
	// a row of their first ASIN moved without refreshing them - an unreleased
	// row, or a released one the refresh refused (refresh.go); each is also an
	// EnrichedRecordings one.
	MovedPreorderDates int
	// NarratorlessPreorders counts the recordings a run CREATED with no
	// narrators: a preorder whose listing names none yet (preorder.go). Each is
	// also a NewRecordings one.
	NarratorlessPreorders int
	// FilledNarrators counts the narrator-less recordings whose narrators a row
	// proven to be that production filled (fillNarrators): its own ASIN, or a
	// --copies-of attachment. Mostly not disjoint: a filled recording is
	// usually also an Enriched, Attested or (for a copy) CopiesAttached one. The
	// exception is an exact-ASIN attestation of a record it may not overwrite,
	// which fills the narrators and is counted here alone. Reported in a note of
	// its own, never in the refresh's.
	FilledNarrators int
	// AttestedWorks / AttestedRecordings count the bulk-mirror-only records a
	// USER-library run took over: the row's stated facts overwrote the mirror's
	// and the run's source entry was appended, so the record is user-attested
	// from now on (LICENSING.md's trust tiers; internal/importer/attest.go).
	// Counted even when no field changed - the attestation itself is the change,
	// and it is what a "libex-only records remaining" metric watches fall. Always
	// 0 for a libex run.
	AttestedWorks      int
	AttestedRecordings int
	// GenreWorks counts ALREADY-ATTESTED works a user-library row added genres
	// to - the additive genre rule (applyWorkGenres). Disjoint from
	// Attested*/Enriched*, which count the other branches of applyToWork.
	GenreWorks int
	// Conflicts counts rows a USER-library run refused because they contradicted
	// what a record already states (see recordingContradicts). The recorded value
	// stands - first writer wins - and this is the "flag for review" half of that
	// rule: the intake bot surfaces the count so a maintainer adjudicates rather
	// than the catalogue churning between two users. Always 0 for a libex run:
	// a bulk mirror disagreeing with the catalogue is expected source noise, not
	// something to put in front of a maintainer per import.
	//
	// It is the narrower of the two records a contradiction leaves. Every refused
	// row, in every tier, also WARNS and - when the run was given a worklist
	// (Options.Conflicts) - appends a Conflict row naming both values, which is
	// where a libex run's disagreements are read from (conflicts.go).
	Conflicts int
	// Credits counts the (person, role) contributor credits a run wrote onto a
	// work, whether it created that work or filled the field on an existing one.
	// It is the counter that makes role capture VISIBLE in a seed wave: the
	// qualifiers were previously stripped and discarded, so a wave summary that
	// did not report this would look identical whether roles were captured or
	// silently lost again.
	Credits int
	// SeriesPlacements counts works an enrichment run placed into an existing
	// series they were not yet a member of. Always 0 outside ModeEnrich.
	SeriesPlacements int
	// Matched counts enrichment (and genre-regeneration) rows whose ASIN located
	// a catalogued recording, whether or not the row then changed anything (a row
	// every one of whose facts was already recorded, and a row dropped for
	// contradicting the record, both count as matched). Always 0 outside
	// ModeEnrich and ModeRegenerateGenres.
	Matched int
	// NotInCatalog counts enrichment (and genre-regeneration) rows whose ASIN
	// matches nothing in the catalogue. They are ignored (neither mode creates),
	// so this is the expected outcome for the overwhelming majority of a large
	// export's rows. Always 0 outside ModeEnrich and ModeRegenerateGenres.
	NotInCatalog int
	// GenreChanges is one entry per work a ModeRegenerateGenres run changed, in
	// work order (the `--genre-changes` worklist; GenreTally counts it).
	// GenreWorksUnchanged counts the works a row reached and nothing changed,
	// GenreWorksNoRow the catalogued works no input row reached. All zero
	// outside ModeRegenerateGenres.
	GenreChanges        []GenreChange
	GenreWorksUnchanged int
	GenreWorksNoRow     int
	// GenreRowsContradicted counts the rows a ModeRegenerateGenres run refused as
	// genre evidence because they contradicted their recording's RUNTIME
	// (rowContradiction in the ASIN-merge scope, which never reads a release
	// date). GenreWorksNewer counts the works a row reached that were not judged
	// because their newest provenance is later than Options.RowsAsOf.
	GenreRowsContradicted int
	// GenreRowsAnotherBook counts the rows refused as genre evidence because their
	// ASIN names another book (rowTitleApart and rowAuthorsApart).
	GenreRowsAnotherBook int
	GenreWorksNewer      int
	// SkippedNoWork counts RECORDINGS-ONLY rows whose work is not in the
	// catalogue. That mode never creates a work, so those rows are dropped -
	// which makes this the counter that proves an excerpt, a trivia title or a
	// book we simply do not hold did NOT fall through to work creation. Always 0
	// outside ModeRecordingsOnly.
	SkippedNoWork int
	// SkippedTitleNoMatch is the SUBSET of SkippedNoWork whose title IS
	// catalogued but whose credits matched no work stored under it. The two
	// failures look identical in a counter and are not the same news: "we do not
	// hold this book" is the mode's expected answer on an unfiltered dump, while
	// "we hold this title and could not agree on who wrote it" is where a
	// title-matching or work-identity defect surfaces. Reported as its own
	// aggregate warning with examples. Always 0 outside ModeRecordingsOnly.
	SkippedTitleNoMatch int
	// SkippedDuplicateIdentity counts CREATE-path rows the duplicate-identity
	// guard refused: the row names a book the catalogue (or an earlier row of the
	// same run) already holds under a differently-spelled title, so no work was
	// created for it (dupidentity.go). Always 0 outside ModeCreate.
	//
	// It is disjoint from Skipped, which counts the ASIN dedup - that row is a
	// re-import of a record we hold and there is nothing to do; this row is a
	// DIFFERENT edition or listing of a book we hold under another title, and the
	// pair needs a human. Both are reported, and this one additionally names a few
	// examples and writes a conflict-worklist row per refusal, because it is a
	// review queue rather than a no-op.
	SkippedDuplicateIdentity int
	// SkippedUnsluggable counts rows skipped because names that slug to nothing
	// left them no identity: every individual author's name (missing-author) or
	// every narrator's (missing-narrator) is in a script the slug rule folds
	// away, and such a credit is left off rather than credited to the shared
	// catch-all (unrecorded.go). A LibriVox row is a worklist row instead
	// (author-unsluggable) and is not counted. Counted apart from the other
	// skips so a caller can say why an export of such books imported nothing
	// (internal/issueform's import composer), rather than blaming the file.
	SkippedUnsluggable int
	// SeriesClaimsDropped counts the series claims an ExistingSeriesOnly run
	// discarded because they would have FOUNDED a series. The row itself is
	// unaffected - it imports, and every other claim it makes is placed - so
	// this is disjoint from every row-skip counter. Always 0 without the option.
	SeriesClaimsDropped int
	// Attached counts the rows an AttachEditions create run ATTACHED to the
	// catalogued work already at the series position they claim, because they
	// are another edition of that same book (attach.go), counted only when a
	// recording was written or the ASIN merged - which the summary line already
	// counts as NewRecordings or MergedASINs, so that line reads exactly as
	// before. Always 0 without the option.
	Attached int
	// SkippedOccupied counts the rows an AttachEditions create run REFUSED at a
	// position the catalogue already holds (attach.go): a row that is not another
	// edition of the work there (skipped with a warning rather than planned as a
	// sibling work), or one attached without anything being written. It is read
	// off Skips (their position-claimed entries), so the printed count and the
	// --skipped worklist cannot disagree. Always 0 without the option.
	SkippedOccupied int
	// CopiesAttached counts the --copies-of rows merged onto their anchor's
	// recording (copies.go), a subset of MergedASINs. Always 0 without the
	// option.
	CopiesAttached int
	// Skips names the rows the run refused for a reason that has a refusal
	// code (refusalcodes.go), one entry per refused COPY with an ASIN or a
	// LibriVox project id (RowSkip carries whichever the row has): the parse
	// layer's malformed-ASIN, unmapped-region and credit refusals, an unmapped
	// language, SkippedOccupied's position-claimed, and the import-only codes -
	// identity-duplicate (the create path's duplicate-identity guard and the
	// LibriVox trailing-qualifier rule), missing-author, missing-title,
	// missing-narrator and the copy-* refusals of a --copies-of run (copies.go).
	// An entry whose ASIN the run recorded after all (a
	// sibling copy imported) is dropped. It is what `metaimport libex
	// --skipped` and `metaimport librivox import --skipped` write; an ASIN may
	// appear more than once, and a row stating neither key is not listed.
	Skips []RowSkip

	// RelocationSkips records relocation refusals independently of ASIN admission.
	// It includes parse refusals outside the candidate set, preserving input copies.
	RelocationSkips []RowSkip
	// SkippedRows counts rows the source's PARSE layer refused before planning
	// ever saw them (no well-formed ASIN, or a marketplace that does not map).
	// It is what makes the run's accounting reconcile: in enrichment mode the
	// rows read are exactly Matched + NotInCatalog + SkippedRows, so a row can
	// never vanish unexplained - which matters precisely because enrichment
	// reports its parse warnings in aggregate rather than per row. Set in both
	// modes, and by two layers whose counts ADD: libex's own parse layer (every
	// credit-side rule, and the only one that can refuse a row for a bad ASIN or
	// region) and runBooks' shared AI-credit gate, which covers every source
	// (refuseAIBooks). For a libex run the shared gate refuses nothing, because
	// the parse layer already has. A user-library row whose NARRATION is
	// synthetic is not counted here at all: it is admitted under the canonical
	// record and reported in Notes (synthetic.go).
	SkippedRows int
	// HonorificMerges lists every credit spelling the honorific rule resolved
	// onto a bare twin this run, as sorted "<credited> -> <bare>" lines
	// (honorific.go). It is reported for the same reason MergedASINs is
	// counted: the rule silently decides that two spellings are ONE HUMAN, which
	// is the least reversible thing an import does, and a wave's list is
	// something a maintainer can read in a minute and a diff of 40,000 files is
	// not. Empty when the rule never fired.
	HonorificMerges []string
	// CredentialMerges is the same list for the academic-credential fold
	// (credential.go): every credentialed spelling resolved onto a bare twin
	// this run ("Philip Zimbardo Ph.D. -> Philip Zimbardo"). Kept separate from
	// HonorificMerges because they are two different decisions about a name and
	// a maintainer auditing one is not auditing the other. Empty when the rule
	// never fired.
	CredentialMerges []string
	// DoubledCreditMerges is the same list for the list-scoped doubled-name
	// drop (dropListDoubles): every doubled spelling resolved onto the entry the
	// same credit list states ("XKarnation XKarnation -> XKarnation"). Empty
	// when the rule never fired.
	DoubledCreditMerges []string
	// Files names the pack files the run's flush created or rewrote,
	// data-relative and sorted (pack.Written.Wrote) - what a caller reporting
	// the run lists, since it did not write them itself (the intake bot's import
	// template). Empty for a dry run and for a run that changed nothing on disk.
	Files []string
	// Warnings are informational lines for books or fields that could not be
	// imported cleanly, in REPORTING order (planner.result): the run-level lines
	// first, then the per-row "asin/title: reason" ones - conflicts ahead of the
	// rest.
	Warnings []string
	// RunLevelWarnings is how many leading Warnings are run-level; the rest are
	// per-row (RowWarnings).
	RunLevelWarnings int
	// LibrivoxProjects counts the snapshot projects a LibriVox run selected
	// (its --ids), and LibrivoxIDsStamped the LibriVox reader and author ids it
	// recorded on people (librivox.go). Both 0 for every other source.
	LibrivoxProjects   int
	LibrivoxIDsStamped int
	// LibrivoxInProgress is the ids, ascending, of the selected projects
	// librivoxInProgress set aside that the catalogue does not hold (one it
	// holds counts as Skipped); nothing was written for them. LibrivoxRetired
	// is the ids of the selected project numbers LibriVox retired or holds
	// for reuse (librivoxRetiredNumber), set aside before either. Both empty
	// for every other source.
	LibrivoxInProgress []int
	LibrivoxRetired    []int
	// LibrivoxReadersSplit counts the readers minted at model.LibrivoxReaderSlug
	// because another reader id already held their name, and
	// LibrivoxReadersMoved the narrator credits a rerun moved off that holder
	// onto such a reader on a recording the catalogue already held (a project
	// imported before readers were keyed apart). Both 0 for every other source.
	LibrivoxReadersSplit int
	LibrivoxReadersMoved int
	// LibrivoxRestated is what the recording pass restated on the run's
	// LibriVox recordings, landed and held (librivoxrecording.go). Zero for
	// every other source.
	LibrivoxRestated LibrivoxRestated
	// LibrivoxReadersUnslugged counts the readers minted at
	// model.LibrivoxUnslugReaderSlug (`librivox-reader-<reader id>`) because
	// their name slugs to nothing. 0 for every other source.
	LibrivoxReadersUnslugged int
	// LibrivoxVariantsAttached counts the LibriVox rows attached to a work whose
	// title differs from theirs only by a leading article or punctuation, and
	// LibrivoxFallbackSlugs the works created at `librivox-<id>` for a non-Latin
	// title (librivoxmatch.go). LibrivoxWorklist is every LibriVox row
	// the run skipped for a person to resolve, in row order: re-importing the
	// project id once its work is settled lands it. A project the catalogue
	// already holds is on it (first, in project order) when a translator id
	// of its is left uncredited (same-name-author): re-importing it once the
	// person is settled credits them. All zero for other sources.
	LibrivoxVariantsAttached int
	LibrivoxFallbackSlugs    int
	// LibrivoxReviewedPlaced counts the LibriVox rows a reviewed decision placed
	// (librivoxreviewed.go): attached to the work it names, or minted on their own.
	LibrivoxReviewedPlaced int
	// LibrivoxAuthorVariants counts the LibriVox rows attached to a work of
	// their title whose author LibriVox spells with more or fewer words
	// (librivoxauthors.go rule 1). 0 for other sources.
	LibrivoxAuthorVariants int
	LibrivoxWorklist       []LibrivoxWorklistEntry
	// LibrivoxAuthorPairs is the worklist's people half: two author ids of
	// the run one courtesy title apart, kept as people of their own (or held
	// by rule 2, LibrivoxPairAuthor.Person ""), for a person to merge or
	// confirm (librivoxpeople.go rule 1b).
	LibrivoxAuthorPairs []LibrivoxAuthorPair
	// LibrivoxAuthorSplits is the worklist's other people half: author ids
	// the run filed at their author-id form (model.LibrivoxAuthorSlug) beside
	// a same-name person they are kept apart from, for a person to merge or
	// confirm (librivoxpeople.go rule 4).
	LibrivoxAuthorSplits []LibrivoxAuthorSplit
	// UnrecordedCredits is every author, translator or other role credit a
	// landed row of ANY source states that the run did not record, in row
	// order: the row attached to a work that does not name the person, and a
	// create run never edits a catalogued work's credits (attachRowAuthors). A
	// person such a credit would have created is not created (an orphan
	// record, meta#2760), so these are kept for recording-level credits
	// (meta#2752) to pick up. A credit whose name slugs to nothing carries
	// Reason "unsluggable", whether the row attached or created its work, and
	// so does a narrator whose name slugs to nothing (Roles ["narrator"]): no
	// importer credits the shared catch-all person (unrecorded.go, meta#2778).
	// A row the --attach-editions rule attaches reports its credits here too.
	UnrecordedCredits []UnrecordedCredit
	// ISBNRecordings counts the recordings, each once, that gained an ISBN from a
	// row with nothing else to write there: an exact-ASIN row meeting an
	// already-attested recording or one this run landed that ASIN on, or an
	// ASIN-less row passing attachRowISBNs. An ISBN that rides a merge, a fill or an
	// attestation is counted by that outcome instead.
	ISBNRecordings int
	// ISBNsMirrorOnly counts the ASIN-less rows that passed every other test of
	// attachRowISBNs, state a value the claim would take, and were refused because
	// the recording is bulk-mirror-only (isbn-not-attached: mirror-only). The match
	// identifies nothing, so it may not end that status. Not in Produced: nothing
	// was written.
	ISBNsMirrorOnly int
	// Notes are aggregated lines about what a run DID, where the doing is a
	// decision a reader should see rather than something that went wrong -
	// today, the AI-narration fold (synthetic.go). They are kept apart from
	// Warnings on purpose: the intake bot reads a non-empty warning list as
	// evidence that entries fell out of the export, and a note is the opposite
	// claim.
	Notes []string
}

// Produced counts the outcomes that mean a run actually CHANGED the tree: it
// created records, merged a re-release ASIN into one, attested a
// bulk-mirror-only record on the submitter's behalf (LICENSING.md's trust tiers
// - an export whose every book is already catalogued still takes those records
// over, and reporting that as "nothing new" would silently discard it), or added
// an ISBN to a recording it did not otherwise touch.
//
// It lives beside the counters rather than at the caller that asks the question
// (internal/issueform's import composer, which branches its duplicate verdict on
// it) so that adding a counter here is visibly a decision about this verdict too.
//
// Deliberately excluded: Skipped, SkippedDuplicateIdentity and SkippedUnsluggable,
// which are all the
// opposite of a change (the second is a REFUSAL that its caller reports on its own
// terms - see internal/issueform's import composer), and the
// Enriched*/Matched/NotInCatalog family, which only a libex mode ever sets.
// FilledNarrators is included: a user-library row of a catalogued ASIN that
// fills a narrator-less recording (fillNarrators) changed the tree.
func (s Summary) Produced() int {
	return s.NewWorks + s.NewRecordings + s.NewPeople + s.NewSeries + s.MergedASINs +
		s.AttestedWorks + s.AttestedRecordings + s.GenreWorks + s.ISBNRecordings + s.StoreLinksAdded +
		s.FilledNarrators
}

// RowWarnings is the per-row tail of Warnings: the lines that each name one
// export row and why it fell out or was refused, conflicts first.
func (s Summary) RowWarnings() []string {
	return s.Warnings[min(s.RunLevelWarnings, len(s.Warnings)):]
}
