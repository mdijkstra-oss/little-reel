package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func lit(size int, n int, ranges ...[2]int) []int {
	v := make([]int, size)
	for _, r := range ranges {
		for i := r[0]; i < r[1]; i++ {
			v[i] = n
		}
	}
	return v
}

func TestPictureArea(t *testing.T) {
	full := Crop{IW: 640, IH: 480, W: 640, H: 480}
	for _, c := range []struct {
		name       string
		rows, cols []int
		want       Crop
	}{
		{"letterbox", lit(480, 30, [2]int{60, 420}), lit(640, 30, [2]int{0, 640}), Crop{IW: 640, IH: 480, W: 640, H: 360, Y: 60}},
		{"odd edges round inward", lit(480, 30, [2]int{59, 421}), lit(640, 30, [2]int{0, 640}), Crop{IW: 640, IH: 480, W: 640, H: 360, Y: 60}},
		{"dark edge lit by a few scenes", lit(480, 5, [2]int{0, 480}), lit(640, 30, [2]int{0, 640}), full},
		{"title card lights the bars once", func() []int {
			r := lit(480, 1, [2]int{0, 480})
			copy(r[60:420], lit(360, 30, [2]int{0, 360}))
			return r
		}(),
			lit(640, 30, [2]int{0, 640}), Crop{IW: 640, IH: 480, W: 640, H: 360, Y: 60}},
		{"thin side bars", lit(480, 30, [2]int{0, 480}), lit(640, 30, [2]int{8, 632}), full},
		{"dark video", lit(480, 0), lit(640, 0), full},
	} {
		if got := pictureArea(640, 480, c.rows, c.cols, 40); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The picture is dark in most frames, as in the Cinderella clip whose top got cut. The live case reads a prefix of a
// fragmented mp4, as the TV does while the download runs.
func TestDetectCrop(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "v.mp4")
	src := "testsrc2=size=640x360:rate=25:duration=30,eq=brightness='if(lt(mod(t,10),2),0,-0.6)':eval=frame,pad=640:480:0:60:black"
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", src, "-g", "25", "-pix_fmt", "yuv420p",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof", p).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "live.mp4")
	if err := os.WriteFile(prefix, b[:len(b)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	want := Crop{IW: 640, IH: 480, W: 640, H: 360, Y: 60}
	for _, f := range []string{p, prefix} {
		got, err := (&Tools{Ffmpeg: ff}).DetectCrop(f)
		if err != nil || got != want {
			t.Errorf("%s: got %+v %v, want %+v", filepath.Base(f), got, err, want)
		}
	}
}
