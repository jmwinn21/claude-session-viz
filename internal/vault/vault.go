// Package vault indexes Obsidian vaults: notes, aliases, tags, wikilinks.
package vault

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type Note struct {
	Rel, Title, Folder   string
	Aliases, Tags, Links []string
}

// Topics are #tags plus the top-level folder.
func (n *Note) Topics() []string {
	var out []string
	for _, t := range n.Tags {
		out = append(out, "#"+t)
	}
	if n.Folder != "" {
		out = append(out, n.Folder+"/")
	}
	return out
}

type Vault struct {
	Name, Root string
	Notes      []*Note
	byAbs      map[string]*Note
	byStem     map[string]*Note
	stamps     map[string]stamp // abs path -> size and mtime when parsed
}

type stamp struct {
	size int64
	mod  int64
}

// Load indexes the vault at root. Notes unchanged since prev (same size and mtime) are reused, the
// rest are parsed on all CPUs. prev may be nil.
func Load(root string, prev *Vault) (*Vault, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	type file struct {
		abs string
		st  stamp
	}
	var files []file
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); p != root && (strings.HasPrefix(n, ".") || n == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			files = append(files, file{p, stamp{fi.Size(), fi.ModTime().UnixNano()}})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	notes := make([]*Note, len(files))
	var wg sync.WaitGroup
	work := make(chan int)
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				f := files[i]
				if prev != nil && prev.stamps[f.abs] == f.st {
					notes[i] = prev.byAbs[f.abs]
					continue
				}
				if b, err := os.ReadFile(f.abs); err == nil { // unreadable note: skip, keep indexing
					rel, _ := filepath.Rel(root, f.abs)
					notes[i] = parseNote(rel, string(b))
				}
			}
		}()
	}
	for i := range files {
		work <- i
	}
	close(work)
	wg.Wait()

	v := &Vault{Name: filepath.Base(root), Root: root, byAbs: map[string]*Note{}, byStem: map[string]*Note{}, stamps: map[string]stamp{}}
	for i, n := range notes {
		if n == nil {
			continue
		}
		v.Notes = append(v.Notes, n)
		v.byAbs[files[i].abs], v.stamps[files[i].abs] = n, files[i].st
		key := strings.ToLower(n.Title)
		if old, ok := v.byStem[key]; !ok || len(n.Rel) < len(old.Rel) { // Obsidian: shortest path wins
			v.byStem[key] = n
		}
	}
	return v, nil
}

// Version names what parseNote extracts. Bump it when a Note gains or changes data, so notes
// stored by an older csviz are parsed again.
const Version = 1

// Cached is a parsed note with the size and mtime of the file it was parsed from.
type Cached struct {
	Abs       string
	Size, Mod int64
	Note      *Note
}

// Cache lists every note with its stamp, for keeping between processes.
func (v *Vault) Cache() []Cached {
	out := make([]Cached, 0, len(v.Notes))
	for abs, n := range v.byAbs {
		st := v.stamps[abs]
		out = append(out, Cached{abs, st.size, st.mod, n})
	}
	return out
}

// FromCache rebuilds a stored vault for use as Load's prev.
func FromCache(root string, cs []Cached) *Vault {
	v := &Vault{Root: root, byAbs: map[string]*Note{}, stamps: map[string]stamp{}}
	for _, c := range cs {
		v.Notes = append(v.Notes, c.Note)
		v.byAbs[c.Abs], v.stamps[c.Abs] = c.Note, stamp{c.Size, c.Mod}
	}
	return v
}

// ByPath returns the note at an absolute path, or nil.
func (v *Vault) ByPath(abs string) *Note { return v.byAbs[filepath.Clean(abs)] }

// Resolve finds a [[wikilink]] target by file name, case-insensitively.
func (v *Vault) Resolve(link string) *Note {
	link = strings.TrimSuffix(filepath.Base(link), ".md")
	return v.byStem[strings.ToLower(link)]
}

func (v *Vault) URI(n *Note) string {
	return "obsidian://open?vault=" + url.PathEscape(v.Name) + "&file=" + url.PathEscape(n.Rel)
}

var (
	wikiRe = regexp.MustCompile(`\[\[([^\]|#^]+)`)
	tagRe  = regexp.MustCompile(`(?:^|\s)#([\p{L}\p{N}_/-]*\p{L}[\p{L}\p{N}_/-]*)`)
)

func parseNote(rel, text string) *Note {
	rel = filepath.ToSlash(rel)
	n := &Note{Rel: rel, Title: strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))}
	if i := strings.IndexByte(rel, '/'); i > 0 {
		n.Folder = rel[:i]
	}
	body := text
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			fm := text[4 : 4+end]
			n.Aliases = fmList(fm, "aliases")
			n.Tags = fmList(fm, "tags")
			body = text[4+end+4:]
		}
	}
	for _, m := range tagRe.FindAllStringSubmatch(body, -1) {
		n.Tags = append(n.Tags, m[1])
	}
	for _, m := range wikiRe.FindAllStringSubmatch(body, -1) {
		n.Links = append(n.Links, strings.TrimSpace(m[1]))
	}
	slices.Sort(n.Tags)
	n.Tags = slices.Compact(n.Tags)
	return n
}

// fmList reads `key: [a, b]`, `key: a`, or `key:` followed by `  - a` lines.
// ponytail: not a YAML parser; covers the list shapes Obsidian writes.
func fmList(fm, key string) []string {
	lines := strings.Split(fm, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, key+":") {
			continue
		}
		var out []string
		if rest := strings.TrimSpace(l[len(key)+1:]); rest != "" {
			for _, p := range strings.Split(strings.Trim(rest, "[]"), ",") {
				if p = clean(p); p != "" {
					out = append(out, p)
				}
			}
			return out
		}
		for _, l2 := range lines[i+1:] {
			t := strings.TrimSpace(l2)
			if !strings.HasPrefix(t, "- ") {
				break
			}
			if p := clean(t[2:]); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

func clean(s string) string { return strings.Trim(strings.TrimSpace(s), `"'#`) }
