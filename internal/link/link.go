// Package link connects sessions to vault notes.
package link

import (
	"regexp"
	"sort"
	"strings"

	"csviz/internal/parse"
	"csviz/internal/vault"
)

// Version names how links are made. Bump it when matching changes, so cached links are made again.
const Version = 1

type Match struct {
	Vault *vault.Vault
	Note  *vault.Note
	Kind  string // read, edited, written, mentioned, related
	Score int
}

type Links struct{ Touched, Related []Match }

func (l Links) All() []Match { return append(append([]Match(nil), l.Touched...), l.Related...) }

var rank = map[string]int{"mentioned": 0, "read": 1, "edited": 2, "written": 3}

func kind(tool string) string {
	switch tool {
	case "Read":
		return "read"
	case "Edit", "MultiEdit", "NotebookEdit":
		return "edited"
	case "Write":
		return "written"
	}
	return "mentioned"
}

// Touched lists vault notes whose paths appear in the session's tool calls.
func Touched(s *parse.Session, vs []*vault.Vault) []Match {
	idx := map[*vault.Note]int{}
	var out []Match
	for _, tc := range s.AllTools() {
		for _, p := range tc.Paths {
			for _, v := range vs {
				n := v.ByPath(p)
				if n == nil {
					continue
				}
				k := kind(tc.Name)
				if i, ok := idx[n]; ok {
					if rank[k] > rank[out[i].Kind] {
						out[i].Kind = k
					}
					continue
				}
				idx[n] = len(out)
				out = append(out, Match{Vault: v, Note: n, Kind: k})
			}
		}
	}
	return out
}

var (
	nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	digits  = regexp.MustCompile(`^[\d ]+$`)
	stop    = map[string]bool{"readme": true, "index": true, "todo": true, "notes": true, "inbox": true, "untitled": true, "test": true, "the": true, "and": true,
		"claude": true, "agents": true} // agent config notes (CLAUDE.md, AGENTS.md) would match every session
)

// maxWords caps phrase length; longer note titles never match.
const maxWords = 6

func normalize(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

// Normalize is the form names and text are compared in: lower case, words split by single spaces.
func Normalize(s string) string { return normalize(s) }

// Phrases is every run of 1..6 consecutive normalized words in text.
func Phrases(text string) map[string]bool { return indexText(text) }

// phrases is every run of 1..maxWords consecutive words in the text.
type phrases = map[string]bool

func indexText(text string) phrases {
	w := strings.Fields(normalize(text))
	idx := phrases{}
	for i := range w {
		p := w[i]
		idx[p] = true
		for j := i + 1; j < min(i+maxWords, len(w)); j++ {
			p += " " + w[j]
			idx[p] = true
		}
	}
	return idx
}

// Index maps every normalized note title, alias and tag to the notes that carry it, so matching a
// session costs one lookup per phrase of its text instead of one check per note.
type Index struct {
	vaults []*vault.Vault
	refs   map[string][]ref
}

type ref struct {
	v    *vault.Vault
	n    *vault.Note
	ord  int  // vault order, then note order: ties keep this order
	kind byte // 't' title, 'a' alias, 'g' tag
}

func NewIndex(vs []*vault.Vault) *Index {
	ix := &Index{vaults: vs, refs: map[string][]ref{}}
	add := func(r ref, phrase string) {
		if p := normalize(phrase); len(p) >= 2 && !stop[p] && !digits.MatchString(p) {
			ix.refs[p] = append(ix.refs[p], r)
		}
	}
	ord := 0
	for _, v := range vs {
		for _, n := range v.Notes {
			add(ref{v, n, ord, 't'}, n.Title)
			for _, a := range n.Aliases {
				add(ref{v, n, ord, 'a'}, a)
			}
			for _, t := range n.Tags {
				add(ref{v, n, ord, 'g'}, strings.ReplaceAll(t, "/", " "))
			}
			ord++
		}
	}
	return ix
}

func (ix *Index) ForSession(s *parse.Session) Links {
	t := Touched(s, ix.vaults)
	return Links{Touched: t, Related: ix.Related(s, t, 5)}
}

// Related scores notes by title (3), alias (3, once) and tag (1 each) matches against the
// session title and first prompts. Keeps the top n with score >= 3.
func (ix *Index) Related(s *parse.Session, touched []Match, n int) []Match {
	var sb strings.Builder
	sb.WriteString(s.Title)
	for i, p := range s.Prompts {
		if i == 20 {
			break
		}
		sb.WriteString(" " + p.Text)
	}
	skip := map[*vault.Note]bool{}
	for _, m := range touched {
		skip[m.Note] = true
	}
	type hit struct {
		r            ref
		title, alias bool
		tags         int
	}
	hits := map[*vault.Note]*hit{}
	for p := range indexText(sb.String()) {
		for _, r := range ix.refs[p] {
			if skip[r.n] {
				continue
			}
			h := hits[r.n]
			if h == nil {
				h = &hit{r: r}
				hits[r.n] = h
			}
			switch r.kind {
			case 't':
				h.title = true
			case 'a':
				h.alias = true
			default:
				h.tags++
			}
		}
	}
	var out []Match
	var ords []int
	for _, h := range hits {
		score := h.tags
		if h.title {
			score += 3
		}
		if h.alias {
			score += 3
		}
		if score >= 3 {
			out = append(out, Match{Vault: h.r.v, Note: h.r.n, Kind: "related", Score: score})
			ords = append(ords, h.r.ord)
		}
	}
	idx := make([]int, len(out))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool {
		i, j := idx[a], idx[b]
		return out[i].Score > out[j].Score || out[i].Score == out[j].Score && ords[i] < ords[j]
	})
	sorted := make([]Match, 0, min(n, len(out)))
	for _, i := range idx[:min(n, len(idx))] {
		sorted = append(sorted, out[i])
	}
	return sorted
}
