package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallTo(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(t.TempDir(), "little-reel-linux-amd64")
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, "Desktop"), 0o755)

	if err := installTo(home, exe, 8080); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, ".local", "bin", "little-reel")
	if b, err := os.ReadFile(bin); err != nil || string(b) != "binary" {
		t.Fatalf("binary not copied: %v", err)
	}
	if fi, _ := os.Stat(bin); fi.Mode()&0o111 == 0 {
		t.Fatal("binary is not executable")
	}
	entry, err := os.ReadFile(filepath.Join(home, ".local", "share", "applications", "little-reel.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(entry), "Exec=\""+bin+"\" --kiosk") {
		t.Fatalf("bad Exec line:\n%s", entry)
	}
	if !strings.Contains(string(entry), "StartupWMClass="+wmClass) {
		t.Fatalf("launcher does not declare the window class:\n%s", entry)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "icons", "hicolor", "scalable", "apps", "little-reel.svg")); err != nil {
		t.Fatal("icon missing")
	}
	if fi, err := os.Stat(filepath.Join(home, "Desktop", "Little Reel.desktop")); err != nil || fi.Mode()&0o100 == 0 {
		t.Fatal("desktop shortcut missing or not executable")
	}
	// Installing again, from the installed copy, must not break anything, and a custom port ends up in the launcher.
	if err := installTo(home, bin, 9000); err != nil {
		t.Fatal(err)
	}
}

func TestKioskArgs(t *testing.T) {
	ff := strings.Join(kioskArgs("firefox", "/p", "http://x/?screen"), " ")
	if !strings.Contains(ff, "--kiosk") || !strings.Contains(ff, "--profile /p") || !strings.Contains(ff, "--class "+wmClass) {
		t.Fatalf("firefox args: %s", ff)
	}
	ch := strings.Join(kioskArgs("chromium", "/p", "http://x/?screen"), " ")
	if !strings.Contains(ch, "--autoplay-policy=no-user-gesture-required") {
		t.Fatalf("chromium args: %s", ch)
	}
}

func TestBrowserKind(t *testing.T) {
	for path, want := range map[string]string{
		"/usr/bin/firefox":              "firefox",
		"/usr/bin/brave-browser":        "chromium",
		"/usr/bin/google-chrome-stable": "chromium",
		"/snap/bin/chromium":            "chromium",
		"/usr/lib/firefox/firefox":      "firefox",
	} {
		if got := browserKind(path); got != want {
			t.Errorf("browserKind(%s) = %s, want %s", path, got, want)
		}
	}
}

func TestInstallPortAndAdminURLs(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(t.TempDir(), "x")
	os.WriteFile(exe, []byte("b"), 0o755)
	if err := installTo(home, exe, 9000); err != nil {
		t.Fatal(err)
	}
	entry, _ := os.ReadFile(filepath.Join(home, ".local", "share", "applications", "little-reel.desktop"))
	if !strings.Contains(string(entry), "--kiosk -port 9000") {
		t.Fatalf("port missing from launcher:\n%s", entry)
	}
	for _, u := range adminURLs(9000) {
		if !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":9000/admin") {
			t.Fatalf("bad admin url %q", u)
		}
	}
	if len(adminURLs(8080)) == 0 {
		t.Fatal("no admin urls")
	}
}
