package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const defaultUpdateURL = "https://github.com/mdijkstra-oss/little-reel/releases/latest/download/"

// updateInfo is update.json, attached to every release next to the binaries.
type updateInfo struct {
	Built  string            `json:"built"`
	SHA256 map[string]string `json:"sha256"`
}

// errNoUpdates means updating can never work here (for example the binary is in a read-only folder).
var errNoUpdates = errors.New("updates are not possible here")

// Updater downloads a newer release next to the running binary and keeps it staged until it is applied: when the
// program is next started, or when someone presses the update lever.
type Updater struct {
	exe      string
	base     string
	onChange func()
	mu       sync.Mutex
	checkMu  sync.Mutex
	ready    bool
	applying bool
}

func NewUpdater(exe string, onChange func()) *Updater {
	base := os.Getenv("LITTLE_REEL_UPDATE_URL")
	if base == "" {
		base = defaultUpdateURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return &Updater{exe: exe, base: base, onChange: onChange, ready: stagedWaiting(exe)}
}

func (u *Updater) State() (ready, applying bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.ready, u.applying
}

func (u *Updater) setReady(ready bool) {
	u.mu.Lock()
	changed := u.ready != ready
	u.ready = ready
	u.mu.Unlock()
	if changed && u.onChange != nil {
		u.onChange()
	}
}

func (u *Updater) setApplying(applying bool) {
	u.mu.Lock()
	changed := u.applying != applying
	u.applying = applying
	u.mu.Unlock()
	if changed && u.onChange != nil {
		u.onChange()
	}
}

// Loop checks on start and then daily; after a failed check it tries again soon (a release can still be uploading).
func (u *Updater) Loop() {
	for {
		wait := 24 * time.Hour
		if err := u.Check(); err != nil {
			if errors.Is(err, errNoUpdates) {
				log.Printf("not checking for updates: %v", err)
				return
			}
			log.Printf("update check: %v", err)
			wait = 15 * time.Minute
		}
		time.Sleep(wait)
	}
}

func stagedPath(exe string) string  { return exe + ".new" }
func stagedStamp(exe string) string { return exe + ".new.built" }

func removeStaged(exe string) {
	os.Remove(stagedPath(exe))
	os.Remove(stagedStamp(exe))
	os.Remove(stagedPath(exe) + ".part")
}

// stagedBuilt is the build time of the staged download, if there is a complete one.
func stagedBuilt(exe string) (time.Time, bool) {
	b, err := os.ReadFile(stagedStamp(exe))
	if err != nil {
		return time.Time{}, false
	}
	if _, err := os.Stat(stagedPath(exe)); err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return t, err == nil
}

// stagedWaiting reports a staged download that is newer than this build.
func stagedWaiting(exe string) bool {
	mine, ok := builtAt()
	if !ok {
		return false
	}
	t, ok := stagedBuilt(exe)
	return ok && t.After(mine)
}

func (u *Updater) Check() error {
	u.checkMu.Lock()
	defer u.checkMu.Unlock()
	mine, ok := builtAt()
	if !ok {
		return nil
	}
	key := runtime.GOOS + "-" + runtime.GOARCH
	var info updateInfo
	if err := u.getJSON("update.json", &info); err != nil {
		return err
	}
	theirs, err := time.Parse(time.RFC3339, info.Built)
	if err != nil {
		return fmt.Errorf("update.json has no valid build time")
	}
	if !theirs.After(mine) {
		removeStaged(u.exe)
		u.setReady(false)
		return nil
	}
	want := info.SHA256[key]
	if want == "" {
		return nil
	}
	if t, ok := stagedBuilt(u.exe); ok && t.Equal(theirs) {
		u.setReady(true)
		return nil
	}
	if err := u.download("little-reel-"+key, want, info.Built); err != nil {
		return err
	}
	log.Printf("update %s downloaded; it applies on the next start or from the update lever", info.Built)
	u.setReady(true)
	return nil
}

func (u *Updater) getJSON(name string, v any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", u.base+name, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", name, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v)
}

// download fetches the binary next to the running one and only keeps it when its checksum matches.
func (u *Updater) download(name, want, built string) error {
	part := stagedPath(u.exe) + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
			return fmt.Errorf("%w: %v", errNoUpdates, err)
		}
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", u.base+name, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.Close()
		os.Remove(part)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		f.Close()
		os.Remove(part)
		return fmt.Errorf("GET %s: %s", name, resp.Status)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(part)
		return fmt.Errorf("checksum mismatch (the release may still be uploading)")
	}
	// Binary first, stamp last: a staged file only counts once its stamp says which build it is.
	os.Remove(stagedStamp(u.exe))
	if err := os.Rename(part, stagedPath(u.exe)); err != nil {
		os.Remove(part)
		return err
	}
	tmp := stagedStamp(u.exe) + ".tmp"
	if err := os.WriteFile(tmp, []byte(built), 0o644); err != nil {
		os.Remove(stagedPath(u.exe))
		return err
	}
	return os.Rename(tmp, stagedStamp(u.exe))
}

// applyStaged puts a staged download in place of the binary, unless it is not newer than this build.
func applyStaged(exe string) (bool, error) {
	mine, ok := builtAt()
	if !ok {
		return false, nil
	}
	t, ok := stagedBuilt(exe)
	if !ok || !t.After(mine) {
		removeStaged(exe)
		return false, nil
	}
	if err := os.Rename(stagedPath(exe), exe); err != nil {
		return false, err
	}
	os.Remove(stagedStamp(exe))
	return true, nil
}

// Apply swaps in the staged download and restarts into it. On success it does not return.
func (u *Updater) Apply(cancelWork func()) error {
	u.mu.Lock()
	if !u.ready {
		u.mu.Unlock()
		return errors.New("no update is ready")
	}
	if u.applying {
		u.mu.Unlock()
		return nil
	}
	u.applying = true
	u.mu.Unlock()
	if u.onChange != nil {
		u.onChange()
	}
	time.Sleep(600 * time.Millisecond) // lets the pages show "updating" before the server goes away
	ok, err := applyStaged(u.exe)
	if err == nil && !ok {
		err = errors.New("the staged update is not newer than this build")
		u.setReady(false)
	}
	if err != nil {
		u.setApplying(false)
		return err
	}
	cancelWork()
	err = relaunch(u.exe, true)
	u.setReady(false) // the new binary is in place; it runs on the next start
	u.setApplying(false)
	return err
}

// relaunch replaces this process with the program at exe. After a relaunch from the update lever the new process
// keeps the kiosk window that is already open (adopt) and brings the TV back to what it was showing (restore).
func relaunch(exe string, sameSession bool) error {
	env := os.Environ()
	if sameSession {
		env = withEnv(env, "LITTLE_REEL_RELAUNCH=1")
		if w := currentWindow(); w.pid != 0 {
			env = withEnv(env, fmt.Sprintf("LITTLE_REEL_ADOPT=%d|%s", w.pid, w.flatpak))
		}
	}
	return syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), env)
}

func withEnv(env []string, kv string) []string {
	key := kv[:strings.Index(kv, "=")+1]
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if !strings.HasPrefix(e, key) {
			out = append(out, e)
		}
	}
	return append(out, kv)
}
