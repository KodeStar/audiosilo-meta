// Package model defines the on-disk entity types, the slug rules every id
// follows, and PackLocation, the address a problem report names an entity by.
// It has no dependency on validation or storage; both metacheck and metabuild
// build on it.
//
// This package is PUBLIC API: it is consumed by the sibling audiosilo-sidecars
// tool as an ordinary module dependency (and reached through pkg/check's
// exported Catalog), so its exported surface is a contract.
package model

import (
	"encoding/json"
	"fmt"
)

// Kind identifies an entity type.
type Kind string

const (
	KindWork       Kind = "work"
	KindRecording  Kind = "recording"
	KindPerson     Kind = "person"
	KindSeries     Kind = "series"
	KindCharacters Kind = "characters"
	KindRecaps     Kind = "recaps"
	// KindDescription is the works-community entry's spoiler-free description
	// member. Singular, because one work has ONE description - the member name is
	// the kind, and pkg/check's communityMembers is where the two meet.
	KindDescription Kind = "description"
	// KindPositionScale is the works-community entry's position_scale member:
	// the ruler its characters and recaps are numbered on (PositionScale).
	KindPositionScale Kind = "position_scale"
)

// Source records the provenance of a record. Every entity carries at least one.
type Source struct {
	Type       string `json:"type"`
	Ref        string `json:"ref,omitempty"`
	ImportedAt string `json:"imported_at,omitempty"`
}

// PersonXref holds cross-references to external databases for a person.
type PersonXref struct {
	Wikidata    string `json:"wikidata,omitempty"`
	Openlibrary string `json:"openlibrary,omitempty"`
	Audible     string `json:"audible,omitempty"`
}

// Person entity kinds. The zero value (an absent kind) means an individual
// person; the named kinds exist to mark the records that are not one. See
// schema/person.schema.json - nothing infers the first three, so an empty Kind
// is "unclassified or an individual", never a guess.
//
// KindEntitySynthetic is the one kind a writer sets by itself, and it can only
// ever land on ONE record: the canonical synthetic-voice person every
// AI-narration credit folds onto (internal/importer/synthetic.go). It says the
// record names a text-to-speech production rather than an individual, which is
// a fact about the credit rather than a classification somebody made.
const (
	KindEntityPerson    = "person"
	KindEntityGroup     = "group"
	KindEntityPublisher = "publisher"
	KindEntitySynthetic = "synthetic"
)

// PersonKinds is the person.kind vocabulary, in the schema enum's own order. It
// is the ONE list every consumer reads (internal/issueform's correction
// allowlist, the drift guard against the schema), so a kind added to the enum
// cannot be accepted in one door and rejected in another.
func PersonKinds() []string {
	return []string{KindEntityPerson, KindEntityGroup, KindEntityPublisher, KindEntitySynthetic}
}

