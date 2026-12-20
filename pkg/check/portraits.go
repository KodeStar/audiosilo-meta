package check

import "github.com/kodestar/audiosilo-meta/pkg/model"

// checkPortraits holds each of a person's portrait URLs (model.PersonPortraits)
// to what the schema's pattern cannot relate to the record around it:
//
//   - the style directory in the URL is the key it sits under, so a flat key
//     never shows a painted image;
//   - the slug in the URL names THIS record. fanart.tv files a portrait under the
//     slug it was uploaded for and never renames it, so after a merge-people
//     fold retires that slug the survivor carries the loser's URL unchanged. The
//     rule is therefore "the slug resolves to this record": the record's own id,
//     or a people tombstone whose survivor is this record. Chains are collapsed
//     as the table is written and refused as it is read (model.Redirects), so
//     that is ONE lookup - exactly the one metaserve answers a retired
//     /people/{slug} with - and a URL naming another live person, or a retired
//     slug that now stands for someone else, is refused.
//
// A URL off the pattern is the schema's to report, not this rule's.
func checkPortraits(cat *model.Catalog, idx *pathIndex, add addFunc) {
	for _, p := range cat.People {
		for key, url := range p.Portraits.All() {
			style, slug, ok := model.ParsePortraitURL(url)
			if !ok {
				continue
			}
			if style != key {
				add(idx.person[p], "portraits.%s %q is a %s portrait", key, url, style)
			}
			if slug != p.ID && cat.Redirects.Live(model.RedirectPeople, slug) != p.ID {
				add(idx.person[p], "portraits.%s %q names person %q, which is neither %q nor a slug redirected to it",
					key, url, slug, p.ID)
			}
		}
	}
}
