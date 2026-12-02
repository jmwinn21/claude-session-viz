package store

// Links caches each session's note links, so a new process can skip topic matching for sessions
// whose transcript and vaults have not changed. Key and data are written by internal/model.
// ponytail: rows of deleted or hidden sessions stay until their id comes back; a few bytes each.
const linksSchema = `CREATE TABLE IF NOT EXISTS links (
	session TEXT PRIMARY KEY,
	key     TEXT NOT NULL,
	data    BLOB NOT NULL)`

type CachedLinks struct {
	Key  string
	Data []byte
}

// Links returns every cached session's links by session id.
func (s *Store) Links() (map[string]CachedLinks, error) {
	rows, err := s.db.Query("SELECT session, key, data FROM links")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CachedLinks{}
	for rows.Next() {
		var id string
		var c CachedLinks
		if err := rows.Scan(&id, &c.Key, &c.Data); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// SaveLinks writes the given sessions' links in one transaction.
func (s *Store) SaveLinks(ls map[string]CachedLinks) error {
	if len(ls) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, c := range ls {
		if _, err := tx.Exec(`INSERT INTO links(session, key, data) VALUES(?, ?, ?)
			ON CONFLICT(session) DO UPDATE SET key = excluded.key, data = excluded.data`, id, c.Key, c.Data); err != nil {
			return err
		}
	}
	return tx.Commit()
}
