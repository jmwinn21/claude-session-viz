// Package store keeps parsed sessions in SQLite so they outlive the harnesses' transcript cleanup.
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"csviz/internal/harness"
	"csviz/internal/parse"
)

const schemaVersion = 1

type Store struct{ db *sql.DB }

type SyncResult struct {
	Parsed, Unchanged, Archived int
	Errors                      []string
}

// Open opens or creates the archive. Creating it (switching to WAL, the schema) can't wait on
// SQLite's busy timeout, so a process that loses that race to another csviz retries.
func Open(path string, reset bool) (*Store, error) {
	for i := 0; ; i++ {
		st, err := open(path, reset)
		if err == nil || i == 50 || !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return st, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func open(path string, reset bool) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_txlock=immediate") // several csviz processes (app, mod, TUI) share one archive
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Store, error) { db.Close(); return nil, err }
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return fail(err)
	}
	if v != 0 && v != schemaVersion {
		if !reset {
			return fail(fmt.Errorf("store %s has schema v%d, this csviz needs v%d: rerun with --reset-store (archived sessions whose transcripts are gone will be lost)", path, v, schemaVersion))
		}
		if _, err := db.Exec("DROP TABLE IF EXISTS sessions"); err != nil {
			return fail(err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS sessions (
		path        TEXT PRIMARY KEY,
		fingerprint TEXT NOT NULL,
		archived    INTEGER NOT NULL DEFAULT 0,
		data        BLOB NOT NULL)`); err != nil {
		return fail(err)
	}
	if _, err := db.Exec(notesSchema); err != nil { // a cache of parsed vault notes, see notes.go
		return fail(err)
	}
	if _, err := db.Exec(linksSchema); err != nil { // a cache of session links, see links.go
		return fail(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fail(err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Sync re-parses the source's new or changed sessions and marks vanished ones archived.
// Only store keys the source owns (its Prefix) are archived, so other harnesses are untouched.
func (s *Store) Sync(src harness.Source) (SyncResult, error) {
	var res SyncResult
	known := map[string]string{}
	rows, err := s.db.Query("SELECT path, fingerprint FROM sessions")
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var p, fp string
		if err := rows.Scan(&p, &fp); err != nil {
			rows.Close()
			return res, err
		}
		known[p] = fp
	}
	rows.Close()

	entries, err := src.Scan()
	if err != nil {
		return res, err
	}
	type job struct {
		entry harness.Entry
		sess  *parse.Session
		err   error
	}
	var jobs []*job
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Path] = true
		if known[e.Path] == e.Fingerprint {
			res.Unchanged++
			continue
		}
		jobs = append(jobs, &job{entry: e})
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			j.sess, j.err = src.Load(j.entry)
			<-sem
		}()
	}
	wg.Wait()

	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	for _, j := range jobs {
		if j.err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", j.entry.Path, j.err))
			continue
		}
		data, err := json.Marshal(j.sess)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO sessions(path, fingerprint, archived, data) VALUES(?, ?, 0, ?)
			ON CONFLICT(path) DO UPDATE SET fingerprint = excluded.fingerprint, archived = 0, data = excluded.data`,
			j.entry.Path, j.entry.Fingerprint, data); err != nil {
			return res, err
		}
		res.Parsed++
	}
	prefix := src.Prefix()
	for p := range known {
		if !seen[p] && strings.HasPrefix(p, prefix) {
			if _, err := tx.Exec("UPDATE sessions SET archived = 1 WHERE path = ?", p); err != nil {
				return res, err
			}
			res.Archived++
		}
	}
	return res, tx.Commit()
}

// Sessions returns every stored session, newest first.
func (s *Store) Sessions() ([]*parse.Session, error) {
	rows, err := s.db.Query("SELECT archived, data FROM sessions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*parse.Session
	for rows.Next() {
		var archived bool
		var data []byte
		if err := rows.Scan(&archived, &data); err != nil {
			return nil, err
		}
		var sess parse.Session
		if err := json.Unmarshal(data, &sess); err != nil {
			return nil, err
		}
		sess.Archived = archived
		out = append(out, &sess)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out, rows.Err()
}
