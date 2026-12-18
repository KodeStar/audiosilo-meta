// Package issueform turns a GitHub issue-form submission into the canonical
// data-tree records a hand-authored pull request would carry. It parses the
// rendered issue body (### <label> headings), composes work/recording/person/
// series records (add-work, add-recording), applies a single-field correction
// (correct-data) or a batch of them (correction-batch), or places a community sidecar attachment (characters/recaps),
// deduplicating against the existing catalog. It reuses internal/importer's
// building blocks (slug rules, ASIN normalization, name splitting) so a form
// submission is indistinguishable from a direct edit, and returns a
// machine-readable Result the intake workflow branches on.
//
// SECURITY: the issue body and any fetched attachment are treated strictly as
// untrusted data. Nothing in a submission is ever executed or evaluated;
// attachments are fetched over HTTPS from a pinned host allowlist with a size
// cap (see fetch.go) and only ever JSON-decoded and schema-validated.
package issueform

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/audit"
	"github.com/kodestar/audiosilo-meta/internal/importer"
	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
	"github.com/kodestar/audiosilo-meta/pkg/redirects"
)

// Status is the outcome of processing a submission.
type Status string

const (
	// StatusOK means records were composed, formatted, and validated cleanly.
	StatusOK Status = "ok"
	// StatusDuplicate means the submission's ASIN/ISBN/slug already exists.
	StatusDuplicate Status = "duplicate"
	// StatusNeedsHuman means the submission is well-formed but cannot be applied
	// mechanically (an unresolved reference, a complex correction, a disagreement
	// with a recorded value).
	StatusNeedsHuman Status = "needs-human"
	// StatusInvalid means the submission is malformed (missing required field,
	// unchecked license box, bad JSON, failed validation).
	StatusInvalid Status = "invalid"
)

// Result is the machine-readable outcome written to stdout by cmd/metaissue.
// Template is the normalized routing template the submission was processed as
// (add-work, add-recording, correct-data, correction-batch, characters, recaps,
// import); the intake workflow reads it for the pull-request title/body and license layer.
type Result struct {
	Status   Status   `json:"status"`
	Template string   `json:"template,omitempty"`
	License  string   `json:"license,omitempty"`
	Files    []string `json:"files"`
	Messages []string `json:"messages"`
	// NeedsHuman is the part of an OK verdict a maintainer still has to apply:
	// the correction-batch form applies what it can in one pull request and lists
	// the rest here, so the intake workflow comments them on the issue and labels
	// it data:needs-human after the pull request opens. Empty on every other
	// template, and on a batch that applied everything.
	NeedsHuman []string `json:"needs_human,omitempty"`
	// Changes is the correction-batch form's per-change outcome, in submission
	// order; absent on every other template.
	Changes []ChangeResult `json:"changes,omitempty"`
}

// MarshalJSON owns the two WIRE guarantees, on the type rather than in any one
// producer because several build a Result (the no-routing-label verdict in
// cmd/metaissue is a literal, and every non-ok verdict leaves Files nil):
//
//   - Files always serializes as [] (never null), so a jq over .files[] never
//     errors on a JSON null. (The intake workflow lists the pull request's
//     files from the tree it commits, which the libex fill can widen past this
//     list.)
//   - messages is BOUNDED (wireMessages), because the workflow renders it
//     verbatim into a pull-request body or an issue comment, both of which
//     GitHub stops at 65,536 characters: an import of a large library raises
//     hundreds of warnings, and a message can echo submitted text of any
//     length. When the bound bit, the complete list rides beside it as
//     all_messages, which the workflow's log prints and nothing renders.
//
// In Go the Result keeps every message; only the wire form is bounded. The
// alias avoids infinite recursion.
func (r Result) MarshalJSON() ([]byte, error) {
	type alias Result
	w := struct {
		alias
		AllMessages []string `json:"all_messages,omitempty"`
	}{alias: alias(r)}
	if w.Files == nil {
		w.Files = []string{}
	}
	if head := wireMessages(r.Messages); !slices.Equal(head, r.Messages) {
		w.Messages, w.AllMessages = head, r.Messages
	}
	// The remainder is rendered into an issue comment, so it is bounded the same
	// way (it is at most maxBatchChanges lines by construction, each clipped).
	w.NeedsHuman = wireMessages(r.NeedsHuman)
	return json.Marshal(w)
}

// Fetcher fetches the bytes of a URL (used for issue-form file attachments),
// refusing a body over maxBytes - the cap is the CALLER's, because it depends on
// which form the file came from (fetch.go). It is injectable so tests never touch
// the network; the default (fetch.go) is HTTPS-only and host-pinned.
type Fetcher func(url string, maxBytes int64) ([]byte, error)

