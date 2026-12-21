package repair

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/kodestar/audiosilo-meta/internal/audit"
	"github.com/kodestar/audiosilo-meta/internal/importer"
	"github.com/kodestar/audiosilo-meta/internal/rawentry"
	"github.com/kodestar/audiosilo-meta/internal/titlerule"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

// works.go applies W-DUP's merge-works proposal: the cluster's losers fold onto the
// canonical work and their slugs are tombstoned.
//
// WHAT A MERGE PRESERVES, stated exactly, because the first version of this comment
// claimed more than the code does. A merge loses no RECORD and no SET-VALUED fact: every
// recording, every identifier, every provenance entry, every genre, every credit and every
// works-community sidecar member on either side is present afterwards, and each is unioned
// on the very key pkg/check enforces uniqueness with. The ONE exception is an author the
// loser lists whom the merged work credits in a role (a translator, an introducer): that
// person is kept as the credit, not imported as an author, and the note names them - see
// unionAuthors.
//
// A POSITIONAL fact - one where the two records state the same field differently and only
// one value can survive - is CHOSEN, and every choice is reported. The canonical record's
// own scalars win (it is the record a human reviewed as the survivor) and the loser fills
// only what the canonical does not state; a chapter LIST is chosen by length rather than by
// which side happened to be the keeper, because a longer list is strictly more evidence
// about the same production. Every value dropped that way is named in the applied record's
// notes, which is the audit trail for a pass that deletes records: a measured 386-merge wave
// discarded 48 cover URLs, 39 publishers, 39 release dates, 21 runtimes and 40 chapter lists
// with no note at all, 4 of those lists richer than the one kept.
//
// THREE THINGS REFUSE THE WHOLE CLUSTER, and each is checked here independently of
// the audit's own veto (the audit reads the tree at load; this reads the plan, which
// earlier proposals in the same run have already changed):
//
//   - both sides carry the same works-community MEMBER (both have characters, or
//     both have recaps, or both have a description). Which community-authored text
//     belongs to the surviving work is not a mechanical decision, and the
//     alternative - dropping or overwriting one - would destroy the most expensive
//     data in the repository. The rule is written over the member NAMES the entries
//     hold, so it covered the description member the day the model gained it.
//   - the cluster holds two different positions for one book in one series. The
//     catalogue itself is then saying they are different volumes.
//   - a record the proposal names was retired by an earlier proposal in this run.
//
// A merge that would leave a translation_of link breaking pkg/check's rules - a two-hop
// chain, a translation in its original's language - refuses it too (CatTranslationLink):
// see links.go, which also re-points the links OTHER works hold onto a loser, so none is
// left naming a retired slug.
//
// A recording-key collision refuses NOTHING: two colliding recordings either merge
// (same narrators, no contradicting runtime, and the same LibriVox project if either
// is one - a librivox_id is identity, so two projects never fuse) or the mover is
// re-keyed through the
// project's own numbered-slug chain and moved intact. Both outcomes keep every
// recording.
//
// The same-production evidence a colliding recording key is judged by is the
// IMPORTER's, called rather than restated (see rawentry.SameProduction).

// maxRecordingRekeys bounds the numbered-slug walk for a colliding recording key. A
// work with this many recordings of one name is a data problem, not a merge to press on
// with.
const maxRecordingRekeys = 100

