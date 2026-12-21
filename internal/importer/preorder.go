package importer

import (
	"fmt"
	"strings"
)

// preorder.go holds the rules for a PREORDER catalogued before its listing names
// a narrator. Audible lists a preorder months ahead of its release, often with
// no narrator at all or a "To Be Announced" placeholder; refusing every such row
// left the book uncatalogued until release, and a contributor's bare work sitting
// at its series position with no recording. So:
//
//   - a row whose release date is after the run's day, carrying its listing's
//     ASIN or store page (preorderRow), may be
//     catalogued with NO narrators: admitRecordingFacts admits it, and the
//     recording is written with the narrators field absent (never an empty
//     list, which the schema refuses) under the long-standing
//     `unknown-narrator-<year>` id (addRecording). The id is never renamed when
//     narrators arrive: there are no recording redirects, and the server keys
//     book matches and community chapters by recording id;
//   - on such a row a placeholder narrator credit is dropped rather than
//     refusing the row (dropPreorderPlaceholders), at the libex, store and
//     libex-select doors. A RELEASED row with no narrator, or with a
//     placeholder, is still refused, and a --copies-of row keeps the placeholder
//     refusal (copies.go): the copy rule judges whose performance a listing
//     carries, which a placeholder leaves open whatever its release date;
//   - an empty narrator set never matches anything on its own
//     (sameNarratorMatches, rowProduction.sameProductionAs,
//     rawentry.SameProduction): two narrator-less preorders of one work are two
//     recordings unless an identifier joins them;
//   - a row that NAMES narrators fills a narrator-less recording when it is
//     proven to be that production - its own ASIN (enrichment, libex-fill, the
//     user-library attestation) or the sync bot's skuGroup proof (a --copies-of
//     attachment) - and only ever when the recording has none (fillNarrators):
//     a narrator list is identity, never replaced. Enrichment fills ahead of
//     the contradiction guard only on a preorder-era record, whose runtime and
//     date are the preorder listing's estimates; on any other record a
//     contradicted row fills nothing (applyToRecording).
//
// A released recording left without narrators is pkg/check's
// released-without-narrators advisory, never an error: the check has a clock of
// its own (LoadOptions.Now), and failing on the passage of time would block
// every writer, the fill tools included.

// preorderRow reports whether the row lists a PREORDER: a release date after the
// run's day (UTC; releasedAfter, at the release date's own precision). Only such
// a row may be catalogued without a narrator. A planner given no run date (a
// test, a selection that could load no catalogue) has no preorders.
//
// The row must also carry its listing's identifier - an ASIN or a store page -
// since a narrator-less recording is matched by nothing else: an ASIN-less
// library row (audiosilo-books) with no narrator would dedupe on nothing and be
// minted again by every run that reads it.
func (p *planner) preorderRow(b sourceBook) bool {
	if p == nil || NormalizeASIN(b.str("asin")) == "" && b.store == nil {
		return false
	}
	return releasedAfter(b.str("release_date"), p.importDate)
}

// missingNarratorIn reports whether a row lacks the narrator a recording
// requires, by admitRecordingFacts' own rule: it keeps no narrator (under ctx)
// and is no preorder, or every narrator it names slugs to nothing (a preorder
// that names a cast this catalogue cannot record is still refused). It is the
// one gate every door that admits a row ahead of admitRecordingFacts asks (the
// series pre-pass's claimPlacesIn, attachCandidate, relocateRecording), so none
// of them refuses a preorder the writer admits, or admits one it refuses.
func (p *planner) missingNarratorIn(ctx creditContext, b sourceBook) bool {
	kept, dropped := rowNarratorSplitIn(ctx, b)
	return len(kept) == 0 && (len(dropped) > 0 || !p.preorderRow(b))
}