// Options configures a run.
type Options struct {
	// DataDir is the data root (the Profile's family roots).
	DataDir string
	// Profile is the TREE PROFILE of DataDir (pack.Profile): which families this
	// root deliberately holds. The zero value is pack.ProfileAll - one root
	// holding the whole database - so every existing caller is unchanged.
	//
	// It is threaded to the store the submission is composed through and to the
	// post-write validation, and it decides which TEMPLATES are in scope: a form
	// that writes a family this root does not hold belongs on the other
	// repository, and the verdict says so (templateBelongsElsewhere).
	Profile pack.Profile
	// WorksDB is the path to a built meta.sqlite release artifact, used to answer
	// the one question a root without the works family cannot: does this
	// sidecar's entry key name a live CORE work slug (see worksdb.go)? It is
	// consulted ONLY when Profile does not hold pack.FamilyWorks; where the works
	// family is in the tree, the catalogue load already answers and the artifact
	// would be a second, staler opinion.
	WorksDB string
	// LibrivoxReviewed replaces the importer's embedded reviewed decisions for the identity
	// gate (importer.LibrivoxOwnWorkHomes); nil reads the embedded file, which is what every
	// real run does. A test's own table goes here.
	LibrivoxReviewed map[int]importer.LibrivoxReview
	// Template is the issue-form template id (add-work, add-recording,
	// correct-data, correction-batch, characters, recaps, import). A leading "data:" and legacy
	// aliases are accepted.
	Template string
	// Body is the raw rendered issue-form markdown body.
	Body string
	// Date is the YYYY-MM-DD stamp for composed sources. Defaults to today (UTC).
	Date string
	// Fetch resolves attachment URLs. Defaults to the pinned HTTPS fetcher.
	Fetch Fetcher
	// SeriesLookup is handed to the bulk importer by the IMPORT template alone
	// (importer.Options.SeriesLookup, seriespos.go): a library export names the
	// series a file is tagged with and very often no part number, and the lookup
	// is what turns that into a placement instead of a warning. nil is the
	// default and means the rule is off, so every other template and every
	// existing caller is unchanged.
	SeriesLookup importer.SeriesPositionLookup
	// SeriesLookupLimit bounds those lookups per submission; 0 takes the
	// importer's own default cap.
	SeriesLookupLimit int
	// ContentTypes is asked, on the two add forms (add-work, add-recording),
	// what kind of product each submitted ASIN is; one listed as anything but a
	// book is refused `invalid` (contenttype.go). nil is off, and every other
	// template ignores it.
	ContentTypes ContentTypeLookup
}

// recRef locates a recording by its work and recording slugs. It is the
// importer's type: both writers address a recording the same way, because a
// recording has no identity of its own - it is a key inside its work's
// composite entry - and out.go already shares every record shape the two paths
// have in common.
type recRef = importer.RecRef

// composer accumulates the writes, messages, and status for one submission.
type composer struct {
	dataDir string
	// profile is the tree profile dataDir was opened under. It decides which
	// families may be written and how the WORK-EXISTENCE question is answered
	// (resolveWorkKey), and it is what the post-write validation loads with.
	profile pack.Profile
	// worksDB is the release artifact standing in for a core tree this root does
	// not hold, or nil. Only resolveWorkKey reads it.
	worksDB *worksDB
	date    string
	fetch   Fetcher
	// seriesLookup / seriesLookupLimit ride through to the bulk importer on the
	// IMPORT path alone (Options.SeriesLookup). nil is off.
	seriesLookup      importer.SeriesPositionLookup
	seriesLookupLimit int
	// contentTypes is Options.ContentTypes, read by refuseNonBook. nil is off.
	contentTypes ContentTypeLookup
	// store is the write layer: composed records land as pack entries and
	// nothing reaches disk until flush. Its reads are queued-write-first, so a
	// submission that writes a work and then its first recording composes both
	// into one works-family entry.
	store *pack.Store

	// Identity maps seeded from the existing catalog for dedup.
	people  map[string]bool
	works   map[string]*model.Work
	series  map[string]*model.Series
	asinRec map[string]recRef // ASIN -> the recording carrying it
	// isbnRec maps an ISBN to the recording carrying it, keyed through
	// isbnKey: an ISBN-10's check digit is X or x in the schema, and the two
	// are one identifier.
	isbnRec map[string]recRef
	// printISBN maps each of a work's print ISBN keys (model.Work.PrintISBNKeys) to
	// that work's slug. No recording may claim one, the rule pkg/check enforces.
	printISBN map[string]string

	// redirects is the tree's own slug TOMBSTONE table, off the same load: read by
	// resolveWorkKey and by every minting path (internal/importer/tombstone.go).
	// A profile carrying no tombstone table leaves it empty, and the artifact
	// carries the answer there instead.
	redirects model.Redirects
	// redirectsChanged is set when a composed change added a tombstone to
	// redirects (a title correction's retitle alias, aliasRetitle), so flush writes
	// the table back and the bot's pull request carries it.
	redirectsChanged bool
	// links is the catalogue as pkg/check's link rules read it (check.NewLinkView),
	// built on the first link judgement (compose_links.go), since most corrections
	// never make one.
	links check.LinkView
	// retiredNoted is the set of retired slugs noteRetired has already reported, so
	// a person the form names twice (an author who also narrates) is noted once.
	retiredNoted map[string]bool
	// joinedNoted is the set of joins under another stored name noteJoined has
	// already reported.
	joinedNoted map[importer.SeriesNameJoin]bool

	// identity is the normalized-identity index over the catalogue, taken from the
	// load that seeded the dedup maps rather than built here (check.Result.Identity).
	// It is the same index the bulk importer's create guard reads, so the two writers
	// cannot disagree about what one book is (dupidentity.go).
	identity *check.WorkIdentity
	// reviewed is Options.LibrivoxReviewed.
	reviewed map[int]importer.LibrivoxReview
	// ownWorks are the reviewed LibriVox own-work homes the identity gate sets apart
	// (importer.LibrivoxOwnWorkHomes), off the same load.
	ownWorks map[string]bool

	// seriesAuthors is the member-author evidence of every catalogued series: the
	// importer's rule for which same-named series a book may join
	// (importer.SeriesAuthorIndex), so the form and the importer place one book in
	// one series. It is built on the first series lookup (seriesIndex) from
	// catalog, since most templates never make one; nil admits every series.
	seriesAuthors *importer.SeriesAuthorIndex
	// apart is the reviewed merge-people rejections (audit.ReviewedDistinct)
	// resolved through redirects, off the same load (loadExisting): the
	// same-person rule the work-slug, takeover and series gates decide by never
	// reads two people a review separated as one author, as the importer's
	// does not. nil keeps nothing apart.
	apart   *importer.PeopleApart
	catalog *model.Catalog
	// personName indexes the catalogue's person names by id, built on first use
	// (nameOf).
	personName map[string]string
	// formSeries memoizes seriesForForm per series name: one submission is one
	// row, so a name resolves once however many gates ask.
	formSeries map[string]formSeries

	// submissionASINs is the set of normalized ASINs THIS submission stated in
	// its own ASIN field, filled by parseASINs. provenance.go checks a libex
	// marker against it, so a marker can only vouch for a book the submission
	// actually identifies. Nil until an ASIN is parsed (lookups on a nil map are
	// fine), so a form with no ASIN field never mints a typed libex source.
	submissionASINs map[string]bool

	// queued counts the entries this submission wrote through the store. The
	// store's queue is not introspectable, and "nothing to write" is a verdict,
	// so the count is kept here.
	queued int
	// wrote is the pack files flush actually rewrote, data-relative - the
	// composer's own flush, or the bulk importer's on the import template.
	wrote    []string
	messages []string
	status   Status
	// noop is set by failNoop, so a scoped correction (applyCorrection) can tell
	// "already says that" apart from the other duplicate verdict, an identifier
	// recorded on ANOTHER record, which is a disagreement for a maintainer.
	noop bool
	// needsHuman and changes are the correction-batch verdict's remainder and
	// per-change outcomes (Result.NeedsHuman, Result.Changes).
	needsHuman []string
	changes    []ChangeResult
}