// Person is an author and/or narrator.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is the entity kind (see the KindEntity* constants). Empty means
	// the record was never classified, which reads as an individual person.
	Kind     string `json:"kind,omitempty"`
	SortName string `json:"sort_name,omitempty"`
	// Description says who the person is, in our own words (PEOPLE-DESCRIPTIONS.md);
	// PersonDescriptionProblems is the rule for its text.
	Description string      `json:"description,omitempty"`
	Xref        *PersonXref `json:"xref,omitempty"`
	// LibrivoxReaderID / LibrivoxAuthorID are the person's LibriVox catalogue
	// ids (two namespaces: a reader and an author are numbered apart). A
	// LibriVox import keys people on them, so a rerun never mints a second
	// record; pkg/check holds each unique across the dataset. 0 = none.
	LibrivoxReaderID int `json:"librivox_reader_id,omitempty"`
	LibrivoxAuthorID int `json:"librivox_author_id,omitempty"`
	// LibrivoxReaderAliases / LibrivoxAuthorAliases are further LibriVox ids
	// this person answers to, each in its namespace: LibriVox lists some people
	// under two records, and a person is one record. An import resolves an alias
	// to this record as it does the record's own id, so a second id cannot mint
	// a twin. THE RULE, stated here and pointed at from everywhere else: only an
	// evidenced decision writes these lists, never an importer (no run records a
	// second id on a person). LibrivoxReaderID and LibrivoxAuthorID stay the
	// record's own ids, the ones its slug (PersonIDMatches) and the LibriVox-shaped
	// feed state. Sorted ascending, each unique across every id and alias of its
	// namespace (pkg/check).
	LibrivoxReaderAliases []int `json:"librivox_reader_aliases,omitempty"`
	LibrivoxAuthorAliases []int `json:"librivox_author_aliases,omitempty"`
	// BirthYear / DeathYear are the years the person was born and died, as a
	// source stated them (today LibriVox's author dob/dod): a signed year, a
	// negative one BC, 0 = not stated. There is no year 0, so the zero value
	// can never be a real year; pkg/check holds DeathYear >= BirthYear.
	BirthYear int `json:"birth_year,omitempty"`
	DeathYear int `json:"death_year,omitempty"`
	// Portraits references fanart.tv's illustrations of this person, one URL
	// per style (portraits.go). A REFERENCE, not data: the image is fanart.tv's
	// and licensed by it, so the record holds a URL as a recording holds its
	// cover_url (LICENSING.md). Written by cmd/metaportraits from fanart.tv's
	// feed; pkg/check holds each URL to its key and to this record's slug or one
	// that redirects here. nil = none.
	Portraits *PersonPortraits `json:"portraits,omitempty"`
	License   string           `json:"license"`
	Sources   []Source         `json:"sources"`
}

// Contributor roles: the controlled vocabulary of
// schema/common.schema.json #/$defs/credit_role. Authorship and narration are
// deliberately absent - a Credit never restates what Work.Authors and
// Recording.Narrators already model.
//
// TestCreditRolesCoverSchemaEnum pins these against the embedded schema, so a
// role added to the enum without a constant here (or the reverse) fails a test
// rather than drifting.
const (
	RoleAdaptation   = "adaptation"
	RoleAfterword    = "afterword"
	RoleContributor  = "contributor"
	RoleEditor       = "editor"
	RoleForeword     = "foreword"
	RoleIllustrator  = "illustrator"
	RoleIntroduction = "introduction"
	RolePreface      = "preface"
	RoleTranslator   = "translator"
)

// Credit is one role-qualified contributor credit on a work: a person slug and
// the role a source stated for them. A person may hold several credits on one
// work (different roles), but never the same role twice - see pkg/check.
type Credit struct {
	Person string `json:"person"`
	Role   string `json:"role"`
}

// WorkXref holds cross-references to external databases for a work.
type WorkXref struct {
	Wikidata    string   `json:"wikidata,omitempty"`
	Openlibrary string   `json:"openlibrary,omitempty"`
	Goodreads   string   `json:"goodreads,omitempty"`
	ISBN        []string `json:"isbn,omitempty"`
}

// Work is the abstract book.
type Work struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	// AlternateTitles are other titles this one book is published or known under
	// (a retitled re-release, a regional title, another spelling): search finds
	// the work by them, and Title stays the one it leads with. Never the title
	// itself (pkg/check), never a decorated listing.
	AlternateTitles []string `json:"alternate_titles,omitempty"`
	Authors         []string `json:"authors"`
	Credits         []Credit `json:"credits,omitempty"`
	Language        string   `json:"language"`
	FirstPublished  string   `json:"first_published,omitempty"`
	Description     string   `json:"description,omitempty"`
	Genres          []string `json:"genres,omitempty"`
	// TranslationOf links a TRANSLATION to the work(s) it translates, as a set
	// of work slugs. Stated evidence only, never inferred; almost always one
	// element (an array so a translated omnibus of two originals fits).
	TranslationOf []string  `json:"translation_of,omitempty"`
	Xref          *WorkXref `json:"xref,omitempty"`
	// AddedAt is when the work entered the database, stamped at creation
	// rather than derived from git history, which pack files cannot support
	// (a pack's add-date is not its entries'). It is a plain YYYY-MM-DD date
	// everywhere except for records dated by the one-time backfill, which
	// carry the commit's full RFC 3339 timestamp verbatim so the release
	// artifact's bytes survive the storage migration unchanged.
	AddedAt string   `json:"added_at,omitempty"`
	License string   `json:"license"`
	Sources []Source `json:"sources"`

	// Recordings is populated by the loader, not read from work.json. In the
	// pack layout the recordings are a map inside the work's entry; see
	// pkg/pack.WorkEntry, which keeps this wire shape untouched.
	Recordings []*Recording `json:"-"`
}