// mergeWorks plans one cluster's merge into t.
func (rn *runner) mergeWorks(t *txn, fd audit.Finding) error {
	target := fd.Propose.Target
	tw, sorted, loserEntries, err := t.loadCluster(pack.FamilyWorks, "work", fd.Propose)
	if err != nil {
		return err
	}

	// The sidecars first: a cluster that cannot take them is refused before
	// anything else is composed, so the report says the one thing that matters
	// about it rather than the first field that happened to differ.
	if err := t.mergeSidecars(target, sorted); err != nil {
		return err
	}
	retiring := importer.ToSet(sorted)
	if err := t.rewriteMemberships(target, sorted, retiring); err != nil {
		return err
	}

	merged := tw.Clone()
	recs, err := merged.Recordings()
	if err != nil {
		return fmt.Errorf("work %q: %w", target, err)
	}
	// credits union across the WHOLE cluster before any loser folds: the author union
	// reads them (unionAuthors), and a credit only a LATER loser states must still keep
	// an earlier loser's author column from importing that person - unioned per loser,
	// the outcome turned on the losers' slug order.
	credits := merged.Credits()
	for _, lw := range loserEntries {
		credits = rawentry.UnionCredits(credits, lw.Credits())
	}
	rawentry.SetListOrDrop(merged, "credits", credits)
	roles := make(map[string][]string, len(credits))
	for _, c := range credits {
		roles[c.Person] = append(roles[c.Person], c.Role)
	}
	for i, slug := range sorted {
		if err := t.foldWork(target, slug, merged, recs, loserEntries[i], roles); err != nil {
			return err
		}
	}
	if err := merged.SetRecordings(recs); err != nil {
		return fmt.Errorf("work %q: %w", target, err)
	}
	// translation_of: the losers' links union onto the survivor and every work naming a
	// loser is re-pointed (links.go), so no link is left naming a retired slug.
	if err := t.relinkTranslations(pack.FamilyWorks, target, merged, sorted, loserEntries, retiring); err != nil {
		return err
	}
	t.works.put(target, merged)

	for _, slug := range sorted {
		t.works.remove(slug)
		t.retire(pack.FamilyWorks, slug)
		// The slug keeps resolving: it is public API (a meta.audiosilo.app URL, a
		// books.work_id in every audiosilo-sidecars install, a contributed
		// sidecar's work reference), so retiring it without a tombstone is the one
		// thing pkg/redirects exists to prevent.
		t.redirect(model.RedirectWorks, slug, target)
	}
	t.note("retired %d work slug(s) with a redirect onto %s: %s", len(sorted), target, joinList(sorted))
	// The staged merge is held to pkg/check's link rules (links.go): a re-point can chain
	// a translation, and a survivor's language is what its new links are judged in.
	return t.refuseLinkFaults(target)
}

// foldWork folds one loser into the merged work entry and its recordings map. roles is
// the whole cluster's credits as person -> roles (see mergeWorks).
func (t *txn) foldWork(target, loser string, merged entry, recs map[string]entry, lw entry, roles map[string][]string) error {
	lrecs, err := lw.Recordings()
	if err != nil {
		return fmt.Errorf("work %q: %w", loser, err)
	}
	for _, key := range rawentry.SortedKeys(lrecs) {
		if err := t.moveRecording(target, loser, key, recs, lrecs[key]); err != nil {
			return err
		}
	}
	lost, declined := mergeWorkFields(merged, lw, roles)
	t.noteLost(lost, loser)
	if added := addAlternateTitles(merged, lw); len(added) > 0 {
		t.note("  alternate_titles: kept %s from %s, so a search for it still finds the work", joinQuoted(added), loser)
	}
	if len(declined) > 0 {
		t.note("  authors: did not add %s from %s: the merged %s credits them in a non-author role, and a credit is not authorship",
			joinList(declined), loser, target)
	}
	return nil
}

// noteLost names every value a merge chose away, one indented line each, against the
// record it came from - the one note format every merge op writes its audit trail in.
func (t *txn) noteLost(lost []mergedFacts, from string) {
	for _, f := range lost {
		t.note("  %s: kept %s, dropped %s from %s", f.field, quoteFact(f.kept), quoteFact(f.dropped), from)
	}
}

