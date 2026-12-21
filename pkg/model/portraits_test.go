package model

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// personSchemaPortraits reads person.schema.json's portraits property and its
// portrait_url pattern.
func personSchemaPortraits(t *testing.T) (keys []string, pattern string) {
	t.Helper()
	raw, err := os.ReadFile("../../schema/person.schema.json")
	if err != nil {
		t.Fatalf("read person.schema.json: %v", err)
	}
	var doc struct {
		Properties struct {
			Portraits struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"portraits"`
		} `json:"properties"`
		Defs struct {
			PortraitURL struct {
				Pattern string `json:"pattern"`
			} `json:"portrait_url"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse person.schema.json: %v", err)
	}
	for k := range doc.Properties.Portraits.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys, doc.Defs.PortraitURL.Pattern
}

// TestPortraitStylesCoverSchema pins the style vocabulary to the schema's
// portraits keys, the PersonPortraits JSON tags and the URL pattern's style
// alternation, so a style added on one side only fails here.
func TestPortraitStylesCoverSchema(t *testing.T) {
	keys, _ := personSchemaPortraits(t)
	styles := slices.Sorted(slices.Values(PortraitStyles()))
	if !slices.Equal(keys, styles) {
		t.Errorf("schema portraits keys %v, model styles %v", keys, styles)
	}
	var p PersonPortraits
	for _, s := range PortraitStyles() {
		if !p.Set(s, "x") {
			t.Errorf("Set(%q) refused a vocabulary style", s)
		}
	}
	raw, _ := json.Marshal(p)
	var tags map[string]string
	_ = json.Unmarshal(raw, &tags)
	for _, s := range PortraitStyles() {
		if tags[s] != "x" {
			t.Errorf("PersonPortraits has no %q JSON key wired to Set", s)
		}
	}
	if !strings.Contains(PortraitURLPattern, "("+strings.Join(PortraitStyles(), "|")+")") {
		t.Errorf("PortraitURLPattern's style alternation does not list %v in order", PortraitStyles())
	}
}

// TestPortraitURLPatternMatchesSchema: the Go pattern is the schema's, byte for byte.
func TestPortraitURLPatternMatchesSchema(t *testing.T) {
	_, pattern := personSchemaPortraits(t)
	if pattern != PortraitURLPattern {
		t.Errorf("schema portrait_url pattern\n  %s\nPortraitURLPattern\n  %s", pattern, PortraitURLPattern)
	}
}

func TestParsePortraitURL(t *testing.T) {
	cases := []struct {
		url, style, slug string
		ok               bool
	}{
		{"https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=bf88609d", "flat", "terry-pratchett", true},
		{"https://assets.fanart.tv/people/engraved/a1.webp?v=00000000", "engraved", "a1", true},
		{"http://assets.fanart.tv/people/flat/terry-pratchett.webp?v=bf88609d", "", "", false},
		{"https://assets.fanart.tv/people/sketch/terry-pratchett.webp?v=bf88609d", "", "", false},
		{"https://assets.fanart.tv/people/flat/Terry.webp?v=bf88609d", "", "", false},
		{"https://assets.fanart.tv/people/flat/terry-pratchett.webp", "", "", false},
		{"https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=BF88609D", "", "", false},
		{"https://assets.fanart.tv/people/flat/terry--pratchett.webp?v=bf88609d", "", "", false},
	}
	for _, c := range cases {
		style, slug, ok := ParsePortraitURL(c.url)
		if style != c.style || slug != c.slug || ok != c.ok {
			t.Errorf("ParsePortraitURL(%q) = %q, %q, %v; want %q, %q, %v", c.url, style, slug, ok, c.style, c.slug, c.ok)
		}
	}
}

func TestPersonPortraitsAccessors(t *testing.T) {
	var nilP *PersonPortraits
	if !nilP.Empty() || nilP.Get(PortraitFlat) != "" {
		t.Error("a nil PersonPortraits must read as empty")
	}
	p := &PersonPortraits{}
	if p.Set("sketch", "x") {
		t.Error("Set accepted a style outside the vocabulary")
	}
	p.Set(PortraitEngraved, "e")
	p.Set(PortraitFlat, "f")
	var got []string
	for s, u := range p.All() {
		got = append(got, s+"="+u)
	}
	if want := []string{"flat=f", "engraved=e"}; !slices.Equal(got, want) {
		t.Errorf("All() = %v, want %v (the fixed style order)", got, want)
	}
	p.Set(PortraitFlat, "")
	p.Set(PortraitEngraved, "")
	if !p.Empty() {
		t.Error("clearing every style must leave the portraits empty")
	}
}
