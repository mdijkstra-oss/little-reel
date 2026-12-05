package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGainFor(t *testing.T) {
	for _, c := range []struct{ lufs, peak, want float64 }{
		{-18, -5, 0},
		{-18, 0.3, 0},        // already peaks high: no extra cut
		{-21, 0.5, 0},        // quiet but no headroom: no boost
		{-11.3, 0.3, -6.7},   // loud: cut to target
		{-24.3, -4.8, 3.8},   // quiet, but the peak limits the boost
		{-36.2, -20, 18.2},   // very quiet, room to boost
		{-60, -40, maxBoost}, // near silence: boost is capped
	} {
		got := gainFor(c.lufs, c.peak)
		if got != c.want {
			t.Errorf("gainFor(%v, %v) = %v, want %v", c.lufs, c.peak, got, c.want)
		}
		if got > 0 && c.peak+got > peakCeiling+0.001 {
			t.Errorf("gainFor(%v, %v) = %v pushes the peak over the ceiling", c.lufs, c.peak, got)
		}
	}
}

func TestParseEbur128(t *testing.T) {
	out := []byte("[Parsed_ebur128_0 @ 0x1] Summary:\n\n  Integrated loudness:\n    I:         -23.0 LUFS\n" +
		"    Threshold: -33.5 LUFS\n\n  True peak:\n    Peak:       -6.9 dBFS\n")
	lufs, peak, err := parseEbur128(out)
	if err != nil || lufs != -23 || peak != -6.9 {
		t.Fatalf("got %v %v %v", lufs, peak, err)
	}
	if _, _, err := parseEbur128([]byte("    I:         -inf LUFS\n    Peak:       -inf dBFS\n")); err == nil {
		t.Fatal("silence must not give a loudness")
	}
}

func TestMeasureLoudness(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	p := filepath.Join(t.TempDir(), "tone.m4a")
	// lavfi's sine is at 1/8 of full scale (-18 dBFS). A 1 kHz mono sine measures about 3 LU below its peak.
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=1000:duration=5",
		"-af", "volume=-20dB", "-c:a", "aac", "-b:a", "192k", p).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	lufs, peak, err := (&Tools{Ffmpeg: ff}).MeasureLoudness(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if lufs < -42 || lufs > -40 || peak < -39 || peak > -37 {
		t.Fatalf("lufs %v peak %v, want about -41 and -38", lufs, peak)
	}
}