// Process turns one issue-form submission into records and returns the outcome.
// It never returns an error; every failure is encoded in the Result so the
// intake workflow can comment it back. The returned Result carries the
// normalized routing template (Result.Template) so the workflow does not
// re-derive it.
func Process(opts Options) Result {
	r := process(opts)
	if r.Template == "" {
		r.Template = normalizeTemplate(opts.Template)
	}
	r.License = licenseLayer(r.Template)
	return r
}

// licenseLayer names the license layer the composed records carry, keyed off the
// normalized routing template: the community expressive sidecars (characters/
// recaps) are CC BY-SA 4.0, every core template (work/recording/correction/
// import) is CC0-1.0. Go owns this classification (the schema enforces the same
// split structurally); the intake workflow reads Result.License for the pull-
// request body instead of re-deriving it in bash.
func licenseLayer(tmpl string) string {
	switch tmpl {
	case "characters", "recaps":
		return licenseBySALabel + " (community expressive layer)"
	default:
		return "CC0-1.0 (factual core)"
	}
}

func process(opts Options) Result {
	tmpl := normalizeTemplate(opts.Template)
	date := opts.Date
	if date == "" {
		date = time.Now().UTC().Format("2006-01-02")
	}
	fetch := opts.Fetch
	if fetch == nil {
		fetch = defaultFetch
	}

	profile := opts.Profile
	if !profile.Valid() {
		return Result{Status: StatusInvalid, Messages: []string{fmt.Sprintf("unknown tree profile %q", string(profile))}}
	}
	// An unknown template is judged FIRST, because writeFamilies answers for one
	// with the core families (its default) and the profile gate below would then
	// tell a submitter their nonexistent form belongs on the other repository.
	// The switch's own default stays as an unreachable backstop sharing this
	// verdict, so the one contributor-facing message cannot drift.
	if !normalizedTemplates[tmpl] {
		return unknownTemplate(opts.Template)
	}
	// A form that writes a family this root does not hold is refused BEFORE
	// anything is opened or parsed: the submission is fine, it is simply on the
	// wrong repository, and the verdict names the right one.
	if msg := templateBelongsElsewhere(tmpl, profile); msg != "" {
		return Result{Status: StatusNeedsHuman, Messages: []string{msg}}
	}

	c := &composer{
		reviewed:  opts.LibrivoxReviewed,
		dataDir:   opts.DataDir,
		profile:   profile,
		date:      date,
		fetch:     fetch,
		people:    map[string]bool{},
		works:     map[string]*model.Work{},
		series:    map[string]*model.Series{},
		asinRec:   map[string]recRef{},
		isbnRec:   map[string]recRef{},
		printISBN: map[string]string{},

		seriesLookup:      opts.SeriesLookup,
		seriesLookupLimit: opts.SeriesLookupLimit,
		contentTypes:      opts.ContentTypes,
	}
	// The artifact is opened only where it is the answer to a question the tree
	// cannot answer, so a core run never touches it (see Options.WorksDB).
	if opts.WorksDB != "" && !profile.Has(pack.FamilyWorks) {
		wdb, err := openWorksDB(opts.WorksDB)
		if err != nil {
			// needs-human for the same reason a legacy tree is: the submission is
			// fine, the bot's own inputs are not.
			return Result{Status: StatusNeedsHuman, Messages: []string{err.Error()}}
		}
		defer func() { _ = wdb.Close() }()
		c.worksDB = wdb
	}
	store, err := openStore(opts.DataDir, profile, tmpl)
	if err != nil {
		// needs-human, not invalid: the submission is fine, the repository is
		// mid-migration. StatusInvalid is the contributor-fault verdict, and the
		// intake workflow would tell a submitter THEIR form was wrong.
		return Result{Status: StatusNeedsHuman, Messages: []string{err.Error()}}
	}
	c.store = store
	sections := parseBody(opts.Body)

	// The import template hands the tree to the bulk importer, which writes and
	// validates it itself and loads the catalogue through a store of its own - so
	// it is dispatched BEFORE loadExisting, whose dedup maps would otherwise be a
	// SECOND whole-catalogue load held live for the importer's entire run. The
	// store is still opened above: its legacy-layout refusal is the verdict.
	if tmpl == "import" {
		c.importLibrary(sections)
		if c.status == "" {
			c.status = StatusOK
		}
		return Result{Status: c.status, Files: c.fileList(), Messages: c.messages}
	}
	c.loadExisting()

	switch tmpl {
	case "add-work":
		c.addWork(sections)
	case "add-recording":
		c.addRecording(sections)
	case "correct-data":
		c.correctData(sections)
	case "correction-batch":
		c.correctBatch(sections)
	case "characters":
		c.addSidecar(sections, model.KindCharacters)
	case "recaps":
		c.addSidecar(sections, model.KindRecaps)
	default:
		return unknownTemplate(opts.Template)
	}

	// A terminal status (duplicate/needs-human/invalid) short-circuits: never
	// write partial records for a submission we are not accepting.
	if c.failed() {
		return Result{Status: c.status, Messages: c.messages, Changes: c.changes}
	}
	// A takeover wrote through the importer, which flushed and validated the tree
	// itself - as the import template does - so there is nothing left to flush.
	if len(c.wrote) > 0 {
		return Result{Status: StatusOK, Files: c.fileList(), Messages: c.messages}
	}
	if c.queued == 0 {
		return Result{Status: StatusInvalid, Messages: appendIfEmpty(c.messages, "nothing to write")}
	}

	if msg := c.flush(); msg != "" {
		return Result{Status: StatusInvalid, Messages: append(c.messages, msg)}
	}
	if probs := c.validate(); len(probs) > 0 {
		return Result{Status: StatusInvalid, Messages: append(c.messages, probs...)}
	}
	return Result{Status: StatusOK, Files: c.fileList(), Messages: c.messages, NeedsHuman: c.needsHuman, Changes: c.changes}
}

