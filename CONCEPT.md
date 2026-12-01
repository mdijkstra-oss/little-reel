# little-reel — concept

A curated, locally-run video viewer for a 2.5-year-old, built like a toy TV. Only videos the parent has explicitly added, grouped into "TV channels". No search for her, no shorts, no ads, no suggestions, no sync.

Status: design phase. Visual base for the kid UI: `concepts/c/index.html` (static mockup, working interactions).

## Scope: personal, minimal

Personal tool for one child on one laptop. Keep it as small and simple as possible. No queues, no sync, no accounts, no auth, no config systems, no abstractions for hypothetical futures. If something isn't needed on day one, leave it out. When in doubt, build less.

## The three parts (one repo, one Go binary)

1. **Kid player**: React app, embedded in the Go binary (`go:embed`), served at `/`.
2. **Backend**: Go, REST + SQLite, shells out to yt-dlp/ffmpeg, manages the video cache.
3. **Manager page**: a second route of the same React app at `/admin`. For parents only. Replaces the earlier browser-extension idea.

## Content model

- **TV channel** = a parent-made named playlist with an icon. Holds videos from anywhere on YouTube. A video can be in several channels. The only kid-facing concept.
- Icon defaults to the first video's thumbnail; can be changed to any thumbnail of a video already in the library. Thumbnails are downloaded once at add time (maxres, then hq720, then mqdefault), so the kid UI never contacts YouTube. On startup, videos missing a thumbnail are backfilled and small (320px) ones are upgraded.
- **No auto-sync.** Nothing appears unless the parent adds it. Pasting a playlist URL is a one-time bulk add; videos can be removed afterwards.
- **Shorts are rejected/hidden** (duration under ~61s or `/shorts/` URL).

## Backend

- REST + SQLite via a pure-Go driver (`modernc.org/sqlite`, no cgo) so the Mac can cross-compile one Linux binary.
- **yt-dlp** (not youtube-dl, which is stale) does metadata, search and download. The app always uses its own downloaded copy, never the system one: Homebrew's was months old and failed. A fresh yt-dlp works without a JS runtime today (warning only, deprecated), so deno is used if present or downloaded.
- **ffmpeg** is needed to merge 720p video+audio. On first run the app downloads yt-dlp and a static ffmpeg build into its data dir (ffmpeg via `tar`, since Go has no xz) and uses `--ffmpeg-location`. `apt install ffmpeg` is the fallback. yt-dlp self-updates.
- **Cache**: own directory (`~/.cache/little-reel`), not `/tmp` (not cleaned while running).
  - Files named by YouTube video id; written as `.part`, renamed when complete.
  - Cap 3GB; least recently played evicted after each download, never the one playing.
  - Concurrent requests for one video share one download.
  - Format: `height<=720` mp4 (H.264); fall back to VP9/webm if Firefox lacks H.264. Test on the real laptop.
- **Playback streams while it downloads.** Uncached videos are not downloaded first: yt-dlp pipes video and audio into ffmpeg, which remuxes (no re-encode) into a fragmented mp4 written to the cache. The stream endpoint tails that growing file, so playback starts after ~7-10s regardless of video length (an hour-long video starts as fast as a short one). No seeking (the UI has none). Finished files are served normally with range support.
- If nobody is watching an unfinished download any more (she hit next), it is cancelled. Prefetch only runs for videos up to 30 minutes.
- **Prefetch**: while a video plays, the next autoplay pick (from channels already in the library, <=30 min) is downloaded in the background. Nothing else is fetched ahead of time.
- **Baked-in black bars**: some source videos have black borders inside the frame. ffmpeg `cropdetect` finds the real picture (sampled at several points, union of results, ignored if marginal or implausible); the player zooms to it with CSS. No re-encode.
- Endpoints (sketch): list channels; list a channel's videos; create/rename/delete channel; add video or playlist URL to a channel; remove video; set icon; search; stream video.
- **No auth.** The manager page is open to the local network; the kid UI never links to it and kiosk mode has no URL bar.
- Search source: yt-dlp `ytsearch` (no setup), hidden behind one function so it can be swapped for the YouTube Data API later. Shorts filtered out of results.

