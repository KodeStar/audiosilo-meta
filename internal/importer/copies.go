package importer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
)

// copies.go is the DIRECT-ATTACHMENT half of the recordings-only pass
// (`metaimport libex --recordings-only --copies-of <file>`): a row the caller
// has already PROVEN to be another marketplace's copy of a catalogued
// production is merged as one more ASIN onto the recording its anchor ASIN
// sits on.
//
// The proof is the caller's, not the importer's. audiosilo-meta-sync, the
// series-completion bot, lists a row only when its libex skuGroup equals the
// anchor's (one production sold in several marketplaces). The importer knows
// nothing of skuGroups, so it never re-derives the claim; what it does is take
// the claim at its word for IDENTITY and keep every PHYSICAL guard a merge
// has:
//
//   - the anchor ASIN must be catalogued on ONE recording (copy-anchor-unknown:
//     an anchor two recordings carry names neither; a copy anchored on another
//     copy this run attached is located, whatever order the rows arrive in),
//   - the row's language must be the recording's (copy-language),
//   - the runtimes must agree (copy-runtime-mismatch: sameRuntime, the
//     same-production test every merge uses),
//   - an abridged copy never joins an unabridged recording or the other way
//     round (copy-abridged: abridgedConflict, asked of the RECORD's own flag,
//     since a recording loaded from disk carries none on its recInfo),
//   - the region must map (unmapped-region) and the recording must not already
//     carry ANOTHER ASIN in it (copy-region-held: one production has one
//     listing per marketplace, so a second is another product).
//
// What the pass never reads is the row's SERIES, nor its CREDITS but in one
// case: a listed row is kept out of the batch's series resolution and of its
// author-side credit decisions (run), resolves no work by title and authors,
// and so forks no work and touches no series, whatever its credits say. The one
// case is a recording catalogued with NO narrators (a preorder whose listing
// named none, preorder.go): a copy naming its cast fills them
// (fillCopyNarrators), after every narrator refusal an unlisted row gets, and
// only that can mint a person. So a copy that may fill puts its narrators, and
// nothing else, into the batch's credit decisions (copyCastRows), which the
// fill resolves them through.
// That is the point: the six regional copies of work reborn-as-a-demonic-tree-8
// credit ["XKarnation","XKarnation XKarnation"], which the identity machinery
// read as another author's book.
//
// A row the file does not list goes through the ordinary recordings-only path
// in the same run.
//
// One door stands ahead of the pass: the libex parse layer (parseRow). A
// listed copy with a malformed ASIN or an unmapped region is refused there
// under that rule's own code, as is one whose credits say the LISTING is not
// the anchor's production: an AI voice (ai-narrator), a platform account
// (credit-platform-account: a developer or test listing), or a placeholder
// narrator (credit-cast-placeholder: the cast is not booked yet, so whose
// performance it will carry is open). Its other credit refusals - a placeholder
// author, a semicolon-joined list, a name that slugs to nothing (kana, kanji) -
// are skipped for a listed row (refuseLibexCopyCredits), since this pass reads
// no credit and so cannot mint the person those rules guard against. Unlisted
// rows keep them all.

// copyOf is one line of the --copies-of file: the copy row's ASIN and the
// catalogued ASIN whose recording it is another marketplace's listing of.
// The rows themselves arrive through the run's usual libex rows input.
type copyOf struct {
	ASIN   string `json:"asin"`
	Anchor string `json:"anchor"`
}

// ReadCopiesOf reads a --copies-of file: one {"asin","anchor"} JSON object per
// line, blank lines ignored, unknown keys ignored (the writer may say more
// than this reader needs). Both ASINs must be well-formed, and a copy may name
// one anchor only. A copy listed as its own anchor is not an error that stops
// the run: attachCopy refuses that one row. It returns copy ASIN -> anchor
// ASIN, normalized.
func ReadCopiesOf(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return parseCopiesOf(f)
}

