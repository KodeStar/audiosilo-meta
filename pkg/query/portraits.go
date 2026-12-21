package query

import "github.com/kodestar/audiosilo-meta/pkg/model"

// portraits.go is the API's side of a person's PORTRAITS (portraitsSchemaVersion):
// fanart.tv portrait URLs, one per stated style, returned on the person document.
// They are references to images fanart.tv hosts and licenses, carried as URLs.

// portraitsSchemaVersion is the artifact schema_version that first carried the
// person_portraits table. A newer binary serving an older release states no
// portrait, and an artifact CLAIMING it without the table fails to open
// (loadStats, the store links precedent).
const portraitsSchemaVersion = 15

// portraitsShapeSQL proves what a version 15 artifact claims: it names the
// table's columns and reads no row.
const portraitsShapeSQL = `SELECT person_id, style, url FROM person_portraits LIMIT 0`

// personPortraitsSQL reads one person's rows, a primary-key lookup
// (TestServeLookupsAreIndexed).
const personPortraitsSQL = `SELECT style, url FROM person_portraits WHERE person_id=?`

// hasPortraits reports whether the artifact carries the person_portraits table.
func (s *DB) hasPortraits() bool { return s.schemaVersion >= portraitsSchemaVersion }

// personPortraits returns a person's portraits, or nil when it states none (or
// the artifact predates the table). A style outside this binary's vocabulary - a
// newer artifact's - is skipped rather than failing the page.
func (s *DB) personPortraits(personID string) (*model.PersonPortraits, error) {
	if !s.hasPortraits() {
		return nil, nil
	}
	rows, err := s.db.Query(personPortraitsSQL, personID)
	if err != nil {
		return nil, err
	}
	var out model.PersonPortraits
	if _, err := scanPairs(rows, func(style, url string) bool { return out.Set(style, url) }); err != nil {
		return nil, err
	}
	if out.Empty() {
		return nil, nil
	}
	return &out, nil
}
