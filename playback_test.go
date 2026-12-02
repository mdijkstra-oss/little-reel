package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestPickWorksThroughPlaylistBeforeRepeating(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := st.CreateChannel("p")
	for i := 0; i < 6; i++ {
		st.AddVideo(ch, Entry{ID: fmt.Sprintf("vid%08d", i), Title: "t"})
	}
	h := &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}}
	s := newSession(PlayState{})
	last := ""
	for round := 0; round < 4; round++ {
		seen := map[string]bool{}
		for i := 0; i < 6; i++ {
			if id0, _ := h.pick(s, ch, s.st.Video); true {
				h.play(s, ch, id0, true)
			}
			id := s.st.Video
			if seen[id] {
				t.Fatalf("round %d: %s played twice before the rest", round, id)
			}
			if id == last {
				t.Fatalf("round %d: %s repeated back to back", round, id)
			}
			seen[id], last = true, id
		}
	}
}

func TestPickAfterSwitchingAwayAndBack(t *testing.T) {
	st, _ := OpenStore(filepath.Join(t.TempDir(), "db"))
	a, _ := st.CreateChannel("a")
	b, _ := st.CreateChannel("b")
	for i := 0; i < 5; i++ {
		st.AddVideo(a, Entry{ID: fmt.Sprintf("aaa%08d", i), Title: "t"})
		st.AddVideo(b, Entry{ID: fmt.Sprintf("bbb%08d", i), Title: "t"})
	}
	h := &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}}
	s := newSession(PlayState{})
	seen := map[string]bool{}
	for _, ch := range []int64{a, b, a, b, a} {
		id, _ := h.pick(s, ch, "")
		if ch == a && seen[id] {
			t.Fatalf("%s played again before the playlist was worked through", id)
		}
		if ch == a {
			seen[id] = true
		}
		h.play(s, ch, id, true)
	}
}
