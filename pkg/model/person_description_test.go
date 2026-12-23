package model

import (
	"strings"
	"testing"
)

func TestPersonDescriptionProblems(t *testing.T) {
	const ok = "Ann Example (born 1970) is a British author of crime fiction."
	for name, c := range map[string]struct {
		text string
		want []string // a fragment of each problem, in order; none = accepted
	}{
		"plain":                        {ok, nil},
		"life years, dash, ampersand":  {"Zoë O'Neill-Å (1920–1999) wrote Q&A, Salt & Ash and *Other* plays.", nil},
		"masked words in titles":       {"Ann Example wrote F**k No!, Toddlers Are A**holes, The S** Word, What the **** and Life Is _____.", nil},
		"a sign in a title":            {"Jefferson Bethke wrote Jesus > Religion, and others wrote 3 < 4 and Chapter <3.", nil},
		"a backtick in a name":         {"Michelle Rene` is an American narrator of romance.", nil},
		"an ampersand, a semicolon":    {ok + " She ran a Q&A; it was about D&D; both ended.", nil},
		"a host as a company":          {ok + " She founded Example.com and wrote Yes/No.", nil},
		"names in other scripts":       {"村上春樹 (Haruki Murakami), Лев Толстой, نجيب محفوظ and ฮารูกิ wrote novels.", nil},
		"joiners in a name":            {"Mi\u200cr\u200dror Example\u200e is a British author of crime fiction.", nil},
		"at the floor":                 {strings.Repeat("é", PersonDescriptionMin), nil},
		"under the floor":              {strings.Repeat("é", PersonDescriptionMin-1), []string{"is 29 characters long"}},
		"at the cap, counted in runes": {strings.Repeat("é", PersonDescriptionMax), nil},
		"over the cap":                 {strings.Repeat("a", PersonDescriptionMax+1), []string{"is 351 characters long"}},
		"empty":                        {"", []string{"is 0 characters long"}},
		"leading space":                {" " + ok, []string{"space around"}},
		"trailing no-break space":      {ok + "\u00a0", []string{"space around"}},
		"line break":                   {ok + "\nMore.", []string{"line break"}},
		"tab":                          {"Ann\t" + ok, []string{"line break"}},
		"line separator":               {ok + "\u2028More.", []string{"line break"}},
		"bidirectional override":       {"Ann Example \u202ewrote\u202c crime fiction and history.", []string{"bidirectional override"}},
		"undecodable character":        {ok + " She wrote S\ufffdo Paulo.", []string{"undecodable"}},
		"host and path":                {ok + " See example.co.uk/about.", []string{`has a URL ("example.co.uk/about.")`}},
		"url":                          {ok + " See https://example.com.", []string{"has a URL"}},
		"www":                          {ok + " See WWW.example.com.", []string{"has a URL"}},
		"mailto":                       {ok + " mailto:a@example.com", []string{"has a URL"}},
		"tag":                          {ok + " <b>Bold</b>.", []string{"has markup"}},
		"character reference":          {ok + " Salt &amp; Ash.", []string{"has markup"}},
		"numeric reference":            {ok + " It&#39;s good.", []string{"has markup"}},
		"markdown link":                {ok + " See [her site](x).", []string{"has markup"}},
		"bold":                         {ok + " She wrote **Salt**.", []string{"has markup"}},
		"bold opening the text":        {"**Ann Example** is a British author of crime fiction.", []string{"has markup"}},
		"bold in brackets, underlines": {ok + " She wrote (__Salt__).", []string{"has markup"}},
		"closing tag":                  {ok + " Bold</b>.", []string{"has markup"}},
		"comment":                      {ok + " <!-- x -->", []string{"has markup"}},
		"quote marker":                 {"> " + ok, []string{"has markup"}},
		"code span":                    {ok + " She wrote `Salt`.", []string{"has markup"}},
		"list marker":                  {"- " + ok, []string{"has markup"}},
		"heading":                      {"## " + ok, []string{"has markup"}},
		"several at once":              {" <b>x</b>\n", []string{"characters long", "space around", "line break", "has markup"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := PersonDescriptionProblems(c.text)
			if len(got) != len(c.want) {
				t.Fatalf("problems = %q, want %d of them (%q)", got, len(c.want), c.want)
			}
			for i, want := range c.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("problem %d = %q, want it to say %q", i, got[i], want)
				}
			}
		})
	}
}

func TestIsBidiControl(t *testing.T) {
	for r, want := range map[rune]bool{'\u202a': true, '\u202e': true, '\u2066': true, '\u2069': true, '\u200c': false, '\u200d': false, '\u200e': false, 'a': false} {
		if got := IsBidiControl(r); got != want {
			t.Errorf("IsBidiControl(%U) = %v, want %v", r, got, want)
		}
	}
}
