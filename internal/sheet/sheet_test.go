package sheet

import "testing"

func TestCSVURL(t *testing.T) {
	id := "1AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
	cases := []struct{ in, tab, want string }{
		{"https://docs.google.com/spreadsheets/d/e/2PACX-abcdefghijklmnopqrstuvwxyz/pubhtml", "News",
			"https://docs.google.com/spreadsheets/d/e/2PACX-abcdefghijklmnopqrstuvwxyz/pub?output=csv"},
		{"https://docs.google.com/spreadsheets/d/" + id + "/edit#gid=42", "",
			"https://docs.google.com/spreadsheets/d/" + id + "/export?format=csv&gid=42"},
		{"https://docs.google.com/spreadsheets/d/" + id + "/edit?usp=sharing", "Film & TV",
			"https://docs.google.com/spreadsheets/d/" + id + "/gviz/tq?tqx=out:csv&sheet=Film+%26+TV"},
	}
	for _, c := range cases {
		if got := CSVURL(c.in, c.tab); got != c.want {
			t.Errorf("%s %q\n got  %s\n want %s", c.in, c.tab, got, c.want)
		}
	}
	if ByTab("https://docs.google.com/spreadsheets/d/e/2PACX-abcdefghijklmnopqrstuvwxyz/pubhtml") || !ByTab("https://docs.google.com/spreadsheets/d/"+id+"/edit") {
		t.Error("ByTab")
	}
}
