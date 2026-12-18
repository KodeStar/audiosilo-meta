package titlerule

import "testing"

func TestStripAuthorSuffix(t *testing.T) {
	const scramble = "Scramble For The Skies: The 2nd Space Race | Namrata Goswami"
	cases := []struct {
		name, title string
		authors     []string
		want        string
		stripped    bool
	}{
		{"the real case", scramble, []string{"Namrata Goswami"},
			"Scramble For The Skies: The 2nd Space Race", true},
		{"case and whitespace folded", "Scramble For The Skies |  namrata   GOSWAMI ", []string{"Namrata Goswami"},
			"Scramble For The Skies", true},
		{"same person slug", "Scramble For The Skies | Námrata Goswami", []string{"Namrata Goswami"},
			"Scramble For The Skies", true},
		{"a co-author", scramble, []string{"Someone Else", "Namrata Goswami"},
			"Scramble For The Skies: The 2nd Space Race", true},
		{"another name", scramble, []string{"Peter Garretson"}, scramble, false},
		{"no authors", scramble, nil, scramble, false},
		{"a pipe that is part of the title", "Virtues of the Sons | Sins of the Fathers", []string{"Andy Smillie"},
			"Virtues of the Sons | Sins of the Fathers", false},
		{"only the last pipe is read", "Kueshango Ghji | Namrata Goswami | War at Dawn", []string{"Namrata Goswami"},
			"Kueshango Ghji | Namrata Goswami | War at Dawn", false},
		{"no space around the pipe", "Scramble|Namrata Goswami", []string{"Namrata Goswami"},
			"Scramble|Namrata Goswami", false},
		{"nothing before the pipe", " | Namrata Goswami", []string{"Namrata Goswami"},
			" | Namrata Goswami", false},
		{"unsluggable names never match by slug", "Title | ???", []string{"!!!"}, "Title | ???", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := StripAuthorSuffix(tc.title, tc.authors)
			if got != tc.want || ok != tc.stripped {
				t.Errorf("StripAuthorSuffix(%q, %q) = (%q, %v), want (%q, %v)",
					tc.title, tc.authors, got, ok, tc.want, tc.stripped)
			}
		})
	}
}
