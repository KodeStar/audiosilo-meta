package check

import (
	"strings"
	"testing"
)

// authorWithPortraits is baseValid's author-one carrying portraits, in canonical
// (sorted-key) form.
func authorWithPortraits(portraits string) string {
	return `{"id":"author-one","license":"CC0-1.0","name":"Author One","portraits":` + portraits + `,"sources":[{"type":"user"}]}`
}

func portraitURL(style, slug string) string {
	return "https://assets.fanart.tv/people/" + style + "/" + slug + ".webp?v=bf88609d"
}

func TestPortraitsValid(t *testing.T) {
	for name, c := range map[string]struct {
		portraits string
		redirects string
	}{
		"the record's own slug, every style": {
			portraits: `{"engraved":"` + portraitURL("engraved", "author-one") + `","flat":"` + portraitURL("flat", "author-one") +
				`","painted":"` + portraitURL("painted", "author-one") + `"}`,
		},
		// The loser of a merge-people fold: its file on fanart.tv keeps the slug it
		// was uploaded under, which now redirects to the survivor.
		"a slug redirected to the record": {
			portraits: `{"flat":"` + portraitURL("flat", "author-uno") + `"}`,
			redirects: `{"people":{"author-uno":"author-one"},"series":{},"works":{}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			files := baseValid()
			files["people/au/author-one.json"] = authorWithPortraits(c.portraits)
			if c.redirects != "" {
				files["redirects.json"] = c.redirects
			}
			res := loadTree(t, files)
			if !res.OK() {
				t.Fatalf("portraits should validate, got:\n%s", joinProblems(res.Problems))
			}
			for _, p := range res.Catalog.People {
				if p.ID == "author-one" && p.Portraits.Empty() {
					t.Error("author-one's portraits did not load")
				}
			}
		})
	}
}

func TestPortraitsRefused(t *testing.T) {
	cases := []struct {
		name      string
		portraits string
		redirects string
		want      string
	}{
		{"a style under another key", `{"flat":"` + portraitURL("painted", "author-one") + `"}`, "",
			`portraits.flat "` + portraitURL("painted", "author-one") + `" is a painted portrait`},
		{"another live person's slug", `{"flat":"` + portraitURL("flat", "narrator-one") + `"}`, "",
			`portraits.flat "` + portraitURL("flat", "narrator-one") + `" names person "narrator-one", which is neither "author-one" nor a slug redirected to it`},
		{"a slug nobody holds", `{"flat":"` + portraitURL("flat", "author-two") + `"}`, "",
			`names person "author-two", which is neither`},
		{"a slug redirected to someone else", `{"flat":"` + portraitURL("flat", "author-uno") + `"}`,
			`{"people":{"author-uno":"narrator-one"},"series":{},"works":{}}`,
			`names person "author-uno", which is neither`},
		{"an empty object (the schema)", `{}`, "", `portraits`},
		{"an unknown style key (the schema)", `{"sketch":"` + portraitURL("flat", "author-one") + `"}`, "", `sketch`},
		{"another host (the schema)", `{"flat":"https://example.com/people/flat/author-one.webp?v=bf88609d"}`, "", `portraits`},
		{"no content version (the schema)", `{"flat":"https://assets.fanart.tv/people/flat/author-one.webp"}`, "", `portraits`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := baseValid()
			files["people/au/author-one.json"] = authorWithPortraits(c.portraits)
			if c.redirects != "" {
				files["redirects.json"] = c.redirects
			}
			res := loadTree(t, files)
			if res.OK() || !strings.Contains(joinProblems(res.Problems), c.want) {
				t.Fatalf("want a problem containing %q, got:\n%s", c.want, joinProblems(res.Problems))
			}
		})
	}
}