// factValue renders a raw member for a note: the VALUE of a JSON string, the bytes of
// anything else. Without it a dropped QID reads as `"\"Q222\""` - the note is for a human.
func factValue(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

// quoteFact renders a value for a note, shortened so one dropped description cannot make a
// record unreadable. A value that is already a count ("42 chapters") is left alone.
func quoteFact(v string) string {
	const max = 80
	if len(v) > max {
		return fmt.Sprintf("%q... (%d bytes)", v[:max], len(v))
	}
	return fmt.Sprintf("%q", v)
}

// moveRecording places one of a loser's recordings under the merged work: merged
// into a colliding sibling when they are the same production, else moved intact -
// under a new key when the old one is taken.
func (t *txn) moveRecording(target, loser, key string, recs map[string]entry, rec entry) error {
	move, ok := rawentry.MoveRecording(recs, rec, target, key, []string{key}, func() (string, bool) {
		return freeRecordingKey(recs, key)
	})
	if !ok {
		return refusef(CatRecordingKey,
			"recording %q of %s cannot be moved onto %s: the key is taken and no numbered variant is free within %d tries",
			key, loser, target, maxRecordingRekeys)
	}
	switch {
	case move.Merged:
		t.noteRecordingMerged(loser+"/"+key, target+"/"+key, move.Why, move.Lost)
	case move.ID != key:
		t.note("re-keyed recording %s/%s as %s/%s and moved it intact (%s)", loser, key, target, move.ID, move.Why)
	default:
		t.note("moved recording %s/%s to %s/%s", loser, key, target, key)
	}
	return nil
}

// noteRecordingMerged notes one recording folded into another, from and into each
// "<work>/<recording>", with every value the fold chose away.
func (t *txn) noteRecordingMerged(from, into, why string, lost []rawentry.RecordingLoss) {
	t.note("merged recording %s into %s (same production: %s)", from, into, why)
	facts := make([]mergedFacts, len(lost))
	for i, f := range lost {
		facts[i] = mergedFacts{field: f.Field, kept: f.Kept, dropped: f.Dropped}
	}
	t.noteLost(facts, from)
}

// addAlternateTitles keeps a folded record's titles on the merged work as alternate
// titles, so a search for the title the loser was found by still finds the book
// (merge-works keeps the survivor's title and drops the loser's): its own alternate
// titles, and its title unless that only restates the survivor's - one comparison
// key extending the other ("The Prince by Nicolo Machiavelli" beside "The Prince",
// "Hammered: The Druid Tales, Book 3" beside "Hammered"), which a search for the
// survivor's title already reaches - or an alternate the work already lists, which a
// second loser of one cluster would otherwise repeat with its decoration. The
// survivor's title itself and a title already listed are never added, and a title is
// added trimmed: pkg/check refuses a padded alternate (checkAlternateTitles), which a
// title may be. It returns what it added, for the note.
func addAlternateTitles(merged, lw entry) []string {
	title := merged.Str("title")
	have := merged.Strs("alternate_titles")
	var added []string
	add := func(c string) {
		if c = strings.TrimSpace(c); c == "" || c == title || slices.Contains(have, c) {
			return
		}
		have = append(have, c)
		added = append(added, c)
	}
	if lt := lw.Str("title"); !restatesTitle(lt, title) &&
		!slices.ContainsFunc(have, func(alt string) bool { return restatesTitle(lt, alt) }) {
		add(lt)
	}
	for _, c := range lw.Strs("alternate_titles") {
		add(c)
	}
	rawentry.SetListOrDrop(merged, "alternate_titles", have)
	return added
}

// restatesTitle reports whether one title's comparison key extends the other's at a
// WORD boundary: the same book's title with decoration, a series designation or a
// subtitle added. A bare prefix of the joined keys is not enough - "It" would restate
// "Itch". A title in a script the key folds away (titlerule.CompareWords has no words
// for it) is compared word by word as written, so a regional title in Cyrillic is
// never read as restating a Latin one, nor one Cyrillic title another.
func restatesTitle(a, b string) bool {
	wa, wb := titlerule.CompareWords(titlerule.Clean(a, "")), titlerule.CompareWords(titlerule.Clean(b, ""))
	if len(wa) == 0 || len(wb) == 0 {
		wa, wb = scriptWords(a), scriptWords(b)
		if len(wa) == 0 || len(wb) == 0 {
			return true // nothing to search by
		}
	}
	return wordsExtend(wa, wb) || wordsExtend(wb, wa)
}

// wordsExtend reports whether long's leading words join to exactly short's words
// joined: the key short spells is long's up to a word boundary. Joined, not compared
// word for word, so "A.B. Kovacs" (a, b, kovacs) and "AB Kovacs" (ab, kovacs) still
// meet, as their keys do.
func wordsExtend(long, short []string) bool {
	key, joined := strings.Join(short, ""), ""
	for _, w := range long {
		if joined += w; len(joined) >= len(key) {
			return joined == key
		}
	}
	return false
}

// scriptWords is a title's lower-cased letter and digit runs, in any script: the words
// restatesTitle compares when the slug fold has none. The title is read as written,
// not through titlerule.Clean, whose segment peels judge a segment by its Latin key and
// so drop a Cyrillic one whole ("Война и мир: Том 1" cleans to "Том 1"). A combining
// mark is part of its word (a Hebrew point, a Devanagari vowel sign, a decomposed
// accent): split there, a word's first letters would read as a word of their own, the
// bare prefix restatesTitle exists to refuse.
func scriptWords(title string) []string {
	return strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
}

// joinQuoted renders a list of values for a note, each as quoteFact does one.
func joinQuoted(vs []string) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = quoteFact(v)
	}
	return joinList(out)
}

