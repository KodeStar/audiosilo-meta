package importer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kodestar/audiosilo-meta/internal/atomicfile"
	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

// libexselect.go is the BOUNDED-SUBSET selector that stands between libex's
// ~1.1M-row dump and `metaimport libex`. LICENSING.md's import posture is that
// this project is never a mirror of a retailer database: it imports curated,
// maintainer-reviewed tranches. This tool is how a tranche is chosen
// mechanically instead of by hand - it selects the rows that COMPLETE series
// the catalogue already tracks, and refuses everything else.
//
// A row is series-completing only when EVERY series claim the importer would act
// on - every claim with a usable position - resolves to a series the catalogue
// already holds. Not the first such claim: the create path places the new work
// in each of those claims and CREATES the series any of them resolved to but the
// catalogue does not hold, so a row claiming one catalogued series and one
// uncatalogued one would mint a series on import. Selecting it broke the
// series-completion bot, whose whole bound is "never a mirror, never a new
// series": it refuses its own pull request when the import would create one. A
// claim the importer merely warns about disqualifies nothing - one with no
// usable position is never placed, and one whose name has no addressable slug
// has no identity to mint.
//
// It is a pure selection pass: it decides which rows to keep and re-emits them
// VERBATIM as NDJSON for the normal create path (`metaimport libex
// subset.ndjson`). It never reshapes a row, never writes into data/, and never
// invents a fact - a reshaping selector would silently become a second,
// untested mapping layer.
//
// Rows stream, but two structures grow with the input and both bounds are worth
// stating plainly: the SELECTED rows are held in full (that is what the
// series-completion bound buys - a tranche, not a dump), and the within-export
// ASIN dedup set holds one entry per DISTINCT ASIN READ, which is the whole
// export (~115MB measured over the 1.06M-row dump). A selection run is
// therefore a few hundred MB, not a few GB - bounded, but not row-count-free.
//
// Every excluded row is counted under the first rule it failed, so the report
// accounts for every row read. Nothing is truncated silently: the per-series cap
// prints exactly what it cut.
//
// One flag widens what a row may be, and only for a caller holding a bound of its
// own: with --reported (SelectOptions.Reported) a row stating no series at all is
// kept as a STANDALONE, after every refusal but the series ones. It is for the sync
// bot's reported-ASIN lane (GOVERNANCE.md), whose input is a handful of ASINs read
// one at a time and which caps its own records; over a dump it would select nearly
// everything series-less, which is the mirror this tool exists to prevent. A row
// claiming a series takes the same rules as without the flag (a standalone's credits
// do join the batch census, as they will in the import), so the lane can no more
// found a series than the feeds can. A standalone naming a book the catalogue
// already holds under another spelling is refused as identity-duplicate
// (reportedguard.go), a wider test than the import's own guard.
//
// Deliberately NOT implemented: a --top popularity flag. The dump carries no
// ratings-count column, so any "top N" would be a guess dressed as a fact.

// SelectOptions configures a libex subset-selection run.
type SelectOptions struct {
	// DataDir is the data root the selection is made against (its series are
	// the completion targets, its ASINs the already-present set).
	DataDir string
	// MaxPerSeries caps how many NEW distinct works may be selected per
	// catalogue series. 0 means unlimited.
	MaxPerSeries int
	// AttachEditions (`--attach-editions`) keeps a row whose position the
	// catalogue already fills when it is another edition of the work there
	// (attach.go), for the import's own --attach-editions to attach; without it
	// every such row is refused as position-claimed, as it always was.
	AttachEditions bool
	// Reported (`--reported`) keeps a row stating no series as a standalone, under
	// every refusal that does not read a series (selectStandalone) and the
	// standalone duplicate guard (reportedguard.go); without it such a row is
	// refused as no-catalogue-series, as it always was. A row claiming a series
	// takes the ordinary rules.
	Reported bool
	// RefusalsPath, when set, is where the per-row refusal worklist is written:
	// one {"asin","reason"} line (RowSkip) per refused row, the reason one of
	// RefusalCodes - a contract with the sync bot.
	RefusalsPath string
	// AttachmentsPath, when set, lists the rows kept for ATTACHMENT, one
	// {"asin","work","series","position"} line (Attachment) each: how a caller
	// tells them from completions in the subset, which holds both. A contract
	// with the sync bot like the refusal codes.
	//
	// The subset and both worklists are committed together (atomicfile), the
	// subset last.
	AttachmentsPath string
	// ImportDate is the run day (YYYY-MM-DD) the preorder-estimate rule reads
	// for a row carrying no updatedAt (estimate.go, planner.rowDay): a row whose
	// release date is later than its capture day is a preorder listing whose
	// runtime is an estimate, judged exactly as the import of it judges it.
	// Empty makes no undated row an estimate.
	ImportDate string
	// Distinct are the reviewed "not one record" decisions, as Options.Distinct:
	// the selection folds credits exactly as the import of its subset will, so a
	// pair a merge-people rejection names is two people here too.
	Distinct []check.ReviewedDistinct
}

// SeriesCount is one catalogue series' share of a selection.
type SeriesCount struct {
	Series string // catalogue series slug
	Name   string // catalogue series name
	Rows   int    // rows selected for it
	Works  int    // distinct projected new works selected for it
	// CutWorks / CutRows are what the per-series cap removed. They are always
	// reported (never silently dropped).
	CutWorks int
	CutRows  int
}

// Attachment is one row selected for attachment to a catalogued work. Its JSON
// form, in this field order, is one --attachments line - a contract with the
// sync bot (SelectOptions.AttachmentsPath).
type Attachment struct {
	ASIN     string `json:"asin"`
	Work     string `json:"work"`     // the incumbent work's slug
	Series   string `json:"series"`   // the catalogue series slug
	Position string `json:"position"` // the position the row and the work share
}

// SelectResult is everything a selection run learned, for the report.
type SelectResult struct {
	RowsRead     int
	RowsSelected int
	// SeriesMatched is the number of distinct catalogue series the selected
	// completion rows belong to.
	SeriesMatched int
	// ProjectedWorks is the number of NEW works the selection would create,
	// counted by distinct (work title slug, catalogue series) - NOT by row, so
	// the per-region sibling rows of one title (which the importer folds into
	// one recording) count once. A standalone is counted by (title slug, first
	// author) instead (standaloneWorkKey), and it is a projection: the import may
	// still land one on a work already held, or refuse it.
	ProjectedWorks int
	// StandaloneWorks and StandaloneRows are the share of ProjectedWorks, and of
	// RowsSelected, that belongs to no series (SelectOptions.Reported); always 0
	// without the flag.
	StandaloneWorks int
	StandaloneRows  int
	// PerSeries is the per-series breakdown, ordered by works desc, then rows
	// desc, then series slug. A standalone is in no entry.
	PerSeries []SeriesCount
	// Excluded counts rows per rule, keyed by the rule's report wording.
	Excluded map[string]int
	// Attachments are the selected rows that complete nothing: each claims a
	// position the catalogue already fills and is another edition of the work
	// there (attach.go). They are part of RowsSelected and of no per-series
	// count, in input order.
	Attachments []Attachment
	// UnnamedRefusals counts the refused rows the --refusals worklist could not
	// name because they state no ASIN (still counted under their rule above);
	// always 0 when no worklist was asked for.
	UnnamedRefusals int
	// CutOnly are series the per-series cap cut works from and for which no
	// completion row was finally kept (a later pass of the cap/re-check fixpoint
	// dropped the rest), so they have no PerSeries entry; the report lists them
	// with the other capped series.
	CutOnly []SeriesCount
	// Warnings are informational lines (a catalogue that did not fully
	// validate) that do not stop the run. A malformed row is NOT a warning: it
	// is an exclusion, counted like every other one.
	Warnings []string
}

