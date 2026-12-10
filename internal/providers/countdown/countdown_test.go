package countdown

import (
	"testing"
	"time"
)

func TestFromRows(t *testing.T) {
	today := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	got, err := FromRows([][]string{
		{"\ufeffEvent", "Date", "Every year"},
		{"Trip to Istanbul", "1/20/2027", ""},
		{"Birthday", "1990-03-05", "yes"},
		{"Christmas", "2026-12-25", "yes"},
		{"Old thing", "2026-12-01", ""},
		{"Today", "12/9/2026", ""},
		{"Bad date", "soon", ""},
	}, today)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Today 2026-12-09", "Christmas 2026-12-25", "Trip to Istanbul 2027-01-20", "Birthday 2027-03-05"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i, w := range want {
		if got[i].Name+" "+got[i].Date != w {
			t.Fatalf("%d: %v", i, got[i])
		}
	}
	if _, err := FromRows([][]string{{"Album link"}}, today); err == nil {
		t.Fatal("wrong tab accepted")
	}
}
