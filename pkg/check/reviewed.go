package check

import (
	"slices"
	"time"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// reviewed.go is how the advisory census honours a maintainer's REVIEW. The duplicate
// classes are deliberately broad - a maintainer's reading list (checkIdentityEqualWorks,
// differentVolumes) - so most of what they name is NOT one record, and a census that
// keeps naming a pair somebody has already read and ruled on is a census nobody reads.
// The rulings live in internal/audit/reviewed.json, which this package cannot import
// (audit imports check), so they arrive as plain data on LoadOptions and the caller that
// may import the audit - cmd/metacheck - supplies them. The same resolution
// (ResolveDistinct) is what internal/importer's honorific fold reads, so an import
// never re-merges a pair the census withholds.

// ReviewedDistinct is one reviewed decision that the records it names are NOT one
// record: internal/audit/reviewed.json's `reject` of a `merge-works` (Kind
// model.RedirectWorks), `merge-series` (model.RedirectSeries) or `merge-people`
// (model.RedirectPeople) proposal, its target and others together. Every PAIR of its ids is read as distinct, so a reviewer who
// finds two of a group's members really are one record rejects only the others (and
// asserts that merge), rather than rejecting the whole group.
//
// The ids are the ones the review named. They are resolved through the tree's own
// slug tombstone table at load, so a decision taken before a repair wave retired one
// of its members still names that member's survivor.
type ReviewedDistinct struct {
	Kind model.RedirectKind
	IDs  []string
}

// LoadOptions are what a caller may add to a load beyond the tree itself. The zero
// value is a plain load, byte-identical to LoadProfile.
type LoadOptions struct {
	// Distinct are the reviewed "not one record" decisions the duplicate advisories
	// honour: a pair one of them covers is neither reported nor counted by
	// identity-equal-works, normalized-duplicate-works, series-designation-duplicate-works (works), duplicate-series
	// (series) or honorific-person-pair (people), and Result.Suppressed counts every pair
	// so withheld. Problems are never touched - a review is about a census, not about
	// what is valid.
	Distinct []ReviewedDistinct
	// Now is the clock the released-without-narrators advisory reads (narrators.go):
	// a recording whose release date is on or before its UTC day is released.
	// nil is time.Now. A test fixes it; nothing else in a load reads a clock, and
	// the advisory it feeds never fails a load, so the passage of time can list a
	// recording but never block a writer.
	Now func() time.Time
}

// reviewedPairs is the load's resolved form of LoadOptions.Distinct: every pair of
// live ids a decision covers, per namespace, plus the count of pairs it has
// withheld. Empty for a load given no decisions.
type reviewedPairs struct {
	pairs      DistinctPairs
	suppressed int
}

// DistinctPairs is a resolved set of reviewed "not one record" decisions: per
// namespace, every PAIR of surviving ids a decision covers, keyed in sorted order.
// It is the one resolution of ReviewedDistinct, shared by this package's census
// and by internal/importer's honorific fold, which may not re-merge a pair a
// review separated - so the two can never disagree about which pairs a decision
// names.
type DistinctPairs map[model.RedirectKind]map[[2]string]bool

// ResolveDistinct resolves ds through the tombstone table reds: each id is read
// as its survivor, and two members merged since are one record, not a pair.
func ResolveDistinct(ds []ReviewedDistinct, reds model.Redirects) DistinctPairs {
	out := DistinctPairs{}
	for _, d := range ds {
		ids := make([]string, 0, len(d.IDs))
		for _, id := range d.IDs {
			ids = append(ids, reds.Live(d.Kind, id))
		}
		slices.Sort(ids)
		ids = slices.Compact(ids) // two members merged since are one record, not a pair
		set := out[d.Kind]
		if set == nil {
			set = map[[2]string]bool{}
			out[d.Kind] = set
		}
		for i := range ids {
			for j := i + 1; j < len(ids); j++ {
				set[[2]string{ids[i], ids[j]}] = true
			}
		}
	}
	return out
}

// Has reports whether a decision recorded a and b, of namespace kind, as distinct.
// The ids are asked as given: a caller holding a retired slug resolves it to its
// survivor first, as the decisions were.
func (d DistinctPairs) Has(kind model.RedirectKind, a, b string) bool {
	if b < a {
		a, b = b, a
	}
	return d[kind][[2]string{a, b}]
}

// withheld reports whether a reviewed decision recorded a and b, of namespace kind,
// as distinct, counting it when it did. A rule asks it LAST, after every rule of its
// own has passed the pair, so the count is exactly the pairs a review took out of the
// census rather than every pair it happens to name. A pair class reports one finding
// per pair, so there the count is findings; a GROUP class (a normalized-duplicate
// group, a duplicate series' supersets) counts each pair it drops, the group still
// being reported for whatever pairs remain.
func (r *reviewedPairs) withheld(kind model.RedirectKind, a, b string) bool {
	if !r.pairs.Has(kind, a, b) {
		return false
	}
	r.suppressed++
	return true
}
