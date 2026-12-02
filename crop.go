package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// Crop is the real picture rectangle inside a video that has black bars baked into its frames.
type Crop struct {
	IW int `json:"iw"`
	IH int `json:"ih"`
	W  int `json:"w"`
	H  int `json:"h"`
	X  int `json:"x"`
	Y  int `json:"y"`
}

var cropRe = regexp.MustCompile(`crop=(\d+):(\d+):(\d+):(\d+)`)

func (t *Tools) probe(path string) (w, h int, dur float64, err error) {
	out, err := exec.Command(filepath.Join(filepath.Dir(t.Ffmpeg), "ffprobe"), "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:format=duration", "-of", "json", path).Output()
	if err != nil {
		return
	}
	var p struct {
		Streams []struct{ Width, Height int }
		Format  struct{ Duration string }
	}
	if err = json.Unmarshal(out, &p); err != nil {
		return
	}
	if len(p.Streams) == 0 {
		err = fmt.Errorf("no video stream")
		return
	}
	dur, _ = strconv.ParseFloat(p.Format.Duration, 64)
	return p.Streams[0].Width, p.Streams[0].Height, dur, nil
}

// DetectCrop samples a few short spans and takes the union of their detected picture areas,
// so dark scenes can't cut into the image. Marginal or implausible results mean "no crop".
func (t *Tools) DetectCrop(path string) (Crop, error) {
	_, _, dur, err := t.probe(path)
	if err != nil {
		return Crop{}, err
	}
	offs := []float64{0}
	if dur >= 10 {
		offs = []float64{dur * 0.15, dur * 0.4, dur * 0.65, dur * 0.85}
	}
	return t.detectCrop(path, offs)
}

// DetectCropLive works on a file that is still being written: only the first seconds exist.
func (t *Tools) DetectCropLive(path string) (Crop, error) {
	return t.detectCrop(path, []float64{1, 4, 7})
}

// detectCrop tries strict black first. Only when that finds no bars does it accept dim ones (old or recompressed
// video whose bars reach luma ~31); the loose limit alone would cut into dark scenes.
func (t *Tools) detectCrop(path string, offsets []float64) (Crop, error) {
	var c Crop
	for _, limit := range []int{24, 40} {
		var err error
		if c, err = t.detectCropAt(path, offsets, limit); err != nil || c.W != c.IW || c.H != c.IH {
			return c, err
		}
	}
	return c, nil
}

func (t *Tools) detectCropAt(path string, offsets []float64, limit int) (Crop, error) {
	iw, ih, _, err := t.probe(path)
	if err != nil {
		return Crop{}, err
	}
	full := Crop{IW: iw, IH: ih, W: iw, H: ih}
	left, top, right, bottom := iw, ih, 0, 0
	for _, ss := range offsets {
		out, _ := exec.Command(t.Ffmpeg, "-hide_banner", "-ss", fmt.Sprintf("%.2f", ss), "-i", path, "-t", "2",
			"-vf", fmt.Sprintf("cropdetect=limit=%d:round=2:reset=0", limit), "-an", "-f", "null", "-").CombinedOutput()
		m := cropRe.FindAllSubmatch(out, -1)
		if len(m) == 0 {
			continue
		}
		last := m[len(m)-1]
		n := func(i int) int { v, _ := strconv.Atoi(string(last[i])); return v }
		w, h, x, y := n(1), n(2), n(3), n(4)
		left, top = min(left, x), min(top, y)
		right, bottom = max(right, x+w), max(bottom, y+h)
	}
	if right <= left || bottom <= top {
		return full, nil
	}
	c := Crop{IW: iw, IH: ih, X: left, Y: top, W: right - left, H: bottom - top}
	if c.W*100 > iw*92 && c.H*100 > ih*92 { // under ~8% of border: not worth zooming
		return full, nil
	}
	if c.W*c.H*4 < iw*ih { // under 25% of the frame: probably a dark video, not borders
		return full, nil
	}
	return c, nil
}

func (c *Cache) cropPath(id string) string { return filepath.Join(c.dir, id+".crop") }

// Crop returns the stored crop for a cached video, detecting and storing it on first use.
func (c *Cache) Crop(id string) Crop {
	var cr Crop
	if b, err := os.ReadFile(c.cropPath(id)); err == nil && json.Unmarshal(b, &cr) == nil {
		return cr
	}
	cr, err := c.tools.DetectCrop(c.Path(id))
	if err != nil {
		return Crop{}
	}
	if b, err := json.Marshal(cr); err == nil {
		os.WriteFile(c.cropPath(id), b, 0o644)
	}
	return cr
}

// LiveCrop waits until enough of a still-downloading video exists, then detects the crop from its first seconds.
func (c *Cache) LiveCrop(ctx context.Context, j *job) (Crop, bool) {
	deadline := time.After(30 * time.Second)
	for {
		fi, err := os.Stat(j.live)
		enough := err == nil && fi.Size() >= 6<<20
		select {
		case <-j.done:
			return Crop{}, false
		default:
		}
		if enough {
			cr, err := c.tools.DetectCropLive(j.live)
			return cr, err == nil
		}
		select {
		case <-ctx.Done():
			return Crop{}, false
		case <-deadline:
			return Crop{}, false
		case <-time.After(150 * time.Millisecond):
		}
	}
}
