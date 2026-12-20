package model

import (
	"iter"
	"regexp"
	"strings"
)

// portraits.go is the PORTRAIT vocabulary: the illustration styles a person's
// `portraits` may reference, and the one URL shape each reference takes. The
// images are fanart.tv's, hosted there and licensed by fanart.tv (LICENSING.md
// "Referenced, never copied"); the record holds only the URL, exactly as a
// recording holds a cover_url.
//
// The one table the schema drift test, pkg/check (which holds a URL to its key
// and its record) and the writer (internal/portraits, cmd/metaportraits) read,
// so the three can never disagree about what a portrait reference is.

// The portrait styles: the PersonPortraits JSON keys, the URL path segment and
// fanart.tv's feed `style` values, one spelling each.
const (
	PortraitFlat     = "flat"
	PortraitPainted  = "painted"
	PortraitEngraved = "engraved"
)

// portraitStyles is the vocabulary in its fixed order (the order the artifact's
// rows and the API's object use). The first is the default a page shows.
var portraitStyles = []struct {
	style string
	field func(*PersonPortraits) *string
}{
	{PortraitFlat, func(p *PersonPortraits) *string { return &p.Flat }},
	{PortraitPainted, func(p *PersonPortraits) *string { return &p.Painted }},
	{PortraitEngraved, func(p *PersonPortraits) *string { return &p.Engraved }},
}

// PersonPortraits is a person's portrait references, one URL per style, each
// optional (the schema requires at least one when the object is present). A URL
// is https://assets.fanart.tv/people/<style>/<slug>.webp?v=<8 hex> - see
// ParsePortraitURL for what the path must say.
type PersonPortraits struct {
	Flat     string `json:"flat,omitempty"`
	Painted  string `json:"painted,omitempty"`
	Engraved string `json:"engraved,omitempty"`
}

// PortraitStyles lists the styles in their fixed order.
func PortraitStyles() []string {
	out := make([]string, len(portraitStyles))
	for i, s := range portraitStyles {
		out[i] = s.style
	}
	return out
}

// ValidPortraitStyle reports whether style is one of the vocabulary's.
func ValidPortraitStyle(style string) bool {
	for _, s := range portraitStyles {
		if s.style == style {
			return true
		}
	}
	return false
}

// All yields each stated (style, url) pair in the fixed style order. A nil
// receiver yields nothing.
func (p *PersonPortraits) All() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		if p == nil {
			return
		}
		for _, s := range portraitStyles {
			if u := *s.field(p); u != "" && !yield(s.style, u) {
				return
			}
		}
	}
}

// Get returns the URL stated for style, or "" (also for an unknown style or a
// nil receiver).
func (p *PersonPortraits) Get(style string) string {
	if p == nil {
		return ""
	}
	for _, s := range portraitStyles {
		if s.style == style {
			return *s.field(p)
		}
	}
	return ""
}

// Set states url for style ("" clears it) and reports whether style is one of
// the vocabulary's.
func (p *PersonPortraits) Set(style, url string) bool {
	for _, s := range portraitStyles {
		if s.style == style {
			*s.field(p) = url
			return true
		}
	}
	return false
}

// Empty reports whether no style is stated (a nil receiver is empty). An empty
// object is never written: the schema's minProperties refuses it, so a writer
// that clears the last style drops the field.
func (p *PersonPortraits) Empty() bool {
	for range p.All() {
		return false
	}
	return true
}

// PortraitURLPattern is the URL shape, byte for byte person.schema.json's
// $defs/portrait_url pattern (TestPortraitURLPatternMatchesSchema pins the two):
// the style directory, the person slug the image was uploaded under, and
// fanart.tv's 8-hex content version, which changes whenever the image does so a
// cache never serves a replaced portrait.
const PortraitURLPattern = `^https://assets\.fanart\.tv/people/(flat|painted|engraved)/[a-z0-9]+(?:-[a-z0-9]+)*\.webp\?v=[0-9a-f]{8}$`

var portraitURL = regexp.MustCompile(PortraitURLPattern)

// portraitPrefix is the fixed head of every portrait URL, before the style.
const portraitPrefix = "https://assets.fanart.tv/people/"

// ParsePortraitURL splits a portrait URL into the style and the person slug its
// path names, and reports whether it has the shape at all. The slug is the one
// the image was UPLOADED under: fanart.tv never renames a file, so after a merge
// retires that slug the URL keeps it (pkg/check's checkPortraits accepts a slug
// that redirects to the record).
func ParsePortraitURL(url string) (style, slug string, ok bool) {
	if !portraitURL.MatchString(url) {
		return "", "", false
	}
	style, file, _ := strings.Cut(strings.TrimPrefix(url, portraitPrefix), "/")
	slug, _, _ = strings.Cut(file, ".webp?")
	return style, slug, true
}
