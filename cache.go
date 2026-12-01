package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type job struct {
	done chan struct{}
	err  error
}

// Cache holds downloaded videos as <id>.mp4, evicting the least recently played beyond max bytes.
type Cache struct {
	dir, tmp string
	max      int64
	tools    *Tools
	mu       sync.Mutex
	jobs     map[string]*job
}

func NewCache(dir string, max int64, tools *Tools) *Cache {
	tmp := filepath.Join(dir, "tmp")
	os.RemoveAll(tmp)
	os.MkdirAll(tmp, 0o755)
	return &Cache{dir: dir, tmp: tmp, max: max, tools: tools, jobs: map[string]*job{}}
}

func (c *Cache) Path(id string) string { return filepath.Join(c.dir, id+".mp4") }

func (c *Cache) start(id string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	if j, ok := c.jobs[id]; ok {
		return j
	}
	j := &job{done: make(chan struct{})}
	if exists(c.Path(id)) {
		close(j.done)
		return j
	}
	c.jobs[id] = j
	go func() {
		j.err = c.tools.Download(context.Background(), id, c.dir, c.tmp)
		if j.err == nil {
			c.evict(id)
		}
		c.mu.Lock()
		delete(c.jobs, id)
		c.mu.Unlock()
		close(j.done)
	}()
	return j
}

// Get returns the cached file path, downloading first if needed.
func (c *Cache) Get(ctx context.Context, id string) (string, error) {
	j := c.start(id)
	select {
	case <-j.done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if j.err != nil {
		return "", j.err
	}
	now := time.Now()
	os.Chtimes(c.Path(id), now, now)
	return c.Path(id), nil
}

func (c *Cache) Prefetch(id string) { c.start(id) }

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
		if x.path == c.Path(keep) {
			continue
		}
		if os.Remove(x.path) == nil {
			total -= x.size
		}
	}
}
