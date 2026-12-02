package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Prefs for the dedicated kiosk Firefox profile. The important ones allow autoplay with sound (a remote's "next"
// must start the TV without anyone touching its screen); the rest keep first-run, update and restore prompts out.
const firefoxPrefs = `user_pref("media.autoplay.default", 0);
user_pref("media.autoplay.blocking_policy", 0);
user_pref("media.block-autoplay-until-in-foreground", false);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.page", 0);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("browser.tabs.warnOnClose", false);
user_pref("browser.rights.3.shown", true);
user_pref("app.update.auto", false);
user_pref("app.update.enabled", false);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("datareporting.healthreport.uploadEnabled", false);
user_pref("toolkit.telemetry.enabled", false);
user_pref("toolkit.telemetry.reportingpolicy.firstRun", false);
user_pref("dom.webnotifications.enabled", false);
user_pref("permissions.default.desktop-notification", 2);
user_pref("full-screen-api.warning.timeout", 0);
user_pref("apz.overscroll.enabled", false);
user_pref("general.smoothScroll", false);
user_pref("browser.gesture.swipe.left", "");
user_pref("browser.gesture.swipe.right", "");
user_pref("extensions.pocket.enabled", false);
`

// wmClass is the window class of the kiosk browser. The launcher declares the same one (StartupWMClass), so the dock
// shows the Little Reel icon and name for the running window instead of the browser's.
const wmClass = "LittleReel"

// browser is how to start one: a program (or a Flatpak app), the arguments that come before the kiosk flags, and
// whether it takes Firefox or Chromium flags.
type browser struct {
	exe     string
	lead    []string
	kind    string
	flatpak string // Flatpak app id; the profile folder is shared into its sandbox
}

var browserNames = []string{
	"firefox", "firefox-esr", "brave-browser", "brave", "brave-browser-stable", "chromium", "chromium-browser",
	"google-chrome", "google-chrome-stable", "vivaldi", "vivaldi-stable", "microsoft-edge", "microsoft-edge-stable",
}

var flatpakBrowsers = []struct{ id, kind string }{
	{"org.mozilla.firefox", "firefox"},
	{"com.brave.Browser", "chromium"},
	{"org.chromium.Chromium", "chromium"},
	{"com.google.Chrome", "chromium"},
	{"com.vivaldi.Vivaldi", "chromium"},
	{"com.microsoft.Edge", "chromium"},
}

// extraDirs are looked in as well as PATH: a launcher's PATH can be shorter than a terminal's.
func extraDirs() []string {
	dirs := []string{"/usr/bin", "/usr/local/bin", "/snap/bin", "/opt/brave.com/brave", "/opt/google/chrome", "/opt/vivaldi", "/opt/microsoft/msedge"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

// findBrowser picks the browser for kiosk mode. LITTLE_REEL_BROWSER (a command, optionally with arguments) overrides the search.
func findBrowser() (browser, error) {
	if v := strings.Fields(os.Getenv("LITTLE_REEL_BROWSER")); len(v) > 0 {
		return browser{exe: v[0], lead: v[1:], kind: browserKind(strings.Join(v, " "))}, nil
	}
	names := append([]string{}, browserNames...)
	if runtime.GOOS == "darwin" {
		names = append(names,
			"/Applications/Firefox.app/Contents/MacOS/firefox",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium")
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return browser{exe: p, kind: browserKind(p)}, nil
		}
		for _, d := range extraDirs() {
			p := filepath.Join(d, n)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
				return browser{exe: p, kind: browserKind(p)}, nil
			}
		}
	}
	if b, ok := findFlatpak(); ok {
		return b, nil
	}
	return browser{}, errors.New("no browser found (looked for Firefox, Brave, Chromium, Chrome, Vivaldi and Edge, also as Flatpaks); set LITTLE_REEL_BROWSER to the browser's command, for example \"flatpak run com.brave.Browser\"")
}

func findFlatpak() (browser, bool) {
	if _, err := exec.LookPath("flatpak"); err != nil {
		return browser{}, false
	}
	for _, f := range flatpakBrowsers {
		if exec.Command("flatpak", "info", f.id).Run() == nil {
			return browser{exe: "flatpak", kind: f.kind, flatpak: f.id}, true
		}
	}
	return browser{}, false
}

func browserKind(path string) string {
	if strings.Contains(strings.ToLower(path), "firefox") {
		return "firefox"
	}
	return "chromium"
}

func kioskArgs(kind, profile, url string) []string {
	if kind == "firefox" {
		return []string{"--kiosk", "--no-remote", "--profile", profile, "--class", wmClass, "--name", wmClass, url}
	}
	return []string{
		"--kiosk", "--class=" + wmClass, "--user-data-dir=" + profile, "--autoplay-policy=no-user-gesture-required",
		"--no-first-run", "--noerrdialogs", "--disable-infobars", "--disable-pinch",
		"--overscroll-history-navigation=0", "--check-for-update-interval=31536000", url,
	}
}

func startBrowser(b browser, profile, url string, out io.Writer) (*exec.Cmd, error) {
	if err := os.MkdirAll(profile, 0o755); err != nil {
		return nil, err
	}
	args := kioskArgs(b.kind, profile, url)
	var cmd *exec.Cmd
	if b.flatpak != "" {
		cmd = exec.Command("flatpak", append([]string{"run", "--filesystem=" + profile, b.flatpak}, args...)...)
	} else {
		cmd = exec.Command(b.exe, append(append([]string{}, b.lead...), args...)...)
	}
	if b.kind == "firefox" {
		if err := os.WriteFile(filepath.Join(profile, "user.js"), []byte(firefoxPrefs), 0o644); err != nil {
			return nil, err
		}
		cmd.Env = append(os.Environ(), "MOZ_USE_XINPUT2=1")
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cmd.Start()
}

// window is the kiosk browser: its process (also the id of its process group) and the Flatpak app, if it is one.
type window struct {
	pid     int
	flatpak string
}

var win struct {
	mu sync.Mutex
	w  window
}

func setWindow(w window) {
	win.mu.Lock()
	win.w = w
	win.mu.Unlock()
}

func currentWindow() window {
	win.mu.Lock()
	defer win.mu.Unlock()
	return win.w
}

// adoptWindow takes over the browser a previous run of this program started (see relaunch). The browser is still
// this process's child, since a relaunch replaces the program in place.
func adoptWindow() (window, <-chan error, bool) {
	a := os.Getenv("LITTLE_REEL_ADOPT")
	pid, fp, _ := strings.Cut(a, "|")
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 1 || syscall.Kill(n, 0) != nil {
		return window{}, nil, false
	}
	done := make(chan error, 1)
	go func() {
		var ws syscall.WaitStatus
		if _, err := syscall.Wait4(n, &ws, 0, nil); err == nil {
			done <- nil
			return
		}
		for syscall.Kill(n, 0) == nil { // not our child after all: watch for it to go away
			time.Sleep(time.Second)
		}
		done <- nil
	}()
	return window{pid: n, flatpak: fp}, done, true
}

// stopWindow closes the browser and everything it started (its own process group), then makes sure.
func stopWindow(w window, done <-chan error) {
	pid := w.pid
	syscall.Kill(-pid, syscall.SIGTERM)
	if w.flatpak != "" {
		exec.Command("flatpak", "kill", w.flatpak).Run() // the sandboxed app can outlive the `flatpak run` process
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func waitReady(port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
		if err == nil {
			resp.Body.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("server did not come up on port %d", port)
}

// logToFile also writes the log to little-reel.log in the data folder: a launcher has no terminal to show errors in.
func logToFile(dataDir string) *os.File {
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if os.Getenv("LITTLE_REEL_RELAUNCH") != "1" {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(filepath.Join(dataDir, "little-reel.log"), flags, 0o644)
	if err != nil {
		return os.Stderr
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return f
}

// fatalKiosk logs the error and shows it as a desktop notification, since nobody is watching a terminal.
func fatalKiosk(err error) {
	log.Print(err)
	exec.Command("notify-send", "-i", "little-reel", "Little Reel could not start", err.Error()+" (see little-reel.log in the data folder)").Run()
	os.Exit(1)
}

// runKiosk serves and opens the browser fullscreen on the TV page (/?screen). When the browser exits, so does the app.
func runKiosk(srv *http.Server, port int, dataDir string, quit <-chan struct{}) {
	out := logToFile(dataDir)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	if err := waitReady(port, 15*time.Second); err != nil {
		select {
		case e := <-errc:
			fatalKiosk(e)
		default:
			fatalKiosk(err)
		}
	}
	select {
	case e := <-errc:
		log.Printf("could not start a server (%v); using the one already running on port %d", e, port)
	default:
	}
	url := fmt.Sprintf("http://localhost:%d/?screen", port)
	w, done, adopted := adoptWindow()
	if adopted {
		log.Printf("kept the open browser window (pid %d)", w.pid)
		setWindow(w)
		waitWindow(srv, w, done, quit, time.Time{})
		return
	}
	log.Printf("looking for a browser (PATH=%s)", os.Getenv("PATH"))
	b, err := findBrowser()
	if err != nil {
		// Keep serving: the TV page can be opened by hand and the edit mode still works from other computers.
		log.Print(err)
		exec.Command("notify-send", "-i", "little-reel", "Little Reel",
			fmt.Sprintf("No browser found, so the TV page was not opened. Little Reel keeps running: open %s in a browser. (%v)", url, err)).Run()
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		srv.Close()
		return
	}
	started := time.Now()
	cmd, err := startBrowser(b, filepath.Join(dataDir, "browser"), url, out)
	if err != nil {
		fatalKiosk(fmt.Errorf("could not start %s: %w", b.exe, err))
	}
	log.Printf("kiosk: %s %s (%s) on %s", b.exe, b.flatpak, b.kind, url)

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	w = window{pid: cmd.Process.Pid, flatpak: b.flatpak}
	setWindow(w)
	waitWindow(srv, w, exited, quit, started)
}

// waitWindow runs until the browser closes, a quit is requested or the program is stopped, then shuts the server down.
func waitWindow(srv *http.Server, w window, done <-chan error, quit <-chan struct{}, started time.Time) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-done:
		if !started.IsZero() && time.Since(started) < 5*time.Second {
			log.Printf("the browser exited right away: %v", err)
			exec.Command("notify-send", "-i", "little-reel", "Little Reel", "The browser closed right away (see little-reel.log in the data folder).").Run()
		}
	case <-sig:
		stopWindow(w, done)
	case <-quit:
		log.Print("quit requested")
		stopWindow(w, done)
	}
	srv.Close()
}
