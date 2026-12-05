package main

import (
	"encoding/json"
	"maps"
	"math/rand"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// PlayState is what the TV is doing. Every page subscribed to a session renders exactly this.
type PlayState struct {
	On      bool   `json:"on"`
	Channel int64  `json:"channel"`
	Video   string `json:"video"`
	Paused  bool   `json:"paused"`
	Seq     int    `json:"seq"`
	// Dim is how far the brightness dial is turned down, 0 (full) to 1. It belongs to the TV, so every page shows it.
	Dim float64 `json:"dim"`
	// Vol is the shared volume level, 0 to 6. Nil until someone sets it, so pages fall back to their default.
	Vol *int `json:"vol,omitempty"`
	// Next is the video that plays after this one, so a TV can get its shape and loudness ahead of time.
	Next string `json:"next,omitempty"`
}

type Cmd struct {
	Cmd     string  `json:"cmd"`
	Channel int64   `json:"channel"`
	Video   string  `json:"video"`
	Seq     int     `json:"seq"`
	Value   float64 `json:"value"`
}

// Session is one independent TV. "main" is the shared one; admin pages get a private copy.
type Session struct {
	mu    sync.Mutex
	st    PlayState
	order map[int64][]string
	subs  map[chan PlayState]struct{}
	idle  time.Time
}

type Hub struct {
	stateFile string
	lib       atomic.Int64
	mu        sync.Mutex
	sessions  map[string]*Session
	store     *Store
	cache     *Cache
	tools     *Tools
}

func newSession(st PlayState) *Session {
	return &Session{st: st, order: map[int64][]string{}, subs: map[chan PlayState]struct{}{}, idle: time.Now()}
}

func NewHub(store *Store, cache *Cache, tools *Tools) *Hub {
	h := &Hub{sessions: map[string]*Session{"main": newSession(PlayState{})}, store: store, cache: cache, tools: tools}
	go h.gc()
	return h
}

// session returns the session, creating private ones as a copy of main so nothing visibly restarts.
func (h *Hub) session(id string) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.sessions[id]; ok {
		return s
	}
	main := h.sessions["main"]
	main.mu.Lock()
	st := main.st
	main.mu.Unlock()
	s := newSession(st)
	h.sessions[id] = s
	return s
}

func (h *Hub) gc() {
	for range time.Tick(5 * time.Minute) {
		h.mu.Lock()
		for id, s := range h.sessions {
			s.mu.Lock()
			if id != "main" && len(s.subs) == 0 && time.Since(s.idle) > 30*time.Minute {
				delete(h.sessions, id)
			}
			s.mu.Unlock()
		}
		h.mu.Unlock()
	}
}

func (s *Session) subscribe() (chan PlayState, func()) {
	ch := make(chan PlayState, 1)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	ch <- s.st
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.idle = time.Now()
		s.mu.Unlock()
	}
}

func (s *Session) publishLocked() {
	for ch := range s.subs {
		select {
		case <-ch:
		default:
		}
		ch <- s.st
	}
}

func (h *Hub) Do(id string, c Cmd) PlayState {
	if c.Cmd == "sync" && id != "main" {
		m := h.session("main")
		m.mu.Lock()
		st, order := m.st, maps.Clone(m.order)
		m.mu.Unlock()
		s := h.session(id)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st, s.order, s.idle = st, order, time.Now()
		s.publishLocked()
		return s.st
	}
	s := h.session(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idle = time.Now()
	switch c.Cmd {
	case "start":
		if !s.st.On {
			if ch, ok := h.firstChannel(); ok {
				h.tune(s, ch)
			}
		}
	case "channel":
		if !h.tune(s, c.Channel) && c.Channel != 0 {
			// An empty channel can still be selected, so videos can be added to it.
			s.st = PlayState{On: true, Channel: c.Channel, Seq: s.st.Seq + 1, Dim: s.st.Dim, Vol: s.st.Vol}
			s.publishLocked()
		}
	case "video":
		ch := c.Channel
		if ch == 0 {
			ch = s.st.Channel
		}
		if idRe.MatchString(c.Video) {
			h.play(s, ch, c.Video)
		}
	case "next":
		h.advance(s, 1)
	case "ended":
		if c.Seq == s.st.Seq {
			h.advance(s, 1)
		}
	case "back":
		// Value is how far the pressing page is into the video. Past the first seconds back restarts it, on every
		// page, by bumping Seq (pages key the video on it). Only near the start does it go to the previous one.
		if s.st.On && s.st.Video != "" && c.Value > 3 {
			s.st.Seq++
			s.st.Paused = false
			s.publishLocked()
		} else {
			h.advance(s, -1)
		}
	case "dim":
		s.st.Dim = min(1, max(0, c.Value))
		s.publishLocked()
	case "volume":
		v := min(6, max(0, int(c.Value)))
		s.st.Vol = &v
		s.publishLocked()
	case "pause", "resume":
		if want := c.Cmd == "pause"; s.st.On && s.st.Paused != want {
			s.st.Paused = want
			s.publishLocked()
		}
	}
	if id == "main" {
		h.saveState(s.st)
	}
	return s.st
}

// saveState remembers what the shared TV is showing, so a relaunch can bring it back.
func (h *Hub) saveState(st PlayState) {
	if h.stateFile == "" {
		return
	}
	if b, err := json.Marshal(st); err == nil {
		tmp := h.stateFile + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			os.Rename(tmp, h.stateFile)
		}
	}
}

