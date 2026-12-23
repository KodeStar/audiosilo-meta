package check

import (
	"encoding/json"
	"strings"
	"testing"
)

func authorDescribed(t *testing.T, text string) map[string]string {
	t.Helper()
	b, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	files := baseValid()
	files["people/au/author-one.json"] = `{"description":` + string(b) + `,"id":"author-one","license":"CC0-1.0","name":"Author One","sources":[{"type":"user"}]}`
	return files
}

func TestPersonDescriptionValid(t *testing.T) {
	// The second is the one description the tree held before the rule: under the 40
	// characters the guide's writer asks for, and accepted.
	for _, text := range []string{
		"Author One (born 1970) is a British author of crime fiction.",
		"S. C. Lee also writes as DrDoritosMD.",
	} {
		if res := loadTree(t, authorDescribed(t, text)); !res.OK() {
			t.Errorf("%q should validate, got:\n%s", text, joinProblems(res.Problems))
		}
	}
}

func TestPersonDescriptionRefused(t *testing.T) {
	const ok = "Author One (born 1970) is a British author of crime fiction."
	for name, c := range map[string]struct{ text, want string }{
		"a stub":     {"An author.", "description is 10 characters long"},
		"a line":     {ok + "\nMore.", "description has a line break"},
		"a URL":      {ok + " https://example.com", "description has a URL"},
		"markup":     {ok + " <i>Salt</i>", "description has markup"},
		"space":      {ok + " ", "description has space around it"},
		"a long one": {strings.Repeat("a", 351), "description is 351 characters long"},
	} {
		t.Run(name, func(t *testing.T) {
			res := loadTree(t, authorDescribed(t, c.text))
			if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Msg, c.want) {
				t.Fatalf("problems = %s, want one saying %q", joinProblems(res.Problems), c.want)
			}
		})
	}
}
