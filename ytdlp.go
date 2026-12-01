package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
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

const format = "bv*[height<=720][vcodec^=avc1]+ba[ext=m4a]/b[height<=720][ext=mp4]/b[height<=720]"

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
		if !idRe.MatchString(r.ID) || strings.HasPrefix(r.Title, "[") || (d > 0 && d <= 60) {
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

func (t *Tools) Download(ctx context.Context, id, dir, tmp string) error {
	if !idRe.MatchString(id) {
		return errors.New("bad video id")
	}
	_, err := t.run(ctx, "--no-playlist", "-f", format, "--merge-output-format", "mp4",
		"-P", "home:"+dir, "-P", "temp:"+tmp, "-o", id+".%(ext)s", "--", ytURL(id))
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, id+".mp4")); err != nil {
		return errors.New("download finished but file is missing")
	}
	return nil
}
