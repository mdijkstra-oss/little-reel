package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type release struct {
	built  string
	binary []byte
	sha    string // overrides the checksum in update.json when set
	noKey  bool
}

func (r release) server() *httptest.Server {
	key := runtime.GOOS + "-" + runtime.GOARCH
	sum := sha256.Sum256(r.binary)
	hash := hex.EncodeToString(sum[:])
	if r.sha != "" {
		hash = r.sha
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/update.json", func(w http.ResponseWriter, _ *http.Request) {
		if r.noKey {
			fmt.Fprintf(w, `{"built":%q,"sha256":{}}`, r.built)
			return
		}
		fmt.Fprintf(w, `{"built":%q,"sha256":{%q:%q}}`, r.built, key, hash)
	})
	mux.HandleFunc("/little-reel-"+key, func(w http.ResponseWriter, _ *http.Request) { w.Write(r.binary) })
	return httptest.NewServer(mux)
}

func setup(t *testing.T, mine string, r release) (*Updater, string) {
	t.Helper()
	old := buildTime
	buildTime = mine
	t.Cleanup(func() { buildTime = old })
	srv := r.server()
	t.Cleanup(srv.Close)
	exe := filepath.Join(t.TempDir(), "little-reel")
	os.WriteFile(exe, []byte("old"), 0o755)
	t.Setenv("LITTLE_REEL_UPDATE_URL", srv.URL)
	return NewUpdater(exe, nil), exe
}

func read(t *testing.T, p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

func TestUpdateDownloadsAndApplies(t *testing.T) {
	u, exe := setup(t, "2026-01-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("new build")})
	if ready, _ := u.State(); ready {
		t.Fatal("nothing is staged yet")
	}
	if err := u.Check(); err != nil {
		t.Fatal(err)
	}
	if ready, _ := u.State(); !ready {
		t.Fatal("update should be ready")
	}
	if read(t, exe) != "old" {
		t.Fatal("the running binary must not change before the update is applied")
	}
	if !stagedWaiting(exe) {
		t.Fatal("a fresh updater should see the staged download")
	}
	ok, err := applyStaged(exe)
	if err != nil || !ok {
		t.Fatalf("apply: %v %v", ok, err)
	}
	if read(t, exe) != "new build" {
		t.Fatalf("binary not replaced: %q", read(t, exe))
	}
	if _, err := os.Stat(stagedPath(exe)); err == nil {
		t.Fatal("staged file should be gone")
	}
	if fi, _ := os.Stat(exe); fi.Mode()&0o111 == 0 {
		t.Fatal("new binary is not executable")
	}
}

func TestUpdateSkipsWhenNotNewer(t *testing.T) {
	for _, built := range []string{"2026-01-01T00:00:00Z", "2025-06-01T00:00:00Z"} {
		u, exe := setup(t, "2026-01-01T00:00:00Z", release{built: built, binary: []byte("x")})
		if err := u.Check(); err != nil {
			t.Fatal(err)
		}
		if ready, _ := u.State(); ready {
			t.Fatalf("release built %s is not newer", built)
		}
		if _, err := os.Stat(stagedPath(exe)); err == nil {
			t.Fatal("nothing should be downloaded")
		}
	}
}

func TestUpdateRejectsBadChecksum(t *testing.T) {
	u, exe := setup(t, "2026-01-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("new"), sha: "00"})
	if err := u.Check(); err == nil {
		t.Fatal("expected a checksum error")
	}
	if ready, _ := u.State(); ready {
		t.Fatal("must not be ready")
	}
	for _, p := range []string{stagedPath(exe), stagedPath(exe) + ".part", stagedStamp(exe)} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s left behind", p)
		}
	}
	if read(t, exe) != "old" {
		t.Fatal("binary changed")
	}
}

func TestUpdateDevBuildNeverUpdates(t *testing.T) {
	u, exe := setup(t, "", release{built: "2030-01-01T00:00:00Z", binary: []byte("new")})
	if err := u.Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stagedPath(exe)); err == nil {
		t.Fatal("a development build must not download updates")
	}
	if ok, _ := applyStaged(exe); ok {
		t.Fatal("a development build must not apply updates")
	}
}

func TestUpdateNoAssetForThisPlatform(t *testing.T) {
	u, exe := setup(t, "2026-01-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("new"), noKey: true})
	if err := u.Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stagedPath(exe)); err == nil {
		t.Fatal("nothing to download for this platform")
	}
}

