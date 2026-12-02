package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed all:web/dist
var webFS embed.FS

func spa(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "."
		}
		if _, err := fs.Stat(fsys, p); err != nil {
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

func main() {
	port := flag.Int("port", defaultPort, "http port")
	data := flag.String("data", "", "data dir (default: user config dir)")
	cacheDir := flag.String("cache", "", "video cache dir (default: user cache dir)")
	cacheGB := flag.Float64("cache-gb", 3, "video cache size cap in GB")
	kiosk := flag.Bool("kiosk", false, "serve and open the browser fullscreen on the TV page")
	shortcut := flag.Bool("shortcut", false, "add Little Reel to the application menu and the desktop (Linux), then exit")
	install := flag.Bool("install", false, "same as -shortcut")
	noUpdate := flag.Bool("no-update", false, "do not download updates (also: LITTLE_REEL_NO_UPDATE=1)")
	version := flag.Bool("version", false, "print the build time and exit")
	flag.Parse()

	if *version {
		if buildTime == "" {
			fmt.Println("development build")
		} else {
			fmt.Println(buildTime)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	updatesOff := *noUpdate || envOn("LITTLE_REEL_NO_UPDATE")
	if !*shortcut && !*install && !updatesOff {
		// An update downloaded by an earlier run is put in place now, and this process becomes the new version.
		if ok, err := applyStaged(exe); err != nil {
			log.Printf("could not apply the downloaded update: %v", err)
		} else if ok {
			log.Print("updated; restarting")
			if err := relaunch(exe, false); err != nil {
				log.Printf("restart failed: %v", err)
			}
		}
	}

	if *data == "" {
		d, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		*data = filepath.Join(d, "little-reel")
	}
	if *cacheDir == "" {
		d, err := os.UserCacheDir()
		if err != nil {
			log.Fatal(err)
		}
		*cacheDir = filepath.Join(d, "little-reel", "videos")
	}
	if *shortcut || *install {
		if err := installLauncher(*port); err != nil {
			log.Fatal(err)
		}
		return
	}
	thumbs := filepath.Join(*data, "thumbs")
	for _, d := range []string{*data, *cacheDir, thumbs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}

	store, err := OpenStore(filepath.Join(*data, "little-reel.db"))
	if err != nil {
		log.Fatal(err)
	}
	if n, err := store.DeleteEmptyChannels(); err == nil && n > 0 {
		log.Printf("discarded %d empty playlist(s)", n)
	}
	tools := &Tools{dir: filepath.Join(*data, "bin")}
	go func() {
		if err := tools.Setup(); err != nil {
			log.Printf("tools setup failed: %v", err)
		}
	}()
	cache := NewCache(*cacheDir, int64(*cacheGB*1e9), tools)
	hub := NewHub(store, cache, tools)
	hub.stateFile = filepath.Join(*data, "tv-state.json")
	if os.Getenv("LITTLE_REEL_RELAUNCH") == "1" {
		go func() { // the video may need downloading, which needs the tools
			for i := 0; i < 600 && !tools.Ready() && tools.Status().Error == ""; i++ {
				time.Sleep(200 * time.Millisecond)
			}
			hub.restore()
		}()
	}
	s := &Server{store: store, tools: tools, cache: cache, hub: hub, thumbs: thumbs}
	if !updatesOff {
		s.updater = NewUpdater(exe, hub.Notify)
		go s.updater.Loop()
	}

	go s.backfillThumbs()

	mux := http.NewServeMux()
	s.routes(mux)
	mux.Handle("/thumbs/", http.StripPrefix("/thumbs/", http.FileServer(http.Dir(thumbs))))
	sub, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", spa(sub))

	addr := fmt.Sprintf(":%d", *port)
	quit := make(chan struct{}, 1)
	if *kiosk {
		s.quit = func() {
			select {
			case quit <- struct{}{}:
			default:
			}
		}
	}
	srv := &http.Server{Addr: addr, Handler: s.bumpOnChange(mux)}
	log.Printf("little-reel on http://localhost%s", addr)
	for _, u := range adminURLs(*port) {
		log.Printf("  from another device: %s", u)
	}
	if !*kiosk {
		log.Fatal(srv.ListenAndServe())
	}
	runKiosk(srv, *port, *data, quit)
}

// envOn is true for a variable that is set to anything but empty, 0 or false.
func envOn(name string) bool {
	v := strings.ToLower(os.Getenv(name))
	return v != "" && v != "0" && v != "false"
}