// ASIN pairs a region with a region-scoped Audible identifier.
type ASIN struct {
	Region string `json:"region"`
	ASIN   string `json:"asin"`
}

// ISBNRef is one ISBN on a recording, optionally scoped to the marketplace
// region it identifies the production in. Region is empty when the source did
// not state one, which is the ordinary case.
//
// It has two on-disk spellings, and only two: a bare string (region unstated)
// and {"region":..,"isbn":..} (region known). The custom (Un)MarshalJSON below
// is what keeps them one type. The bare string is not merely the legacy form,
// it is the SCALE form - every importer and the issue-form composer write it,
// and one canonical line beats the object's four against the pack size caps
// once enrichment starts filling ISBNs in bulk.
type ISBNRef struct {
	Region string `json:"region,omitempty"`
	ISBN   string `json:"isbn"`
}

// isbnObject is the object spelling of an ISBNRef: a defined type over the same
// struct, so it inherits the fields and tags but not the methods below (which is
// what stops encoding/json recursing into them).
type isbnObject ISBNRef

// UnmarshalJSON accepts either spelling: a JSON string is an ISBN with no
// region, an object is the region-scoped form. Anything else is an error, which
// the schema has already rejected before a decode is ever reached.
//
// An entry that decodes cleanly to an EMPTY ISBN is an error too, and that one
// is not merely belt and braces: `null` is a documented no-op for
// json.Unmarshal (it leaves the value untouched and returns nil), and `{}` and
// `""` are just as quiet, so all three would otherwise yield a zero ISBNRef
// with no error at all. Inside this repo the schema rejects them first, but
// pkg/model is a public dependency (audiosilo-sidecars), and a consumer
// decoding a record without validating it must not be handed an identifier that
// silently is not there.
func (r *ISBNRef) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		r.Region, r.ISBN = "", s
	} else {
		var o isbnObject
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		*r = ISBNRef(o)
	}
	if r.ISBN == "" {
		return fmt.Errorf("model: isbn entry %s states no isbn", b)
	}
	return nil
}

// MarshalJSON emits the bare string whenever the region is unstated, so a value
// that came off disk as a string goes back as one. One state, one spelling.
func (r ISBNRef) MarshalJSON() ([]byte, error) {
	if r.Region == "" {
		return json.Marshal(r.ISBN)
	}
	return json.Marshal(isbnObject(r))
}

// ISBNRefOf reads one element of an ALREADY-DECODED raw isbn[] - a `string` or a
// `map[string]any` out of a generic JSON decode - into an ISBNRef. ok is false
// for anything else, and for an element that states no ISBN.
//
// It lives here, beside UnmarshalJSON, because it is the same contract asked of
// a different input, and the repo has three consumers of it: the importer's
// raw-map enrichment writers, the issue-form correction path, and any external
// reader of a pack entry. Spelled separately in each, a spelling added to one
// would silently read as absent in the others - the failure mode the person-slug
// rule exists to prevent, and the reason PersonSlug is a leaf here too.
// TestISBNRefOfAgreesWithUnmarshal pins the two readers against each other.
func ISBNRefOf(v any) (ISBNRef, bool) {
	switch e := v.(type) {
	case string:
		if e == "" {
			return ISBNRef{}, false
		}
		return ISBNRef{ISBN: e}, true
	case map[string]any:
		isbn, _ := e["isbn"].(string)
		if isbn == "" {
			return ISBNRef{}, false
		}
		region, _ := e["region"].(string)
		return ISBNRef{Region: region, ISBN: isbn}, true
	}
	return ISBNRef{}, false
}

