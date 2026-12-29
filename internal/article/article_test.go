package article

import (
	"strings"
	"testing"
)

func TestExtractLD(t *testing.T) {
	body := strings.Repeat("Fenerbahçe signed a 32-year-old midfielder on Monday. ", 6)
	page := `<html><head><meta property="og:description" content="Short description of the story.">
<script type="application/ld+json">{"@graph":[{"@type":"NewsArticle","articleBody":"` + body + `"}]}</script></head>
<body><nav><p>Menu menu menu menu menu menu menu menu menu menu menu menu menu menu</p></nav></body></html>`
	got := Extract([]byte(page), "text/html; charset=utf-8")
	if !strings.HasPrefix(got, "Short description of the story. Fenerbahçe signed") || strings.Contains(got, "Menu") {
		t.Fatalf("%q", got)
	}
}

func TestExtractParagraphs(t *testing.T) {
	page := `<html><body><header><p>Subscribe to our newsletter today for all the latest updates and more</p></header>
<article><p>Marcus Rashford scored his first goal in two years as United beat Forest 2-0.</p><p>Short.</p>
<p>The win lifted United to 14 points, out of the relegation zone, said the manager after.</p></article>
<footer><p>Copyright 2026 Example News, all rights reserved, privacy policy, terms of use</p></footer></body></html>`
	got := Extract([]byte(page), "text/html")
	want := "Marcus Rashford scored his first goal in two years as United beat Forest 2-0. The win lifted United to 14 points, out of the relegation zone, said the manager after."
	if got != want {
		t.Fatalf("%q", got)
	}
}

func TestDecodeAnswer(t *testing.T) {
	reply := ")]}'\n\n[[\"wrb.fr\",\"Fbv4je\",\"[\\\"garturlres\\\",\\\"https://example.com/story\\\",1]\",null,null,null,\"generic\"]]"
	u, err := decodeAnswer(reply)
	if err != nil || u != "https://example.com/story" {
		t.Fatalf("%q %v", u, err)
	}
}