// loadExisting seeds the dedup maps from the committed data tree.
//
// It loads THROUGH the store, so the catalogue read and the submission's own
// entry reads share one walk and one parse of each pack.
func (c *composer) loadExisting() {
	// The reviewed pairs resolve through the tombstone table this load reads,
	// on every way out of it, as the importer's planner does.
	defer func() { c.apart = importer.NewPeopleApart(audit.ReviewedDistinct(), c.redirects) }()
	res := check.LoadStore(c.store)
	// The normalized-identity index comes OFF the load (its own duplicate census
	// builds it), so the add-work gates probe the index this load already has instead
	// of cleaning every catalogued title a second time - see identityIndex, which
	// substitutes an empty index when a load produced none.
	c.identity = res.Identity
	cat := res.Catalog
	if cat == nil {
		return
	}
	c.ownWorks = importer.LibrivoxOwnWorkHomes(cat.Works, c.reviewed)
	c.redirects = cat.Redirects
	for _, p := range cat.People {
		c.people[p.ID] = true
	}
	for _, w := range cat.Works {
		c.works[w.ID] = w
		for _, key := range w.PrintISBNKeys() {
			c.printISBN[key] = w.ID
		}
		for _, r := range w.Recordings {
			ref := recRef{Work: w.ID, Rec: r.ID}
			for _, a := range r.ASIN {
				// FIRST wins, as the importer's locateASIN decides it, so an ASIN a
				// broken tree records twice names the same record on both sides of
				// the takeover.
				if _, taken := c.asinRec[a.ASIN]; !taken {
					c.asinRec[a.ASIN] = ref
				}
			}
			for _, isbn := range r.ISBN {
				// Indexed by the ISBN value: a submitted identifier is a
				// duplicate of a recorded one whether or not the record
				// scopes it to a region.
				c.isbnRec[isbnKey(isbn.ISBN)] = ref
			}
		}
	}
	for _, s := range cat.Series {
		c.series[s.ID] = s
	}
	c.catalog = cat
}

// seriesIndex is the catalogue's series author evidence, built on first use.
func (c *composer) seriesIndex() *importer.SeriesAuthorIndex {
	if c.seriesAuthors == nil && c.catalog != nil {
		c.seriesAuthors = importer.NewSeriesAuthorIndex(c.catalog, c.apart)
	}
	return c.seriesAuthors
}

// coreFamilies are the CC0 families every template may touch: a work, its
// recordings, the people they credit, and the series they sit in.
var coreFamilies = []pack.Family{pack.FamilyWorks, pack.FamilyPeople, pack.FamilySeries}

// writeFamilies are the families a template writes. Gating per template rather
// than on the union matters during the dual-layout window: works-community
// converts on its own schedule, and an add-work submission that never touches a
// sidecar must not be refused because that family is still legacy.
func writeFamilies(tmpl string) []pack.Family {
	switch tmpl {
	case "characters", "recaps":
		// The sidecar entry only; the compose path reads the work from the
		// catalogue but writes nothing outside works-community.
		return []pack.Family{pack.FamilyWorksCommunity}
	default:
		return coreFamilies
	}
}

// openStore opens dataDir for the families tmpl writes, refusing a legacy one
// before anything is composed (pack.OpenForProfile owns that rule). The clause it
// appends names who refused, since the wrapped error only says what is wrong
// with the tree.
//
// The profile is the root's, not a per-template narrowing: it says which families
// this tree HOLDS, while writeFamilies says which of them this submission
// touches. A template whose families the profile does not hold never reaches
// here - templateBelongsElsewhere refused it - so the two can never disagree.
func openStore(dataDir string, p pack.Profile, tmpl string) (*pack.Store, error) {
	s, err := pack.OpenForProfile(dataDir, p, writeFamilies(tmpl)...)
	if err != nil {
		return nil, fmt.Errorf("%w (the intake bot writes the pack layout only)", err)
	}
	return s, nil
}

// The two repositories the database is split across, named in the verdict that
// sends a submission to the other one. They are contributor-facing URLs (the
// template chooser), not API endpoints.
const (
	coreRepoIssues      = "https://github.com/KodeStar/audiosilo-meta/issues/new/choose"
	communityRepoIssues = "https://github.com/KodeStar/audiosilo-meta-community/issues/new/choose"
)

// templateBelongsElsewhere reports why tmpl cannot be processed against a root
// with this profile, or "" when it can.
//
// The rule is DERIVED from writeFamilies rather than being a second list of
// which forms are "core" and which are "community": a template belongs here iff
// every family it writes is one this root holds. So ProfileCommunity admits the
// two sidecar forms and nothing else, ProfileCore admits everything but them,
// and ProfileAll - one tree holding the whole database - admits all six, which
// is what this repository is today.
//
// It is only ever asked of a KNOWN template (Process refuses the rest first),
// because writeFamilies answers for an unknown one with the core families.
func templateBelongsElsewhere(tmpl string, p pack.Profile) string {
	for _, f := range writeFamilies(tmpl) {
		if p.Has(f) {
			continue
		}
		if f == pack.FamilyWorksCommunity {
			return fmt.Sprintf("the %s form contributes to the CC BY-SA community layer, which this data root does not hold - "+
				"open it on the community repository instead: %s", tmpl, communityRepoIssues)
		}
		return fmt.Sprintf("the %s form contributes to the CC0 factual core, which this data root does not hold - "+
			"open it on the core repository instead: %s", tmpl, coreRepoIssues)
	}
	return ""
}

