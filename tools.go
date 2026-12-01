package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

type Status struct {
	Tool    string `json:"tool"`
	Percent int    `json:"percent"`
	Ready   bool   `json:"ready"`
	Error   string `json:"error,omitempty"`
}

// Tools resolves the external binaries (yt-dlp, deno, ffmpeg), downloading what is missing.
type Tools struct {
	dir    string
	mu     sync.Mutex
	status Status
	YtDlp  string
	Deno   string
	Ffmpeg string
}

func (t *Tools) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *Tools) Ready() bool { return t.Status().Ready }

func (t *Tools) set(tool string, pct int) {
	t.mu.Lock()
	t.status.Tool, t.status.Percent = tool, pct
	t.mu.Unlock()
}

type progressReader struct {
	r          io.Reader
	total, n   int64
	t          *Tools
	tool       string
	lastPct    int
	lastLogged int
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.total > 0 {
		pct := int(p.n * 100 / p.total)
		if pct != p.lastPct {
			p.lastPct = pct
			p.t.set(p.tool, pct)
			if pct/10 != p.lastLogged/10 {
				p.lastLogged = pct
				log.Printf("downloading %s: %d%%", p.tool, pct)
			}
		}
	}
	return n, err
}

func (t *Tools) fetch(tool, url, dest string) error {
	log.Printf("downloading %s", tool)
	t.set(tool, 0)
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, &progressReader{r: resp.Body, total: resp.ContentLength, t: t, tool: tool})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dest)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// lookTool finds a program on PATH, then in the usual install folders: a launcher or a GUI session often has a
// shorter PATH than a terminal (no Homebrew, no ~/.local/bin).
func lookTool(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/snap/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".deno", "bin"))
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

func (t *Tools) Setup() error {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return err
	}
	for _, step := range []struct {
		name string
		fn   func() error
	}{{"yt-dlp", t.ensureYtDlp}, {"deno", t.ensureDeno}, {"ffmpeg", t.ensureFfmpeg}} {
		if err := step.fn(); err != nil {
			err = fmt.Errorf("%s: %w", step.name, err)
			t.mu.Lock()
			t.status.Error = err.Error()
			t.mu.Unlock()
			return err
		}
	}
	t.mu.Lock()
	t.status = Status{Ready: true, Percent: 100}
	t.mu.Unlock()
	log.Printf("tools ready: yt-dlp=%s deno=%s ffmpeg=%s", t.YtDlp, t.Deno, t.Ffmpeg)
	return nil
}

// yt-dlp is always the app's own copy: distro/brew packages go stale and break against YouTube.
func (t *Tools) ensureYtDlp() error {
	asset := map[string]string{
		"darwin/arm64": "yt-dlp_macos", "darwin/amd64": "yt-dlp_macos",
		"linux/amd64": "yt-dlp_linux", "linux/arm64": "yt-dlp_linux_aarch64",
	}[runtime.GOOS+"/"+runtime.GOARCH]
	if asset == "" {
		return errors.New("unsupported platform")
	}
	p := filepath.Join(t.dir, "yt-dlp")
	t.YtDlp = p
	if !exists(p) {
		if err := t.fetch("yt-dlp", "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"+asset, p); err != nil {
			return err
		}
		return os.Chmod(p, 0o755)
	}
	if fi, _ := os.Stat(p); time.Since(fi.ModTime()) > 24*time.Hour {
		log.Printf("checking for a newer yt-dlp")
		if out, err := exec.Command(p, "-U").CombinedOutput(); err != nil {
			log.Printf("yt-dlp -U failed (continuing): %v: %s", err, out)
		}
		now := time.Now()
		os.Chtimes(p, now, now)
	}
	return nil
}

func (t *Tools) ensureDeno() error {
	if p, ok := lookTool("deno"); ok {
		t.Deno = p
		return nil
	}
	asset := map[string]string{
		"darwin/arm64": "deno-aarch64-apple-darwin.zip", "darwin/amd64": "deno-x86_64-apple-darwin.zip",
		"linux/amd64": "deno-x86_64-unknown-linux-gnu.zip", "linux/arm64": "deno-aarch64-unknown-linux-gnu.zip",
	}[runtime.GOOS+"/"+runtime.GOARCH]
	p := filepath.Join(t.dir, "deno")
	t.Deno = p
	if exists(p) {
		return nil
	}
	if asset == "" {
		t.Deno = ""
		return nil
	}
	zp := p + ".zip"
	if err := t.fetch("deno", "https://github.com/denoland/deno/releases/latest/download/"+asset, zp); err != nil {
		return err
	}
	defer os.Remove(zp)
	zr, err := zip.OpenReader(zp)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "deno" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, rc)
		return err
	}
	return errors.New("deno binary not found in archive")
}

func (t *Tools) ensureFfmpeg() error {
	if p, ok := lookTool("ffmpeg"); ok {
		t.Ffmpeg = p
		return nil
	}
	p := filepath.Join(t.dir, "ffmpeg")
	t.Ffmpeg = p
	if exists(p) {
		return nil
	}
	asset := map[string]string{
		"linux/amd64": "ffmpeg-master-latest-linux64-gpl.tar.xz", "linux/arm64": "ffmpeg-master-latest-linuxarm64-gpl.tar.xz",
	}[runtime.GOOS+"/"+runtime.GOARCH]
	if asset == "" {
		return errors.New("ffmpeg not found; install it (e.g. brew install ffmpeg)")
	}
	tp := p + ".tar.xz"
	if err := t.fetch("ffmpeg", "https://github.com/BtbN/FFmpeg-Builds/releases/latest/download/"+asset, tp); err != nil {
		return err
	}
	defer os.Remove(tp)
	out, err := exec.Command("tar", "-xJf", tp, "-C", t.dir, "--strip-components=2", "--wildcards", "*/bin/ffmpeg", "*/bin/ffprobe").CombinedOutput()
	if err != nil {
		return fmt.Errorf("tar: %v: %s", err, out)
	}
	return nil
}