// restore starts the video the TV was showing before a relaunch, if it is still there.
func (h *Hub) restore() {
	b, err := os.ReadFile(h.stateFile)
	if err != nil {
		return
	}
	var st PlayState
	if json.Unmarshal(b, &st) != nil {
		return
	}
	main := h.session("main")
	main.mu.Lock()
	main.st.Dim, main.st.Vol = st.Dim, st.Vol
	main.mu.Unlock()
	if !st.On || !idRe.MatchString(st.Video) {
		return
	}
	vs, err := h.store.Videos(st.Channel)
	if err != nil {
		return
	}
	for _, v := range vs {
		if v.ID == st.Video {
			s := h.session("main")
			s.mu.Lock()
			h.play(s, st.Channel, st.Video)
			s.mu.Unlock()
			return
		}
	}
}

func (h *Hub) firstChannel() (int64, bool) {
	cs, err := h.store.Channels()
	if err != nil {
		return 0, false
	}
	for _, c := range cs {
		if c.Count > 0 {
			return c.ID, true
		}
	}
	return 0, false
}

// orderOf is the session's shuffled order of a channel, made on first use and then kept, so next and back
// walk one fixed sequence. Videos added later go to the end in random order. Removed ones drop out.
func (h *Hub) orderOf(s *Session, ch int64) []string {
	vs, err := h.store.Videos(ch)
	if err != nil {
		return nil
	}
	live := make(map[string]bool, len(vs))
	for _, v := range vs {
		live[v.ID] = true
	}
	o := make([]string, 0, len(vs))
	have := map[string]bool{}
	for _, id := range s.order[ch] {
		if live[id] && !have[id] {
			o, have[id] = append(o, id), true
		}
	}
	var add []string
	for _, v := range vs {
		if !have[v.ID] {
			add = append(add, v.ID)
		}
	}
	rand.Shuffle(len(add), func(i, j int) { add[i], add[j] = add[j], add[i] })
	o = append(o, add...)
	s.order[ch] = o
	return o
}

// step is the video d places from `from` in the channel's order, wrapping at both ends.
func (h *Hub) step(s *Session, ch int64, from string, d int) (string, bool) {
	o := h.orderOf(s, ch)
	if len(o) == 0 {
		return "", false
	}
	i := slices.Index(o, from)
	if i < 0 {
		return o[0], true
	}
	return o[((i+d)%len(o)+len(o))%len(o)], true
}

// tune switches to a channel with a fresh shuffle and plays the first video of it.
func (h *Hub) tune(s *Session, ch int64) bool {
	delete(s.order, ch)
	o := h.orderOf(s, ch)
	if len(o) == 0 {
		return false
	}
	h.play(s, ch, o[0])
	return true
}

func (h *Hub) advance(s *Session, d int) {
	if !s.st.On {
		return
	}
	if id, ok := h.step(s, s.st.Channel, s.st.Video, d); ok {
		h.play(s, s.st.Channel, id)
	}
}

func (h *Hub) play(s *Session, ch int64, id string) {
	s.st = PlayState{On: true, Channel: ch, Video: id, Paused: false, Seq: s.st.Seq + 1, Dim: s.st.Dim, Vol: s.st.Vol}
	// Long videos start within seconds anyway; prefetching them would download hours of video.
	if nid, ok := h.step(s, ch, id, 1); ok && nid != id {
		s.st.Next = nid
		if h.tools.Ready() && h.store.Duration(nid) <= 30*60 {
			h.cache.Prefetch(nid)
		}
	}
	s.publishLocked()
}

// ChannelGone moves any session off a channel that was just deleted.
// Bump tells every connected page the library changed (playlists or videos added, renamed, removed).
func (h *Hub) Bump() {
	h.lib.Add(1)
	h.Notify()
}

// Notify sends every page the current state again, so they pick up anything the stream carries besides the TV state.
func (h *Hub) Notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.sessions {
		s.mu.Lock()
		s.publishLocked()
		s.mu.Unlock()
	}
}

func (h *Hub) Lib() int64 { return h.lib.Load() }

func (h *Hub) ChannelGone(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.sessions {
		s.mu.Lock()
		if s.st.Channel == id {
			if ch, ok := h.firstChannel(); ok {
				h.tune(s, ch)
			} else {
				s.st = PlayState{Seq: s.st.Seq + 1, Dim: s.st.Dim, Vol: s.st.Vol}
				s.publishLocked()
			}
			if s == h.sessions["main"] {
				h.saveState(s.st)
			}
		}
		s.mu.Unlock()
	}
}
