package model

import (
	"testing"

	"csviz/internal/link"
	"csviz/internal/vault"
)

// Cached links must come back as the same notes, touched and related kept apart, and a cache
// naming a note that is gone must be refused so the links are made again.
func TestLinkCacheRoundTrip(t *testing.T) {
	v, err := vault.Load("../link/testdata/vault", nil)
	if err != nil {
		t.Fatal(err)
	}
	var tomato, basil *vault.Note
	for _, n := range v.Notes {
		switch n.Title {
		case "Tomato":
			tomato = n
		case "Basil":
			basil = n
		}
	}
	in := link.Links{Touched: []link.Match{{Vault: v, Note: tomato, Kind: "edited"}}, Related: []link.Match{{Vault: v, Note: basil, Kind: "related", Score: 7}}}
	out, ok := decodeLinks(encodeLinks(in), []*vault.Vault{v})
	if !ok || len(out.Touched) != 1 || out.Touched[0].Note != tomato || out.Touched[0].Kind != "edited" ||
		len(out.Related) != 1 || out.Related[0].Note != basil || out.Related[0].Score != 7 {
		t.Fatalf("got %+v ok=%v", out, ok)
	}
	if _, ok := decodeLinks(encodeLinks(in), nil); ok {
		t.Fatal("links to notes no vault has must be refused")
	}
}
