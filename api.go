package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Server struct {
	updater *Updater
	quit    func()
	store   *Store
	tools   *Tools
	cache   *Cache
	hub     *Hub
	thumbs  string
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func chanID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		h, _ := os.Hostname()
		h, _, _ = strings.Cut(h, ".")
		writeJSON(w, 200, struct {
			Status
			Host string `json:"host"`
		}{s.tools.Status(), h})
	})
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/control", s.control)
	mux.HandleFunc("POST /api/quit", s.quitKiosk)
	mux.HandleFunc("POST /api/update/check", s.checkUpdate)
	mux.HandleFunc("POST /api/update/apply", s.applyUpdate)
	mux.HandleFunc("GET /favicon.svg", favicon)
	mux.HandleFunc("GET /api/resolve", s.resolve)
	mux.HandleFunc("GET /api/channels", func(w http.ResponseWriter, r *http.Request) {
		cs, err := s.store.Channels()
		if err != nil {
			fail(w, 500, err)
			return
		}
		writeJSON(w, 200, cs)
	})
	mux.HandleFunc("POST /api/channels", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.Name == "" {
			fail(w, 400, fmt.Errorf("name required"))
			return
		}
		id, err := s.store.CreateChannel(b.Name)
		if err != nil {
			fail(w, 500, err)
			return
		}
		writeJSON(w, 201, map[string]int64{"id": id})
	})
	mux.HandleFunc("PATCH /api/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name *string `json:"name"`
			Icon *string `json:"icon"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			fail(w, 400, err)
			return
		}
		if err := s.store.UpdateChannel(chanID(r), b.Name, b.Icon); err != nil {
			fail(w, 400, err)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ifEmpty") == "1" {
			n, err := s.store.DeleteChannelIfEmpty(chanID(r))
			if err != nil {
				fail(w, 500, err)
				return
			}
			if n > 0 {
				s.hub.ChannelGone(chanID(r))
			}
			w.WriteHeader(204)
			return
		}
		if err := s.store.DeleteChannel(chanID(r)); err != nil {
			fail(w, 500, err)
			return
		}
		s.hub.ChannelGone(chanID(r))
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/channels/{id}/videos", func(w http.ResponseWriter, r *http.Request) {
		vs, err := s.store.Videos(chanID(r))
		if err != nil {
			fail(w, 500, err)
			return
		}
		writeJSON(w, 200, vs)
	})
	mux.HandleFunc("POST /api/channels/{id}/videos", s.addVideos)
	mux.HandleFunc("PUT /api/channels/{id}/order", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			fail(w, 400, err)
			return
		}
		if err := s.store.SetOrder(chanID(r), b.IDs); err != nil {
			fail(w, 500, err)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/channels/{id}/videos/{vid}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.store.RemoveVideo(chanID(r), r.PathValue("vid")); err != nil {
			fail(w, 500, err)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/videos/{vid}/stream", s.stream)
	mux.HandleFunc("GET /api/videos/{vid}/crop", s.crop)
	mux.HandleFunc("GET /api/videos/{vid}/loudness", s.loudness)
}

type searchResult struct {
	Entry
	Thumb string `json:"thumb"`
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeJSON(w, 200, []searchResult{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	es, err := s.tools.Search(ctx, q)
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, 200, withThumbs(es))
}

func withThumbs(es []Entry) []searchResult {
	res := make([]searchResult, len(es))
	for i, e := range es {
		res[i] = searchResult{e, "https://i.ytimg.com/vi/" + e.ID + "/mqdefault.jpg"}
	}
	return res
}

// resolve lists what a video/playlist/channel URL contains, without adding anything.
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("url")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		fail(w, 400, fmt.Errorf("url required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	es, err := s.tools.Resolve(ctx, u)
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, 200, withThumbs(es))
}

func (s *Server) addVideos(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL    string  `json:"url"`
		Videos []Entry `json:"videos"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || (b.URL == "" && len(b.Videos) == 0) {
		fail(w, 400, fmt.Errorf("url or videos required"))
		return
	}
	// Videos already known to the caller (search results) skip the slow yt-dlp lookup.
	var es []Entry
	for _, v := range b.Videos {
		if idRe.MatchString(v.ID) && v.Title != "" {
			es = append(es, v)
		}
	}
	if len(es) == 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		var err error
		es, err = s.tools.Resolve(ctx, b.URL)
		if err != nil {
			fail(w, 502, err)
			return
		}
	}
	ch := chanID(r)
	added := 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, e := range es {
		ok, err := s.store.AddVideo(ch, e)
		if err != nil {
			fail(w, 500, err)
			return
		}
		if ok {
			added++
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()
			s.fetchThumb(id)
		}(e.ID)
	}
	wg.Wait()
	writeJSON(w, 200, map[string]int{"found": len(es), "added": added})
}

