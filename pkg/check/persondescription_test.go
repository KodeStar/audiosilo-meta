package check

import (
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/testpack"
)

func authorDescribed(t *testing.T, text string) map[string]string {
	t.Helper()
	const author = "people/au/author-one.json"
	files := baseValid()
	files[author] = testpack.WithField(t, files[author], "description", text)
	return files
}

func TestPersonDescriptionValid(t *testing.T) {
	// The second is the one description the tree held before the rule: under the 40
	// characters scripts/people-descriptions/write.py asks for, and accepted.
	for _, text := range []string{
		"Author One (born 1970) is a British author of crime fiction.",
		"S. C. Lee also writes as DrDoritosMD.",
	} {
		if res := loadTree(t, authorDescribed(t, text)); !res.OK() {
			t.Errorf("%q should validate, got:\n%s", text, joinProblems(res.Problems))
		}
	}
}

// What the rule refuses is pkg/model's test; this is that metacheck asks it.
func TestPersonDescriptionRefused(t *testing.T) {
	res := loadTree(t, authorDescribed(t, "Author One is a British author. See https://example.com"))
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Msg, "description has a URL") {
		t.Fatalf("problems = %s, want one naming the URL", joinProblems(res.Problems))
	}
}
