package model

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// person_description.go is the ONE rule for the text of a person's `description`
// (PEOPLE-DESCRIPTIONS.md says what one says). It lives here, beside the portrait
// rules and for the same reason: pkg/check reports each problem and the writer
// (internal/persondesc) refuses a text that has one, so the two can never disagree
// about what the tree accepts.

// The length bounds of a person's description, in characters (runes).
//
// The floor is under the 40 scripts/people-descriptions/write.py asks for: one sentence naming the
// person and what they do can be short, and a hand-written one of 37 characters was
// in the tree before the rule. It exists to refuse a stub ("Author."), not to judge
// a short sentence.
const (
	PersonDescriptionMin = 30
	PersonDescriptionMax = 350
)

var (
	// descriptionURL is a link: a scheme, or a host spelled as an address ("www.", or
	// with a path after it). A bare host name is ordinary text (a company is called
	// "Example.com").
	descriptionURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|\bwww\.|\bmailto:|\b(?:[a-z0-9-]+\.)+[a-z]{2,}/\S+`)
	// descriptionMarkup is an HTML tag or Markdown (a link, bold, a code span, a
	// heading, quote or list marker opening the text). Every reader shows the text as
	// it stands, so any of it would show as its own characters. Each pattern asks for
	// the markup's shape and not for its character alone, because real titles and names
	// hold those: "Jesus > Religion", "F**k No!", "Life Is _____.", "Michelle Rene`".
	descriptionMarkup = regexp.MustCompile("<[a-zA-Z/!?]|`[^`]+`|\\]\\(|(?:^|[^\\pL\\pN*])\\*\\*[^\\s*]|(?:^|[^\\pL\\pN_])__[^\\s_]|^(?:#+|[*+>-]) ")
	// characterReference has the shape of an HTML character reference. Only one HTML
	// defines is markup: "a weekly Q&A; she" has the shape too.
	characterReference = regexp.MustCompile(`&(?:[a-zA-Z][a-zA-Z0-9]*|#[0-9]+|#[xX][0-9a-fA-F]+);`)
)

// PersonDescriptionProblems reports what keeps text from being a person's
// description, one phrase per problem, each reading after the field's name ("is 12
// characters long, ..."). An empty result accepts it.
func PersonDescriptionProblems(text string) []string {
	var problems []string
	if n := utf8.RuneCountInString(text); n < PersonDescriptionMin || n > PersonDescriptionMax {
		problems = append(problems, fmt.Sprintf("is %d characters long, outside %d to %d", n, PersonDescriptionMin, PersonDescriptionMax))
	}
	if strings.TrimSpace(text) != text {
		problems = append(problems, "has space around it")
	}
	// U+2028 and U+2029 are line and paragraph separators, not controls.
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		problems = append(problems, "has a line break or another control character; it is one line")
	}
	// Bidirectional overrides make the text read differently from what is stored, and
	// U+FFFD is what a page decoded in the wrong encoding leaves behind.
	if strings.ContainsFunc(text, func(r rune) bool { return IsBidiControl(r) || r == unicode.ReplacementChar }) {
		problems = append(problems, "has a bidirectional override or an undecodable character")
	}
	if m := descriptionURL.FindString(text); m != "" {
		problems = append(problems, fmt.Sprintf("has a URL (%q); its source goes in sources", m))
	}
	if m := markupIn(text); m != "" {
		problems = append(problems, fmt.Sprintf("has markup (%q); it is plain text", m))
	}
	return problems
}

// markupIn returns the first markup in text, "" when it has none.
func markupIn(text string) string {
	if m := descriptionMarkup.FindString(text); m != "" {
		return strings.TrimSpace(m)
	}
	for _, m := range characterReference.FindAllString(text, -1) {
		if html.UnescapeString(m) != m {
			return m
		}
	}
	return ""
}

// IsBidiControl reports the bidirectional embedding, override and isolate
// controls (U+202A-U+202E, U+2066-U+2069): they reorder how a value displays, so
// the text a reviewer reads is not the text written. Other format characters (ZWJ,
// ZWNJ, the direction marks) are legitimate in scripts and emoji and stay allowed.
func IsBidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}
