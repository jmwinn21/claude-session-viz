package store

import (
	"encoding/json"
	"path/filepath"

	"csviz/internal/vault"
)

const notesSchema = `CREATE TABLE IF NOT EXISTS notes (
	vault   TEXT NOT NULL,
	path    TEXT NOT NULL,
	version INTEGER NOT NULL,
	size    INTEGER NOT NULL,
	mtime   INTEGER NOT NULL,
	data    BLOB NOT NULL,
	PRIMARY KEY (vault, path))`

// Vault returns the notes stored for the vault at root, as a prev for vault.Load. Notes stored by
// a csviz with another vault.Version are left out, so they are parsed again.
func (s *Store) Vault(root string) (*vault.Vault, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT path, size, mtime, data FROM notes WHERE vault = ? AND version = ?", root, vault.Version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cs []vault.Cached
	for rows.Next() {
		var c vault.Cached
		var data []byte
		if err := rows.Scan(&c.Abs, &c.Size, &c.Mod, &data); err != nil {
			return nil, err
		}
		c.Note = new(vault.Note)
		if err := json.Unmarshal(data, c.Note); err != nil {
			return nil, err
		}
		cs = append(cs, c)
	}
	return vault.FromCache(root, cs), rows.Err()
}

// SaveVault stores v's notes. prev is the vault v was loaded from (nil for none): notes v reused
// from it are already stored, so only parsed notes are written and vanished ones deleted.
func (s *Store) SaveVault(v, prev *vault.Vault) error {
	var write []vault.Cached
	for _, c := range v.Cache() {
		if prev == nil || prev.ByPath(c.Abs) != c.Note {
			write = append(write, c)
		}
	}
	var gone []string
	if prev != nil {
		for _, c := range prev.Cache() {
			if v.ByPath(c.Abs) == nil {
				gone = append(gone, c.Abs)
			}
		}
	}
	if len(write) == 0 && len(gone) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range write {
		data, err := json.Marshal(c.Note)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO notes(vault, path, version, size, mtime, data) VALUES(?, ?, ?, ?, ?, ?)
				ON CONFLICT(vault, path) DO UPDATE SET version = excluded.version, size = excluded.size, mtime = excluded.mtime, data = excluded.data`,
			v.Root, c.Abs, vault.Version, c.Size, c.Mod, data); err != nil {
			return err
		}
	}
	for _, p := range gone {
		if _, err := tx.Exec("DELETE FROM notes WHERE vault = ? AND path = ?", v.Root, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}