// SelectLibex reads a libex export from exportPath, selects the rows worth
// importing against opts.DataDir, and writes them to outPath as NDJSON (one
// row per line, each row's own JSON passed through verbatim). It returns the
// report either way, but an error means the report covers only the rows the run
// reached and NO output file was written (atomicfile) - so a caller must not
// present a failed run's report as a tranche.
func SelectLibex(exportPath, outPath string, opts SelectOptions) (SelectResult, error) {
	if err := refuseOverlappingOutputs(exportPath, outPath, opts.RefusalsPath, opts.AttachmentsPath); err != nil {
		return SelectResult{}, err
	}
	in, err := os.Open(exportPath) //nolint:gosec // an operator-supplied export path is the whole point of the tool
	if err != nil {
		return SelectResult{}, fmt.Errorf("read %s: %w", exportPath, err)
	}
	defer func() { _ = in.Close() }()

	subset, err := atomicfile.Stage(outPath)
	if err != nil {
		return SelectResult{}, fmt.Errorf("-o: %w", err)
	}
	defer subset.Discard() // every Discard is a no-op once committed
	refusalFile, err := atomicfile.StageIf(opts.RefusalsPath)
	if err != nil {
		return SelectResult{}, fmt.Errorf("--refusals: %w", err)
	}
	defer refusalFile.Discard()
	attachmentFile, err := atomicfile.StageIf(opts.AttachmentsPath)
	if err != nil {
		return SelectResult{}, fmt.Errorf("--attachments: %w", err)
	}
	defer attachmentFile.Discard()

	var refusals *refusalLog
	if refusalFile != nil {
		refusals = &refusalLog{f: refusalFile}
	}
	res, rows, err := selectLibexRows(in, opts, refusals)
	if err != nil {
		return res, err
	}
	var buf bytes.Buffer
	for _, row := range rows {
		// Each row is its own bytes from the export, only insignificant whitespace
		// removed, so `metaimport libex` sees exactly the facts the dump stated - a
		// selection pass must never become a second mapping layer.
		buf.Reset()
		if err := json.Compact(&buf, row.raw); err != nil {
			return res, fmt.Errorf("write %s: %w", outPath, err)
		}
		buf.WriteByte('\n')
		subset.Write(buf.Bytes())
	}
	for _, a := range res.Attachments {
		attachmentFile.Encode(a)
	}
	res.UnnamedRefusals = refusals.flush(rows)
	// The subset LAST: its presence means the worklists are there with it.
	if err := atomicfile.CommitInOrder(refusalFile, attachmentFile, subset); err != nil {
		return res, err
	}
	return res, nil
}

// exclusions is a run's exclusion accounting: a refused row is counted under
// its rule and, when the worklist was asked for, written to it - one call, so
// the counts and the worklist cannot disagree.
type exclusions struct {
	res *SelectResult
	log *refusalLog
}

func (x exclusions) add(asin string, r refusal) {
	x.res.Excluded[r.report]++
	x.log.add(asin, r)
}

// hold is add for a duplicate-asin refusal whose first copy was KEPT at stream
// time: its line waits for the end, because it names an ASIN the subset may
// still carry (refusalLog.flush).
func (x exclusions) hold(asin string) {
	x.res.Excluded[reasonDuplicateASIN.report]++
	x.log.hold(asin)
}

// selectedRow is a kept row plus the facts the cap and the report need. raw is
// the row's own JSON bytes, never re-marshalled from the decoded map: the
// output of a selection pass must be the input row, not this package's
// rendering of it.
//
// Every kept completion carries a parseable series position (the completion
// rules refuse the rest), so pos is always meaningful and the cap needs no
// "unpositioned" tiebreak.
type selectedRow struct {
	raw        []byte
	seriesSlug string
	workKey    string
	pos        float64
	// book is the row as the import reads it (libexToBook), with the series
	// targets and cleaned author credits its last resolution left; title is its
	// work title slug, which a re-targeted row's workKey is rebuilt from.
	book  sourceBook
	title string
	// asin is the row's normalized ASIN, which a later exclusion names.
	asin string
	// attach is set for a row kept for ATTACHMENT (attach.go), nil for a
	// completion: an attachment claims no slot, is never cut by the cap and
	// counts in no per-series tally.
	attach *Attachment
}

// standalone says the row was kept under SelectOptions.Reported stating no series,
// the one way a kept row has no series slug. It is outside the batch re-check's
// verdict, the per-series cap and every per-series tally, and has no position.
func (r selectedRow) standalone() bool { return r.seriesSlug == "" }

// selectState is the within-export memory the per-row rules keep: the ASINs
// already seen, and the (series,
// position) slots already claimed by a selected row. All first-seen-wins, so a
// run is deterministic in input order.
type selectState struct {
	seenASIN map[string]bool
	// keptASIN is the ASINs a row was kept for at stream time: a later copy's
	// duplicate-asin line is held until the subset is known (refusalLog.flush).
	keptASIN map[string]bool
	// claimed maps "<series slug>\x00<position>" to the work key holding it.
	// The value matters because the per-region sibling rows of ONE title
	// legitimately claim the same slot - they are one work.
	claimed map[string]string
}

func newSelectState() *selectState {
	return &selectState{seenASIN: map[string]bool{}, keptASIN: map[string]bool{}, claimed: map[string]string{}}
}

// claimPosition reserves (series, position) for workKey, reporting false when
// an earlier row of this run claimed it for a different work (the two
// DE-sibling volumes libex lists at one position): the importer's addToSeries
// refuses the loser and creates the work ANYWAY, orphaned outside the series -
// exactly what a series COMPLETION must not produce. A position the CATALOGUE
// fills is decided before this (selectLibexRow).
func (st *selectState) claimPosition(slug, seq, workKey string) bool {
	key := slug + "\x00" + seq
	if owner, taken := st.claimed[key]; taken {
		return owner == workKey
	}
	st.claimed[key] = workKey
	return true
}

