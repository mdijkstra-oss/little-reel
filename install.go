package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

//go:embed icon.svg
var iconSVG []byte

// installLauncher puts the app where a Linux desktop can find it: the binary in ~/.local/bin, the icon, a menu entry
// and (if there is a Desktop folder) a desktop shortcut. All of it launches `little-reel --kiosk`.
func installLauncher(dataDir string) error {
	if runtime.GOOS != "linux" {
		return errors.New("--install only works on Linux (it writes a desktop launcher)")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := installTo(home, exe); err != nil {
		return err
	}
	fmt.Println("Launcher installed. Now downloading the tools it needs (yt-dlp, and ffmpeg and deno if missing)...")
	tools := &Tools{dir: filepath.Join(dataDir, "bin")}
	if err := tools.Setup(); err != nil {
		return fmt.Errorf("the launcher is installed, but downloading the tools failed: %w", err)
	}
	fmt.Println("Done. Open \"Little Reel\" from the application menu or the desktop.")
	return nil
}

func installTo(home, exe string) error {
	bin := filepath.Join(home, ".local", "bin", "little-reel")
	icon := filepath.Join(home, ".local", "share", "icons", "hicolor", "scalable", "apps", "little-reel.svg")
	apps := filepath.Join(home, ".local", "share", "applications")
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Little Reel
Comment=Curated videos for little ones
Exec="%s" --kiosk
Icon=little-reel
Terminal=false
Categories=AudioVideo;Video;
StartupNotify=false
StartupWMClass=%s
`, bin, wmClass)

	if err := copyExecutable(exe, bin); err != nil {
		return err
	}
	if err := writeFile(icon, iconSVG, 0o644); err != nil {
		return err
	}
	desktopFile := filepath.Join(apps, "little-reel.desktop")
	if err := writeFile(desktopFile, []byte(entry), 0o644); err != nil {
		return err
	}
	if fi, err := os.Stat(filepath.Join(home, "Desktop")); err == nil && fi.IsDir() {
		shortcut := filepath.Join(home, "Desktop", "Little Reel.desktop")
		if err := writeFile(shortcut, []byte(entry), 0o755); err != nil {
			return err
		}
		exec.Command("gio", "set", shortcut, "metadata::trusted", "true").Run() // lets Cinnamon/GNOME run it without asking
	}
	exec.Command("update-desktop-database", apps).Run()
	exec.Command("gtk-update-icon-cache", "-f", "-t", filepath.Join(home, ".local", "share", "icons", "hicolor")).Run()
	return nil
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// copyExecutable copies the running binary to dst (atomically), unless it already is dst.
func copyExecutable(src, dst string) error {
	if a, err := filepath.EvalSymlinks(src); err == nil {
		if b, err := filepath.EvalSymlinks(dst); err == nil && a == b {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
