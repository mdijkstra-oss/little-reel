# little-reel — concept

A curated, locally-run video viewer for a 2.5-year-old, built like a toy TV. Only videos the parent has explicitly added, grouped into "TV channels". No search for her, no shorts, no ads, no suggestions, no sync.

See [README.md](README.md) for what exists and how to install it.

Status: design phase. Visual base for the kid UI: `concepts/c/index.html` (static mockup, working interactions).

## Scope: personal, minimal

Personal tool for one child on one laptop. Keep it as small and simple as possible. No queues, no sync, no accounts, no auth, no config systems, no abstractions for hypothetical futures. If something isn't needed on day one, leave it out. When in doubt, build less.

## The parts (one repo, one Go binary)

1. **Player**: React app embedded in the Go binary (`go:embed`), served at `/`.
2. **Edit mode**: the same app at `/admin`: just a client-side route (single-page app, no reload) that adds the edit controls and detaches you from the shared TV. A "To player" button goes back.
3. **Backend**: Go, REST + SQLite, server-sent events for live state, shells out to yt-dlp/ffmpeg, manages the video cache.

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
- **Prefetch**: the server prefetches the next autoplay pick (<=30 min) while the current video plays.
- **Baked-in black bars**: some source videos have black borders inside the frame. ffmpeg `cropdetect` finds the real picture (sampled at several points, union of results, ignored if marginal or implausible); the player zooms to it with CSS. No re-encode.
- Endpoints: channels CRUD, channel videos (add by URL, or by already-known video entries for instant adds), search, resolve (preview a URL's contents), stream, crop, state (SSE), control.
- **No auth.** The manager page is open to the local network; the kid UI never links to it and kiosk mode has no URL bar.
- Search source: yt-dlp `ytsearch` (no setup), hidden behind one function so it can be swapped for the YouTube Data API later. Shorts filtered out of results.

## Shared TV and edit mode

- **The server owns what the TV is doing** (`on`, channel, video, paused, seq) in a *session*. `main` is the shared one. Pages subscribe over server-sent events (`GET /api/state?session=`) and send commands (`POST /api/control?session=`: start, channel, video, next, back, pause, resume, ended, sync). The server also picks the next video (no-repeat rules, history for back) and prefetches it (only videos up to 30 min).
- **Screen vs remote**: her laptop's kiosk launcher opens `/?screen`: that page plays with sound and is the one that reports "ended". Any other page on `/` is a **remote**: it shows the same TV, plays the video **muted the first time** (volume is per device and remembered in the browser; it never syncs between devices). The volume bar sets the level; tapping its lowest segment again mutes or unmutes (her screen has no mute). A remote that has been unmuted before starts with its last volume, so it may need one tap before the browser lets it play sound.
- **Edit mode (`/admin`)** is a pure playlist manager: the TV never plays video there (back/next/volume are dimmed). It opens on the playlist the TV is on. A **physical switch** on the right side of the TV (EDIT/PLAY lever) toggles between the two modes, which are one app (`/admin` is just a client-side route, so nothing reloads). The switch only exists on a browser tab that has been in edit mode (remembered per tab), so a child never sees it, and her `?screen` page never shows it. Library edits are global.
  - **Circle menu**: opening it moves the current playlist's icon out into the ring and turns the centre into a big **+**. Pressing + creates "New playlist N", opens it and focuses its name field. Pressing a playlist circle selects it (no pencils).
  - **Above the device** (in the sky): the playlist **name** (same cream pill as the video title, editable in place) and **delete**.
  - **On the TV**: two rows, search results on top and the playlist below, and the **search** field under the playlist row (YouTube search or a pasted video/playlist/channel link, with "Add all N"). Drag a result into the playlist where you want it; drag within the row to reorder; drag a playlist card up out of the row to remove it. Hovering a result shows **+** (add to the end); hovering a playlist card shows **✕** (remove) and **★** (use as icon). A result already in the playlist is outlined green. Hover shows the title. Drag and drop is mouse-only (the admin machine); order is stored per channel.
  - **Popout player**: clicking any card opens a small normal player (native controls: pause, progress, volume) in the bottom-right corner of the page, with a close button. It plays a small **480p** copy, so previews download faster (or the 720p file if that is already cached; borrowing it does not refresh its age). Previews are disposable: they live in their own `previews/` folder with their own cap (400MB), are dropped after 30 minutes, are wiped at every start, never count against the 3GB pool and never make the TV think a video is cached (the TV always fetches its own 720p). Seeking works for cached videos; one still being downloaded streams forward only.
  - **The playlist button shows a ?** while the playlist is empty, the first video's thumbnail (or the chosen ★ one) once it has videos, and ? again if emptied. There is only ever one empty playlist: pressing + while on a draft just returns to it.
  - **No empty playlists**: "+" only makes a draft in the page; the playlist is saved when its first video is added. If a saved playlist ends up empty, it is deleted when you leave it (server-side, only if still empty), and empty ones are discarded at server start.
  - Pasting a playlist/channel link only fills the results row (nothing is added by itself); "Add all N" is an optional shortcut.
- Not built yet: a one-off "play this search result on her TV", and the kiosk launcher needs the browser set to allow autoplay without a tap (otherwise a remote's "next" can't start sound on her page).

## Kid UI

Toy-TV look, base = `concepts/c`. The TV is the whole app: no home screen, no back-to-menu, nowhere to get lost.

- The app chrome is always visible like a physical toy; the video never goes fullscreen. 720p screen (about 720x405 in the mockup) in a red moulded body with speckled grain and a teal bezel.
- **Sky background**: day mode (sun, clouds, hills) and night mode (moon, stars, dim clouds). Follows the clock (night 18:00-07:00); `?mode=day|night` for previews.
- **Channel button**: big embossed button with the current channel's icon. Tap it, a radial menu fans out around it with the other channels' icons. Tap one to switch. Tap only.
- **Back / forward**: teal back button (previous video) and yellow forward button (next video from the current channel), side by side under the screen; moderately sized, with a decorative dotted speaker grille filling the rest of the row.
- **Logo mark**: an original "Little Reel" script wordmark made like a die-struck enamel pin: raised gold metal rim, dark recess line, cream enamel fill (Yellowtail, Apache 2.0, bundled in `web/src/fonts` with its licence), with a large teal enamel film reel nested into the corner so its gold rim fuses with the letters' rims: one piece of metal, drawn as one merged gold body with the enamel areas recessed on top. Free-standing on the speaker plate (no plate or circle). References were concepts only: Marshall -> bold confident cream script wordmark; the pin photo -> metal-and-enamel craft. Layout: the volume strip is in the bottom row next to back/forward; the dotted speaker plate is under the channel button.
- **Volume**: LED bar of 7 chunky segments, green to red. Tap a segment or drag along the bar. Lowest segment always lit (no mute). Only sets the page's video volume; the system volume (set low once by the parent) is the effective cap.
- **Autoplay only**: random video from the current channel, keeps going. Avoid repeating the last few videos in small channels.
- **Loading look**: while a video loads, its thumbnail shows (slightly dimmed) and the film reel in the logo spins; the reel stops where it is once the video plays.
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