// fetchThumb stores the best available thumbnail for a video; it reports whether one exists afterwards.
func (s *Server) fetchThumb(id string) bool {
	p := filepath.Join(s.thumbs, id+".jpg")
	if exists(p) {
		return true
	}
	c := http.Client{Timeout: 15 * time.Second}
	for _, name := range []string{"maxresdefault", "hq720", "mqdefault"} {
		if downloadTo(&c, "https://i.ytimg.com/vi/"+id+"/"+name+".jpg", p) {
			return true
		}
	}
	return false
}

func downloadTo(c *http.Client, url, dest string) bool {
	resp, err := c.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	f, err := os.Create(dest + ".tmp")
	if err != nil {
		return false
	}
	_, err = io.Copy(f, resp.Body)
	f.Close()
	if err != nil {
		os.Remove(dest + ".tmp")
		return false
	}
	return os.Rename(dest+".tmp", dest) == nil
}

// backfillThumbs fetches thumbnails missing for videos already in the library.
func (s *Server) backfillThumbs() {
	ids, err := s.store.VideoIDs()
	if err != nil {
		return
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()
			p := filepath.Join(s.thumbs, id+".jpg")
			if fi, err := os.Stat(p); err == nil && fi.Size() >= 25000 {
				return
			} else if err == nil {
				// small file = the 320px fallback; try for a sharper one
				c := http.Client{Timeout: 15 * time.Second}
				for _, name := range []string{"maxresdefault", "hq720"} {
					if downloadTo(&c, "https://i.ytimg.com/vi/"+id+"/"+name+".jpg", p) {
						return
					}
				}
				return
			}
			s.fetchThumb(id)
		}(id)
	}
	wg.Wait()
}

func (s *Server) crop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("vid")
	if !idRe.MatchString(id) {
		fail(w, 400, fmt.Errorf("bad id"))
		return
	}
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		if exists(s.cache.Path(id)) {
			writeJSON(w, 200, s.cache.Crop(id))
			return
		}
		if j := s.cache.running(id); j != nil {
			if cr, ok := s.cache.LiveCrop(r.Context(), j); ok {
				writeJSON(w, 200, cr)
				return
			}
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	writeJSON(w, 200, Crop{})
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("vid")
	if !idRe.MatchString(id) {
		fail(w, 400, fmt.Errorf("bad id"))
		return
	}
	if !s.tools.Ready() {
		fail(w, 503, fmt.Errorf("tools are still being set up"))
		return
	}
	preview := r.URL.Query().Get("q") == "480"
	for {
		// A preview is happy with the full-quality file if that is already cached.
		p := s.cache.Path(id)
		if preview && !exists(p) {
			p = s.cache.Preview(id)
		}
		if exists(p) {
			f, err := os.Open(p)
			if err != nil {
				fail(w, 500, err)
				return
			}
			defer f.Close()
			fi, _ := f.Stat()
			if !preview || p != s.cache.Path(id) { // a preview borrowing the TV's file must not refresh its LRU age
				s.cache.touch(p)
			}
			w.Header().Set("Content-Type", "video/mp4")
			http.ServeContent(w, r, id+".mp4", fi.ModTime(), f)
			return
		}
		j := s.cache.start(id, preview, false)
		if j == nil {
			continue
		}
		j.attach()
		defer j.detach()
		s.tail(w, r, j)
		return
	}
}

