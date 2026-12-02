# Little Reel

A toy TV for a small child. A big picture button, a tap, and a video plays.

It plays a set of YouTube videos you picked yourself: no search, no recommendations, no ads, no shorts, no comments, no way out to the rest of YouTube. Little Reel is one program that runs on a **host**: a laptop, a mini PC, a Raspberry Pi. Any device with a browser on the same network can then be the TV, a remote, or the playlist manager: a tablet, a phone, another computer. The simplest setup is a touchscreen laptop that runs it and shows the TV fullscreen (the "TV laptop").

![The player](images/player.png)

## What the child sees

- **A toy TV on a sky.** Sun and clouds by day, moon and stars at night.
- **Playlists are round picture buttons.** Tap the big round button and the other playlists fan out around it. Tap one and a random video from it plays. Videos keep playing one after the other; a playlist is played through before any video repeats.
- **Back and forward** buttons, and a **volume strip** of LEDs from green to red. Tap a segment to set the level.
- **Tap the screen** to pause, tap again to play.
- **Hold a finger on the screen** and the video shrinks into a row of every video in the playlist. Swipe sideways, tap one, and it zooms up and plays.
- **While a video loads,** its thumbnail shows and the reel in the logo spins.
- No search box, no text, no menus.

| Program list | Playlist buttons |
| --- | --- |
| ![Program list](images/program-list.png) | ![Playlist buttons](images/channel-menu.png) |

## What you see: edit mode

Open `/admin`, for example `http://tv-laptop:8080/admin`. It is the same TV, but the screen becomes a playlist manager. The EDIT/PLAY switch on the side of the TV flips between edit mode and normal mode. It only appears in a browser tab that has been in edit mode, never on the fullscreen TV.

![Edit mode, circle menu](images/edit-menu.png)

- **New playlist:** open the circle menu and press the big **+**. It shows a **?** until it has a video, and is discarded if you leave it empty.
- **Edit a playlist:** press it in the circle menu. Its name is editable above the TV, next to the delete button.
- **Search:** type a YouTube search, or paste a video, playlist or channel link, in the field under the playlist. Results appear in the top row. A pasted playlist only lists its videos; nothing is added until you add it.
- **Add, order, remove:** drag a result into the playlist where you want it, drag within the playlist to reorder, drag a card out to remove it. Hovering a card shows its title and a `+`, `✕` or ★ (use as the playlist's icon).
- **Preview:** click any card to watch it in a small player in the corner.

![Edit mode, playlist](images/edit-playlist.png)

### Any device

The host only serves; the pages run in whatever browser opens them, at `http://<host>:8080`:

- `/?screen` is the TV: it plays the video, with sound. The launcher opens this on the TV laptop; a tablet can open it too.
- `/` is a remote for the TV. It shows the same thing, muted at first, and next, back, a playlist or pause there happen on the TV.
- `/admin` is the playlist manager.

Everyone sees the same video. Volume is per device and is never shared.

## Install on the host (Linux)

On the host, in a terminal:

```sh
mkdir -p ~/little-reel && cd ~/little-reel
wget https://github.com/mdijkstra-oss/little-reel/releases/latest/download/little-reel-linux-amd64
chmod +x little-reel-linux-amd64
./little-reel-linux-amd64 --install
```

On an ARM machine use `little-reel-linux-arm64`. The `--install` step also adds the launcher that opens the TV fullscreen on the host itself; skip it on a headless host (no screen, no browser) and just run `./little-reel-linux-amd64`: it serves, prints the addresses other devices can open, and needs no display.

This puts the program in `~/.local/bin`, adds **Little Reel** to the application menu and the desktop, and downloads the tools it needs (yt-dlp, and ffmpeg and deno if they are missing) with progress shown in the terminal. It needs no root and internet access. Opening **Little Reel** starts the server and a fullscreen browser (Firefox, Brave, Chromium, Chrome, Vivaldi or Edge) on the TV page; closing the browser quits the app. To close it from the keyboard press **Ctrl+Alt+Q** (or Alt+F4); F5 reloads. Changes made in edit mode show up on the TV by themselves. It does not start at boot.

If it does not open, run `~/.local/bin/little-reel --kiosk` in a terminal to see why. The same output is saved in `~/.config/little-reel/little-reel.log`, and a failure shows a desktop notification.

At the end, the installer prints the addresses other devices can use, for example `http://tv-laptop.local:8080/admin` (the hostname with `.local`, or the IP address). They work while Little Reel is running on the host.

## Run it on your own machine

```sh
make build && ./little-reel      # open http://localhost:8080, add /admin for edit mode
make dev                         # live reload: web on :5180, Go on :8081
make linux                       # dist/little-reel-linux-amd64
```

Building needs Go 1.26+ and Node.

| Flag | Default | |
| --- | --- | --- |
| `-port` | 8080 | HTTP port |
| `-data` | user config dir | database, thumbnails, downloaded tools, browser profile |
| `-cache` | user cache dir | video cache |
| `-cache-gb` | 3 | size cap of the video cache |
| `-kiosk` | off | serve and open the browser fullscreen on the TV page |
| `-install` | off | install the desktop launcher (Linux) and exit |

`LITTLE_REEL_BROWSER` sets the browser used by `-kiosk`.

Data lives in `~/Library/Application Support/little-reel` and `~/Library/Caches/little-reel` on macOS, and `~/.config/little-reel` and `~/.cache/little-reel` on Linux.

## How it works

- One Go binary serves the React app (embedded), a REST API, live state and the videos. State is in SQLite.
- yt-dlp downloads the videos. The app fetches its own copy, and ffmpeg and deno if needed, and keeps yt-dlp up to date.
- A video starts playing while it is still downloading, so it starts within seconds however long it is. Played videos are cached (3GB). The next video is fetched while one plays.
- Black bars baked into a video are detected and cropped away in the player.

```
main.go api.go        server, REST and live state
playback.go           the shared TV: next, back, prefetch
ytdlp.go tools.go     yt-dlp, ffmpeg, deno
cache.go crop.go      video cache, previews, black-bar detection
store.go              SQLite
kiosk.go install.go   --kiosk and --install
web/src               the React app
```

## Notes

- There is no login. Anyone on your network can open `/admin`.
- Downloading YouTube videos is against YouTube's terms. This is for personal, local use.
- If videos stop downloading, restart the app: it updates yt-dlp on start.

## License

MIT, see [LICENSE](LICENSE). The bundled script font (Yellowtail) is Apache 2.0, with its licence in `web/src/fonts`. yt-dlp, ffmpeg and deno are downloaded when the app runs and keep their own licences.
