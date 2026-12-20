package check

import "github.com/kodestar/audiosilo-meta/pkg/model"

// checkPortraits holds each of a person's portrait URLs (model.PersonPortraits)
// to what the schema's pattern cannot relate to the record around it: the style
// is its key and the slug resolves to this record (model.PortraitURLProblems,
// the rule the writer in internal/portraits applies too). A URL off the pattern
// is the schema's to report, not this rule's.
func checkPortraits(cat *model.Catalog, idx *pathIndex, add addFunc) {
	for _, p := range cat.People {
		for key, url := range p.Portraits.All() {
			problems, _ := model.PortraitURLProblems(key, url, p.ID, cat.Redirects)
			for _, problem := range problems {
				add(idx.person[p], "portraits.%s %q %s", key, url, problem)
			}
		}
	}
}
