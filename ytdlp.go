package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type Entry struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Channel  string `json:"channel"`
	Duration int    `json:"duration"`
}

type rawEntry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
	Channel  string  `json:"channel"`
	Uploader string  `json:"uploader"`
}

type rawList struct {
	rawEntry
	Type    string     `json:"_type"`
	Entries []rawEntry `json:"entries"`
}

var (
	idRe      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	channelRe = regexp.MustCompile(`youtube\.com/(@[^/?]+|channel/[^/?]+|c/[^/?]+|user/[^/?]+)/?$`)
)

// Browsers other than Safari cannot decode the AC-3 / E-AC-3 surround tracks YouTube offers for some videos
// (they also come as m4a), so those are the last resort.
const audioFmt = "ba[acodec^=mp4a]/ba[acodec=opus]/ba[acodec!^=ac-3][acodec!^=ec-3]/ba"

func videoFmt(height int) string {
	h := strconv.Itoa(height)
	return "bv*[height<=" + h + "][vcodec^=avc1]/bv*[height<=" + h + "]"
}

func ytURL(id string) string { return "https://www.youtube.com/watch?v=" + id }

func (t *Tools) args(extra ...string) []string {
	a := []string{"--no-warnings", "--ffmpeg-location", filepath.Dir(t.Ffmpeg)}
	if t.Deno != "" {
		a = append(a, "--js-runtimes", "deno:"+t.Deno)
	}
	return append(a, extra...)
}

func (t *Tools) run(ctx context.Context, extra ...string) ([]byte, error) {
	if !t.Ready() {
		return nil, errors.New("tools are still being set up")
	}
	out, err := exec.CommandContext(ctx, t.YtDlp, t.args(extra...)...).Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil, fmt.Errorf("yt-dlp: %s", strings.TrimSpace(string(ee.Stderr)))
	}
	return out, err
}

func entries(out []byte) ([]Entry, error) {
	var l rawList
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, err
	}
	raws := l.Entries
	if l.Type != "playlist" {
		raws = []rawEntry{l.rawEntry}
	}
	res := []Entry{}
	for _, r := range raws {
		d := int(r.Duration)
		if !idRe.MatchString(r.ID) || r.Title == "" || strings.HasPrefix(r.Title, "[") || (d > 0 && d <= 60) {
			continue
		}
		ch := r.Channel
		if ch == "" {
			ch = r.Uploader
		}
		res = append(res, Entry{ID: r.ID, Title: r.Title, Channel: ch, Duration: d})
	}
	return res, nil
}

func (t *Tools) Search(ctx context.Context, q string) ([]Entry, error) {
	out, err := t.run(ctx, "--flat-playlist", "-J", "--", "ytsearch25:"+q)
	if err != nil {
		return nil, err
	}
	return entries(out)
}

// Resolve expands a video, playlist or channel URL into videos (shorts dropped).
func (t *Tools) Resolve(ctx context.Context, target string) ([]Entry, error) {
	if channelRe.MatchString(target) {
		target = strings.TrimSuffix(target, "/") + "/videos"
	}
	out, err := t.run(ctx, "--flat-playlist", "-J", "--", target)
	if err != nil {
		return nil, err
	}
	return entries(out)
}

// Stream pulls video and audio through yt-dlp into pipes and remuxes them with ffmpeg into a
// fragmented mp4 at out. The file is playable while it is still being written.
func (t *Tools) Stream(ctx context.Context, id, out string, height int) error {
	if !idRe.MatchString(id) {
		return errors.New("bad video id")
	}
	if !t.Ready() {
		return errors.New("tools are still being set up")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	vr, vw, err := os.Pipe()
	if err != nil {
		return err
	}
	ar, aw, err := os.Pipe()
	if err != nil {
		return err
	}
	var logs bytes.Buffer
	var logMu sync.Mutex
	w := lockedWriter{&logs, &logMu}

	ytdlp := func(f string, dst *os.File) *exec.Cmd {
		c := exec.CommandContext(ctx, t.YtDlp, t.args("-f", f, "--no-playlist", "--no-progress", "-o", "-", "--", ytURL(id))...)
		c.Stdout, c.Stderr = dst, w
		return c
	}
	ff := exec.CommandContext(ctx, t.Ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-i", "pipe:3", "-i", "pipe:4", "-map", "0:v:0", "-map", "1:a:0", "-c", "copy",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", out)
	ff.ExtraFiles = []*os.File{vr, ar}
	ff.Stderr = w

	cmds := []*exec.Cmd{ytdlp(videoFmt(height), vw), ytdlp(audioFmt, aw), ff}
	for _, c := range cmds {
		if err := c.Start(); err != nil {
			cancel()
			return err
		}
	}
	for _, f := range []*os.File{vr, ar, vw, aw} {
		f.Close()
	}

	errs := make(chan error, len(cmds))
	for _, c := range cmds {
		go func(c *exec.Cmd) {
			err := c.Wait()
			if err != nil {
				cancel()
			}
			errs <- err
		}(c)
	}
	var first error
	for range cmds {
		if err := <-errs; err != nil && first == nil {
			first = err
		}
	}
	if first != nil {
		if ctx.Err() != nil && strings.TrimSpace(logs.String()) == "" {
			return ctx.Err()
		}
		logMu.Lock()
		defer logMu.Unlock()
		return fmt.Errorf("stream failed: %v: %s", first, strings.TrimSpace(logs.String()))
	}
	return nil
}

type lockedWriter struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() < 8192 {
		l.b.Write(p)
	}
	return len(p), nil
}