func parseCopiesOf(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var c copyOf
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		asin, anchor := NormalizeASIN(c.ASIN), NormalizeASIN(c.Anchor)
		if asin == "" || anchor == "" {
			return nil, fmt.Errorf("line %d: asin %q and anchor %q must both be well-formed ASINs", n, c.ASIN, c.Anchor)
		}
		if prev, listed := out[asin]; listed && prev != anchor {
			return nil, fmt.Errorf("line %d: %s is listed as a copy of both %s and %s", n, asin, prev, anchor)
		}
		out[asin] = anchor
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// splitCopies separates the rows a --copies-of run attaches directly (listed
// by ASIN in p.copiesOf) from the rest, keeping each side in input order.
// Without the option every row is a plain row.
func (p *planner) splitCopies(books []sourceBook) (rows, copies []sourceBook) {
	if len(p.copiesOf) == 0 {
		return books, nil
	}
	for _, b := range books {
		if _, listed := p.copiesOf[NormalizeASIN(b.str("asin"))]; listed {
			copies = append(copies, b)
			continue
		}
		rows = append(rows, b)
	}
	return rows, copies
}

// planCopies attaches each listed copy row to its anchor's recording.
//
// A copy may be anchored on another listed copy (one production's second
// marketplace named against its first), which only has a recording once that
// copy is attached. So a row whose anchor is a copy still waiting in this run
// waits a round, and the rounds end when one attaches nothing new; whatever is
// left then (a cycle, a chain whose head was refused) is asked as it stands
// and refused under the anchor rule.
func (p *planner) planCopies(books []sourceBook) {
	normalizeEditionMarkers(books)
	p.warnUnlistedCopies(books)
	pending := books
	// stuck is a round that attached nothing: the next asks every row as it stands.
	stuck := false
	for len(pending) > 0 {
		waiting := map[string]bool{}
		for _, b := range pending {
			waiting[NormalizeASIN(b.str("asin"))] = true
		}
		var later []sourceBook
		for _, b := range pending {
			asin := NormalizeASIN(b.str("asin"))
			anchor := p.copiesOf[asin]
			if _, located := p.asinLoc[anchor]; !stuck && !located && anchor != asin && waiting[anchor] {
				later = append(later, b)
				continue
			}
			p.setSource(asin, b)
			p.attachCopy(b, asin, anchor)
			if p.fatal != nil {
				return
			}
		}
		stuck = len(later) == len(pending)
		pending = later
	}
}

// warnUnlistedCopies warns, in ASIN order, about every copy the --copies-of
// file lists that the run has no row for and that the parse layer did not
// refuse either: otherwise it vanishes from the run without a line, and the
// caller learns only that nothing attached.
func (p *planner) warnUnlistedCopies(books []sourceBook) {
	present := make(map[string]bool, len(books)+len(p.summary.Skips))
	for _, b := range books {
		present[NormalizeASIN(b.str("asin"))] = true
	}
	for _, s := range p.summary.Skips {
		present[s.ASIN] = true
	}
	var missing []string
	for asin := range p.copiesOf {
		if !present[asin] {
			missing = append(missing, asin)
		}
	}
	slices.Sort(missing)
	for _, asin := range missing {
		p.summary.Warnings = append(p.summary.Warnings, fmt.Sprintf(
			"--copies-of lists %s as a copy of %s, but the run has no row for it; nothing attached", asin, p.copiesOf[asin]))
	}
}

// attachCopy merges row b's ASIN onto the recording anchor sits on, or refuses
// it under one of the copy codes (refusalcodes.go). An ASIN the catalogue
// already holds is the ordinary dedup skip.
func (p *planner) attachCopy(b sourceBook, asin, anchor string) {
	if p.dedupeByASIN(asin) {
		return
	}
	warn := p.bookWarn(b)
	if asin == anchor {
		warn("listed as a copy of itself; not attached")
		p.noteSkip(b, reasonCopyAnchorUnknown)
		return
	}
	if p.sharedASINs[anchor] {
		warn("copy of %s: the anchor ASIN is recorded on more than one recording, so which production this copies is "+
			"not stated; not attached", anchor)
		p.noteSkip(b, reasonCopyAnchorUnknown)
		return
	}
	ref := p.asinLoc[anchor]
	ri := p.recAt(ref)
	if ri == nil {
		warn("copy of %s: the anchor ASIN is not in the catalogue; not attached", anchor)
		p.noteSkip(b, reasonCopyAnchorUnknown)
		return
	}
	if ri.librivox {
		// A LibriVox project is a production of its own (addRecording's rule):
		// it takes no retail ASIN, however the anchor came to sit on it.
		warn("copy of %s: the anchor sits on LibriVox project %s, which takes no retail copy; not attached",
			anchor, recLabel(ref.Work, ref.Rec))
		p.noteSkip(b, reasonCopyAnchorUnknown)
		return
	}
	lang, ok := p.admitLanguage(b, warn)
	if !ok {
		return
	}
	_, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw == nil {
		return
	}
	recLang := coerceStr(raw["language"])
	if recLang == "" {
		recLang = p.works[ref.Work].lang
	}
	if !langCompatible(recLang, lang) {
		warn("copy of %s: language %s, but %s is %s; not attached", anchor, lang, recLabel(ref.Work, ref.Rec), recLang)
		p.noteSkip(b, reasonCopyLanguage)
		return
	}
	// The record's own flag, not ri.abridged: loadExisting leaves that nil for
	// a recording read from disk (recInfo.abridged), and every anchor is one,
	// so asking it would refuse an abridged copy of an abridged recording and
	// let an unabridged copy join it.
	if abridgedConflict(coerceBoolPtr(raw["abridged"]), b.abridged) {
		warn("copy of %s: abridged and unabridged editions are two productions; not attached", anchor)
		p.noteSkip(b, reasonCopyAbridged)
		return
	}
	if !sameRuntime(ri.known, b.evidence) {
		warn("copy of %s: runtime %d min does not match %s; not attached", anchor, b.runtimeMin, recLabel(ref.Work, ref.Rec))
		p.noteSkip(b, reasonCopyRuntime)
		return
	}
	region, ok := p.resolveASINRegion(b, warn)
	if !ok {
		p.noteSkip(b, reasonRegion)
		return
	}
	if held := asinInRegion(raw, region); held != "" {
		warn("copy of %s: %s already carries %s in region %s; not attached", anchor, recLabel(ref.Work, ref.Rec), held, region)
		p.noteSkip(b, reasonCopyRegionHeld)
		return
	}
	if !p.mergeRecordingASIN(ri, b, ref, region, asin, warn) {
		return
	}
	p.registerASIN(asin, ref)
	// asinLoc is otherwise the catalogue as loaded: a later copy anchored on
	// this one has to find the recording it now sits on.
	p.asinLoc[asin] = ref
	p.summary.CopiesAttached++
	p.fillCopyNarrators(b, ref, warn)
}

// fillCopyNarrators fills the narrators of the recording a copy just joined
// when it has none (a preorder catalogued before its cast was named,
// preorder.go) and the copy names them: the skuGroup proof says the copy IS that
// production, so its cast is the recording's. It is the one place this pass
// reads a copy's credits, and so it first asks them every credit refusal an
// unlisted row's narrators get (refuseLibexCredits: the parse layer asked a
// listed copy only the production rules), filling nothing from a list, a
// placeholder or a name this catalogue cannot identify.
//
// Its names resolve as a created row's do, through the run's credit decisions
// (planner.credits), which copyCastRows put this row's narrators into: a
// narrator the catalogue holds under another spelling of the same initials is
// that record, never a second person.
func (p *planner) fillCopyNarrators(b sourceBook, ref RecRef, warn func(string, ...any)) {
	if ri := p.recAt(ref); ri == nil || len(ri.narrators) > 0 || !copyNamesCast(b) {
		return
	}
	entry, raw := p.recordingRaw(ref.Work, ref.Rec)
	if raw != nil && p.fillNarrators(b, ref, raw, warn) {
		p.commitRecording(ref, entry, raw)
	}
}

// copyNamesCast reports whether copy row b names a cast its fill may take:
// narrators, none of which a credit refusal an unlisted row gets would refuse
// (refuseLibexCredits).
func copyNamesCast(b sourceBook) bool {
	if len(b.narrators) == 0 {
		return false
	}
	_, refused := refuseLibexCredits(nil, b.narrators)
	return !refused
}

// copyCastRows is the narrator side of every listed copy whose fill may read
// it, as rows carrying nothing else, for the run's credit decisions
// (creditContextOf). A copy that can never fill keeps its names out as the rest
// of the row stays out, so it sways no other row's cleaning or initials
// decision: one whose ASIN the catalogue already holds (the dedup skip), one
// attachCopy refuses before reading the row (copyAnchorRec), and one whose
// anchor's recording already has narrators.
func (p *planner) copyCastRows(copies []sourceBook) []sourceBook {
	present := make(map[string]bool, len(copies))
	for _, b := range copies {
		present[NormalizeASIN(b.str("asin"))] = true
	}
	var out []sourceBook
	for _, b := range copies {
		asin := NormalizeASIN(b.str("asin"))
		if p.asins[asin] || !copyNamesCast(b) {
			continue
		}
		if ri := p.copyAnchorRec(asin, present); ri == nil || ri.librivox || len(ri.narrators) > 0 {
			continue
		}
		out = append(out, sourceBook{narrators: b.narrators})
	}
	return out
}

// copyAnchorRec is the catalogued recording copy asin would join, as attachCopy
// will locate it, nil where attachCopy refuses the anchor whatever the row says:
// a copy of itself, a shared anchor, or one neither catalogued nor another copy
// row of this run (planCopies attaches a chain from its catalogued head; a
// cycle, or a chain whose head is not catalogued, attaches nothing). present is
// the run's copy ASINs.
func (p *planner) copyAnchorRec(asin string, present map[string]bool) *recInfo {
	for seen := map[string]bool{}; !seen[asin]; {
		seen[asin] = true
		anchor := p.copiesOf[asin]
		if anchor == asin || p.sharedASINs[anchor] {
			return nil
		}
		if ref, located := p.asinLoc[anchor]; located {
			return p.recAt(ref)
		}
		if !present[anchor] {
			return nil
		}
		asin = anchor
	}
	return nil
}

// recAt is the recording ref names, nil when the plan holds none (the zero
// ref included).
func (p *planner) recAt(ref RecRef) *recInfo {
	if ws := p.works[ref.Work]; ws != nil {
		return ws.recs[ref.Rec]
	}
	return nil
}

// asinInRegion is the ASIN a recording's raw asin[] carries in region, "" when
// it carries none there.
func asinInRegion(raw map[string]any, region string) string {
	arr, _ := raw["asin"].([]any)
	for _, v := range arr {
		m, _ := v.(map[string]any)
		if coerceStr(m["region"]) == region {
			return coerceStr(m["asin"])
		}
	}
	return ""
}
