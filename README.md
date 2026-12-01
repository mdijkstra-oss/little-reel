# Little Reel

A toy TV for a small child. She taps a big picture button, a video plays. That is the whole interface.

Behind it is a curated set of YouTube videos you chose yourself: no search, no recommendations, no ads, no shorts, no comments, no way out to the rest of YouTube. You build the playlists on your own computer; the laptop she uses only plays them.

It is a personal tool for one child on one laptop, and it is deliberately small.

![The player](images/player.png)

## What she sees

- **A toy TV on a sky.** The sky follows the clock: sun and clouds by day, moon and stars at night. The video sits in a 720p screen and never goes fullscreen.
- **Playlists are round picture buttons.** Tap the big round button and the other playlists fan out around it. Tap one and a random video from that playlist plays. Videos keep playing, one after the other, at random (never the same few in a row).
- **Back and forward** buttons, and a **volume strip** of LEDs from green to red. Tap a segment to set the level.
- **Tap the screen** to pause; tap again to play.
- **Hold your finger on the screen** and the video shrinks into a card in a row of every video in the playlist. Swipe sideways to browse; tap one and it zooms up and plays.
- **While a video loads**, its thumbnail shows and the reel in the logo spins.
- There is no search box, no text, no menus. Keyboard keys are swallowed.

| Program list | Playlist buttons |
| --- | --- |
| ![Program list](images/program-list.png) | ![Playlist buttons](images/channel-menu.png) |

## What you see: edit mode

Open `/admin` (for example `http://her-laptop:8080/admin`). It is the same TV, but the screen becomes a playlist manager. A little EDIT/PLAY switch on the side of the TV flips between edit mode and normal mode; it only appears on a browser tab that has been in edit mode, never on her screen.

![Edit mode, circle menu](images/edit-menu.png)

