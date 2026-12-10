package news

import (
	"encoding/csv"
	"os"
	"testing"
)

// The ready-made News tab (deploy/sheet/News.csv) must parse into all the
// built-in categories.
func TestNewsCSVTemplate(t *testing.T) {
	f, err := os.Open("../../../deploy/sheet/News.csv")
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	got := TopicsFromRows(rows)
	if len(got) != 11 || got[0].Lang != "tr" || got[9].Name != "Fenerbahçe" || got[9].Lang != "tr" || got[7].Name != "Sports" || len(got[7].Feeds) != 4 || got[10].Name != "UArizona" {
		t.Fatalf("%+v", got)
	}
}

func TestInterleave(t *testing.T) {
	a := []Item{{Title: "a1", Published: 10}, {Title: "a2", Published: 9}, {Title: "a3", Published: 8}}
	b := []Item{{Title: "b1", Published: 5}}
	got := interleave([][]Item{b, a})
	if len(got) != 4 || got[0].Title != "a1" || got[1].Title != "b1" || got[2].Title != "a2" {
		t.Fatalf("%+v", got)
	}
}

func TestSkipWords(t *testing.T) {
	got := TopicsFromRows([][]string{{"Category", "Source", "Language", "Skip words"},
		{"Entertainment", "https://a.example/feed", "", "Bollywood, Telugu"}, {"Entertainment", "https://b.example/feed"}})
	if len(got) != 1 || len(got[0].Feeds) != 2 || len(got[0].Skip) != 2 {
		t.Fatalf("%+v", got)
	}
	if !skipped(Item{Title: "New BOLLYWOOD hit"}, got[0].Skip) || skipped(Item{Title: "Dune 3 trailer"}, got[0].Skip) {
		t.Fatal("skip words")
	}
}