// selectLibexRows streams the export, applies the selection rules, and returns
// the report plus the kept rows in INPUT order (so the per-region sibling rows
// the export SQL made adjacent stay adjacent for the importer's batch pre-pass).
func selectLibexRows(r io.Reader, opts SelectOptions, refusals *refusalLog) (SelectResult, []selectedRow, error) {
	res := SelectResult{Excluded: map[string]int{}}
	x := exclusions{res: &res, log: refusals}
	idx, warnings := loadSeriesIndex(opts)
	res.Warnings = append(res.Warnings, warnings...)
	// With nothing loaded a completion has nothing to complete, so a plain selection
	// keeps no row and a warning is enough. A standalone needs no series, so here it
	// would keep every row as new: a wrong --data must stop the run instead.
	if opts.Reported && len(idx.asins) == 0 {
		why := "it holds no ASIN"
		if len(warnings) > 0 {
			why = warnings[0]
		}
		return res, nil, fmt.Errorf("--reported needs a catalogue to select against, and %s has none: %s", opts.DataDir, why)
	}

	st := newSelectState()
	var kept []selectedRow

	err := streamLibexRows(r, true, func(raw []byte, e rawBook) {
		res.RowsRead++
		row, asin, reason := selectLibexRow(e, idx, st, opts)
		switch {
		case reason == reasonDuplicateASIN && st.keptASIN[asin]:
			x.hold(asin)
		case reason != refusal{}:
			x.add(asin, reason)
		default:
			row.raw = raw
			st.keptASIN[asin] = true
			kept = append(kept, row)
		}
	})
	if err != nil {
		return res, nil, err
	}

	// The cap and the batch re-check each change what the other sees: the cap can
	// cut the row that let another anchor, and a re-check can move or drop rows
	// the cap counted. So the two run until NEITHER drops anything, which leaves
	// exactly a set the import will resolve as confirmed and the cap no longer
	// cuts.
	cuts := map[string]SeriesCount{}
	for {
		before := len(kept)
		kept = confirmBatch(kept, idx, x, opts)
		var cut map[string]SeriesCount
		kept, cut = applySeriesCap(kept, opts.MaxPerSeries, x)
		for slug, c := range cut {
			t := cuts[slug]
			t.Series = slug
			t.CutWorks += c.CutWorks
			t.CutRows += c.CutRows
			cuts[slug] = t
		}
		if len(kept) == before {
			break
		}
	}
	summarize(kept, cuts, idx, &res)
	return res, kept, nil
}

// confirmBatch re-resolves the kept rows TOGETHER, as the import of exactly
// this selection will (the importer resolves a batch from the catalogue plus a
// census of the batch's own rows, seriesresolve.go), under the batch's own
// credit decisions (creditContext, passed explicitly - the planner is shared).
// Each row keeps the first of its claims the batch sends to a catalogued series
// (completionClaim) - which need not be the one it matched alone: the batch can
// send it to another catalogued series of the same name, which is still a
// completion, and the row then claims its position there. A row the batch sends
// to no catalogued series is dropped under the stream-time reason, and one whose
// position in its new series is already taken under that reason - unless, with
// attachEditions, it is another edition of the work that held the position at
// load (attachFor, the rule the import asks too, under the same context), which
// keeps it for ATTACHMENT; the AUTHOR half of that rule is decided here and only
// here. Dropping a row can change the others' evidence, so the groups a dropped
// row claimed into - its resolution units (seriesUnits) - are resolved again until
// nothing more is dropped, each re-partitioned over the surviving claims, since a
// dropped claim can be all that joined two groups into one unit. A slot a
// dropped row held at STREAM time is not handed back: a sibling that lost the
// slot to it was excluded then, which only ever narrows a tranche.
//
// A standalone is part of the batch, since the import reads its credits with the
// others', but it has no claim to resolve and no verdict to read. It is dropped
// here for one reason only, before the claims are judged: the standalone guard
// (reportedguard.go) finds the catalogue already holds its book, read under the
// batch's credit context and the work title the import resolves it by, and it is
// refused as identity-duplicate. A standalone has no claim, so dropping it
// re-opens no unit.
func confirmBatch(kept []selectedRow, idx seriesIndex, x exclusions, opts SelectOptions) []selectedRow {
	attachEditions := opts.AttachEditions
	if len(kept) == 0 {
		return kept
	}
	cat := idx.catalogue()
	books := make([]sourceBook, len(kept))
	for i, r := range kept {
		books[i] = r.book
		books[i].authorCredits, books[i].unslugAuthors, books[i].creditsCached = nil, nil, false
	}
	ctx := idx.p.creditContextOf(books)
	claims, where := idx.p.batchClaimsIn(ctx, books)
	// With attachEditions, the titles the import resolves each row's work by:
	// its edition-cleaned titles (on a copy of the decoded row - the next pass
	// must see the row the import sees) and the batch title pre-pass over them.
	// A plain selection never asks.
	// Under --reported the standalone guard reads them too.
	var titles []string
	if attachEditions || opts.Reported {
		for i := range books {
			books[i].raw = maps.Clone(books[i].raw)
		}
		normalizeEditionMarkers(books)
		titles = resolveWorkTitles(books)
	}

	claimsOf := make([][]int, len(kept)) // each row's claims
	for ci, w := range where {
		claimsOf[w.book] = append(claimsOf[w.book], ci)
	}
	groups, keys := claimGroups(claims)
	reaches := make([]*groupReach, len(keys))
	for i, k := range keys {
		reaches[i] = reachOf(cat, claims, groups[k])
	}
	units := seriesUnits(reaches)
	unitOf := make([]int, len(claims))
	for ci := range unitOf {
		unitOf[ci] = -1 // a claim with no addressable name is in no unit
	}
	for u, unit := range units {
		for _, g := range unit {
			for _, ci := range reaches[g].idx {
				unitOf[ci] = u
			}
		}
	}
	alive := make([]bool, len(kept))
	for i := range alive {
		alive[i] = true
	}
	for i, r := range kept {
		if r.standalone() {
			if idx.p.reportedDuplicate(ctx, books[i], titles[i]) {
				alive[i] = false
				x.add(r.asin, reasonIdentityDuplicate)
			}
		}
	}
	targets := make([]seriesTarget, len(claims))
	// Every claim's target is stamped on its row, as the import's
	// resolveSeriesTargets stamps it, so the verdict and the attach rule read the
	// batch's resolution off the row itself (completionClaim): every claim once,
	// then a re-resolved unit's claims.
	stamp := func(ci int) { books[where[ci].book].series[where[ci].ref].target = targets[ci] }
	dirty := make([]int, len(units))
	for u := range dirty {
		dirty[u] = u
	}
	first := true
	for len(dirty) > 0 {
		for _, u := range dirty {
			for _, g := range units[u] {
				for _, ci := range reaches[g].idx {
					targets[ci] = seriesTarget{}
				}
			}
			live := func(ci int) bool { return alive[where[ci].book] }
			resolveReaches(cat, claims, liveReaches(cat, claims, reaches, units[u], live), targets, map[string]map[string]bool{})
			if !first {
				for _, g := range units[u] {
					for _, ci := range reaches[g].idx {
						stamp(ci)
					}
				}
			}
		}
		if first {
			for ci := range targets {
				stamp(ci)
			}
			first = false
		}
		var next []int
		dropped := map[int]bool{}
		drop := func(i int, reason refusal) {
			alive[i] = false
			x.add(kept[i].asin, reason)
			for _, ci := range claimsOf[i] {
				if u := unitOf[ci]; u >= 0 && !dropped[u] {
					dropped[u] = true
					next = append(next, u)
				}
			}
		}
		claimed := map[string]string{}
		for i, r := range kept {
			if !alive[i] || r.standalone() {
				continue
			}
			v := verdictOf(books[i])
			if !v.ok {
				drop(i, reasonSeriesAuthors)
				continue
			}
			if v.mints {
				drop(i, reasonOtherSeriesUncatalogued)
				continue
			}
			pos, posOK := seriesPositionValue(v.ref)
			if !posOK {
				drop(i, reasonNoPosition)
				continue
			}
			if occupant := idx.positions[v.slug][v.ref.seq]; occupant != "" {
				if !attachEditions {
					drop(i, reasonPositionTaken)
					continue
				}
				ws, _ := idx.p.attachFor(ctx, books[i], titles[i])
				if ws == nil {
					drop(i, reasonPositionTaken)
					continue
				}
				kept[i].seriesSlug, kept[i].workKey, kept[i].pos = v.slug, "", 0
				kept[i].attach = &Attachment{ASIN: r.asin, Work: ws.slug, Series: v.slug, Position: v.ref.seq}
				continue
			}
			workKey := v.slug + "\x00" + r.title
			key := v.slug + "\x00" + v.ref.seq
			if owned, taken := claimed[key]; taken && owned != workKey {
				drop(i, reasonPositionTaken)
				continue
			}
			claimed[key] = workKey
			kept[i].seriesSlug, kept[i].workKey, kept[i].pos, kept[i].attach = v.slug, workKey, pos, nil
		}
		slices.Sort(next)
		dirty = next
	}
	out := kept[:0:0]
	for i, r := range kept {
		if alive[i] {
			out = append(out, r)
		}
	}
	return out
}

