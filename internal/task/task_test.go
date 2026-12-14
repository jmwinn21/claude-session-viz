package task

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"csviz/internal/parse"
)

const garden = `
[[type]]
id = "planting"
label = "Planting"
alt = ["sow", "seedlings"]
skills = ["plant"]

[[type]]
id = "tomatoes"
broader = "planting"
alt = ["tomato"]
projects = ["veg-patch"]

[[type]]
id = "watering"
alt = ["water", "hose"]
certified = true
`

func load(t *testing.T, body string) (*Set, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tasks.toml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestClassifyPicksTheStrongestTypeAndSaysWhy(t *testing.T) {
	set, err := load(t, garden)
	if err != nil {
		t.Fatal(err)
	}
	s := &parse.Session{Title: "Hose for the beds", Project: "/home/u/veg-patch", Skills: []string{"my-plugin:plant"},
		Prompts: []parse.Prompt{{Text: "the seedlings need water"}}}
	r := set.Classify(s)
	// planting: skill 3 + prompt "seedlings" 1; tomatoes: project 2; watering: title "hose" 2 + prompt "water" 1
	if r.Primary != "planting" || !slices.Equal(r.Also, []string{"watering", "tomatoes"}) {
		t.Fatalf("got %+v", r)
	}
	if !slices.Equal(r.Why, []string{"skill /plant", "prompt: seedlings"}) {
		t.Fatalf("why = %v", r.Why)
	}
	if !slices.Equal(set.Ids(r), []string{"planting", "watering", "tomatoes"}) {
		t.Fatalf("ids = %v", set.Ids(r))
	}
}

func TestOnePromptWordIsNotEnough(t *testing.T) {
	set, _ := load(t, garden)
	r := set.Classify(&parse.Session{Title: "Fix the fence", Prompts: []parse.Prompt{{Text: "then water it"}}})
	if r.Primary != "" || len(r.Also) != 0 {
		t.Fatalf("got %+v, want unclassified", r)
	}
}

func TestOnlyTheFirstPromptsCount(t *testing.T) {
	set, _ := load(t, garden)
	s := &parse.Session{Title: "Fence"}
	for range 3 {
		s.Prompts = append(s.Prompts, parse.Prompt{Text: "nails"})
	}
	s.Prompts = append(s.Prompts, parse.Prompt{Text: "water hose sow seedlings tomato"})
	if r := set.Classify(s); r.Primary != "" {
		t.Fatalf("got %+v, want unclassified: a long pasted prompt late in the session should not decide its type", r)
	}
}

func TestTiesKeepFileOrder(t *testing.T) {
	set, _ := load(t, garden)
	r := set.Classify(&parse.Session{Title: "tomato hose"})
	if r.Primary != "tomatoes" || !slices.Equal(r.Also, []string{"watering"}) {
		t.Fatalf("got %+v", r)
	}
}

func TestIdsIncludeBroaderTypes(t *testing.T) {
	set, _ := load(t, garden)
	r := set.Classify(&parse.Session{Title: "Tomato cages"})
	if !slices.Equal(set.Ids(r), []string{"tomatoes", "planting"}) {
		t.Fatalf("ids = %v", set.Ids(r))
	}
	if set.Label("tomatoes") != "tomatoes" || set.Label("planting") != "Planting" {
		t.Fatal("label falls back to the id")
	}
}

func TestMissingFileMeansDefaults(t *testing.T) {
	set, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || len(set.Types) == 0 || set.Types[0].ID != Default().Types[0].ID {
		t.Fatalf("got %v, %v", set, err)
	}
}

func TestBadFilesAreRejected(t *testing.T) {
	for name, body := range map[string]string{
		"no id":          "[[type]]\nlabel = \"x\"\n",
		"duplicate id":   "[[type]]\nid = \"a\"\n[[type]]\nid = \"a\"\n",
		"unknown parent": "[[type]]\nid = \"a\"\nbroader = \"b\"\n",
		"cycle":          "[[type]]\nid = \"a\"\nbroader = \"b\"\n[[type]]\nid = \"b\"\nbroader = \"a\"\n",
		"bad toml":       "[[type]\n",
	} {
		set, err := load(t, body)
		if err == nil || set == nil || set.Types[0].ID != Default().Types[0].ID {
			t.Errorf("%s: want an error and the defaults, got %v", name, err)
		}
	}
}

func TestCoverageCountsPrimaryTypes(t *testing.T) {
	set, _ := load(t, garden)
	res := map[string]Result{"a": {Primary: "watering"}, "b": {Primary: "watering"}, "c": {}}
	st := set.Stats([]string{"a", "b", "c"}, func(id string) float64 { return map[string]float64{"a": 1, "b": 2, "c": 4}[id] }, res)
	var w Stat
	for _, x := range st {
		if x.ID == "watering" {
			w = x
		}
	}
	if len(st) != 3 || w.Sessions != 2 || w.Cost != 3 || !w.Certified || st[0].ID != "watering" {
		t.Fatalf("stats = %+v", st)
	}
	if !strings.EqualFold(st[1].Label, "Planting") && !strings.EqualFold(st[2].Label, "Planting") {
		t.Fatalf("every type is listed, used or not: %+v", st)
	}
}

// A hand-picked type wins over the score and keeps what the score said; Save refuses a broken
// set without touching the file, keeps the old file as .bak, and a deleted type's override drops.
func TestOverrideAndSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.toml")
	os.WriteFile(p, []byte(garden), 0o644)
	set, _ := Load(p)
	s := &parse.Session{ID: "s1", Title: "Hose for the beds"}
	if r := set.Classify(s); r.Primary != "watering" || r.ByHand {
		t.Fatalf("before = %+v", r)
	}
	if err := Save(p, set.Types, map[string]string{"s1": "nope"}); err == nil {
		t.Fatal("an override to a missing type was saved")
	}
	if err := Save(p, append(slices.Clone(set.Types), Type{ID: "Bad Id"}), nil); err == nil {
		t.Fatal("a bad id was saved")
	}
	if b, _ := os.ReadFile(p); string(b) != garden {
		t.Fatal("a refused save changed the file")
	}
	if err := Save(p, set.Types, map[string]string{"s1": "tomatoes"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p + ".bak"); string(b) != garden {
		t.Fatal("no backup of the previous file")
	}
	set, err := Load(p)
	if r := set.Classify(s); err != nil || r.Primary != "tomatoes" || r.Auto != "watering" || !r.ByHand {
		t.Fatalf("after = %+v %v", r, err)
	}
	if err := Save(p, set.Types[:2], nil); err != nil { // watering deleted, no overrides
		t.Fatal(err)
	}
	os.WriteFile(p, []byte(strings.Replace(garden, `id = "watering"`, `id = "watering2"`, 1)+"\n[overrides]\ns1 = \"watering\"\n"), 0o644)
	if set, err = Load(p); err != nil || len(set.Overrides) != 0 {
		t.Fatalf("override to a gone type kept: %v %v", set.Overrides, err)
	}
	link := filepath.Join(t.TempDir(), "tasks.toml")
	os.Symlink(p, link)
	if err := Save(link, set.Types, nil); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("saving through a link replaced the link with a file")
	}
}
