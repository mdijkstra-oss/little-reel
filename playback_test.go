package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

func testHub(t *testing.T, chans ...string) (*Hub, []int64) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, name := range chans {
		ch, _ := st.CreateChannel(name)
		for i := range 6 {
			st.AddVideo(ch, Entry{ID: fmt.Sprintf("%s%08d", name, i)[:11], Title: "t"})
		}
		ids = append(ids, ch)
	}
	return &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}}, ids
}

func TestNextWalksOneShuffleAndWraps(t *testing.T) {
	h, chs := testHub(t, "aaa")
	s := newSession(PlayState{})
	h.tune(s, chs[0])
	var walk []string
	for range 12 {
		walk = append(walk, s.st.Video)
		h.advance(s, 1)
	}
	seen := map[string]bool{}
	for i, id := range walk[:6] {
		if seen[id] {
			t.Fatalf("%s played twice before the rest", id)
		}
		seen[id] = true
		if walk[i+6] != id {
			t.Fatalf("second round differs at %d: %v", i, walk)
		}
	}
	for i := 11; i >= 0; i-- {
		if s.st.Video != walk[(i+1)%12] {
			t.Fatalf("back did not retrace the order at %d", i)
		}
		h.advance(s, -1)
	}
}

func TestChannelSwitchKeepsAllVideos(t *testing.T) {
	h, chs := testHub(t, "aaa", "bbb")
	s := newSession(PlayState{})
	h.tune(s, chs[0])
	h.tune(s, chs[1])
	if len(s.order[chs[1]]) != 6 || s.st.Video != s.order[chs[1]][0] {
		t.Fatalf("tune should start at the head of a full order: %v", s.order[chs[1]])
	}
	h.store.AddVideo(chs[1], Entry{ID: "bbbnew00000", Title: "t"})
	before := append([]string(nil), s.order[chs[1]]...)
	o := h.orderOf(s, chs[1])
	if len(o) != 7 || o[6] != "bbbnew00000" || fmt.Sprint(o[:6]) != fmt.Sprint(before) {
		t.Fatalf("a new video should be appended without reshuffling: %v", o)
	}
}