// putEntry marshals v and queues it as family f's entry for slug. It returns
// false and fails the run on a marshal error, so a caller writes
// `if !c.putEntry(...) { return }`.
func (c *composer) putEntry(f pack.Family, slug string, v any) bool {
	data, err := json.Marshal(v)
	if err != nil {
		c.fail(StatusInvalid, "marshal %s entry %q: %v", f.Root(), slug, err)
		return false
	}
	if err := c.store.Upsert(f, slug, data); err != nil {
		c.fail(StatusInvalid, "queue %s entry %q: %v", f.Root(), slug, err)
		return false
	}
	c.queued++
	return true
}

// putNewEntry queues a record the submission is CREATING, refusing to write over
// an entry that is already there.
//
// The guard is not belt-and-braces: the dedup maps come from check.Load's
// Catalog, which is best-effort. An entry the loader could not decode is
// reported as a problem but is ABSENT from the Catalog, so the composer's
// duplicate check passes and the create path would replace the whole entry -
// for a work, destroying every recording it held - while the run reported ok,
// because what it wrote back is itself valid. The verdict is needs-human: the
// submission is fine, the repository is not.
func (c *composer) putNewEntry(f pack.Family, slug string, v any) bool {
	taken, err := c.store.Has(f, slug)
	if err != nil {
		c.fail(StatusInvalid, "read %s entry %q: %v", f.Root(), slug, err)
		return false
	}
	if taken {
		c.fail(StatusNeedsHuman, "an entry already exists at %s but is missing from the loaded catalogue; "+
			"a maintainer must run metacheck and fix what it reports before this can be composed",
			c.entryLocation(f, slug, ""))
		return false
	}
	return c.putEntry(f, slug, v)
}

// entryRaw reads family f's entry for slug into a mutable map, queued-write
// first. found is false when there is no such entry; ok is false when the run
// has already been failed (a read or decode error).
func (c *composer) entryRaw(f pack.Family, slug string) (obj map[string]any, found, ok bool) {
	raw, found, err := c.store.Get(f, slug)
	if err != nil {
		c.fail(StatusInvalid, "read %s entry %q: %v", f.Root(), slug, err)
		return nil, false, false
	}
	if !found {
		return nil, false, true
	}
	obj, err = pack.DecodeEntry(raw)
	if err != nil {
		c.fail(StatusInvalid, "parse %s entry %q: %v", f.Root(), slug, err)
		return nil, false, false
	}
	return obj, true, true
}

// entryLocation names where an entity lives: the pack file plus the entry key
// (and the recording key inside it). It is the MAINTAINER-facing address form,
// and every intake message is maintainer-facing - a verdict is read by whoever
// has to act on it, and acting means opening a file. The importer's per-row
// warnings use the entity form instead (see importer.recLabel), because a
// warning is a run report with nothing to open.
func (c *composer) entryLocation(f pack.Family, slug, recSlug string) string {
	loc := model.PackLocation{Family: f.Root(), Slug: slug, RecSlug: recSlug}
	ref, err := c.store.Locate(f, slug)
	if err != nil {
		// Only reachable for a family the store may not touch, where naming the
		// entry is still more use than naming nothing.
		return "entry " + slug
	}
	loc.Pack = ref.Path()
	return "data/" + loc.String()
}

// recLocation names a recording inside its work's composite entry.
func (c *composer) recLocation(ref recRef) string {
	return c.entryLocation(pack.FamilyWorks, ref.Work, ref.Rec)
}

// dedupIdentifiers fails when any of the submission's ASINs or ISBNs already
// resolves to a recording in the catalog, returning dup=true so the caller stops
// before composing anything. asinHint is appended to the ASIN-duplicate message:
// the add-work path steers the submitter to the add-recording form,
// add-recording passes "".
//
// The verdict depends on the matched records' TRUST TIER (LICENSING.md), and it
// is decided over EVERY matched ASIN at once, so the order a submitter listed
// them in cannot change it: any matched recording someone has attested makes the
// submission an ordinary duplicate (StatusDuplicate, as it always was); matches
// on two different recordings are conflicting evidence for a maintainer; and
// matches that all name ONE recording that is still bulk-mirror-only are the case
// the user-overwrite rule is written for - a person attesting, by ASIN, a book
// nobody has attested yet - so the gate returns the planned TAKEOVER
// (takeover.go) for the caller to apply. An ISBN match on a mirror-only record is
// not an ASIN match, and routes to a maintainer saying so (failDuplicate).
func (c *composer) dedupIdentifiers(asins []outASIN, isbns []model.ISBNRef, asinHint string) (t *takeover, dup bool) {
	matched := map[string]recRef{}
	var keys []string
	for _, a := range asins {
		if ref, ok := c.asinRec[a.ASIN]; ok {
			if _, seen := matched[a.ASIN]; !seen {
				matched[a.ASIN] = ref
				keys = append(keys, a.ASIN)
			}
		}
	}
	if len(keys) > 0 {
		sort.Strings(keys)
		for _, k := range keys {
			if ref := matched[k]; !c.bulkMirrorOnly(ref) {
				c.fail(StatusDuplicate, "ASIN %s already exists (duplicate of %s)%s", k, c.recLocation(ref), asinHint)
				return nil, true
			}
		}
		first := matched[keys[0]]
		for _, k := range keys[1:] {
			if other := matched[k]; other != first {
				c.fail(StatusNeedsHuman, "your ASINs name two different recordings, both seeded from %s: "+
					"%s is recorded at %s and %s at %s - a maintainer checks which edition this submission is",
					seededFrom(slices.Concat(c.recordingSources(first), c.recordingSources(other))),
					keys[0], c.recLocation(first), k, c.recLocation(other))
				return nil, true
			}
		}
		return c.planTakeover(first, keys[0], asins, isbns), true
	}
	// Keyed on the ISBN VALUE, so a submission that scopes its ISBN to a region
	// still collides with a recorded bare one: they are one identifier in two
	// spellings, and the index (loadExisting) reads the recorded side the same
	// way.
	for _, isbn := range isbns {
		if ref, ok := c.isbnRec[isbnKey(isbn.ISBN)]; ok {
			c.failDuplicate(ref, "ISBN "+isbn.ISBN, "ISBN %s already exists (duplicate of %s)", isbn.ISBN, c.recLocation(ref))
			return nil, true
		}
		if work, held := c.printISBN[isbnKey(isbn.ISBN)]; held {
			c.fail(StatusDuplicate, "%s", printISBNRefusal(isbn.ISBN, work))
			return nil, true
		}
	}
	return nil, false
}