// liveReaches is a re-checked unit's name groups over their surviving claims (live):
// a group that lost none keeps its reach, one that lost some is reached again from
// the survivors alone - a dropped claim's row language may have been all that
// joined it to another group, and the import of the surviving rows would not see
// that link - and a group that lost all is gone. resolveReaches partitions the
// result into units again.
func liveReaches(cat seriesCatalogue, claims []nameClaim, reaches []*groupReach, unit []int, live func(ci int) bool) []*groupReach {
	var out []*groupReach
	for _, g := range unit {
		var survivors []int
		for _, ci := range reaches[g].idx {
			if live(ci) {
				survivors = append(survivors, ci)
			}
		}
		switch {
		case len(survivors) == len(reaches[g].idx):
			out = append(out, reaches[g])
		case len(survivors) > 0:
			out = append(out, reachOf(cat, claims, survivors))
		}
	}
	return out
}

// selectLibexRow applies the per-row rules to one decoded row, returning the
// kept row, the row's ASIN (normalized when it is one, else as refusedRowASIN
// names it) and the first rule it failed (the zero refusal when kept). st
// carries the within-export dedup set and position claims, and is updated as
// the rules pass.
//
// The rules are ordered so the counts read usefully: identity first (a row we
// cannot address, or already have), then the completion test that defines the
// tranche, and only then the mapping and credit tests - so "unmapped language"
// counts rows we actually wanted, not the 99 percent of the dump that was never
// in scope. The position claim comes last because it MUTATES state: only a row
// that would otherwise be kept may reserve a slot.
//
// Under opts.Reported a row stating no series (statesNoSeries) is judged by
// selectStandalone instead of the completion test. A claim whose name has no
// addressable slug is still a claim, so that row takes the ordinary path.
func selectLibexRow(e rawBook, idx seriesIndex, st *selectState, opts SelectOptions) (selectedRow, string, refusal) {
	asin := NormalizeASIN(e.str("asin"))
	if asin == "" {
		return selectedRow{}, refusedRowASIN(e.str("asin")), reasonNoASIN
	}
	if idx.asins[asin] {
		return selectedRow{}, asin, reasonAlreadyASIN
	}
	if st.seenASIN[asin] {
		return selectedRow{}, asin, reasonDuplicateASIN
	}
	st.seenASIN[asin] = true

	// The series a row completes is one its authors may JOIN (seriesauthors.go):
	// a same-named series of another author's is not a completion - the importer
	// would mint a new series for the row - so it is reported as such.
	// A row naming no series the catalogue's chains could hold is out before its
	// book is composed - the whole dump streams through here.
	if opts.Reported && statesNoSeries(e["series"]) {
		return selectStandalone(e, idx, asin)
	}
	refs := libexSeries(e["series"])
	if !idx.namesACatalogueChain(refs) {
		return selectedRow{}, asin, reasonNoSeries
	}
	// So is one in another language (languageCloses): the German "Orphan X" is
	// not completed by an English volume of it.
	v, book := idx.match(idx.libexBook(e, asin))
	if !v.ok {
		switch {
		case v.otherLanguage:
			return selectedRow{}, asin, reasonSeriesLanguage
		case v.othersOnly:
			return selectedRow{}, asin, reasonSeriesAuthors
		}
		return selectedRow{}, asin, reasonNoSeries
	}
	// A completion may not ALSO be a series creation, and that is a rule about
	// EVERY claim the importer acts on, not just the one that matched here
	// (mintsSeries says which claims those are): a row that completes one
	// catalogued series and mints another is exactly what this tool exists to make
	// impossible (never a mirror, never a new series).
	if v.mints {
		return selectedRow{}, asin, reasonOtherSeriesUncatalogued
	}
	slug, ref := v.slug, v.ref
	// A row that names a series but no usable position in it is not a
	// completion: the importer would create the work and then warn that it
	// could not be placed, leaving an orphan work outside the series it was
	// selected to complete.
	pos, posOK := seriesPositionValue(ref)
	if !posOK {
		return selectedRow{}, asin, reasonNoPosition
	}
	if r := refuseRowFacts(e, idx.day()); r != (refusal{}) {
		return selectedRow{}, asin, r
	}

	// The work key is the importer's own work identity as far as a selection
	// pass can know it: the slug of the work title (libex's "title", which
	// libexToBook carries as title_short) within the matched series. Two
	// per-region sibling rows of one title therefore share a key and project
	// ONE new work, which is what the importer's same-narrator ASIN merge
	// actually does with them.
	title := Slugify(book.str("title_short"))
	// A position the CATALOGUE already fills is not a completion. With
	// attachEditions a row there that passes the census-independent half of the
	// attach rule (attachCandidate) is kept as a CANDIDATE - its authors are
	// judged in confirmBatch, under the batch's credit decisions - and reserves
	// no slot, since the slot is the incumbent's.
	if occupant := idx.positions[slug][ref.seq]; occupant != "" {
		if !opts.AttachEditions {
			return selectedRow{}, asin, reasonPositionTaken
		}
		ws := idx.p.attachCandidate(book, idx.names[slug], occupant, ref)
		if ws == nil {
			return selectedRow{}, asin, reasonPositionTaken
		}
		return selectedRow{
			seriesSlug: slug, book: book, title: title, asin: asin,
			attach: &Attachment{ASIN: asin, Work: ws.slug, Series: slug, Position: ref.seq},
		}, asin, refusal{}
	}
	workKey := slug + "\x00" + title
	if !st.claimPosition(slug, ref.seq, workKey) {
		return selectedRow{}, asin, reasonPositionTaken
	}
	return selectedRow{seriesSlug: slug, workKey: workKey, pos: pos, book: book, title: title, asin: asin}, asin, refusal{}
}

// refuseRowFacts applies the rules that read no series, in order: the language,
// the marketplace and the credit-side refusals the parse layer applies
// (refuseLibexCredits). A row the importer will refuse must not be selected: it
// would be counted as a work the tranche does not actually deliver, and - because
// a completion's position claim is first-seen-wins - it would take the slot away
// from a sibling row that IS importable. The zero refusal means none applies.
func refuseRowFacts(e rawBook, day string) refusal {
	if _, langOK := mapLanguage(e.str("language")); !langOK {
		return reasonLanguage
	}
	if _, _, regionOK := libexRegion(e); !regionOK {
		return reasonRegion
	}
	if r, refused := refuseLibexCredits(libexNames(e["authors"]), libexRowNarrators(e, day)); refused {
		return r.reason
	}
	return refusal{}
}