type mergedFacts struct {
	field   string
	kept    string
	dropped string
}

func sameRawMember(a, b entry, field string) bool { return string(a[field]) == string(b[field]) }

// mergeWorkFields folds a loser's work-level facts into the merged work, returning the
// values it chose away and the loser authors it declined to add (each named with the
// role the merged work credits them in, for the note).
//
// authors are UNIONED rather than kept: the identity rule that clustered these two
// records (check.IdentityEqualWorks) matches NESTED author sets, so a loser may
// credit somebody the target does not - the shape that put "June's Wild Flight"
// beside "The Last Kids on Earth: June's Wild Flight" - and dropping them would lose
// a credit the catalogue holds. The target's own order leads, since it is a billing
// order - minus the role-credited people, see unionAuthors. credits are not unioned
// here: mergeWorks unions the whole cluster's first and passes them in as roles.
func mergeWorkFields(merged, lw entry, roles map[string][]string) ([]mergedFacts, declinedAuthors) {
	authors, declined := unionAuthors(merged.Strs("authors"), lw.Strs("authors"), roles)
	rawentry.SetListOrDrop(merged, "authors", authors)
	rawentry.SetListOrDrop(merged, "genres", rawentry.UnionGenres(merged.Strs("genres"), lw.Strs("genres")))
	merged.Set("sources", rawentry.UnionSources(merged.Sources(), lw.Sources()))
	lost := fillStrings(merged, lw, "subtitle", "language", "first_published", "description")
	return append(lost, fillXref(merged, lw)...), declined
}

// declinedAuthors are the loser authors the merge did not import because the merged
// work credits them in a role, each rendered "slug (role, role)" for the applied
// record's note. They are a LOSS - the author column's statement does not survive as
// authorship - so this is a type TestLossHelpersAreLinted tracks beside mergedFacts,
// and a call that discards it fails the linter rather than dropping the note.
type declinedAuthors []string

// unionAuthors is merge-works' author union: the target's authors in their own order,
// then each loser author the target does not list - EXCEPT a person roles names (the
// whole cluster's credits, so a credit stated on any record of it counts). Those are
// returned as declined, for the note.
//
// THE RULE, and why it is one-sided. A source that lists a translator, an introducer, an
// illustrator or a foreword writer in its AUTHOR column puts them in authors[] (the
// importer keeps a source's author column whole, and work.schema.json says a credit is
// additive and never removes anybody from authors), so a duplicate record often states
// them as authors while the record it folds into states them only by role. Unioning
// them in was measured three times in one day of merge waves: 12 Rules for Life gained
// its foreword writer and its illustrator as authors, A Fine and Private Place its
// introducer, White Nights two translators - each hand-fixed afterwards. So the union
// does not IMPORT a role-credited person. It removes nobody: an author the target
// itself lists stays one even when it credits them too, because that is the reviewed
// record's own statement and the identity rule reads authors[].
//
// IDENTITY. The skipped people never counted toward the merged work's identity anyway:
// check.IdentityEqualWorks and the importer's diskIdentityAuthorList
// (internal/importer/workidentity.go) both drop every role-credited author from the
// identity set, so the survivor's identity set is the one the full union would have
// produced. The one exception is their FALLBACK, when every author is role-credited and
// the whole list is the identity: there the survivor's identity is the target's own list
// rather than that list plus the loser's role-credited people - the narrower statement,
// and the one the reviewed record makes. authors[] never empties (the target's own,
// minItems 1, are always kept). What else changes is the WHOLE author set the nesting
// rule's containment check reads, which shrinks to what the records state as authorship.
// Nothing has to be reconciled after: the post-write pkg/check load and any later audit
// run judge the tree as written.
func unionAuthors(target, loser []string, roles map[string][]string) (authors []string, declined declinedAuthors) {
	have := importer.ToSet(target)
	authors = slices.Clone(target)
	for _, a := range loser {
		switch {
		case have[a]:
			continue
		case len(roles[a]) > 0:
			declined = append(declined, a+" ("+strings.Join(roles[a], ", ")+")")
		default:
			authors = append(authors, a)
		}
		have[a] = true
	}
	return authors, declined
}

