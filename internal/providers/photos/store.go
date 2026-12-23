package photos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // DecodeConfig for saved copies
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Size asked from Google: fits inside 1000×600 keeping the aspect ratio
// (~150–250 KB), a little over the 800×480 screen so "cover" crops stay sharp.
const sizeSuffix = "=w1000-h600"

func idOf(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:10])
}

var idRE = regexp.MustCompile(`^[0-9a-f]{20}$`)

// Store keeps screen-sized copies of the album photos in Dir.
type Store struct {
	Dir    string
	Client *http.Client
	Log    *slog.Logger
	Gap    time.Duration // pause between background downloads (be gentle)

	mu    sync.Mutex
	urls  map[string]string // id → Google URL, for the current album list
	sizes map[string][2]int // id → width, height of saved copies (cache)
	queue chan struct{}
	once  sync.Once
}

func (s *Store) path(id string) string { return filepath.Join(s.Dir, id+".jpg") }

// Sync remembers the current list, starts filling in missing copies in the
// background. Copies are never deleted: photos from an album that was removed
// stay in the slideshow (see Saved).
func (s *Store) Sync(items []Photo) {
	os.MkdirAll(s.Dir, 0o755)
	urls := make(map[string]string, len(items))
	for _, it := range items {
		urls[it.ID] = it.URL
	}
	s.mu.Lock()
	s.urls = urls
	s.mu.Unlock()
	// The pages get only a sample; keep the whole list for after a restart.
	if b, err := json.Marshal(items); err == nil {
		if err := os.WriteFile(filepath.Join(s.Dir, "list.json"), b, 0o600); err != nil {
			s.Log.Warn("photos: list not saved", "err", err)
		}
	}

	s.once.Do(func() {
		s.queue = make(chan struct{}, 1)
		go s.fill()
	})
	select {
	case s.queue <- struct{}{}:
	default:
	}
}

// Resume picks up the whole album list saved by the last Sync (after a
// restart) so copies keep filling in. false: no saved list.
func (s *Store) Resume() bool {
	b, err := os.ReadFile(filepath.Join(s.Dir, "list.json"))
	if err != nil {
		return false
	}
	var items []Photo
	if json.Unmarshal(b, &items) != nil || len(items) == 0 {
		return false
	}
	s.Sync(items)
	return true
}

// Saved lists copies on disk whose photo is not in the given set (e.g. from
// an album that was removed), with their size read from the JPEG header.
func (s *Store) Saved(skip map[string]bool) []Photo {
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.jpg"))
	var out []Photo
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sizes == nil {
		s.sizes = map[string][2]int{}
	}
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".jpg")
		if skip[id] || !idRE.MatchString(id) {
			continue
		}
		wh, ok := s.sizes[id]
		if !ok {
			fh, err := os.Open(f)
			if err != nil {
				continue
			}
			cfg, _, err := image.DecodeConfig(fh)
			fh.Close()
			if err != nil {
				continue // partial or broken file
			}
			wh = [2]int{cfg.Width, cfg.Height}
			s.sizes[id] = wh
		}
		out = append(out, Photo{ID: id, W: wh[0], H: wh[1]})
	}
	return out
}

// fill downloads missing copies one at a time.
func (s *Store) fill() {
	for range s.queue {
		s.mu.Lock()
		var missing []string
		for id := range s.urls {
			if _, err := os.Stat(s.path(id)); err != nil {
				missing = append(missing, id)
			}
		}
		s.mu.Unlock()
		got, failed := 0, 0
		for _, id := range missing {
			if err := s.download(context.Background(), id); err != nil {
				failed++
				if failed >= 5 { // offline or blocked: try again at the next sync
					break
				}
			} else {
				got++
			}
			time.Sleep(s.Gap)
		}
		if len(missing) > 0 {
			s.Log.Info("photos: saved local copies", "new", got, "failed", failed, "missing_before", len(missing))
		}
	}
}

func (s *Store) download(ctx context.Context, id string) error {
	s.mu.Lock()
	url, ok := s.urls[id]
	s.mu.Unlock()
	if !ok {
		return errors.New("unknown photo")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", url+sizeSuffix, nil)
	resp, err := s.Client.Do(req)
	if err != nil {
		return errors.New("download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(s.Dir, ".dl-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, io.LimitReader(resp.Body, 8<<20))
	tmp.Close()
	if err != nil {
		os.Remove(tmp.Name())
		return errors.New("download failed")
	}
	os.Chmod(tmp.Name(), 0o644)
	return os.Rename(tmp.Name(), s.path(id))
}

// ServeHTTP serves /photos/{id}: the local copy, downloading it first if needed.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !idRE.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if _, err := os.Stat(s.path(id)); err != nil {
		if err := s.download(r.Context(), id); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "max-age=604800")
	http.ServeFile(w, r, s.path(id))
}