// libexRowNarrators is a libex row's narrator list as the import's parse layer
// keeps it on day: a preorder's placeholder credits left off
// (dropPreorderPlaceholders). Every libex door reads it (libex, store,
// libex-select), so a selection refuses and keeps exactly the rows the import
// does.
func libexRowNarrators(e rawBook, day string) []string {
	return dropPreorderPlaceholders(libexNames(e["narrators"]), isoDatePart(e.str("releaseDate")), day)
}

// day is the selection's run date (SelectOptions.ImportDate), "" when no
// catalogue could be loaded.
func (idx seriesIndex) day() string {
	if idx.p == nil {
		return ""
	}
	return idx.p.importDate
}

// statesNoSeries reports that a row's series field says nothing about a series: it
// is absent or null, or an array whose entries state no name, series ASIN or
// position. libexSeries reads only a named entry of that array, so a "series" spelled
// any other way (a bare string, a lone object, an array of strings, an entry with a
// position or ASIN and no name) also comes back with no claims. That row did state a
// series, and keeping it as a standalone would import the work without it.
func statesNoSeries(v any) bool {
	switch s := v.(type) {
	case nil:
		return true
	case []any:
		return !slices.ContainsFunc(s, func(el any) bool {
			if el == nil {
				return false
			}
			m, isMap := el.(map[string]any)
			return !isMap || coerceStr(m["name"]) != "" || coerceStr(m["asin"]) != "" || coerceStr(m["position"]) != ""
		})
	}
	return false
}

// selectStandalone is selectLibexRow's end for a row stating no series under
// SelectOptions.Reported: the rules that read a series have nothing to read, the
// ones that do not (refuseRowFacts) stand, and it claims no slot. With no claims
// there is nothing to resolve, and nothing the import could found.
func selectStandalone(e rawBook, idx seriesIndex, asin string) (selectedRow, string, refusal) {
	if r := refuseRowFacts(e, idx.day()); r != (refusal{}) {
		return selectedRow{}, asin, r
	}
	book := idx.libexBook(e, asin)
	return selectedRow{workKey: standaloneWorkKey(book), book: book, asin: asin}, asin, refusal{}
}

// standaloneWorkKey is a standalone's work identity as far as a selection pass can
// know it: the title slug and first author. With no series to keep them apart, two
// books of one title by two authors would otherwise count as one work, while the
// per-region sibling rows of one book still count once. The leading NUL keeps it
// off every completion's "<series slug>\x00<title>", since a series slug is never
// empty.
func standaloneWorkKey(book sourceBook) string {
	var first string
	if len(book.authors) > 0 {
		first = Slugify(book.authors[0])
	}
	return "\x00" + Slugify(book.str("title_short")) + "\x00" + first
}