// fillStrings is merge-works' rule for string scalars, field by field: a value only
// `from` states is filled into `into`, and a value both state DIFFERENTLY (compared
// exactly) stays as `into` has it and is returned, for the note naming what was chosen
// away. Nothing is chosen when `from` states nothing or the two agree.
func fillStrings(into, from entry, fields ...string) []mergedFacts {
	var lost []mergedFacts
	for _, field := range fields {
		if rawentry.FillAbsentString(into, from, field) {
			continue // the keeper stated nothing, so nothing was chosen away
		}
		if v := from.Str(field); v != "" && v != into.Str(field) {
			lost = append(lost, mergedFacts{field: field, kept: into.Str(field), dropped: v})
		}
	}
	return lost
}

// fillXref fills the merged work's cross-references from a loser's, member by member
// and only where the merged work states nothing, with the print-ISBN list unioned. A
// recorded value is never replaced: two records of one book that disagree about a
// QID are a fact somebody has to look at, not one to overwrite.
func fillXref(merged, lw entry) []mergedFacts { return fillMembers(merged, lw, "xref", "isbn") }

// fillMembers fills the merged record's object field from a loser's, member by
// member and only where the merged record states nothing (fillXref's rule, which
// a person's portraits share: the survivor's own portrait of a style wins, and the
// loser's fills a style it lacks, its URL keeping the slug it was uploaded under -
// which pkg/check accepts once the fold tombstones that slug onto the survivor).
// A member named in unionLists is a string list, unioned rather than filled.
func fillMembers(merged, lw entry, field string, unionLists ...string) []mergedFacts {
	src, ok := lw[field]
	if !ok {
		return nil
	}
	from, err := rawentry.Decode(src)
	if err != nil {
		return nil
	}
	into := entry{}
	if cur, ok := merged[field]; ok {
		if into, err = rawentry.Decode(cur); err != nil {
			return nil
		}
	}
	var lost []mergedFacts
	for _, k := range rawentry.SortedKeys(from) {
		if slices.Contains(unionLists, k) {
			rawentry.SetListOrDrop(into, k, rawentry.AppendUnique(into.Strs(k), from.Strs(k)))
			continue
		}
		if !into.Has(k) {
			into.SetRaw(k, from[k])
			continue
		}
		// Two records disagreeing about a QID is a fact somebody has to look at, and the
		// surviving one is the reviewed record's - but the other must not vanish unrecorded.
		if !sameRawMember(into, from, k) {
			lost = append(lost, mergedFacts{field: field + "." + k, kept: factValue(into[k]), dropped: factValue(from[k])})
		}
	}
	if len(into) == 0 {
		merged.Drop(field)
		return lost
	}
	merged.SetRaw(field, into.MustRaw())
	return lost
}

