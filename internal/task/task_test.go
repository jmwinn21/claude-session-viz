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