// RegionPublisher is one region's imprint of a production. The recording's own
// Publisher field stays the publisher of record; this list holds the OTHER
// regions, and never restates it - see pkg/check.
type RegionPublisher struct {
	Region    string `json:"region"`
	Publisher string `json:"publisher"`
}

// Chapter is one chapter of a recording, on the recording's own timeline.
type Chapter struct {
	Title    string `json:"title"`
	StartMS  int64  `json:"start_ms"`
	LengthMS int64  `json:"length_ms"`
	// AudioURL is the audio file this chapter IS, for a recording published as
	// one file per section (a LibriVox section's archive.org MP3). pkg/check
	// requires the recording's LibrivoxID beside it.
	AudioURL string `json:"audio_url,omitempty"`
	// Readers is who reads THIS chapter (person slugs, each one of the
	// recording's narrators), for a recording whose chapters are read by
	// different people. When no chapter of a recording carries readers, who
	// reads which chapter is unstated - except that a recording with ONE
	// narrator is read by them throughout; once one chapter does, a chapter
	// without them states none.
	Readers []string `json:"readers,omitempty"`
	// SectionNumber is the source's own number for the chapter (LibriVox's
	// section_number), set only where it differs from the 1-based position:
	// nil means the position is the number. A pointer because
	// LibriVox numbers some projects from 0.
	SectionNumber *int `json:"section_number,omitempty"`
}

// RecordingLinks is where a recording is published, each URL as its source
// stated it (https only): the catalogue page, a zip of every file, the podcast
// feed, and the text the recording reads from (LibriVox's url_text_source) on a
// LibriVox recording; and the product page in a STORE that sells the recording
// outside the identifier-derived retailers (storelinks.go: Audiobook Guild,
// GraphicAudio), on a recording a store listing stated.
type RecordingLinks struct {
	Librivox string `json:"librivox,omitempty"`
	Zip      string `json:"zip,omitempty"`
	RSS      string `json:"rss,omitempty"`
	Text     string `json:"text,omitempty"`
	// AudiobookGuild and GraphicAudio are store product pages, as the store
	// states them. pkg/check holds each to its store's host (StoreLinkOK)
	// and unique across the dataset.
	AudiobookGuild string `json:"audiobookguild,omitempty"`
	GraphicAudio   string `json:"graphicaudio,omitempty"`
}

// Recording is a specific narration/production of a work.
type Recording struct {
	ID   string `json:"id"`
	Work string `json:"work"`
	// Narrators is absent (nil) only on a preorder whose listing names no
	// narrator yet (schema: never an empty list), so it is omitted when empty.
	Narrators []string `json:"narrators,omitempty"`
	Abridged  bool     `json:"abridged"`
	// AbridgedKnown preserves an explicitly stated false. A true Abridged value
	// always states abridgement, including values built by older Go callers.
	AbridgedKnown bool   `json:"-"`
	Language      string `json:"language"`
	RuntimeMin    int    `json:"runtime_min,omitempty"`
	ReleaseDate   string `json:"release_date,omitempty"`
	Publisher     string `json:"publisher,omitempty"`
	// Publishers holds the other regions' imprints of this same production;
	// Publisher above stays the publisher of record.
	Publishers []RegionPublisher `json:"publishers,omitempty"`
	ASIN       []ASIN            `json:"asin,omitempty"`
	ISBN       []ISBNRef         `json:"isbn,omitempty"`
	CoverURL   string            `json:"cover_url,omitempty"`
	Chapters   []Chapter         `json:"chapters,omitempty"`
	// LibrivoxID is the LibriVox project id this recording IS (0 = not a
	// LibriVox recording): the identity a LibriVox import deduplicates on,
	// unique across the dataset. ArchiveID is the Internet Archive item holding
	// its files, Links where it is published.
	LibrivoxID int             `json:"librivox_id,omitempty"`
	ArchiveID  string          `json:"archive_id,omitempty"`
	Links      *RecordingLinks `json:"links,omitempty"`
	// CopyrightYear is the year of the text's copyright as the source stated it
	// (LibriVox's copyright_year): a signed year, negative BC, 0 = not stated.
	// A fact about the recorded TEXT edition, kept on the recording and never
	// written onto Work.FirstPublished, which another source may own.
	CopyrightYear int `json:"copyright_year,omitempty"`
	// LibrivoxTitle is the LibriVox project's own title, repeat markers and
	// spelling kept ("Metamorphosis (version 2)"); the work's Title is the
	// work's. LibrivoxGenres is the project's own genre names, verbatim, in
	// LibriVox's order (LICENSING.md's public-domain exception) - never the
	// work's Genres. Both require LibrivoxID (pkg/check).
	LibrivoxTitle  string   `json:"librivox_title,omitempty"`
	LibrivoxGenres []string `json:"librivox_genres,omitempty"`
	// Credits are the recording's own role credits (a LibriVox project's
	// translator): a fact about this production, not the work, in the same
	// (person, role) shape as Work.Credits.
	Credits []Credit `json:"credits,omitempty"`
	// AddedAt is when the recording entered the database, in the same two
	// accepted shapes as Work.AddedAt.
	AddedAt string   `json:"added_at,omitempty"`
	License string   `json:"license"`
	Sources []Source `json:"sources"`
}