// tail serves a video that is still downloading: the growing file is followed until the job ends.
func (s *Server) tail(w http.ResponseWriter, r *http.Request, j *job) {
	var f *os.File
	for f == nil {
		if fi, err := os.Stat(j.live); err == nil && fi.Size() > 0 {
			f, _ = os.Open(j.live)
			if f != nil {
				break
			}
		}
		select {
		case <-j.done:
			if j.err != nil {
				fail(w, 502, j.err)
				return
			}
			if exists(j.final) {
				http.Redirect(w, r, r.URL.RequestURI(), http.StatusTemporaryRedirect)
				return
			}
			fail(w, 502, fmt.Errorf("download produced nothing"))
			return
		case <-r.Context().Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer f.Close()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	buf := make([]byte, 256<<10)
	finished := false
	for {
		n, err := f.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			rc.Flush()
			continue
		}
		if err == nil {
			continue
		}
		if finished {
			return
		}
		select {
		case <-j.done:
			finished = true
		case <-r.Context().Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func sessionID(r *http.Request) string {
	id := r.URL.Query().Get("session")
	if id == "" || len(id) > 64 {
		return "main"
	}
	return id
}

// state streams the session's PlayState as server-sent events, starting with the current one.
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, done := s.hub.session(sessionID(r)).subscribe()
	defer done()
	rc := http.NewResponseController(w)
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case st := <-ch:
			var ready, applying bool
			if s.updater != nil {
				ready, applying = s.updater.State()
			}
			b, _ := json.Marshal(struct {
				PlayState
				Lib      int64  `json:"lib"`
				Boot     string `json:"boot"`
				Update   bool   `json:"update"`
				Updating bool   `json:"updating"`
			}{st, s.hub.Lib(), bootID, ready, applying})
			fmt.Fprintf(w, "data: %s\n\n", b)
			rc.Flush()
		case <-keep.C:
			fmt.Fprint(w, ": ping\n\n")
			rc.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var c Cmd
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, s.hub.Do(sessionID(r), c))
}

// statusRecorder remembers the status a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// bumpOnChange tells every page about library changes: any successful write under /api/channels.
func (s *Server) bumpOnChange(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/channels") {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if rec.status < 300 {
			s.hub.Bump()
		}
	})
}

// quit stops the kiosk (closes its browser and the app). It does nothing when not running with --kiosk.
func (s *Server) quitKiosk(w http.ResponseWriter, r *http.Request) {
	if s.quit == nil {
		http.NotFound(w, r)
		return
	}
	s.quit()
	w.WriteHeader(http.StatusNoContent)
}

func favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(iconSVG)
}

// checkUpdate looks for a newer release now, and downloads it if there is one.
func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updater == nil {
		http.NotFound(w, r)
		return
	}
	if err := s.updater.Check(); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	ready, _ := s.updater.State()
	json.NewEncoder(w).Encode(map[string]bool{"ready": ready})
}

// applyUpdate restarts into the downloaded update. It answers first; the restart follows a moment later.
func (s *Server) applyUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updater == nil {
		http.NotFound(w, r)
		return
	}
	if ready, _ := s.updater.State(); !ready {
		fail(w, http.StatusConflict, errors.New("no update is ready"))
		return
	}
	w.WriteHeader(http.StatusAccepted)
	go func() {
		if err := s.updater.Apply(s.cache.CancelAll); err != nil {
			log.Printf("update failed: %v", err)
		}
	}()
}