// seriesPositionValue reduces a matched series claim to the numeric value the
// cap orders by. An omnibus range ("1-3.5") sorts by its first volume. A claim
// the shared position rules rejected, or one whose leading token is not a
// number, has no usable position at all.
func seriesPositionValue(ref seriesRef) (float64, bool) {
	if !ref.seqOK {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.SplitN(ref.seq, "-", 2)[0], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// applySeriesCap keeps at most maxPerSeries distinct NEW works per catalogue
// series, in series-position order (ties in first-seen order). Whole works are
// cut, never individual rows of one - a half-selected title would import as a
// work missing a region's ASIN. The cut is returned per series (and counted as
// an exclusion in res), so the cap is never a silent truncation.
//
// A row kept for ATTACHMENT is outside the cap: it adds no work, so it is
// neither counted against a series nor cut. A standalone is too, having no series
// to be capped in; its caller holds the bound on those (SelectOptions.Reported).
func applySeriesCap(rows []selectedRow, maxPerSeries int, x exclusions) ([]selectedRow, map[string]SeriesCount) {
	if maxPerSeries <= 0 {
		return rows, nil
	}
	type workEntry struct {
		key   string
		pos   float64
		order int
		rows  int
	}
	bySeries := map[string][]*workEntry{}
	byKey := map[string]*workEntry{}
	for i, row := range rows {
		if row.attach != nil || row.standalone() {
			continue
		}
		w, ok := byKey[row.workKey]
		if !ok {
			w = &workEntry{key: row.workKey, pos: row.pos, order: i}
			byKey[row.workKey] = w
			bySeries[row.seriesSlug] = append(bySeries[row.seriesSlug], w)
		}
		w.rows++
	}

	cut := map[string]bool{}
	cutBySeries := map[string]SeriesCount{}
	for slug, works := range bySeries {
		if len(works) <= maxPerSeries {
			continue
		}
		sort.SliceStable(works, func(i, j int) bool {
			a, b := works[i], works[j]
			if a.pos != b.pos {
				return a.pos < b.pos
			}
			return a.order < b.order
		})
		tally := SeriesCount{Series: slug}
		for _, w := range works[maxPerSeries:] {
			cut[w.key] = true
			tally.CutWorks++
			tally.CutRows += w.rows
		}
		cutBySeries[slug] = tally
	}
	if len(cut) == 0 {
		return rows, nil
	}

	out := rows[:0]
	for _, row := range rows {
		if row.attach == nil && cut[row.workKey] {
			x.add(row.asin, reasonSeriesCap)
			continue
		}
		out = append(out, row)
	}
	return out, cutBySeries
}

// summarize fills the selection totals and the per-series breakdown from the
// finally-kept rows and the cap's cuts.
func summarize(rows []selectedRow, cuts map[string]SeriesCount, idx seriesIndex, res *SelectResult) {
	res.RowsSelected = len(rows)
	tallies := map[string]*SeriesCount{}
	works := map[string]bool{}
	for _, row := range rows {
		if row.attach != nil {
			res.Attachments = append(res.Attachments, *row.attach)
			continue
		}
		t := tallies[row.seriesSlug]
		if t == nil {
			t = &SeriesCount{Series: row.seriesSlug, Name: idx.names[row.seriesSlug]}
			tallies[row.seriesSlug] = t
		}
		t.Rows++
		if !works[row.workKey] {
			works[row.workKey] = true
			t.Works++
		}
	}
	// Standalones tallied under the empty slug. They are in no series, so their
	// figures leave the per-series ones here (the cap never cuts one).
	if s := tallies[""]; s != nil {
		res.StandaloneWorks, res.StandaloneRows = s.Works, s.Rows
		delete(tallies, "")
	}
	// The cap cuts a series down to maxPerSeries (>= 1) works, but the cap and
	// the batch re-check run to a fixpoint, and a later re-check can drop the
	// works the cap kept - so a cut series need not have a tally. Such a series
	// is reported on its own (CutOnly), never dereferenced as though it did.
	for slug, cut := range cuts {
		t := tallies[slug]
		if t == nil {
			res.CutOnly = append(res.CutOnly, SeriesCount{Series: slug, Name: idx.names[slug], CutWorks: cut.CutWorks, CutRows: cut.CutRows})
			continue
		}
		t.CutWorks, t.CutRows = cut.CutWorks, cut.CutRows
	}
	sort.Slice(res.CutOnly, func(i, j int) bool { return res.CutOnly[i].Series < res.CutOnly[j].Series })
	res.ProjectedWorks = len(works)
	// A tally exists only because a completion was kept for it, and a kept
	// completion always contributes a work, so every listed series is a matched
	// one.
	res.SeriesMatched = len(tallies)
	res.PerSeries = make([]SeriesCount, 0, len(tallies))
	for _, t := range tallies {
		res.PerSeries = append(res.PerSeries, *t)
	}
	sort.Slice(res.PerSeries, func(i, j int) bool {
		a, b := res.PerSeries[i], res.PerSeries[j]
		switch {
		case a.Works != b.Works:
			return a.Works > b.Works
		case a.Rows != b.Rows:
			return a.Rows > b.Rows
		default:
			return a.Series < b.Series
		}
	})
}

// seriesIndex is the catalogue view a selection needs: the series a row's name
// can complete, the ASINs already recorded, and the importer's own planner over
// the same catalogue, through which every series claim is resolved - so a
// selection and the import of what it selects judge a row by one rule, one
// person resolution and one work identity.
type seriesIndex struct {
	bySlug map[string]string // slug -> series name
	names  map[string]string // same map, read under its reporting name
	asins  map[string]bool
	// positions maps a series slug to the positions its works occupied when the
	// catalogue was loaded (canonical position -> work id). With the attach rule
	// it is seriesState.loaded, the very map the import's attach rule reads (every
	// listed position); a plain selection keeps its long-standing one position per
	// work.
	positions map[string]map[string]string
	// redirects is the catalogue's tombstone table (tombstone.go).
	redirects model.Redirects
	// p is a planner loaded over the catalogue that plans nothing: the series
	// resolution, the credit cleaning, the person resolution and the work
	// identity (resolveWork, check.WorkIdentity) are all its own. It is never
	// given a batch's credit decisions: those are passed explicitly
	// (creditContext).
	p *planner
}

// loadSeriesIndex reads the catalogue at dataDir through an importer planner. A
// tree with validation problems is still used (best-effort, exactly like the
// importer's loadExisting) but is warned about: selecting against a half-loaded
// catalogue would silently re-import books that are already there.
// PROFILE: bare dataDir = ProfileAll by Options.Profile's own default rule
// (types.go carries the full statement; adding a --profile flag to this CLI
// means threading it here too).
//
// It reads opts' DataDir, ImportDate and Distinct (the planner's honorific
// fold), AttachEditions (the attach rule) and Reported (standalones, whose
// duplicate guard reads the normalized-identity index too, reportedguard.go);
// without either of the last two the planner lets go of that index, exactly as
// a plain selection always has.
func loadSeriesIndex(opts SelectOptions) (seriesIndex, []string) {
	idx := seriesIndex{
		bySlug:    map[string]string{},
		asins:     map[string]bool{},
		positions: map[string]map[string]string{},
	}
	idx.names = idx.bySlug
	dataDir := opts.DataDir
	store, err := openStore(dataDir, pack.ProfileAll)
	if err != nil {
		return idx, []string{fmt.Sprintf("catalogue at %s: %v; selecting against nothing", dataDir, err)}
	}
	p := newPlanner(store, sourceLibex, Options{DataDir: dataDir, ImportDate: opts.ImportDate, Distinct: opts.Distinct})
	p.loadedPositions = opts.AttachEditions
	p.loadExisting()
	if !opts.AttachEditions && !opts.Reported {
		p.identity = nil // only the attach rule and the standalone guard ask it
	}
	p.seriesAuthorIndex()
	p.catalog = nil
	idx.p, idx.asins, idx.redirects = p, p.asins, p.redirects
	var warnings []string
	if p.loadProblems > 0 {
		warnings = append(warnings, fmt.Sprintf("catalogue at %s has %d validation problem(s); selecting against it best-effort", dataDir, p.loadProblems))
	}
	for slug, ss := range p.series {
		idx.bySlug[slug] = ss.name
		if opts.AttachEditions {
			// Every position the series lists, as the attach rule reads it
			// (seriesState.loaded).
			idx.positions[slug] = ss.loaded
			continue
		}
		// A plain selection's long-standing reading: one position per work (the
		// series' members map), compared in the canonical spelling a row's claim
		// arrives in, so a stored "1.0" and a claimed "1" are one slot.
		taken := make(map[string]string, len(ss.members))
		for work, pos := range ss.members {
			if norm, ok := NormalizeSequence(pos); ok {
				pos = norm
			}
			taken[pos] = work
		}
		idx.positions[slug] = taken
	}
	return idx, warnings
}

// libexBook is a libex row as the import reads it: the sourceBook the parse
// layer builds (libexToBook, with its text decoded as runBooks decodes it and
// the row's marketplace), which is what the planner resolves its series claims from.
func (idx seriesIndex) libexBook(e rawBook, asin string) sourceBook {
	region, _, _ := libexRegion(e)
	book := libexToBook(e, asin, region, libexNames(e["authors"]), libexRowNarrators(e, idx.day()), &libexParse{})
	// This door composes a book runBooks never sees, so it decodes the book's
	// text itself - exactly once, as runBooks does for the import (entities.go) -
	// and resolves its comparable runtime as planner.run does (estimate.go).
	book.decodeText()
	idx.p.setEvidenceRuntime(&book)
	return book
}

// seriesVerdict is where ALL of a row's series claims landed. A selection reads
// two things off it: the completion it was selected for (completionClaim), and
// whether any OTHER claim the importer acts on would mint a series - which a
// completion may not do.
type seriesVerdict struct {
	// slug and ref are the completion claim's series and ref (the caller reads
	// its position); ok says there was one.
	slug string
	ref  seriesRef
	ok   bool
	// othersOnly reports, when nothing matched, that some claim named a
	// catalogued series belonging to other authors or in another language, and
	// otherLanguage that at least one of those was closed by its language - the
	// more specific reason, so it is the one reported.
	othersOnly, otherLanguage bool
	// mints reports that some claim the importer would ACT on resolves to no
	// catalogued series, so importing the row would create one.
	mints bool
}

// match resolves a row's series claims against the catalogue exactly as the
// importer's batch pre-pass would for this row alone (seriesresolve.go), stamps
// every claim's target on the row, and returns the verdict plus the row as that
// left it - its targets and its cleaned author credits, so nothing downstream
// parses them again.
func (idx seriesIndex) match(book sourceBook) (seriesVerdict, sourceBook) {
	books := []sourceBook{book}
	claims, where := idx.p.batchClaims(books)
	for k, t := range resolveSeriesClaims(idx.catalogue(), claims) {
		books[0].series[where[k].ref].target = t
	}
	return verdictOf(books[0]), books[0]
}

// verdictOf reads a row's verdict off its resolved targets: the completion is
// completionClaim (the first claim that landed in a catalogued series - the one
// the import's attach rule reads too), any claim the importer acts on that
// landed in no catalogued series would mint one, and a same-named series a claim
// did not fit is what othersOnly reports when nothing landed. The batch re-check
// reads the batch's own targets through this too (confirmBatch), so the two
// passes cannot read one row's claims differently.
func verdictOf(b sourceBook) seriesVerdict {
	var v seriesVerdict
	if r, at := completionClaim(b); at >= 0 {
		v.slug, v.ref, v.ok = r.target.slug, r, true
	}
	for _, r := range b.series {
		if mintsSeries(r.target, r) {
			v.mints = true
		}
		if !v.ok && len(r.target.stepped) > 0 {
			v.othersOnly = true
			for _, s := range r.target.stepped {
				if s.language != "" {
					v.otherLanguage = true
				}
			}
		}
	}
	return v
}

// mintsSeries reports whether importing a row would CREATE a series for this
// claim. The create path acts on every claim with a usable position (addBook's
// loop over b.series) and getOrCreateSeries creates the series its target names
// whenever the catalogue does not already hold it - so a target that is not
// found, but has an addressable slug, is a new series. The two claims the
// importer only warns about mint nothing and so disqualify nothing: one with no
// usable position (`!seqOK`) is never placed, and one whose name has no
// addressable slug at all (an empty target slug) has no identity to mint.
//
// The `!seqOK` half needs the series-position lookup never to fill a claim this
// predicate cleared - fillSeriesPositions rewrites a missing position from the
// live service BEFORE the series loop reads it, which would turn such a claim
// into a placed, and so minting, one. Nothing about the operator's command line
// decides that: the lookup is installed only for a USER-LIBRARY create run
// (runBooks' `p.userTier` gate) and `libex-import` is bulk-mirror tier
// (pkg/model/trust.go), so `metaimport libex --series-lookup` is a no-op over a
// tranche. Opening the lookup to the bulk mirror is therefore a change to make
// here too.
func mintsSeries(t seriesTarget, ref seriesRef) bool {
	return ref.seqOK && !t.found && t.slug != ""
}

// namesACatalogueChain reports whether any claim's name has a catalogue series
// (or a retired one) at the first slug of its chain, or names the BASE of one the
// qualifier index holds (seriesqualified.go) - the cheap necessary condition for
// resolving into a series the tree holds, since a chain's first free slug ends
// it and the index is the only other way in. A claim's raw spelling (seriesRef.raw)
// is asked for its chain too, since the resolution reaches that chain as well
// (tierRaw).
func (idx seriesIndex) namesACatalogueChain(refs []seriesRef) bool {
	for _, r := range refs {
		base := Slugify(r.name)
		if base == "" {
			continue
		}
		if idx.holdsChain(base) || idx.holdsQualifiedBase(r.name, base) {
			return true
		}
		if r.raw != "" && idx.holdsChain(Slugify(r.raw)) {
			return true
		}
	}
	return false
}

// holdsChain reports whether base's chain starts at a held or retired slug.
func (idx seriesIndex) holdsChain(base string) bool {
	if base == "" {
		return false
	}
	first := SeriesSlugAt(base, 0)
	if _, held := idx.bySlug[first]; held {
		return true
	}
	_, retired := idx.redirects.Survivor(model.RedirectSeries, first)
	return retired
}

// holdsQualifiedBase is SeriesAuthorIndex.holdsQualifiedBase over the planner's
// index; base is the name's own slug.
func (idx seriesIndex) holdsQualifiedBase(name, base string) bool {
	return idx.p != nil && idx.p.seriesIndex.holdsQualifiedBase(name, base)
}

// catalogue is the index as the series resolution reads it: the planner's own.
func (idx seriesIndex) catalogue() seriesCatalogue {
	if idx.p == nil {
		return seriesCatalogue{stored: func(string) (string, bool) { return "", false }}
	}
	return idx.p.seriesCatalogue()
}

// libexRowFn receives one row of an export: its decoded map, and its verbatim
// JSON bytes when the stream keeps them (nil otherwise).
type libexRowFn func(raw []byte, e rawBook)

// streamLibexRows is the ONE reader of the libex export format: the importer's
// parse layer and this selector both read through it, so the shapes the two
// accept, the rows they see and the wording they refuse a file with cannot
// drift apart. It accepts a top-level array, NDJSON, or a wrapper object
// holding the array, and streams rather than materializing the file - the
// intended input IS libex's full dump.
//
// A lone object is the ambiguous case and the row's own "asin" key decides: a
// row with one is a row, and an envelope without one is unwrapped rather than
// silently imported as zero rows. A non-object ARRAY element arrives as a nil
// map: it fails the first rule (no ASIN) and is counted there, so one file
// reports the same totals whichever shape spells it.
//
// keepRaw hands each row's verbatim bytes over too, which this selector needs
// to write its kept rows unchanged; the importer never reads them, so it
// passes false and each row is decoded once, straight into its map.
func streamLibexRows(r io.Reader, keepRaw bool, fn libexRowFn) error {
	return streamRows(r, keepRaw, "asin", fn)
}

// streamRows is streamLibexRows with the lone-object decision keyed on rowKey:
// the store-listing import (store.go) reads the same shapes, and its rows carry
// a "store" where a libex row carries an "asin".
func streamRows(r io.Reader, keepRaw bool, rowKey string, fn libexRowFn) error {
	br := bufio.NewReaderSize(r, 1<<20)
	if err := skipBOMAndSpace(br); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("parse libex export: empty input")
		}
		return fmt.Errorf("parse libex export: %w", err)
	}
	lead, err := br.Peek(1)
	if err != nil {
		return fmt.Errorf("parse libex export: %w", err)
	}

	dec := json.NewDecoder(br)
	dec.UseNumber()
	s := libexStream{dec: dec, keepRaw: keepRaw, fn: fn, rowKey: rowKey}
	switch lead[0] {
	case '[':
		if _, err := dec.Token(); err != nil { // the opening '['
			return fmt.Errorf("parse libex export: %w", err)
		}
		for dec.More() {
			if err := s.element(); err != nil {
				return err
			}
		}
		// The loop ends at ']' OR at EOF, and a stream that simply stopped is a
		// TRUNCATED export - so the closing bracket has to be consumed and the
		// stream checked for more. Without this, "[r1,r2" imported cleanly and
		// "[r1][r2]" imported only its first half, both reporting success.
		if _, err := dec.Token(); err != nil { // the closing ']'
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("parse libex export: %w", err)
		}
		return s.end()
	case '{':
		return s.objects()
	default:
		return errors.New("parse libex export: expected a JSON array of rows, NDJSON, or a wrapper object holding an array")
	}
}