// printISBNRefusal is the words of every form's refusal of a recording ISBN a work
// holds as its print ISBN. Each door keeps the status it gives any claimed ISBN.
func printISBNRefusal(isbn, work string) string {
	return fmt.Sprintf("ISBN %s already exists as the print ISBN of work %q, so a recording cannot carry it; state the audiobook's own ISBN", isbn, work)
}

// isbnKey folds an ISBN to the form the dedup index compares on. NormalizeISBN
// (which both the index's source records and a typed form field have already
// been through) strips the separators an ISBN is printed with but leaves case
// alone, and the schema accepts an ISBN-10 check digit as either X or x - so
// without this a recorded 012345678X and a submitted 012345678x are two keys
// for one identifier. The submission then walks past every duplicate gate and
// is written, and metacheck's own case-insensitive rule (pkg/check normISBN)
// rejects the tree afterwards: the submitter gets a raw uniqueness violation
// instead of the duplicate-or-takeover verdict the gate exists to give them.
// Same fold, same reason, as the importer's claimISBNs.
func isbnKey(isbn string) string { return strings.ToUpper(isbn) }

// failDuplicate records the terminal verdict for an ADD-FORM submission that
// collides with the catalogued recording at ref by something OTHER than an
// ASIN - how names what it matched by, for the message. The status is chosen by
// that record's trust tier: an attested record is a plain duplicate (the
// caller's message), and a bulk-mirror-only one goes to a maintainer, because
// the takeover the user-overwrite rule grants is keyed on an ASIN match alone
// (failMirrorSeed) - with the record's ASINs named, since adding one to the
// submission turns it into a takeover.
func (c *composer) failDuplicate(ref recRef, how, format string, args ...any) {
	c.failDuplicateOf(ref, how, c.recordingASINs(ref), format, args...)
}

// failDuplicateUnhinted is failDuplicate for a submission no ASIN could turn
// into a takeover - a correction, which is about ANOTHER record - so the
// mirror-seed verdict carries no "add its ASIN" advice.
func (c *composer) failDuplicateUnhinted(ref recRef, how, format string, args ...any) {
	c.failDuplicateOf(ref, how, "", format, args...)
}

// failDuplicateOf is the one body of both: asins is the advice to name, or "".
func (c *composer) failDuplicateOf(ref recRef, how, asins, format string, args ...any) {
	if c.bulkMirrorOnly(ref) {
		c.failMirrorSeed(c.recordingSeedLead(ref), how, asins)
		return
	}
	c.fail(StatusDuplicate, format, args...)
}

// failNoop is the verdict for a submission that states exactly what the record
// it addresses ALREADY says. It is a plain duplicate, with no tier lookup, and
// that is the whole point of its existing separately from failDuplicate.
//
// failDuplicate's tier branch answers "you are the first person to attest a
// record only the mirror has stated, so your data is wanted there, but a
// maintainer decides" - true and useful when the collision is with a DIFFERENT
// record. Asked of the record the submitter is correcting, it is false twice
// over: nothing needs replacing (the fact is identical), and the correction path
// can rewrite a record, which is exactly what it does. Since the bulk-mirror seed
// is the dominant population, routing every such no-op to a maintainer with an
// untrue explanation would be the common case, not the edge.
func (c *composer) failNoop(format string, args ...any) {
	c.noop = true
	c.fail(StatusDuplicate, format+" - nothing to change", args...)
}

// failDuplicateWork is failDuplicate for a WORK-level collision on the add-work
// form - the slug gate and the two title-identity gates (dupidentity.go), which
// fire when a submission names a book the catalogue holds under a DIFFERENT
// edition (a fresh ASIN and a different narrator set pass the identifier gate).
// how names what the collision was found by. The tier question is the same one,
// asked of the work record rather than a recording, and so is the answer: a
// title match is not an ASIN match, so a work only the mirror has ever stated
// goes to a maintainer rather than being closed as a duplicate or taken over.
//
// A work the catalogue load could not decode is absent from c.works and reads as
// not-overwritable, the same safe answer bulkMirrorOnly gives.
func (c *composer) failDuplicateWork(workSlug, how, format string, args ...any) {
	if w := c.works[workSlug]; w != nil && model.BulkMirrorOnly(w.Sources) {
		c.failMirrorSeed(mirrorSeedLead(c.entryLocation(pack.FamilyWorks, workSlug, ""), w.Sources), how, workASINs(w))
		return
	}
	c.fail(StatusDuplicate, format, args...)
}

// mirrorSeedLead is the sentence every mirror-seed verdict opens with: the
// record at location, whose sources are sources, names the mirror(s) that
// seeded it (seededFrom), so a LibriVox record is never said to come from
// libex.
func mirrorSeedLead(location string, sources []model.Source) string {
	return location + " was seeded from " + seededFrom(sources) + " and no user has attested it yet"
}