// SeriesWork is one work's membership in a series, with its ordering position.
type SeriesWork struct {
	Work     string `json:"work"`
	Position string `json:"position"`
}

// SeriesXref holds cross-references to external databases for a series.
type SeriesXref struct {
	Wikidata  string `json:"wikidata,omitempty"`
	Goodreads string `json:"goodreads,omitempty"`
}

// Series is an ordered set of works.
type Series struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Authors []string     `json:"authors,omitempty"`
	Works   []SeriesWork `json:"works"`
	// TranslationOf links a TRANSLATED series to the series it translates, as
	// a set of series slugs - a series-level claim, independent of any
	// work-level pairing.
	TranslationOf []string `json:"translation_of,omitempty"`
	// Ordering is which reading order THIS series' positions state (one of
	// SeriesOrderings). Empty means unstated.
	Ordering string `json:"ordering,omitempty"`
	// OrderingOf names the franchise's PRIMARY ordering, set only on a variant
	// ordering of it. The schema requires Ordering beside it.
	OrderingOf string      `json:"ordering_of,omitempty"`
	Xref       *SeriesXref `json:"xref,omitempty"`
	License    string      `json:"license"`
	Sources    []Source    `json:"sources"`
}

// Series orderings: the controlled vocabulary of
// schema/common.schema.json #/$defs/series_ordering. An author's preferred
// order and a recommended listening order are both OrderingRecommended; the
// series NAME keeps the exact wording.
//
// TestSeriesOrderingsCoverSchemaEnum pins these against the schema.
const (
	OrderingPublication   = "publication"
	OrderingChronological = "chronological"
	OrderingRecommended   = "recommended"
)

// SeriesOrderings is the series.ordering vocabulary, in the schema enum's own
// order. Like PersonKinds it is the ONE list every consumer reads, so an
// ordering added to the enum cannot be accepted in one door and rejected in
// another.
func SeriesOrderings() []string {
	return []string{OrderingPublication, OrderingChronological, OrderingRecommended}
}

// OrderingPrimary is the id of the PRIMARY ordering of the family the series
// states it belongs to: the series its ordering_of names, else the series
// itself. Two series with one OrderingPrimary are two reading orders of one
// franchise by their own statement. It reads the field and nothing else - it
// does not follow a chain or check the target is live (pkg/check's link rules
// do).
func (s *Series) OrderingPrimary() string {
	if s.OrderingOf != "" {
		return s.OrderingOf
	}
	return s.ID
}

// Position is a spoiler position within a work's own timeline. Chapter is the
// logical (edition-independent) work chapter, 1-based; 0 means front matter or
// knowledge carried from earlier books in a series.
type Position struct {
	Chapter int `json:"chapter"`
}

// CharacterXref holds cross-references to external databases for a character. A
// shared wikidata QID is how a recurring character is linked across the per-work
// character files of a series.
type CharacterXref struct {
	Wikidata  string `json:"wikidata,omitempty"`
	Goodreads string `json:"goodreads,omitempty"`
}

