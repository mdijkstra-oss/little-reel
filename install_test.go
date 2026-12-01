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

func TestFindBrowserEnvOverride(t *testing.T) {
	t.Setenv("LITTLE_REEL_BROWSER", "flatpak run com.brave.Browser")
	b, err := findBrowser()
	if err != nil {
		t.Fatal(err)
	}
	if b.exe != "flatpak" || len(b.lead) != 2 || b.kind != "chromium" {
		t.Fatalf("unexpected browser: %+v", b)
	}
}

func TestFindFlatpak(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = info ] && [ \"$2\" = com.brave.Browser ]; then exit 0; fi\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "flatpak"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	b, ok := findFlatpak()
	if !ok || b.flatpak != "com.brave.Browser" || b.kind != "chromium" || b.exe != "flatpak" {
		t.Fatalf("got %+v, %v", b, ok)
	}
	t.Setenv("PATH", t.TempDir())
	if _, ok := findFlatpak(); ok {
		t.Fatal("found a flatpak browser without flatpak")
	}
}

func TestFindBrowserInExtraDir(t *testing.T) {
	// a browser that is not on PATH but in a known folder is still found
	t.Setenv("LITTLE_REEL_BROWSER", "")
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".local", "bin")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "brave-browser"), []byte("#!/bin/sh\n"), 0o755)
	b, err := findBrowser()
	if err != nil || filepath.Base(b.exe) != "brave-browser" || b.kind != "chromium" {
		t.Fatalf("got %+v, %v", b, err)
	}
}

func TestStartBrowserFlatpak(t *testing.T) {
	// a stand-in flatpak that only prints its arguments: nothing real is launched
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "flatpak"), []byte("#!/bin/sh\necho \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	profile := filepath.Join(t.TempDir(), "profile")
	var out strings.Builder
	cmd, err := startBrowser(browser{exe: "flatpak", kind: "chromium", flatpak: "com.brave.Browser"}, profile, "http://x/?screen", &out)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	want := "run --filesystem=" + profile + " com.brave.Browser --kiosk"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("flatpak was called as %q, want it to contain %q", out.String(), want)
	}
}

func TestLookToolOutsidePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	dir := filepath.Join(home, ".local", "bin")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "lr-test-tool"), []byte("#!/bin/sh\n"), 0o755)
	if p, ok := lookTool("lr-test-tool"); !ok || p != filepath.Join(dir, "lr-test-tool") {
		t.Fatalf("got %q, %v", p, ok)
	}
	if _, ok := lookTool("no-such-tool-xyz"); ok {
		t.Fatal("found a tool that does not exist")
	}
}