## Manager page (`/admin`)

- A bookmark for the parents on any browser (`http://her-laptop:PORT/admin`).
- Search box -> results with thumbnail, title, duration. Each result: **Add** (pick an existing channel or create one inline) and **Play** (opens the video on YouTube in a new tab to preview).
- Paste a video or playlist URL to add.
- Manage channels: rename, change icon, remove videos, delete channel.
- Easy for a non-technical second user.

## Kid UI

Toy-TV look, base = `concepts/c`. The TV is the whole app: no home screen, no back-to-menu, nowhere to get lost.

- The app chrome is always visible like a physical toy; the video never goes fullscreen. 720p screen (about 720x405 in the mockup) in a red moulded body with speckled grain and a teal bezel.
- **Sky background**: day mode (sun, clouds, hills) and night mode (moon, stars, dim clouds). Follows the clock (night 18:00-07:00); `?mode=day|night` for previews.
- **Channel button**: big embossed button with the current channel's icon. Tap it, a radial menu fans out around it with the other channels' icons. Tap one to switch. Tap only.
- **Back / forward**: teal back button (previous video) and yellow forward button (next video from the current channel), side by side under the screen; moderately sized, with a decorative dotted speaker grille filling the rest of the row.
- **Logo mark**: an original "Little Reel" script wordmark made like a die-struck enamel pin: raised gold metal rim, dark recess line, cream enamel fill (Yellowtail, Apache 2.0, bundled in `web/src/fonts` with its licence), with a large teal enamel film reel nested into the corner so its gold rim fuses with the letters' rims: one piece of metal, drawn as one merged gold body with the enamel areas recessed on top. Free-standing on the speaker plate (no plate or circle). References were concepts only: Marshall -> bold confident cream script wordmark; the pin photo -> metal-and-enamel craft. Layout: the volume strip is in the bottom row next to back/forward; the dotted speaker plate is under the channel button.
- **Volume**: LED bar of 7 chunky segments, green to red. Tap a segment or drag along the bar. Lowest segment always lit (no mute). Only sets the page's video volume; the system volume (set low once by the parent) is the effective cap.
- **Autoplay only**: random video from the current channel, keeps going. Avoid repeating the last few videos in small channels.
- **Loading look**: while a video loads, its thumbnail is shown slightly dimmed with three bouncing dots; it fades out once the video plays.
- **Program list**: long-press (about 0.6s) on the TV screen. The playing video zooms out into the first card of a horizontally scrolling row of every program in the current channel (thumbnails only, current program first). Swipe sideways to browse; tap a card and it zooms back in and plays. Tapping the shrunken video or empty space just zooms back; it also closes after 20s idle or on any button press.
- No pause, search, text input, likes or favourites. No suggestions.
- Page swallows all keyboard events, has no focusable elements, disables pinch-zoom and edge swipes.
- Hover effects (mouse only) on buttons, radial icons and the volume bar. Touch works already on her laptop.

## Running it on her laptop (Linux Mint)

- Build one linux/amd64 binary on the Mac, copy it over.
- `little-reel --kiosk`: starts the server and opens Firefox (preinstalled on Mint) in kiosk mode on the player.
- `little-reel --install`: writes a `.desktop` launcher and an embedded SVG icon (toy TV) under `~/.local/share` (optionally a desktop copy) so it appears in the app menu and can be pinned to the panel.
- No start on boot.
- Optional hardening for later: a minimal LightDM kiosk session without Cinnamon (no media/volume keys) and disabling the built-in keyboard with `xinput`. A web page cannot block OS-level keys.

## Build order

1. Go backend: yt-dlp/ffmpeg bootstrap, metadata + shorts filter, download + cache, SQLite, API.
2. Kid UI, ported from `concepts/c` to React, wired to the API.
3. Manager page.
4. `--kiosk` and `--install`.

## Open questions

- H.264 playback in Firefox on her Mint install.
- Hostname reachability: `her-laptop.local` via mDNS vs a fixed IP.
- Icon artwork for the launcher and the channel icon set.