// isPlaceholderCredit judges one credit name as firstPlaceholderCredit does: the
// name, and the cleaned name when cleaning changes it.
func isPlaceholderCredit(n string) bool {
	if isPlaceholderCreditName(n) {
		return true
	}
	cleaned := CleanCreditName(n)
	return cleaned != n && isPlaceholderCreditName(cleaned)
}

// dropPreorderPlaceholders is a parse door's narrator list with its placeholder
// credits ("To Be Announced") left off when the row is a preorder on day:
// the cast is not booked yet, which is what a narrator-less preorder records.
// The names stay as the door holds them (escaped, for libex: the list refusal
// reads the separators); each is judged decoded, as the refusal judges it. A
// released row's list is returned unchanged, so its placeholder still refuses
// the row (placeholderCreditRefusal).
func dropPreorderPlaceholders(narrators []string, release, day string) []string {
	if !releasedAfter(release, day) {
		return narrators
	}
	var out []string
	for _, n := range narrators {
		if !isPlaceholderCredit(decodeField(n)) {
			out = append(out, n)
		}
	}
	return out
}

// fillNarrators writes the row's narrators onto the recording ref, raw being its
// decoded record, when the record has none - and only then: a narrator list is
// identity (attest.go), so a recorded one is never replaced, whatever the row
// says. The row's names are resolved, and their people created, as the create
// path resolves them (rowNarratorSlugs); a row naming none, or only names that
// slug to nothing, fills nothing. An attestation's narrators arrive resolved
// (sourceBook.narratorSlugs). It reports whether raw changed; the caller commits
// it. The recording keeps its id: an `unknown-narrator-<year>` recording is not
// renamed (preorder.go's header).
func (p *planner) fillNarrators(b sourceBook, ref RecRef, raw map[string]any, warn func(string, ...any)) bool {
	if existing, _ := raw["narrators"].([]any); len(existing) > 0 {
		return false
	}
	slugs := b.narratorSlugs
	var unsluggable []string
	if slugs == nil {
		var names []string
		names, unsluggable = rowNarratorSplitIn(p.credits, b)
		if len(names) == 0 {
			return false
		}
		slugs = p.rowNarratorSlugs(b, names, warn)
	}
	if len(slugs) == 0 {
		return false
	}
	setDecoded(raw, "narrators", slugs)
	// A name left off because it slugs to nothing is reported, as the create
	// path reports one (reportUnsluggable), never dropped silently.
	p.recordUnsluggable(b, NormalizeASIN(b.str("asin")), ref.Work, nil, unsluggable)
	// A later row of the run matches the recording by its narrators now.
	if ws := p.works[ref.Work]; ws != nil {
		if ri := ws.recs[ref.Rec]; ri != nil {
			ri.narrators = ToSet(slugs)
		}
	}
	p.summary.FilledNarrators++
	if len(p.narratorFills) < maxWarnExamples {
		p.narratorFills = append(p.narratorFills, fmt.Sprintf("%s/%s %s", ref.Work, ref.Rec, strings.Join(slugs, ", ")))
	}
	return true
}

// reportPreorderNarrators appends the run's aggregated notes: the preorders it
// catalogued with no narrator, and the narrator-less recordings it filled. Both
// are notes of their own, so the refresh's note (reportRefreshes), whose wording
// audiosilo-meta-sync parses, is unchanged.
func (p *planner) reportPreorderNarrators() {
	s := &p.summary
	if n := s.NarratorlessPreorders; n > 0 {
		s.Notes = append(s.Notes, withExamples(fmt.Sprintf(
			"catalogued %d preorder %s whose listing names no narrator yet, with no narrators recorded",
			n, plural(n, "recording")), p.narratorlessExamples))
	}
	if n := s.FilledNarrators; n > 0 {
		s.Notes = append(s.Notes, withExamples(fmt.Sprintf(
			"filled the narrators of %d %s catalogued without them, from a row proven to be that production",
			n, plural(n, "recording")), p.narratorFills))
	}
}
