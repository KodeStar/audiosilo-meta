package titlerule

import (
	"strings"
	"unicode"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// StripAuthorSuffix removes a trailing " | <name>" from title when <name> is one of
// authors, and reports whether it did. It is the retailer page-title shape ("Scramble
// For The Skies: The 2nd Space Race | Namrata Goswami"): a store's <title> element
// appends the author after a pipe, and a contributor who pastes it hands the intake a
// title its slug would carry the author's name in.
//
// The rule is deliberately NARROW, because a pipe is otherwise a legitimate part of a
// title: the catalogue holds "Virtues of the Sons | Sins of the Fathers" and
// "Kueshango Ghji | War at Dawn", and no stored work title ends in " | " plus one of its
// own authors. So it strips only when
//
//   - the pipe is the LAST one and stands between spaces (" | ", any run of
//     whitespace), with a non-empty title before it;
//   - and what follows it names an author the caller KNOWS: the same name once case
//     and whitespace are folded, or the same person slug (model.PersonSlug, the id
//     the catalogue records people by, so "Namrata  GOSWAMI" and "Námrata Goswami"
//     match too). A slug that fell back to the catalogue's placeholder matches
//     nothing: every unsluggable name shares it.
//
// With no authors nothing is stripped. Only the issue-form intake calls it (it knows
// the submitted authors); the bulk importer's titles come from structured catalogue
// fields that never carry the shape, and its title cleaning (cleanWorkTitle) is a
// re-import identity this rule has no evidence to move.
func StripAuthorSuffix(title string, authors []string) (string, bool) {
	i := strings.LastIndex(title, "|")
	if i < 0 {
		return title, false
	}
	before, after := title[:i], title[i+1:]
	if strings.TrimRightFunc(before, unicode.IsSpace) == before || strings.TrimLeftFunc(after, unicode.IsSpace) == after {
		return title, false
	}
	head := strings.TrimSpace(before)
	name := strings.TrimSpace(after)
	if head == "" || name == "" {
		return title, false
	}
	for _, a := range authors {
		if sameAuthorName(name, a) {
			return head, true
		}
	}
	return title, false
}

// sameAuthorName is StripAuthorSuffix's person test: equal once case and whitespace
// are folded, or the same (non-placeholder) person slug.
func sameAuthorName(a, b string) bool {
	fold := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	fa, fb := fold(a), fold(b)
	if fa == "" || fb == "" {
		return false
	}
	if strings.EqualFold(fa, fb) {
		return true
	}
	sa, fellA := model.PersonSlug(fa)
	sb, fellB := model.PersonSlug(fb)
	return !fellA && !fellB && sa == sb
}
