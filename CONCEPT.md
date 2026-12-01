# little-reel — concept

A curated, locally-run video viewer for a 2.5-year-old, built like a toy TV. Only videos the parent has explicitly added, grouped into "TV channels". No search, no shorts, no ads, no suggestions, no sync.

Status: design phase. Nothing built yet.

## Scope: personal, minimal

This is a personal tool for one child on one laptop. Keep it as small and simple as possible. No queues, no sync, no accounts, no config systems, no abstractions for hypothetical futures, no admin dashboard. If something isn't needed on day one, leave it out. When in doubt, build less.

## Goals

- Only content the parent has accepted. Nothing appears on its own.
- Usable by a toddler on a touchscreen: no reading, no keyboard, no accidental exits.
- Easy to install on one Linux laptop (Linux Mint, presumably Cinnamon/X11).
- Personal, local use only.

## Content model

- **TV channel** = a parent-made named playlist with an icon. Holds videos from anywhere on YouTube. The same video can be in several channels. This is the only kid-facing concept.
- Example channels: "Bing", "Nijntje", "Disney Songs NL".
- **Icon**: defaults to the first video's thumbnail. The parent can pick any thumbnail (or uploader avatar, if cheap) of a video already in one or more channels. Nothing outside the library is selectable. Stored locally, shown cropped to a circle.
- **No auto-sync.** Nothing is added unless the parent adds it. Pasting a playlist/channel URL is a one-time bulk add of its current contents; videos can then be removed individually.
- **Shorts are rejected** at add time (duration under ~61s or `/shorts/` URL).
- Metadata (title, thumbnail, duration) is resolved with yt-dlp (`-J`, `--flat-playlist` for lists) when a video is added. No video file is downloaded at that point.

## Playback

- **Download on tap**, never before. yt-dlp (+ ffmpeg) fetches into a temp cache, then a plain `<video>` plays the local file.
- Format: `height<=720`, combined mp4 (H.264) where possible. If H.264 is missing in Firefox on her machine, fall back to VP9/webm; test on the real laptop.
- Cache is size-capped; oldest files evicted.
- No ads, no end-screen recs, no way out to YouTube.
- Downloading technically goes against YouTube's ToS; accepted for personal local use.
- yt-dlp breaks every few weeks: self-update (`yt-dlp -U`) or cron.

## Kid UI (touchscreen, age 2.5)

A toy TV / 90s gadget feel. The TV is the whole app: no home screen, no back button, nowhere to get lost.

- The app chrome is always visible, like a physical toy; the video never goes fullscreen. Video plays in a 720p frame on screen, surrounded by chunky, embossed, physical-looking controls. Bright, rounded, rainbow touches, soft tap sounds.
- **Channel button**: a big embossed button showing the current channel's icon. Tap it and a **radial menu** fans out: a circle of the other channels' icons. Tap one to switch. Tap only, no dragging.
- **Next button**: huge, brightly coloured. Plays another video from the current channel.
- **Autoplay only**: picks a random video from the current channel and keeps going. Avoid repeating the last few videos in small channels.
- **TV static / "tuning in"** transition on every switch, with a sound. Hides the download wait and makes it part of the toy.
- **Volume**: a 90s-toy LED bar below the channel button, 6-8 chunky segments under plastic-looking shapes, green through yellow to red. Tap a segment to jump to that level, or drag along the bar. Bottom segment is the minimum (no mute). It only sets the page's `<video>` volume; the system volume is set low once by the parent, which is the effective cap. No parental-control setting in the app.
- No pause or mute controls.
- No suggestions, no search, no text input, no likes/favourites.
- The page swallows all keyboard events (`preventDefault`), has no focusable elements, and disables pinch-zoom and edge swipes.

## Parent side: API + browser extension

No web dashboard. The admin surface is an HTTP API in the Go server, driven by a browser extension on the parent's machine.

- **Extension** (Chrome/Firefox, MV3, loaded unpacked — no store):
  - On a YouTube video, playlist or channel page: pick or create a TV channel, add the video (or bulk-add a list).
  - Sends the URL only; the Go side resolves everything with yt-dlp, so YouTube DOM changes don't break it.
  - Popup lists channels: rename, choose icon (from library thumbnails), remove videos, delete channel.
  - Deliberately thin: a glorified playlist manager, nothing more.
  - Requests go through the extension's **background service worker**, not the content script: YouTube pages are https, the laptop API is plain http on the LAN, and content scripts get blocked as mixed content.
  - Settings: server address (e.g. `her-laptop.local:PORT`) and write token.
- **API auth**: read endpoints (used by the kid UI) are open; write endpoints require a token set once in the extension options. Guards against stray devices on the LAN.
- `curl` against the API works for anything the extension doesn't cover.

## Architecture

- **Go**: single binary. Embeds the built React kid UI (`go:embed`), SQLite for state, shells out to yt-dlp/ffmpeg, serves the API and cached video files.
- **React**: kid UI only, rendered in the system browser. Native Go UI toolkits rejected (worse at animation, touch, video). Electron rejected (heavy, redundant). Wails/Tauri rejected: they use WebKitGTK on Linux, whose video codec support and performance are the weak spot.
- **Extension**: parent-side admin.
- **Kiosk**: the system browser in kiosk mode (Firefox `--kiosk`, preinstalled on Mint, or Chromium) pointed at localhost. No wrapper app.

## Kiosk setup (Linux Mint, X11)

- Separate user for her, LightDM autologin into a custom minimal session (`.desktop` in `/usr/share/xsessions`) that starts the Go binary then the browser in kiosk mode on `http://localhost:PORT`.
- No Cinnamon in that session, so no volume/media-key handlers, panel, or Super key.
- Disable the built-in keyboard in that session (`xinput disable <id>`, persisted via udev/systemd) so she can't jam it. Touchscreen stays on.
- Parent's own account keeps normal Cinnamon. Admin happens from the parent's machine over the LAN via the extension.
- To verify on her machine: `cat /etc/os-release`, `echo $XDG_SESSION_TYPE`.
- A web page cannot block OS-level keys; this is why the kiosk session is needed.

## Build order

1. Go backend: yt-dlp metadata + shorts filter, download + cache, SQLite, API.
2. Kid UI (TV frame, channel button + radial menu, next, static transition).
3. Browser extension.
4. Kiosk install script.

## Open questions

- Confirm Cinnamon/X11 on her Mint (`echo $XDG_SESSION_TYPE`). Touch already works on the laptop.
- Whether a pasted playlist/channel URL should bulk-add, or per-video adds only.
- Uploader avatars as icons: worth the extra fetch?
- Visual direction: mascot, palette, sounds, TV frame style.
- How Disney content lists in practice (regions, availability).