// recordingSeedLead is mirrorSeedLead for the catalogued recording at ref.
func (c *composer) recordingSeedLead(ref recRef) string {
	return mirrorSeedLead(c.recLocation(ref), c.recordingSources(ref))
}

// recordingSources is the catalogued recording at ref's sources, nil when the
// loaded catalogue does not hold it.
func (c *composer) recordingSources(ref recRef) []model.Source {
	if r := c.recordingAt(ref); r != nil {
		return r.Sources
	}
	return nil
}

// mirrorNames is the name a verdict gives each bulk-mirror source type.
var mirrorNames = map[string]string{
	model.SourceLibexImport:  "libex",
	model.SourceLibrivox:     "LibriVox",
	model.SourceStoreListing: "store listing",
}

// seededFrom names the bulk mirror(s) among sources as a verdict states them:
// "the libex mirror", "the LibriVox mirror", or "the libex and LibriVox
// mirrors" for a record both seeded. Every bulk-mirror source type has a name
// (TestMirrorNamesCoverTheBulkMirrorTier). Sources naming no mirror read "a
// bulk mirror": the import note, whose summary counts attestations without
// their sources, asks for exactly that.
func seededFrom(sources []model.Source) string {
	var names []string
	for _, s := range sources {
		name, ok := mirrorNames[s.Type]
		if ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	switch len(names) {
	case 0:
		return "a bulk mirror"
	case 1:
		return "the " + names[0] + " mirror"
	}
	return "the " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " mirrors"
}

// failMirrorSeed is the verdict for a submission that meets a record which is
// still nothing but a bulk-mirror seed (lead, its mirrorSeedLead), but meets it
// by something other than an ASIN it carries (how). The submitter's data is wanted, and the message says so
// rather than calling it a duplicate - but the user-overwrite rule takes a record
// over on an ASIN match and on nothing weaker (LICENSING.md, rule 2): a title,
// an ISBN or a narrator set can meet a record that is not this edition at all.
// asins are the record's own ASINs, named so a submitter holding the same
// edition can add the one that turns this into a takeover the bot applies; ""
// leaves that advice out.
func (c *composer) failMirrorSeed(lead, how, asins string) {
	msg := lead + ", but your submission matched it by " + how + ", not by an ASIN it " +
		"carries - the intake bot applies a submission over a mirror seed only when the submission names one of " +
		"that record's ASINs (LICENSING.md, \"Trust tiers and the user-overwrite rule\"), so a maintainer decides this one"
	if asins != "" {
		msg += "; if it is the same edition, edit the issue to add its ASIN (" + asins + ") and the bot will " +
			"apply your data over the seed"
	}
	c.fail(StatusNeedsHuman, "%s", msg)
}

// bulkMirrorOnly reports whether the catalogued recording at ref is still
// nothing but a bulk-mirror seed. It is the intake side's only tier test, and it
// asks pkg/model rather than comparing source-type strings of its own.
//
// A recording the catalogue load could not decode is absent from c.works and
// reads as false: not overwritable, which is the safe answer for a record whose
// provenance we cannot see.
func (c *composer) bulkMirrorOnly(ref recRef) bool {
	r := c.recordingAt(ref)
	return r != nil && model.BulkMirrorOnly(r.Sources)
}

// recordingAt is the catalogued recording at ref, or nil when the loaded
// catalogue does not hold it.
func (c *composer) recordingAt(ref recRef) *model.Recording {
	w := c.works[ref.Work]
	if w == nil {
		return nil
	}
	for _, r := range w.Recordings {
		if r.ID == ref.Rec {
			return r
		}
	}
	return nil
}

// flush writes every queued entry, performing any due pack or directory splits.
// Returns a non-empty error message on an I/O failure.
func (c *composer) flush() string {
	w, err := c.store.Flush()
	if err != nil {
		return fmt.Sprintf("write packs: %v", err)
	}
	c.wrote = w.Wrote
	if c.redirectsChanged {
		if err := redirects.Write(c.dataDir, c.redirects); err != nil {
			return fmt.Sprintf("write %s: %v", pack.RedirectsFile, err)
		}
		c.wrote = append(c.wrote, pack.RedirectsFile)
	}
	return ""
}

// validate runs the full metacheck over the tree after writing and returns any
// problems as messages. The tree is green on main, so any problem is caused by
// this submission's writes.
func (c *composer) validate() []string {
	res := check.LoadProfile(c.dataDir, c.profile)
	if res.OK() {
		return nil
	}
	msgs := make([]string, 0, len(res.Problems))
	for _, p := range res.Problems {
		msgs = append(msgs, p.String())
	}
	return msgs
}

// fileList returns the pack files flush rewrote, data/-prefixed and sorted, plus
// data/redirects.json when a retitle alias was added to it. It is what the intake
// workflow commits, so it names FILES rather than entries - one pack usually
// carries several of a submission's records.
func (c *composer) fileList() []string {
	out := make([]string, 0, len(c.wrote))
	for _, rel := range c.wrote {
		out = append(out, "data/"+rel)
	}
	sort.Strings(out)
	return out
}

// fail sets the terminal status and appends a formatted message. The first
// terminal status wins; later notes still accumulate.
func (c *composer) fail(status Status, format string, args ...any) {
	if c.status == "" || c.status == StatusOK {
		c.status = status
	}
	c.messages = append(c.messages, fmt.Sprintf(format, args...))
}

// failed reports whether a terminal status has already been set, so a compose
// path can stop rather than build on a half-composed submission. It is not
// specific to one status: a person record that could not be created fails
// needs-human, and the work that would have credited it must not be written
// either.
func (c *composer) failed() bool {
	return c.status != "" && c.status != StatusOK
}

// note appends an informational message without changing the status.
func (c *composer) note(format string, args ...any) {
	c.messages = append(c.messages, fmt.Sprintf(format, args...))
}

// source builds the `user` provenance stamp for a composed record from the
// form's free-text sources/evidence field. Composition paths call sources()
// (provenance.go) instead, which adds a typed entry when the field carries a
// machine-written lookup marker.
func (c *composer) source(ref string) outSource {
	return outSource{Type: sourceUser, Ref: strings.TrimSpace(ref), ImportedAt: c.date}
}

// getOrCreatePerson returns the slug for a person name, emitting a new person
// record when the slug is not already in the catalog or this run.
//
// The id comes from model.PersonSlug - the same call the bulk importer mints
// with and pkg/check verifies against - rather than from a bare Slugify, so a
// name whose slug is an API route literal lands on the one variant both rules
// accept ("Search" -> search-person). fellBack is the empty-slug case, which
// this path still REFUSES rather than folding onto the shared catch-all: a form
// names one person, and the submitter can respell them.
func (c *composer) getOrCreatePerson(name, sourceRef string) (string, bool) {
	slug, ok := c.personSlugOf(name)
	if !ok {
		c.fail(StatusInvalid, "name %q produced an empty slug", name)
		return "", false
	}
	if c.people[slug] {
		// A retired slug names its survivor (personSlugOf), and says so.
		if base, _ := model.PersonSlug(name); base != slug {
			c.noteRetired(model.RedirectPeople, base, slug)
		}
		return slug, true
	}
	c.people[slug] = true
	// Kind comes from the NAME and only ever decides one record: the canonical
	// synthetic-voice person a folded narration credit names (the same
	// importer.PersonKindFor call the bulk importer mints with, so a record
	// created by a form and one created by an import are the same record). Every
	// other kind stays a classification, made by a maintainer batch or the
	// correct-data form.
	if !c.putNewEntry(pack.FamilyPeople, slug, outPerson{
		ID: slug, Name: strings.TrimSpace(name), Kind: importer.PersonKindFor(name),
		License: licenseCC0, Sources: c.sources(sourceRef),
	}) {
		return "", false
	}
	return slug, true
}

// personSlugOf is the READ-ONLY half of person resolution: the slug name
// resolves to without creating anything - model.PersonSlug's, or, when that slug
// was RETIRED onto a live record, the survivor (internal/importer/tombstone.go).
// ok is false when the name has no slug of its own (slug is then PersonSlug's
// fallback). Every lookup that must agree with getOrCreatePerson asks it.
func (c *composer) personSlugOf(name string) (slug string, ok bool) {
	slug, fellBack := model.PersonSlug(name)
	if fellBack {
		return slug, false
	}
	if !c.people[slug] {
		if to, retired := c.redirects.Survivor(model.RedirectPeople, slug); retired && c.people[to] {
			return to, true
		}
	}
	return slug, true
}

// normalizeTemplate maps a template id (possibly "data:"-prefixed or a legacy
// alias) to the canonical form used by the switch in Process.
func normalizeTemplate(t string) string {
	t = strings.TrimSpace(strings.ToLower(t))
	t = strings.TrimPrefix(t, "data:")
	switch t {
	case "add-work", "work":
		return "add-work"
	case "add-recording", "recording":
		return "add-recording"
	case "correct-data", "correction", "correct":
		return "correct-data"
	case "correction-batch", "corrections":
		return "correction-batch"
	case "add-characters", "characters":
		return "characters"
	case "add-recaps", "recaps":
		return "recaps"
	case "import", "import-library":
		return "import"
	default:
		return t
	}
}

// routingTemplates is the set of "data:<t>" label suffixes that name an intake
// template, in the canonical routing form Process accepts. It deliberately
// EXCLUDES the outcome labels the intake workflow adds on a non-ok run
// (data:duplicate, data:needs-human, data:invalid) and the bare "data" label, so
// a re-run's own labels can never be mistaken for a routing template.
var routingTemplates = map[string]bool{
	"add-work":         true,
	"add-recording":    true,
	"correction":       true,
	"correction-batch": true,
	"characters":       true,
	"recaps":           true,
	"import":           true,
}

// unknownTemplate is the one spelling of the unknown-template verdict, shared
// by the pre-gate and the switch's unreachable backstop.
func unknownTemplate(template string) Result {
	return Result{Status: StatusInvalid, Messages: []string{fmt.Sprintf("unknown template %q", template)}}
}

// normalizedTemplates is routingTemplates in the CANONICAL spelling Process's
// switch uses ("correct-data", where the routing label says "correction"),
// DERIVED from it rather than restated: the two would otherwise be two lists of
// the same six forms, and a template known to one and not the other is either a
// submission that routes and then reports "unknown template", or one that is
// refused before the profile gate can send it to the right repository.
var normalizedTemplates = func() map[string]bool {
	m := make(map[string]bool, len(routingTemplates))
	for t := range routingTemplates {
		m[normalizeTemplate(t)] = true
	}
	return m
}()

// TemplateFromLabels picks the intake routing template from an issue's label
// names. A label routes when it is "data:<t>" for a known template <t> (add-work,
// add-recording, correction, correction-batch, characters, recaps, import) OR - for issues opened
// before the templates' labels were renamed to the data: namespace - the bare
// legacy label name <t> against the same allowlist; the first routing label (in
// the given order) wins. The bare "data" label and the outcome labels
// (data:duplicate, data:needs-human, data:invalid) never route, because they are
// absent from routingTemplates under either spelling. It returns "" when no label
// routes, which cmd/metaissue surfaces as an invalid verdict. This is the single
// source of the routing allowlist the intake workflow used to duplicate in jq.
func TemplateFromLabels(labels []string) string {
	for _, l := range labels {
		name := strings.ToLower(strings.TrimSpace(l))
		if suffix, ok := strings.CutPrefix(name, "data:"); ok {
			// The current data:<t> routing label.
			if routingTemplates[suffix] {
				return suffix
			}
			continue
		}
		// A legacy bare label from before the data: rename (add-work, correction, ...).
		if routingTemplates[name] {
			return name
		}
	}
	return ""
}

func appendIfEmpty(msgs []string, msg string) []string {
	if len(msgs) == 0 {
		return []string{msg}
	}
	return msgs
}