func TestStagedOlderThanRunningIsDiscarded(t *testing.T) {
	_, exe := setup(t, "2026-03-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("x")})
	os.WriteFile(stagedPath(exe), []byte("stale"), 0o755)
	os.WriteFile(stagedStamp(exe), []byte("2026-02-01T00:00:00Z"), 0o644)
	if ok, err := applyStaged(exe); ok || err != nil {
		t.Fatalf("a staged build older than the running one must not be applied: %v %v", ok, err)
	}
	if read(t, exe) != "old" {
		t.Fatal("binary was replaced by an older build")
	}
	if _, err := os.Stat(stagedPath(exe)); err == nil {
		t.Fatal("stale staged file should be removed")
	}
}

func TestStagedWithoutStampIsIgnored(t *testing.T) {
	_, exe := setup(t, "2026-01-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("x")})
	os.WriteFile(stagedPath(exe), []byte("half"), 0o755)
	if ok, _ := applyStaged(exe); ok {
		t.Fatal("a staged file without a stamp must not be applied")
	}
}

func TestUpdateSecondCheckDoesNotDownloadAgain(t *testing.T) {
	hits := 0
	key := runtime.GOOS + "-" + runtime.GOARCH
	bin := []byte("new build")
	sum := sha256.Sum256(bin)
	mux := http.NewServeMux()
	mux.HandleFunc("/update.json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"built":"2026-02-01T00:00:00Z","sha256":{%q:%q}}`, key, hex.EncodeToString(sum[:]))
	})
	mux.HandleFunc("/little-reel-"+key, func(w http.ResponseWriter, _ *http.Request) { hits++; w.Write(bin) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	old := buildTime
	buildTime = "2026-01-01T00:00:00Z"
	defer func() { buildTime = old }()
	exe := filepath.Join(t.TempDir(), "little-reel")
	os.WriteFile(exe, []byte("old"), 0o755)
	t.Setenv("LITTLE_REEL_UPDATE_URL", srv.URL)
	u := NewUpdater(exe, nil)
	u.Check()
	u.Check()
	if hits != 1 {
		t.Fatalf("downloaded %d times", hits)
	}
}

func TestUpdateReadOnlyFolderStops(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	u, exe := setup(t, "2026-01-01T00:00:00Z", release{built: "2026-02-01T00:00:00Z", binary: []byte("new")})
	os.Chmod(filepath.Dir(exe), 0o555)
	defer os.Chmod(filepath.Dir(exe), 0o755)
	if err := u.Check(); !errorsIs(err, errNoUpdates) {
		t.Fatalf("want errNoUpdates, got %v", err)
	}
}

func errorsIs(err, target error) bool {
	for ; err != nil; err = unwrap(err) {
		if err == target {
			return true
		}
	}
	return false
}

func unwrap(err error) error {
	if u, ok := err.(interface{ Unwrap() error }); ok {
		return u.Unwrap()
	}
	return nil
}

func TestWithEnvReplacesExisting(t *testing.T) {
	got := withEnv([]string{"A=1", "LITTLE_REEL_RELAUNCH=0", "B=2"}, "LITTLE_REEL_RELAUNCH=1")
	n := 0
	for _, e := range got {
		if len(e) > 18 && e[:19] == "LITTLE_REEL_RELAUNC" {
			n++
			if e != "LITTLE_REEL_RELAUNCH=1" {
				t.Fatalf("old value kept: %s", e)
			}
		}
	}
	if n != 1 || len(got) != 3 {
		t.Fatalf("%v", got)
	}
}

func TestSavedTVStateRestores(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := st.CreateChannel("p")
	for i := 0; i < 3; i++ {
		st.AddVideo(ch, Entry{ID: fmt.Sprintf("vid%08d", i), Title: "t"})
	}
	h := &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}, sessions: map[string]*Session{"main": newSession(PlayState{})}}
	h.stateFile = filepath.Join(t.TempDir(), "tv-state.json")

	h.Do("main", Cmd{Cmd: "video", Channel: ch, Video: "vid00000001"})
	h2 := &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}, sessions: map[string]*Session{"main": newSession(PlayState{})}, stateFile: h.stateFile}
	h2.restore()
	got := h2.session("main").st
	if !got.On || got.Video != "vid00000001" || got.Channel != ch {
		t.Fatalf("not restored: %+v", got)
	}

	h.Do("main", Cmd{Cmd: "video", Channel: ch, Video: "vid00000002"})
	st.db.Exec("DELETE FROM channel_videos WHERE video_id = 'vid00000002'")
	h3 := &Hub{store: st, cache: &Cache{jobs: map[string]*job{}}, tools: &Tools{}, sessions: map[string]*Session{"main": newSession(PlayState{})}, stateFile: h.stateFile}
	h3.restore()
	if h3.session("main").st.On {
		t.Fatal("a video that is gone must not be restored")
	}
}
