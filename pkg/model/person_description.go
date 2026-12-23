package model

import (
	"fmt"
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
	// descriptionURL is a link in any form a browser or a reader would follow.
	descriptionURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|\bwww\.|\bmailto:`)
	// descriptionMarkup is HTML (a tag, a character reference) or Markdown (a link,
	// emphasis, a code span, a heading or list marker opening the text). Every reader
	// shows the text as it stands, so any of it would show as its own characters. A
	// lone asterisk or ampersand is ordinary text ("Lucas & Webb").
	descriptionMarkup = regexp.MustCompile("[<>`]|&(?:[a-zA-Z][a-zA-Z0-9]*|#[0-9]+|#[xX][0-9a-fA-F]+);|\\]\\(|\\*\\*|__|^(?:#+|[*+-]) ")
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
	if m := descriptionURL.FindString(text); m != "" {
		problems = append(problems, fmt.Sprintf("has a URL (%q); its source goes in sources", m))
	}
	if m := descriptionMarkup.FindString(text); m != "" {
		problems = append(problems, fmt.Sprintf("has markup (%q); it is plain text", m))
	}
	return problems
}
