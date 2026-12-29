package article

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestLive(t *testing.T) {
	links := os.Getenv("ARTICLE_LINKS")
	if links == "" {
		t.Skip()
	}
	r := &Reader{Client: &http.Client{}}
	for _, l := range strings.Fields(links) {
		txt := r.Text(context.Background(), l)
		t.Logf("%d chars: %.300s", len(txt), txt)
	}
}