// mergeSidecars moves the cluster's works-community entries onto the target,
// merging DISJOINT members and refusing a member both sides hold. An entry still
// keyed by a slug the core retired onto a cluster member counts as that member's
// (sidecarHolders), because that is where check.LoadComposed lands it.
//
// It is also the ONE place a merge can learn that it must not proceed at all. The
// collision refusal below is the human-decision guard over the CC BY-SA layer, and
// after the community-repo split this repository cannot answer the question it is
// made of - so a run that cannot see the sidecars refuses the merge outright
// rather than merging blind (see sidecarSource). Nothing is inferred from silence.
func (t *txn) mergeSidecars(target string, losers []string) error {
	if t.community.sidecar() == sidecarUnknown {
		return refusef(CatCommunityRequired,
			"this tree does not hold the works-community family, so whether %s or any of %s carries a characters, recaps or "+
				"description sidecar cannot be answered here - and folding two works that both carry one loses "+
				"community-authored CC BY-SA content. Re-run with --community <community-checkout>/data "+
				"(KodeStar/audiosilo-meta-community) so the collision check can see them",
			target, joinList(losers))
	}
	holders, err := t.sidecarHolders(audit.Cluster(target, losers))
	if err != nil {
		return err
	}
	// Nothing to move when every holder already describes the target (or there is
	// none): staging its own entry back unchanged would queue a rewrite of a
	// works-community pack per merge, and those are the packs the sidecar layer lives
	// in. An entry riding a tombstone onto the target keeps riding it; this merge
	// changes nothing about it.
	if !slices.ContainsFunc(holders, func(h sidecarHolder) bool { return h.work != target }) {
		return nil
	}
	merged := entry{}
	owner := map[string]sidecarHolder{}
	var moved []string
	for _, h := range holders {
		for _, name := range rawentry.SortedKeys(h.e) {
			if prev, dup := owner[name]; dup {
				return refusef(CatSidecarCollision,
					"%s and %s both carry a %q sidecar for this book: a %s member is community-authored CC BY-SA content, "+
						"so which one describes the surviving work is a human decision - merge the two by hand first",
					prev.label(), h.label(), name, name)
			}
			owner[name] = h
			member, err := rawentry.Decode(h.e[name])
			if err != nil {
				return fmt.Errorf("works-community entry %q member %q: %w", h.slug, name, err)
			}
			m := member.Clone()
			// A position_scale alone has no backref: its entry key is its work.
			if name != string(model.KindPositionScale) {
				m.Set("work", target)
			}
			merged.SetRaw(name, m.MustRaw())
			if h.slug != target {
				moved = append(moved, name+" from "+h.label())
			}
		}
	}
	// A scale is a statement about the sidecars beside it, so a merge that would put
	// it beside a member another work carried applies its ruler to positions nobody
	// numbered on it: the same human decision as two members of one kind. "Another
	// work" is judged by the work a holder DESCRIBES, not the key it sits under: a
	// scale and a member that reach one work by two keys (one riding a tombstone)
	// already stand beside each other in the composed build, and this merge changes
	// nothing about them.
	if scaleOwner, scaled := owner[string(model.KindPositionScale)]; scaled {
		for _, name := range []string{string(model.KindCharacters), string(model.KindRecaps)} {
			if other, held := owner[name]; held && other.work != scaleOwner.work {
				return refusef(CatSidecarCollision,
					"%s states a position_scale and %s carries the %s member: that ruler says nothing about %s's "+
						"positions, so whether it applies to them is a human decision - merge the two by hand first",
					scaleOwner.label(), other.label(), name, other.label())
			}
		}
	}
	// Staged in both modes, written in one - view.queue owns that decision and
	// its rationale.
	t.community.put(target, merged)
	for _, h := range holders {
		if h.slug != target {
			t.community.remove(h.slug)
		}
	}
	if len(moved) > 0 {
		if t.community.sidecar() == sidecarReadOnly {
			// Said plainly, because the operator has to know a follow-up exists: the
			// members stay where they are, keyed by a slug this merge retires, and
			// they reach the surviving work through the tombstone - at build time via
			// check.LoadComposed's re-key (which warns on every ride), durably via the
			// community repository's own re-key sweep.
			t.note("works-community sidecar member(s) for %s stay in the community repository and ride the slug redirect until "+
				"its re-key sweep lands: %s", target, joinList(moved))
		} else {
			t.note("moved works-community sidecar member(s) onto %s: %s", target, joinList(moved))
		}
	}
	return nil
}

// sidecarHolder is one works-community entry that describes a cluster member: under
// the member's own slug, or under a retired slug whose tombstone names it.
type sidecarHolder struct {
	slug string // the works-community key the entry sits under
	work string // the cluster member it describes
	e    entry
}

// label names the holder in a refusal or a note, saying when the key is a retired one,
// because that is the entry an operator would otherwise look for under the live slug.
func (h sidecarHolder) label() string {
	if h.slug == h.work {
		return h.slug
	}
	return h.slug + " (a retired slug of " + h.work + ")"
}

