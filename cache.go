package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// job is one in-flight download. While it runs, the video is written to live (a fragmented mp4)
// and can already be played from there.
type job struct {
	id       string
	final    string
	live     string
	done     chan struct{}
	err      error
	cancel   context.CancelFunc
	prefetch bool
	mu       sync.Mutex
	watchers int
}

// Cache holds finished 720p videos as <id>.mp4 for the TV, evicting the least recently played beyond max bytes.
// Admin previews (480p) live apart in previews/: a small pool that is discarded after a short while and at every
// start, and never counts as "this video is cached" for the TV.
type Cache struct {
	dir, tmp, previews string
	max                int64
	tools              *Tools
	mu                 sync.Mutex
	jobs               map[string]*job
}

const (
	previewTTL = 30 * time.Minute
	previewMax = 400 << 20
)

func NewCache(dir string, max int64, tools *Tools) *Cache {
	tmp := filepath.Join(dir, "tmp")
	previews := filepath.Join(dir, "previews")
	os.RemoveAll(tmp)
	os.RemoveAll(previews)
	os.MkdirAll(tmp, 0o755)
	os.MkdirAll(previews, 0o755)
	old, _ := filepath.Glob(filepath.Join(dir, "*.480.mp4")) // previews used to share the main pool
	for _, p := range old {
		os.Remove(p)
	}
	purgeBadAudio(dir)
	crops, _ := filepath.Glob(filepath.Join(dir, "*.crop")) // detection is redone with the current rules
	for _, p := range crops {
		os.Remove(p)
	}
	c := &Cache{dir: dir, tmp: tmp, previews: previews, max: max, tools: tools, jobs: map[string]*job{}}
	go func() {
		for range time.Tick(10 * time.Minute) {
			c.evictPreviews("")
		}
	}()
	return c
}

// purgeBadAudio drops videos cached before audioFmt avoided AC-3 / E-AC-3 tracks: they never played in most browsers.
// A marker file makes it run once.
func purgeBadAudio(dir string) {
	marker := filepath.Join(dir, ".audio-v2")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.mp4"))
	for _, p := range files {
		os.Remove(p)
	}
	os.WriteFile(marker, nil, 0o644)
}

// Path is the 720p file for the TV; Preview is the small one used by the admin popout.
func (c *Cache) Path(id string) string    { return filepath.Join(c.dir, id+".mp4") }
func (c *Cache) Preview(id string) string { return filepath.Join(c.previews, id+".mp4") }

const previewHeight = 480

func jobKey(id string, preview bool) string {
	if preview {
		return id + "/480"
	}
	return id + "/"
}

// start returns the running job, starting one if needed. It returns nil when the finished file already exists.
func (c *Cache) start(id string, preview, prefetch bool) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := jobKey(id, preview)
	if j, ok := c.jobs[key]; ok {
		return j
	}
	final, height, name := c.Path(id), 720, id+".mp4"
	if preview {
		final, height, name = c.Preview(id), previewHeight, id+".480.mp4" // name is only the temp file
	}
	if exists(final) {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{id: id, final: final, live: filepath.Join(c.tmp, name), done: make(chan struct{}), cancel: cancel, prefetch: prefetch}
	c.jobs[key] = j
	go c.run(ctx, j, key, height, preview)
	return j
}

func (c *Cache) run(ctx context.Context, j *job, key string, height int, preview bool) {
	os.Remove(j.live)
	err := c.tools.Stream(ctx, j.id, j.live, height)
	if err == nil {
		err = os.Rename(j.live, j.final)
	}
	if err != nil {
		os.Remove(j.live)
		if ctx.Err() == nil { // not just a viewer who left
			log.Printf("download of %s failed: %v", j.id, err)
		}
	}
	j.err = err
	c.mu.Lock()
	delete(c.jobs, key)
	c.mu.Unlock()
	close(j.done)
	if err == nil {
		if preview {
			c.evictPreviews(j.final)
		} else {
			c.Crop(j.id)
			c.MeasureLoudness(j.id)
			c.evict(j.final)
		}
	}
}

// CancelAll stops every download, before the program restarts.
func (c *Cache) CancelAll() {
	c.mu.Lock()
	jobs := make([]*job, 0, len(c.jobs))
	for _, j := range c.jobs {
		j.cancel()
		jobs = append(jobs, j)
	}
	c.mu.Unlock()
	deadline := time.After(2 * time.Second)
	for _, j := range jobs {
		select {
		case <-j.done:
		case <-deadline:
			return
		}
	}
}

func (c *Cache) running(id string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jobs[jobKey(id, false)]
}

func (c *Cache) Prefetch(id string) { c.start(id, false, true) }

func (j *job) attach() {
	j.mu.Lock()
	j.watchers++
	j.mu.Unlock()
}

// detach cancels a download nobody is watching any more, unless it was a prefetch.
func (j *job) detach() {
	j.mu.Lock()
	j.watchers--
	idle := j.watchers == 0 && !j.prefetch
	j.mu.Unlock()
	if idle {
		select {
		case <-j.done:
		default:
			j.cancel()
		}
	}
}

func (c *Cache) touch(path string) {
	now := time.Now()
	os.Chtimes(path, now, now)
}

func (c *Cache) evict(keep string) {
	files, _ := filepath.Glob(filepath.Join(c.dir, "*.mp4"))
	type f struct {
		path string
		mod  time.Time
		size int64
	}
	var all []f
	var total int64
	for _, p := range files {
		if fi, err := os.Stat(p); err == nil {
			all = append(all, f{p, fi.ModTime(), fi.Size()})
			total += fi.Size()
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.Before(all[j].mod) })
	for _, x := range all {
		if total <= c.max {
			break
		}
		if x.path == keep {
			continue
		}
		if os.Remove(x.path) == nil {
			total -= x.size
			os.Remove(strings.TrimSuffix(x.path, ".mp4") + ".crop")
			os.Remove(strings.TrimSuffix(x.path, ".mp4") + ".loud")
		}
	}
}

// evictPreviews drops previews older than previewTTL, then the oldest ones beyond previewMax.
func (c *Cache) evictPreviews(keep string) {
	files, _ := filepath.Glob(filepath.Join(c.previews, "*.mp4"))
	type f struct {
		path string
		mod  time.Time
		size int64
	}
	var left []f
	var total int64
	for _, p := range files {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if p != keep && time.Since(fi.ModTime()) > previewTTL {
			os.Remove(p)
			continue
		}
		left = append(left, f{p, fi.ModTime(), fi.Size()})
		total += fi.Size()
	}
	sort.Slice(left, func(i, j int) bool { return left[i].mod.Before(left[j].mod) })
	for _, x := range left {
		if total <= previewMax {
			break
		}
		if x.path != keep && os.Remove(x.path) == nil {
			total -= x.size
		}
	}
}