// Character is one spoiler-tagged, community-authored character entry.
type Character struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Aliases     []string       `json:"aliases,omitempty"`
	Role        string         `json:"role,omitempty"`
	Reveal      Position       `json:"reveal"`
	Description string         `json:"description,omitempty"`
	Xref        *CharacterXref `json:"xref,omitempty"`
}

// Characters is the per-work sidecar holding a work's character entries. It
// lives in the CC BY-SA layer, decoupled from the CC0 core work record.
type Characters struct {
	Work       string      `json:"work"`
	Characters []Character `json:"characters"`
	License    string      `json:"license"`
	Sources    []Source    `json:"sources"`
}

// Recap is one position-keyed "story so far" summary. Through is the position
// the recap is safe to show at (the listener has finished that chapter).
type Recap struct {
	Through Position `json:"through"`
	Scope   string   `json:"scope,omitempty"`
	Text    string   `json:"text"`
}

// Recaps is the per-work sidecar holding a work's recaps. It lives in the CC
// BY-SA layer, decoupled from the CC0 core work record. InShort is a one-
// paragraph whole-book refresher (ending included) and Ending states how the
// book closes; both are optional.
type Recaps struct {
	Work    string   `json:"work"`
	Recaps  []Recap  `json:"recaps"`
	InShort string   `json:"in_short,omitempty"`
	Ending  string   `json:"ending,omitempty"`
	License string   `json:"license"`
	Sources []Source `json:"sources"`
}

// PositionScale is the ruler a work's characters and recaps sidecars are numbered
// on: the book's length in the units AUTHORING.md's position model counts it by.
// A position is the book's own (five acts, 44 chapters, nine sections), a recording
// tracks whatever it tracks, and a consumer gating on the listener's track needs
// both ends of that translation to place one on the other.
//
// It is the works-community entry's `position_scale` member and holds exactly the
// wire shape: GET /works/{id} serves these three fields, and audiosilo-server
// mirrors them by hand. Work is the entry key, set by the loader, so the member
// rides a slug tombstone with its neighbours and is never read from the file.
type PositionScale struct {
	Work   string `json:"-"`
	Length int    `json:"length"`
	Unit   string `json:"unit"`
	// Partial says the sidecar stops short of Length on purpose.
	Partial bool `json:"partial,omitempty"`
}

// PositionScaleUnits is the position_scale.unit vocabulary, in the schema enum's own
// order: the ONE list a Go reader takes it from. TestPositionScaleUnitsAreTheSchemaEnum
// pins it to the schema, and the OpenAPI document's restatement is pinned to it.
func PositionScaleUnits() []string {
	return []string{"act", "chapter", "entry", "episode", "letter", "part", "piece", "poem", "scene", "section", "track"}
}

// Description is the per-work sidecar holding a work's spoiler-free
// description - the paragraph a stranger reads before deciding to listen. It
// lives in the CC BY-SA layer, decoupled from the CC0 core work record.
//
// Deliberately NOT the same thing as Work.Description (a CC0 field nothing
// writes) or as Recaps.InShort (which states the ending): this text is gated by
// no position and reveals nothing past the opening act.
type Description struct {
	Work    string   `json:"work"`
	Text    string   `json:"text"`
	License string   `json:"license"`
	Sources []Source `json:"sources"`
}

// Catalog is the fully loaded, in-memory dataset.
type Catalog struct {
	Works      []*Work
	People     []*Person
	Series     []*Series
	Characters []*Characters
	Recaps     []*Recaps
	// Descriptions is the works-community `description` member, one per work
	// that carries one. Named for the SLICE it is; the member (and the kind) is
	// singular - see KindDescription.
	Descriptions []*Description
	// PositionScales is the works-community `position_scale` member, one per work
	// that states one.
	PositionScales []*PositionScale
	// Redirects is the slug tombstone table (data/redirects.json): which
	// retired slug now stands for which record above. It is nil for a tree
	// that carries no table, which reads as "no redirects" everywhere.
	Redirects Redirects
}