- **Playlists:** open the circle menu and press the big **+** to start a new playlist (it shows a **?** until it has a video, and is discarded if you leave it empty). Press a playlist to edit it. The name is editable above the TV, next to the delete button.
- **Search:** type a YouTube search or paste a video, playlist or channel link in the search field under the playlist. Results appear in the top row. Pasting a playlist link only lists its videos; nothing is added until you say so (`+` on a result, drag, or "Add all").
- **Add, order, remove:** drag a result into the playlist where you want it, drag within the playlist to reorder, drag a card out to remove it. Hover a card for its title and a `+`, `✕` or ★ (use as the playlist's icon).
- **Preview:** click any card to watch it in a small popout player in the corner (a small 480p copy, so it starts quicker).

![Edit mode, playlist](images/edit-playlist.png)

### Remote control

Any other page on `/` is a **remote** for her TV: it shows the same thing, muted at first, and pressing next, back, a playlist or pause there does it on her TV. Her own laptop opens `/?screen` (the kiosk launcher does this), which is the page that plays with sound. Volume is per device and is never shared.

## How it works

- **One Go binary** serves the React app (embedded), a small REST API, live state (server-sent events) and the videos. State lives in SQLite.
- **yt-dlp** finds and downloads videos. The app downloads its own copy (plus ffmpeg and deno if the machine has none) into its data folder, shows progress, and updates yt-dlp itself.
- **Plays while it downloads.** yt-dlp pipes video and audio into ffmpeg, which remuxes them (no re-encode) into a file that is playable while it is still being written, so a video starts in a few seconds however long it is. Finished videos are cached (3GB, least recently used goes first). Nothing is downloaded until someone presses play, except the next video, which is prefetched while one plays.
- **Black bars baked into a video** are detected once with ffmpeg and cropped away in the player.
- **Shared TV.** The server holds what the TV is doing and everyone follows it; edit mode is detached from it.

The design notes, including decisions and rejected ideas, are in [CONCEPT.md](CONCEPT.md).

## Installing it on her laptop (Linux Mint)

Download the program and run the installer. On her laptop, in a terminal:

```sh
mkdir -p ~/little-reel && cd ~/little-reel
wget https://github.com/mdijkstra-oss/little-reel/releases/latest/download/little-reel-linux-amd64
chmod +x little-reel-linux-amd64
./little-reel-linux-amd64 --install
```

(On an ARM machine use `little-reel-linux-arm64` instead.) That copies the program to `~/.local/bin/little-reel`, adds an icon and an app-menu entry called **Little Reel**, and puts a shortcut on the desktop. No root needed. Starting it opens a fullscreen browser (Firefox, which Mint has, or Chromium/Chrome) on the TV page; closing the browser quits the app. It does not start at boot.

The first start downloads yt-dlp (and ffmpeg and deno if they are missing), which takes about a minute. The laptop needs internet and a Firefox, Chromium or Chrome. ffmpeg is unpacked with `tar`, which Mint has.

Then add videos from your own computer: open `http://<her-laptop>:8080/admin` (her laptop's hostname with `.local`, or its IP address; a fixed IP or a DHCP reservation keeps it stable).

To build it yourself instead (needs **Go 1.26+** and **Node**): `make linux` writes `dist/little-reel-linux-amd64` with the web app embedded.

**Kiosk details.** The launcher runs `little-reel --kiosk`: it starts the server, opens the browser fullscreen on `/?screen` using a separate browser profile (so it never touches the normal one) with autoplay enabled, and exits when the browser closes. To leave the kiosk, close the window (Alt+F4) or stop the app from another computer. The icon is the film reel from the logo. The browser window is given the window class `LittleReel`, which the launcher declares as well, so the panel or dock should show the Little Reel icon and name instead of Firefox's (this part is untested on a real desktop).

**Optional hardening (not built in, not tested here):** a child will find the keyboard. The page ignores keys, but system keys (volume, brightness, Super, Ctrl+Alt+F-keys) are the desktop's. You can turn the built-in keyboard off while she watches with `xinput` (find it with `xinput list`, then `xinput disable <id>`; `enable` brings it back), or run her user in a minimal session.

## Running it on your own machine

```sh
make build && ./little-reel      # then open http://localhost:8080 (add /admin for edit mode)
make dev                         # live reload: web on http://localhost:5180, Go on :8081 (needs Go and Node)
```

| Flag | Default | |
| --- | --- | --- |
| `-port` | 8080 | HTTP port |
| `-data` | user config dir | database, thumbnails, downloaded tools, browser profile |
| `-cache` | user cache dir | video cache |
| `-cache-gb` | 3 | size cap of the video cache |
| `-kiosk` | off | serve and open the browser fullscreen on the TV page |
| `-install` | off | install the desktop launcher (Linux) and exit |

Environment: `LITTLE_REEL_BROWSER` is the path of the browser to use for `--kiosk`.

Where things live: on macOS `~/Library/Application Support/little-reel` (data) and `~/Library/Caches/little-reel` (videos); on Linux `~/.config/little-reel` and `~/.cache/little-reel`.

```
main.go api.go        server, REST + live state
playback.go           the shared TV (sessions, next/back, prefetch)
ytdlp.go tools.go     yt-dlp/ffmpeg/deno download and use
cache.go crop.go      video cache, previews, black-bar detection
store.go              SQLite
kiosk.go install.go   --kiosk and --install
web/src               the React app (Kid.tsx is nearly all of it)
```

## License

MIT, see [LICENSE](LICENSE). The bundled script font (Yellowtail) is Apache 2.0, with its licence next to it in `web/src/fonts`. yt-dlp, ffmpeg and deno are downloaded at run time and keep their own licences; they are not part of this repository.

## Good to know

- **No login.** Anyone on your network who can reach the server can open `/admin`. It is meant for a home network; the player never links to it.
- **Downloading YouTube videos is against YouTube's terms.** This is for personal, local use, which is the only use it is built for.
- **Tested** on macOS with Chrome. The Linux build, `--kiosk` with a real Firefox, and the launcher on a real Mint desktop have not been run yet (the launcher logic has a unit test; the kiosk was tested with a stand-in browser).
- If videos stop downloading, YouTube probably changed something: restart the app, which updates yt-dlp.
