package check

import "github.com/kodestar/audiosilo-meta/pkg/model"

// checkPersonDescriptions holds each person's description to the text rule
// (model.PersonDescriptionProblems, the rule the writer in internal/persondesc
// applies too): bounded, one line, plain text, no URL. An absent description is
// the ordinary case and has nothing to report.
func checkPersonDescriptions(cat *model.Catalog, idx *pathIndex, add addFunc) {
	for _, p := range cat.People {
		if p.Description == "" {
			continue
		}
		for _, problem := range model.PersonDescriptionProblems(p.Description) {
			add(idx.person[p], "description %s", problem)
		}
	}
}
