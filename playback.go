package main

import (
	"math/rand"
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
}

type Cmd struct {
	Cmd     string `json:"cmd"`
	Channel int64  `json:"channel"`
	Video   string `json:"video"`
	Seq     int    `json:"seq"`
}

type histItem struct {
	ch int64
	id string
}

// Session is one independent TV. "main" is the shared one; admin pages get a private copy.
type Session struct {
	mu     sync.Mutex
	st     PlayState
	hist   []histItem
	recent map[int64][]string
	played map[int64]map[string]bool
	next   *histItem
	subs   map[chan PlayState]struct{}
	idle   time.Time
}

type Hub struct {
	lib      atomic.Int64
	mu       sync.Mutex
	sessions map[string]*Session
	store    *Store
	cache    *Cache
	tools    *Tools
}

func newSession(st PlayState) *Session {
	return &Session{st: st, recent: map[int64][]string{}, played: map[int64]map[string]bool{}, subs: map[chan PlayState]struct{}{}, idle: time.Now()}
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
		st := m.st
		m.mu.Unlock()
		s := h.session(id)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st, s.hist, s.next, s.idle = st, nil, nil, time.Now()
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
				h.playRandom(s, ch)
			}
		}
	case "channel":
		if id, ok := h.pick(s, c.Channel, ""); ok {
			h.play(s, c.Channel, id, true)
		} else if c.Channel != 0 {
			// An empty channel can still be selected, so videos can be added to it.
			s.st = PlayState{On: true, Channel: c.Channel, Seq: s.st.Seq + 1}
			s.next = nil
			s.publishLocked()
		}
	case "video":
		ch := c.Channel
		if ch == 0 {
			ch = s.st.Channel
		}
		if idRe.MatchString(c.Video) {
			h.play(s, ch, c.Video, true)
		}
	case "next":
		h.advance(s)
	case "ended":
		if c.Seq == s.st.Seq {
			h.advance(s)
		}
	case "back":
		if len(s.hist) >= 2 {
			s.hist = s.hist[:len(s.hist)-1]
			p := s.hist[len(s.hist)-1]
			h.play(s, p.ch, p.id, false)
		}
	case "pause", "resume":
		if want := c.Cmd == "pause"; s.st.On && s.st.Paused != want {
			s.st.Paused = want
			s.publishLocked()
		}
	}
	return s.st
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

// pick chooses a random video of the channel that has not been played yet in this session, so a playlist is
// worked through before anything repeats. When all are played the round starts over, without opening on
// one of the last few.
func (h *Hub) pick(s *Session, ch int64, not string) (string, bool) {
	vs, err := h.store.Videos(ch)
	if err != nil || len(vs) == 0 {
		return "", false
	}
	pool := func() []string {
		var p []string
		for _, v := range vs {
			if v.ID != not && !s.played[ch][v.ID] {
				p = append(p, v.ID)
			}
		}
		return p
	}
	p := pool()
	if len(p) == 0 {
		s.played[ch] = map[string]bool{}
		rec := s.recent[ch]
		for _, id := range rec[max(0, len(rec)-min(3, len(vs)-1)):] {
			s.played[ch][id] = true
		}
		if p = pool(); len(p) == 0 {
			s.played[ch] = map[string]bool{}
			p = pool()
		}
	}
	if len(p) == 0 {
		p = []string{vs[0].ID}
	}
	return p[rand.Intn(len(p))], true
}

func (h *Hub) playRandom(s *Session, ch int64) {
	if id, ok := h.pick(s, ch, ""); ok {
		h.play(s, ch, id, true)
	}
}

func (h *Hub) advance(s *Session) {
	if !s.st.On {
		return
	}
	if n := s.next; n != nil && n.ch == s.st.Channel {
		h.play(s, n.ch, n.id, true)
		return
	}
	if id, ok := h.pick(s, s.st.Channel, s.st.Video); ok {
		h.play(s, s.st.Channel, id, true)
	}
}

func (h *Hub) play(s *Session, ch int64, id string, push bool) {
	s.st = PlayState{On: true, Channel: ch, Video: id, Paused: false, Seq: s.st.Seq + 1}
	if push {
		s.hist = append(s.hist, histItem{ch, id})
		if len(s.hist) > 30 {
			s.hist = s.hist[1:]
		}
	}
	if s.played[ch] == nil {
		s.played[ch] = map[string]bool{}
	}
	s.played[ch][id] = true
	s.recent[ch] = append(s.recent[ch], id)
	if len(s.recent[ch]) > 10 {
		s.recent[ch] = s.recent[ch][1:]
	}
	s.next = nil
	if nid, ok := h.pick(s, ch, id); ok {
		s.next = &histItem{ch, nid}
		// Long videos start within seconds anyway; prefetching them would download hours of video.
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
				h.playRandom(s, ch)
			} else {
				s.st = PlayState{Seq: s.st.Seq + 1}
				s.next = nil
				s.publishLocked()
			}
		}
		s.mu.Unlock()
	}
}
