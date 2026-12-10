// Package sheet reads tabs of a Google Sheet as CSV. A sheet shared as
// "Anyone with the link can view" can be read tab by tab (by tab name); a
// sheet published with "Publish to web" gives only its first (or linked) tab.
// Errors never include the link: it is a secret.
package sheet

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var idRE = regexp.MustCompile(`/spreadsheets/d/([A-Za-z0-9_-]{20,})`)

// CSVURL turns a sheet link into a CSV download URL for one tab ("" = the
// first tab, or the tab in the link).
func CSVURL(link, tab string) string {
	if strings.Contains(link, "/spreadsheets/d/e/") { // "Publish to web": no tab names
		u, err := url.Parse(link)
		if err != nil {
			return link
		}
		u.Path = strings.Replace(u.Path, "/pubhtml", "/pub", 1)
		q := u.Query()
		q.Set("output", "csv")
		u.RawQuery = q.Encode()
		return u.String()
	}
	m := idRE.FindStringSubmatch(link)
	if m == nil {
		return link
	}
	if tab != "" {
		return "https://docs.google.com/spreadsheets/d/" + m[1] + "/gviz/tq?tqx=out:csv&sheet=" + url.QueryEscape(tab)
	}
	out := "https://docs.google.com/spreadsheets/d/" + m[1] + "/export?format=csv"
	if u, err := url.Parse(link); err == nil {
		if gid := u.Query().Get("gid"); gid != "" {
			out += "&gid=" + gid
		} else if strings.HasPrefix(u.Fragment, "gid=") {
			out += "&" + u.Fragment
		}
	}
	return out
}

// ByTab reports whether tabs can be read by name (shared-by-link sheets).
func ByTab(link string) bool {
	return !strings.Contains(link, "/spreadsheets/d/e/") && idRE.MatchString(link)
}

// Read downloads one tab as rows of cells. Note: Google answers with the
// first tab when the named tab does not exist.
func Read(ctx context.Context, client *http.Client, link, tab string) ([][]string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", CSVURL(link, tab), nil)
	if err != nil {
		return nil, errors.New("bad sheet link")
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("download: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d (is the sheet published or shared by link?)", resp.StatusCode)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		return nil, errors.New("got a web page, not CSV (publish the sheet or share it by link)")
	}
	r := csv.NewReader(io.LimitReader(resp.Body, 2<<20))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, errors.New("unreadable CSV")
	}
	return rows, nil
}
