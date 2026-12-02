// Package graph builds Cytoscape elements: sessions, projects, linked notes, topics.
package graph

import (
	"fmt"
	"path/filepath"
	"slices"

	"csviz/internal/link"
	"csviz/internal/stats"
)

type Element struct {
	Data map[string]any `json:"data"`
}

func Build(rows []stats.Row, links map[string]link.Links) []Element {
	var els []Element
	nodes := map[string]bool{}
	edges := 0
	node := func(id string, d map[string]any) {
		if nodes[id] {
			return
		}
		nodes[id] = true
		d["id"] = id
		els = append(els, Element{d})
	}
	edge := func(src, dst, kind string) {
		edges++
		els = append(els, Element{map[string]any{"id": fmt.Sprintf("e%d", edges), "source": src, "target": dst, "kind": kind}})
	}
	noteID := func(m link.Match) string { return "n:" + m.Vault.Name + "/" + m.Note.Rel }

	notes := map[string]link.Match{}
	for _, r := range rows {
		s := r.S
		sid, pid := "s:"+s.ID, "p:"+s.Project
		node(sid, map[string]any{"type": "session", "label": s.Title, "cost": r.Cost, "project": s.Project, "date": s.Start.Local().Format("2006-01-02"), "t": s.Start.UnixMilli()})
		node(pid, map[string]any{"type": "project", "label": filepath.Base(s.Project)})
		edge(sid, pid, "project")
		for _, m := range links[s.ID].All() {
			nid := noteID(m)
			node(nid, map[string]any{"type": "note", "label": m.Note.Title, "vault": m.Vault.Name, "uri": m.Vault.URI(m.Note)})
			notes[nid] = m
			kind := "touched"
			if m.Kind == "related" {
				kind = "related"
			}
			edge(sid, nid, kind)
		}
	}
	ids := make([]string, 0, len(notes))
	for id := range notes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, nid := range ids {
		m := notes[nid]
		for _, t := range m.Note.Topics() {
			node("t:"+t, map[string]any{"type": "topic", "label": t})
			edge(nid, "t:"+t, "topic")
		}
		for _, l := range m.Note.Links {
			if target := m.Vault.Resolve(l); target != nil {
				tid := "n:" + m.Vault.Name + "/" + target.Rel
				if _, ok := notes[tid]; ok && tid != nid {
					edge(nid, tid, "wikilink")
				}
			}
		}
	}
	return els
}
