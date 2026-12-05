package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

// A black bar is dark in every frame, while the picture is bright in many. So a row or column belongs to the picture
// when enough frames, spread over the file, light it up. A few full-frame title or end cards must not count.
const (
	barLimit    = 36 // mean luma on the 16..235 scale: bars sit at 16, old transfers have dim bars up to ~31
	cropSamples = 40
)

// DetectCrop works on a finished file and on one that is still being written: it samples all the data there is.
func (t *Tools) DetectCrop(path string) (Crop, error) {
	iw, ih, dur, err := t.probe(path)
	if err != nil {
		return Crop{}, err
	}
	rows, cols, n := t.litFrames(path, iw, ih, dur, true)
	if n < cropSamples/2 { // a short span holds too few keyframes
		rows, cols, n = t.litFrames(path, iw, ih, dur, false)
	}
	if n == 0 {
		return Crop{}, fmt.Errorf("no frames decoded")
	}
	return pictureArea(iw, ih, rows, cols, n), nil
}

// litFrames decodes up to cropSamples frames spread over the middle 90% of dur (title and end cards sit at the
// ends) and counts, per row and per column, the frames in which its mean luma reaches barLimit.
func (t *Tools) litFrames(path string, iw, ih int, dur float64, keyOnly bool) (rows, cols []int, n int) {
	sel := fmt.Sprintf("select='between(t\\,%.3f\\,%.3f)*(isnan(prev_selected_t)+gte(t-prev_selected_t\\,%.3f))'",
		dur*0.05, dur*0.95, dur*0.9/cropSamples)
	for _, sync := range [][]string{{"-fps_mode", "passthrough"}, {"-vsync", "0"}} { // -fps_mode needs ffmpeg 5.1
		args := []string{"-hide_banner", "-v", "error"}
		if keyOnly {
			args = append(args, "-skip_frame", "nokey")
		}
		args = append(args, "-i", path, "-an", "-sn", "-dn", "-vf", sel+",format=yuv420p,extractplanes=y")
		args = append(append(args, sync...), "-f", "rawvideo", "-")
		var stderr bytes.Buffer
		rows, cols, n = readLit(exec.Command(t.Ffmpeg, args...), &stderr, iw, ih)
		if n > 0 || !bytes.Contains(stderr.Bytes(), []byte("Unrecognized option")) {
			return rows, cols, n
		}
	}
	return rows, cols, n
}

// readLit ignores ffmpeg's exit status: on a growing file the last fragment is cut short and fails to decode.
func readLit(cmd *exec.Cmd, stderr *bytes.Buffer, iw, ih int) (rows, cols []int, n int) {
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, nil, 0
	}
	defer cmd.Wait()
	r := bufio.NewReaderSize(out, 1<<20)
	frame := make([]byte, iw*ih)
	rows, cols = make([]int, ih), make([]int, iw)
	colSum := make([]int, iw)
	for ; ; n++ {
		if _, err := io.ReadFull(r, frame); err != nil {
			io.Copy(io.Discard, r)
			return rows, cols, n
		}
		clear(colSum)
		for y := range ih {
			s := 0
			for x, v := range frame[y*iw : (y+1)*iw] {
				s += int(v)
				colSum[x] += int(v)
			}
			if s >= barLimit*iw {
				rows[y]++
			}
		}
		for x, s := range colSum {
			if s >= barLimit*ih {
				cols[x]++
			}
		}
	}
}

// pictureArea trims the edge rows and columns that too few of the n frames light up.
func pictureArea(iw, ih int, rows, cols []int, n int) Crop {
	full := Crop{IW: iw, IH: ih, W: iw, H: ih}
	need := max(2, n/10)
	span := func(lit []int) (lo, hi int) {
		lo, hi = 0, len(lit)
		for lo < hi && lit[lo] < need {
			lo++
		}
		for hi > lo && lit[hi-1] < need {
			hi--
		}
		return (lo + 1) &^ 1, hi &^ 1
	}
	x0, x1 := span(cols)
	y0, y1 := span(rows)
	c := Crop{IW: iw, IH: ih, X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	if c.W*100 > iw*92 && c.H*100 > ih*92 { // under ~8% of border: not worth zooming
		return full
	}
	if c.W <= 0 || c.H <= 0 || c.W*c.H*4 < iw*ih { // almost nothing lights up: a dark video, not bars
		return full
	}
	return c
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

// LiveCrop waits until enough of a still-downloading video exists, then detects the crop from all of it.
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
			cr, err := c.tools.DetectCrop(j.live)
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
