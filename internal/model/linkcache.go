package model

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"

	"csviz/internal/link"
	"csviz/internal/parse"
	"csviz/internal/vault"
)

// vaultsKey changes when any note in any linked vault changes, since topic matching weighs every
// note against every session. Order independent: the per-note hashes are summed.
func vaultsKey(vs []*vault.Vault) string {
	var sum uint64
	for _, v := range vs {
		for _, c := range v.Cache() {
			h := fnv.New64a()
			fmt.Fprintf(h, "%s\x00%d\x00%d", c.Abs, c.Size, c.Mod)
			sum += h.Sum64()
		}
	}
	return fmt.Sprintf("l%d:v%d:%d:%x", link.Version, vault.Version, len(vs), sum)
}

// sessionKey: a transcript that grows moves End or adds prompts, tools or subagents.
// ponytail: not a content hash; an edit that keeps all of these equal keeps stale links.
func sessionKey(s *parse.Session, vk string) string {
	return fmt.Sprintf("%s|%d:%d:%d:%d", vk, s.End.UnixNano(), len(s.Prompts), len(s.AllTools()), len(s.Subagents))
}

type cachedMatch struct {
	Abs     string `json:"a"`
	Kind    string `json:"k"`
	Score   int    `json:"s"`
	Related bool   `json:"r,omitempty"`
}

func encodeLinks(l link.Links) []byte {
	var out []cachedMatch
	for i, m := range l.All() {
		out = append(out, cachedMatch{filepath.Join(m.Vault.Root, m.Note.Rel), m.Kind, m.Score, i >= len(l.Touched)})
	}
	b, _ := json.Marshal(out)
	return b
}

// decodeLinks returns false when a cached note is gone, so the caller makes the links again.
func decodeLinks(data []byte, vs []*vault.Vault) (link.Links, bool) {
	var cm []cachedMatch
	if json.Unmarshal(data, &cm) != nil {
		return link.Links{}, false
	}
	var l link.Links
	for _, c := range cm {
		var m link.Match
		for _, v := range vs {
			if n := v.ByPath(c.Abs); n != nil {
				m = link.Match{Vault: v, Note: n, Kind: c.Kind, Score: c.Score}
				break
			}
		}
		if m.Note == nil {
			return link.Links{}, false
		}
		if c.Related {
			l.Related = append(l.Related, m)
		} else {
			l.Touched = append(l.Touched, m)
		}
	}
	return l, true
}