// libexStream is one streamLibexRows pass.
type libexStream struct {
	dec     *json.Decoder
	keepRaw bool
	fn      libexRowFn
	// rowKey is the key that makes a lone object a row rather than a wrapper.
	rowKey string
}

// decode reads the next stream value into v, numbers preserved as json.Number
// so the shared coercion helpers read them as every importer does. With keepRaw
// the value is read as its verbatim bytes first and those are returned.
func (s libexStream) decode(v any) ([]byte, error) {
	if !s.keepRaw {
		if err := s.dec.Decode(v); err != nil {
			return nil, fmt.Errorf("parse libex export: %w", err)
		}
		return nil, nil
	}
	var raw json.RawMessage
	if err := s.dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse libex export: %w", err)
	}
	if err := decodeNumbers(raw, v); err != nil {
		return nil, fmt.Errorf("parse libex export: %w", err)
	}
	return raw, nil
}

// decodeNumbers decodes raw into v with numbers kept as json.Number.
func decodeNumbers(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(v)
}

// element reads the next array element; a non-object one is handed over as a
// nil map (see streamLibexRows).
func (s libexStream) element() error {
	var v any
	raw, err := s.decode(&v)
	if err != nil {
		return err
	}
	m, _ := v.(map[string]any)
	s.fn(raw, rawBook(m))
	return nil
}

// objects consumes a stream of top-level values, each of which must be an
// object (NDJSON, or a single wrapper/row object); anything else is refused
// with json's own wording. Only the FIRST object can be a wrapper, and only when
// it is also the last and carries no rowKey ("asin" for libex).
func (s libexStream) objects() error {
	for first := true; ; first = false {
		var m map[string]any
		raw, err := s.decode(&m)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if _, isRow := m[s.rowKey]; first && !isRow && !s.dec.More() {
			if err := s.end(); err != nil {
				return err
			}
			return s.wrapped(raw, m)
		}
		s.fn(raw, rawBook(m))
	}
}