// sidecarHolders returns every works-community entry that describes one of works: the
// entry under each slug, then every entry under a RETIRED slug whose tombstone names one
// of them, in slug order.
//
// The second half is meta#2923. In the split layout a merge retires a slug in the core
// while the community entry keeps its key until the re-key sweep, and check.LoadComposed
// resolves such a key onto the survivor at build time. A collision check over literal
// keys alone never saw it, so a merge whose survivor carried its characters under a
// retired slug planned as clean and would have put two characters members on one work.
// The tombstone table is collapsed (every entry names a live slug, pkg/redirects.Add),
// so one hop answers "who resolves here", and it is the PLAN's table, so a slug an
// earlier proposal retired is included - its entry, already folded by that proposal,
// reads as gone.
func (t *txn) sidecarHolders(works []string) ([]sidecarHolder, error) {
	var out []sidecarHolder
	add := func(slug, work string) error {
		e, ok, err := t.community.get(slug)
		if err != nil {
			return err
		}
		if ok {
			out = append(out, sidecarHolder{slug: slug, work: work, e: e})
		}
		return nil
	}
	describes := make(map[string]bool, len(works))
	for _, w := range works {
		describes[w] = true
		if err := add(w, w); err != nil {
			return nil, err
		}
	}
	var retired []string
	for from := range t.p.redirects[model.RedirectWorks] {
		if to, ok := t.p.redirects.Survivor(model.RedirectWorks, from); ok && describes[to] {
			retired = append(retired, from)
		}
	}
	slices.Sort(retired)
	for _, from := range retired {
		if err := add(from, t.p.redirects.Live(model.RedirectWorks, from)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// rewriteMemberships re-points every series membership naming a loser at the target,
// dedupes the memberships that then say the same thing, and refuses a series where
// the cluster holds two different positions.
func (t *txn) rewriteMemberships(target string, losers []string, loser map[string]bool) error {
	for _, sid := range t.p.seriesNaming(audit.Cluster(target, losers)...) {
		se, ok, err := t.series.get(sid)
		if err != nil {
			return err
		}
		if !ok {
			continue // a dangling membership: pkg/check reports it, and Run refuses a tree it reports on
		}
		var out []model.SeriesWork
		keptPos, keptFrom := "", ""
		changed := false
		for _, sw := range se.SeriesWorks() {
			if sw.Work != target && !loser[sw.Work] {
				out = append(out, sw)
				continue
			}
			if keptFrom == "" {
				keptPos, keptFrom = sw.Position, sw.Work
				out = append(out, model.SeriesWork{Work: target, Position: sw.Position})
				changed = changed || sw.Work != target
				continue
			}
			if importer.SameSlot(keptPos, sw.Position) {
				changed = true // two memberships saying the same thing collapse to one
				continue
			}
			return refusef(CatPositionConflict,
				"series %s holds %s at position %q and %s at position %q: the catalogue itself says these are different volumes",
				sid, keptFrom, keptPos, sw.Work, sw.Position)
		}
		if err := refuseDuplicatePositions(sid, out); err != nil {
			return err
		}
		if changed {
			t.setSeries(sid, se.Clone(), out)
			t.note("re-pointed series %s onto %s at position %q", sid, target, keptPos)
		}
	}
	return nil
}

// refuseDuplicatePositions is the backstop under the position rewrite: pkg/check
// refuses two works at one position, so a rewritten list that holds one would fail
// the post-write gate after the tree had been written. The pre-state is
// metacheck-green (Run refuses otherwise), so this is only reachable from a bug in
// the rewrite - which is exactly why it is a refusal and not a comment.
func refuseDuplicatePositions(seriesID string, works []model.SeriesWork) error {
	seen := make(map[string]string, len(works))
	for _, sw := range works {
		key := slotKey(sw.Position)
		if prev, dup := seen[key]; dup {
			return refusef(CatPositionConflict,
				"the rewritten series %s would hold two works at position %q (%s and %s)", seriesID, sw.Position, prev, sw.Work)
		}
		seen[key] = sw.Work
	}
	return nil
}

// slotKey is a position's SLOT identity as a MAP KEY: the canonical span when the grammar
// accepts the value, else the raw string. It is importer.SameSlot in the shape a lookup
// needs - the same rule, because a map is how both merge paths ask "is this slot taken",
// and a raw-string key let "3" and "03" through as two slots. pkg/check compares the
// strings too, so such a tree stays GREEN with two works at one place in the order.
func slotKey(pos string) string {
	span, ok := importer.PositionSpan(pos)
	if !ok {
		return "raw:" + pos
	}
	return strconv.FormatFloat(span[0], 'f', -1, 64) + "-" + strconv.FormatFloat(span[1], 'f', -1, 64)
}

// freeRecordingKey walks the project's numbered-slug chain for a colliding
// recording key and returns the first free one. It is importer.NumberedSlugAt, the
// one implementation of that formula, so a recording this pass re-keys sits where
// the importer's own collision chain would have put it.
func freeRecordingKey(recs map[string]entry, base string) (string, bool) {
	for i := 1; i <= maxRecordingRekeys; i++ {
		key := importer.NumberedSlugAt(base, i)
		if _, taken := recs[key]; taken || !model.ValidSlug(key) {
			continue
		}
		return key, true
	}
	return "", false
}
