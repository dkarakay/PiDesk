// Package history keeps a log of everything PiDesk generated (facts,
// briefings…) in a CSV file that opens directly in Excel or Google Sheets,
// and, when Remote is set, also adds the rows to the Google Sheet's "Logs"
// tab through a small Apps Script web app.
package history

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Log struct {
	Path   string       // e.g. ~/.local/state/pidesk/history.csv ("" = off)
	Remote string       // Apps Script web app URL ("" = no sheet log); a secret
	Client *http.Client // for Remote

	mu      sync.Mutex
	pending [][]string
	timer   *time.Timer
}

var header = []string{"date", "time", "kind", "topic", "title", "text"}

// Add appends one row. Errors are ignored: the log is a nice-to-have.
func (l *Log) Add(when time.Time, kind, topic, title, text string) {
	if l == nil {
		return
	}
	row := []string{when.Format("2006-01-02"), when.Format("15:04"), kind, topic, title, text}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Path != "" {
		l.appendFile(row)
	}
	if l.Remote != "" {
		l.pending = append(l.pending, row)
		if l.timer == nil { // send rows together, a few seconds after the first
			l.timer = time.AfterFunc(5*time.Second, l.send)
		}
	}
}

func (l *Log) appendFile(row []string) {
	os.MkdirAll(filepath.Dir(l.Path), 0o755)
	_, err := os.Stat(l.Path)
	isNew := os.IsNotExist(err)
	f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if isNew {
		f.WriteString("\xef\xbb\xbf") // so Excel reads it as UTF-8 (Turkish letters)
		w.Write(header)
	}
	w.Write(row)
	w.Flush()
}

func (l *Log) send() {
	l.mu.Lock()
	rows := l.pending
	l.pending, l.timer = nil, nil
	l.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"header": header, "rows": rows})
	client := l.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Post(l.Remote, "application/json", bytes.NewReader(body))
	if err == nil {
		resp.Body.Close()
	}
}