// end refuses anything after the file's one top-level value. dec.More cannot
// ask it: it reports false at a stray ']' or '}' as well as at EOF, so
// "[r1]}r2" and `{"books":[r1]}]` + r2 would import their first half and
// report success.
func (s libexStream) end() error {
	_, err := s.dec.Token()
	if errors.Is(err, io.EOF) {
		return nil
	}
	var syntax *json.SyntaxError
	if err == nil || errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("parse libex export: trailing content after the first JSON value (concatenated exports?)")
	}
	return fmt.Errorf("parse libex export: %w", err)
}

// wrapped emits the rows of a wrapper object ({"books":[...]}) under
// decodeEntries' wrapper-key list and refusal wording: the first key holding an
// array (a null one is no array) is the list. With keepRaw each element is
// handed over as its own verbatim bytes, like every other shape.
func (s libexStream) wrapped(raw []byte, obj map[string]any) error {
	for _, key := range wrapperKeys {
		arr, ok := obj[key].([]any)
		if !ok {
			continue
		}
		var els []json.RawMessage
		if s.keepRaw {
			var o map[string]json.RawMessage
			if err := json.Unmarshal(raw, &o); err != nil {
				return fmt.Errorf("parse libex export: %w", err)
			}
			if err := json.Unmarshal(o[key], &els); err != nil {
				return fmt.Errorf("parse libex export: %w", err)
			}
		}
		for i, el := range arr {
			m, _ := el.(map[string]any)
			var elRaw []byte
			if s.keepRaw {
				elRaw = els[i]
			}
			s.fn(elRaw, rawBook(m))
		}
		return nil
	}
	return errNotAnEntryList("libex export")
}

// skipBOMAndSpace advances past a UTF-8 BOM and any leading whitespace, so the
// shape sniff reads the first structural byte.
func skipBOMAndSpace(br *bufio.Reader) error {
	if lead, err := br.Peek(len(utf8BOM)); err == nil && bytes.Equal(lead, utf8BOM) {
		if _, err := br.Discard(len(utf8BOM)); err != nil {
			return err
		}
	}
	for {
		b, err := br.Peek(1)
		if err != nil {
			return err
		}
		switch b[0] {
		case ' ', '\t', '\r', '\n':
			if _, err := br.Discard(1); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

// topSeries is how many per-series lines the report prints before summarizing
// the tail. The full breakdown stays available on SelectResult.PerSeries.
const topSeries = 20

// Report renders the selection as the operator-facing text block: the totals,
// the per-series breakdown (top 20 plus a total line), and the exclusion
// counts. Every row read is accounted for.
func (r SelectResult) Report() string {
	var b strings.Builder
	fmt.Fprintf(&b, "selected %d of %d rows: %d projected new works across %d catalogue series\n",
		r.RowsSelected, r.RowsRead, r.ProjectedWorks, r.SeriesMatched)

	shown := min(len(r.PerSeries), topSeries)
	for _, s := range r.PerSeries[:shown] {
		name := s.Name
		if name == "" {
			name = s.Series
		}
		fmt.Fprintf(&b, "  %-40s %3d %-5s %3d %s", trimTo(name, 40), s.Works, plural(s.Works, "work")+",", s.Rows, plural(s.Rows, "row"))
		if s.CutWorks > 0 {
			fmt.Fprintf(&b, " (cap cut %d %s, %d %s)",
				s.CutWorks, plural(s.CutWorks, "work"), s.CutRows, plural(s.CutRows, "row"))
		}
		b.WriteByte('\n')
	}
	if len(r.PerSeries) > shown {
		var works, rows int
		for _, s := range r.PerSeries[shown:] {
			works += s.Works
			rows += s.Rows
		}
		fmt.Fprintf(&b, "  ... %d more series: %d %s, %d %s\n",
			len(r.PerSeries)-shown, works, plural(works, "work"), rows, plural(rows, "row"))
	}
	// The total counts the rows that add a work; a row kept for attachment adds
	// none and is reported on its own line, printed only when there is one, so a
	// selection that attached nothing reads exactly as it always has.
	workRows := r.RowsSelected - len(r.Attachments)
	fmt.Fprintf(&b, "  total: %d series, %d %s, %d %s\n",
		len(r.PerSeries), r.ProjectedWorks, plural(r.ProjectedWorks, "work"),
		workRows, plural(workRows, "row"))
	// Printed only when a --reported run kept one, for the same reason. They are
	// within the total above; the series figures count none of them.
	if r.StandaloneRows > 0 {
		fmt.Fprintf(&b, "  of which standalone: %d %s in no series, %d %s (--reported)\n",
			r.StandaloneWorks, plural(r.StandaloneWorks, "work"), r.StandaloneRows, plural(r.StandaloneRows, "row"))
	}
	if n := len(r.Attachments); n > 0 {
		works := map[string]bool{}
		for _, a := range r.Attachments {
			works[a.Work] = true
		}
		fmt.Fprintf(&b, "  attached: %d %s to %d catalogued %s already at the position claimed (another recording, or another ASIN on one)\n",
			n, plural(n, "row"), len(works), plural(len(works), "work"))
	}

	fmt.Fprintf(&b, "excluded %d rows:\n", r.RowsRead-r.RowsSelected)
	for _, rule := range refusals {
		fmt.Fprintf(&b, "  %-38s %d\n", rule.report, r.Excluded[rule.report])
	}
	// The one import-side rule the selector also applies, to a --reported
	// standalone (reportedguard.go). Printed only when it refused a row, so every
	// other report reads exactly as it did.
	if n := r.Excluded[reasonIdentityDuplicate.report]; n > 0 {
		fmt.Fprintf(&b, "  %-38s %d (--reported)\n", reasonIdentityDuplicate.report, n)
	}
	// Printed only when a --refusals worklist was asked for and could not name a
	// row, so every other report reads exactly as it did.
	if r.UnnamedRefusals > 0 {
		fmt.Fprintf(&b, "  (the --refusals worklist omits %d refused %s that state no ASIN)\n",
			r.UnnamedRefusals, plural(r.UnnamedRefusals, "row"))
	}
	if capped := r.cappedSeries(); len(capped) > 0 {
		fmt.Fprintf(&b, "the per-series cap cut works from %d series:\n", len(capped))
		for _, s := range capped {
			name := s.Name
			if name == "" {
				name = s.Series
			}
			fmt.Fprintf(&b, "  %-40s cut %d %s, %d %s\n",
				trimTo(name, 40), s.CutWorks, plural(s.CutWorks, "work"), s.CutRows, plural(s.CutRows, "row"))
		}
	}
	for _, w := range r.Warnings {
		fmt.Fprintln(&b, "  warning:", w)
	}
	return b.String()
}

// cappedSeries lists every series the cap cut from, in report order, then the
// ones it cut from that kept no completion at all.
func (r SelectResult) cappedSeries() []SeriesCount {
	var out []SeriesCount
	for _, s := range r.PerSeries {
		if s.CutWorks > 0 {
			out = append(out, s)
		}
	}
	return append(out, r.CutOnly...)
}

// plural renders "1 work" / "2 works" without a separate format string per
// count.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// trimTo shortens a display name to n runes so the report columns line up.
func trimTo(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-3]) + "..."
}
