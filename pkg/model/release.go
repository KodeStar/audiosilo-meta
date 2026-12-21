package model

import "regexp"

// releaseDatePattern is the shape of a release date at any of its precisions
// (`$defs/date_flex`): a year, a year and month, or a full date.
var releaseDatePattern = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

// ReleasedAfter reports whether a stated release date is strictly LATER than day
// (YYYY-MM-DD, or an RFC 3339 timestamp read by its UTC day), compared at the
// release date's own precision: "2027" is after "2026-12-21", "2026-12" is not.
// An empty or unparseable side is never later.
//
// It is the ONE preorder rule: internal/importer reads a row or a recording as a
// preorder by it (releasedAfter, the run day), and pkg/check's narrator advisory
// reads a recording as released by its negation, so a writer that admits a
// recording with no narrators and the advisory that lists one can never disagree
// about which recordings are still preorders on a given day.
func ReleasedAfter(release, day string) bool {
	if len(day) > 10 {
		day = TimeKey(day)[:10]
	}
	if release == "" || len(day) != 10 || len(release) > len(day) || release <= day[:len(release)] {
		return false
	}
	return releaseDatePattern.MatchString(release)
}
