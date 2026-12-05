package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// Loudness normalization: every video is brought to targetLUFS by a gain the TV applies while playing.
// A boost never pushes the true peak above peakCeiling, so a quiet video with sharp peaks stays a bit quieter
// instead of clipping. A cut only goes to the target: a source that already peaks high is not quietened for it.
const (
	targetLUFS  = -18.0
	peakCeiling = -1.0
	maxBoost    = 20.0
	maxCut      = -20.0
	// YouTube gives loudness but not the peak. Its peak-to-loudness ratio is assumed this high: the most
	// that real kids' songs showed was 19.5 dB.
	assumedPLR = 20.0
)

// Loudness is what the TV needs for one video. Gain is 0 when the loudness is not known.
type Loudness struct {
	LUFS   float64 `json:"lufs"`
	Peak   float64 `json:"peak"`
	Gain   float64 `json:"gain"`
	Source string  `json:"source"` // "file": measured on the downloaded file, "youtube": YouTube's figure
}

func gainFor(lufs, peak float64) float64 {
	g := targetLUFS - lufs
	if g > 0 {
		g = min(g, max(0, peakCeiling-peak), maxBoost)
	}
	return math.Round(max(g, maxCut)*100) / 100
}

func measured(lufs, peak float64) Loudness {
	return Loudness{LUFS: lufs, Peak: peak, Gain: gainFor(lufs, peak), Source: "file"}
}

var (
	ebuIRe    = regexp.MustCompile(`(?m)^\s*I:\s+(-?[\d.]+|-inf) LUFS`)
	ebuPeakRe = regexp.MustCompile(`(?m)^\s*Peak:\s+(-?[\d.]+|-inf) dBFS`)
	ytLoudRe  = regexp.MustCompile(`"perceptualLoudnessDb":(-?[\d.]+)`)
)

func parseEbur128(out []byte) (lufs, peak float64, err error) {
	mi, mp := ebuIRe.FindAllSubmatch(out, -1), ebuPeakRe.FindAllSubmatch(out, -1)
	if len(mi) == 0 || len(mp) == 0 {
		return 0, 0, fmt.Errorf("no ebur128 summary")
	}
	lufs, err1 := strconv.ParseFloat(string(mi[len(mi)-1][1]), 64)
	peak, err2 := strconv.ParseFloat(string(mp[len(mp)-1][1]), 64)
	if err1 != nil || err2 != nil || math.IsInf(lufs, 0) || lufs < -70 {
		return 0, 0, fmt.Errorf("silent or unreadable audio")
	}
	return lufs, peak, nil
}

// MeasureLoudness gives the integrated loudness (LUFS) and true peak (dBTP) of a file's audio, per EBU R128.
func (t *Tools) MeasureLoudness(ctx context.Context, path string) (lufs, peak float64, err error) {
	out, err := exec.CommandContext(ctx, t.Ffmpeg, "-hide_banner", "-nostats", "-i", path, "-vn",
		"-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-").CombinedOutput()
	if err != nil {
		return 0, 0, fmt.Errorf("ffmpeg: %v", err)
	}
	return parseEbur128(out)
}

func (c *Cache) loudPath(id string) string { return filepath.Join(c.dir, id+".loud") }

var (
	loudMu   sync.Mutex
	loudBusy = map[string]chan struct{}{}
	loudSem  = make(chan struct{}, 1) // a 3-hour compilation takes a minute of CPU: one at a time
	ytLoud   sync.Map                 // id -> float64
)

func (c *Cache) storedLoudness(id string) (Loudness, bool) {
	var l Loudness
	b, err := os.ReadFile(c.loudPath(id))
	if err != nil || json.Unmarshal(b, &l) != nil {
		return Loudness{}, false
	}
	return measured(l.LUFS, l.Peak), true // the gain follows the current target, not the stored one
}

// MeasureLoudness measures a cached video once and stores the result next to it. The returned channel
// closes when the measurement is done; calls for a video already being measured share it.
func (c *Cache) MeasureLoudness(id string) <-chan struct{} {
	loudMu.Lock()
	defer loudMu.Unlock()
	if ch, ok := loudBusy[id]; ok {
		return ch
	}
	ch := make(chan struct{})
	loudBusy[id] = ch
	go func() {
		defer func() {
			loudMu.Lock()
			delete(loudBusy, id)
			loudMu.Unlock()
			close(ch)
		}()
		if _, ok := c.storedLoudness(id); ok {
			return
		}
		loudSem <- struct{}{}
		defer func() { <-loudSem }()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		lufs, peak, err := c.tools.MeasureLoudness(ctx, c.Path(id))
		if err != nil {
			return
		}
		if b, err := json.Marshal(Loudness{LUFS: lufs, Peak: peak}); err == nil {
			os.WriteFile(c.loudPath(id), b, 0o644)
		}
	}()
	return ch
}

// Loudness returns the measured loudness of a cached video. A video that is not measured yet (still downloading,
// or cached before measuring existed) gets YouTube's own figure, which matched our measurement within 0.1 dB
// on every video tried. Without either, the gain is 0: the video plays as it is.
func (c *Cache) Loudness(ctx context.Context, id string) Loudness {
	if l, ok := c.storedLoudness(id); ok {
		return l
	}
	var done <-chan struct{}
	if exists(c.Path(id)) {
		done = c.MeasureLoudness(id)
	}
	if lufs, ok := youtubeLoudness(ctx, id); ok {
		return Loudness{LUFS: lufs, Peak: lufs + assumedPLR, Gain: gainFor(lufs, lufs+assumedPLR), Source: "youtube"}
	}
	if done != nil {
		select {
		case <-done:
			if l, ok := c.storedLoudness(id); ok {
				return l
			}
		case <-ctx.Done():
		case <-time.After(20 * time.Second):
		}
	}
	return Loudness{}
}

// youtubeLoudness reads perceptualLoudnessDb from the watch page: the integrated loudness YouTube itself
// normalizes with. yt-dlp does not expose it.
func youtubeLoudness(ctx context.Context, id string) (float64, bool) {
	if v, ok := ytLoud.Load(id); ok {
		return v.(float64), true
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", ytURL(id), nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	req.Header.Set("Accept-Language", "en")
	req.Header.Set("Cookie", "SOCS=CAI") // skips the EU consent page
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	m := ytLoudRe.FindSubmatch(body)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil || v < -70 || v > 10 {
		return 0, false
	}
	ytLoud.Store(id, v)
	return v, true
}

func (s *Server) loudness(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("vid")
	if !idRe.MatchString(id) {
		fail(w, 400, fmt.Errorf("bad id"))
		return
	}
	writeJSON(w, 200, s.cache.Loudness(r.Context(), id))
}
