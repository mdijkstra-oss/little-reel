# Little Reel

A toy TV for a small child. One big button, a tap, and a video plays.

It plays only the YouTube videos you picked: no search, no recommendations, no ads, no shorts, no comments, no way out to the rest of YouTube. You build the playlists in a browser, the child just taps.

![The player](images/player.png)

## Install

Little Reel is a single program for Linux. It runs on one machine, the host, and any browser on your network can open it.

```sh
wget https://github.com/mdijkstra-oss/little-reel/releases/latest/download/little-reel-linux-amd64
chmod +x little-reel-linux-amd64
./little-reel-linux-amd64
```

Use `little-reel-linux-arm64` on ARM. That is all a host needs, a headless one included: it serves, downloads the tools it needs on the first start (yt-dlp, plus ffmpeg and deno if missing), and prints the addresses other devices can open, for example `http://tv-laptop.local:8080/admin`.

To use the host itself as the TV, add it to the application menu and the desktop:

```sh
./little-reel-linux-amd64 --shortcut
```

Opening **Little Reel** then starts the server and a fullscreen browser (Firefox, Brave, Chromium, Chrome, Vivaldi or Edge) showing the TV. Quit with **Ctrl+Alt+Q** or Alt+F4. If it does not open, run `~/.local/bin/little-reel --kiosk` in a terminal; the output is also in `~/.config/little-reel/little-reel.log`.

## Updates

The program checks for a newer release in the background and downloads it next to itself while it keeps running. When one is ready, a small **INSTALL UPDATE** lever lights up in edit mode. Press it and the server restarts into the new version: the TV shows a test card for a moment, every open page reloads, and the TV comes back to the same video. If nobody presses it, the update is applied the next time Little Reel is started. `--no-update` (or `LITTLE_REEL_NO_UPDATE=1`) turns this off.

## Pages

| Address | |
| --- | --- |
| `/?screen` | The TV. Plays the video, with sound. The launcher opens this. |
| `/` | A remote. Shows the same video, muted at first; next, back, playlist and pause act on the TV. |
| `/admin` | Edit mode: manage the playlists. |

Everyone sees the same video. Volume is per device. There is no login, so anyone on the network can open `/admin`.

## The TV

- Tap the big round button and the playlists fan out around it. Tap one and it plays, videos after each other, every video once before any repeats.
- Back and forward buttons, and an LED volume strip: tap a segment to set the level.
- Tap the screen to pause and play.
- Hold a finger on the screen to see every video in the playlist as a row. Swipe, tap one, it plays.

| Program list | Playlist buttons |
| --- | --- |
| ![Program list](images/program-list.png) | ![Playlist buttons](images/channel-menu.png) |

## Edit mode

Open `/admin`. It is the same TV, but the screen becomes a playlist manager; the EDIT/PLAY switch on the side flips back.

![Edit mode](images/edit-playlist.png)

- **New playlist:** press the big **+** in the circle menu. Empty playlists are not kept.
- **Rename or delete:** open the playlist; the name is above the TV.
- **Add videos:** type a YouTube search, or paste a video, playlist or channel link. Drag a result into the playlist.
- **Reorder or remove:** drag within the playlist, or drag a card out.
- **Playlist icon:** hover a card and press the star.
- **Preview:** click a card to watch it in a small player.

## Running from source

```sh
make build && ./little-reel   # http://localhost:8080
make dev                      # live reload
make linux                    # dist/little-reel-linux-amd64 and -arm64
make release                  # build, then publish as the GitHub release (TAG=v0.1.0 by default)
```

Needs Go 1.26+ and Node.

| Flag | Default | |
| --- | --- | --- |
| `-port` | 8080 | HTTP port |
| `-data` | user config dir | database, thumbnails, tools, browser profile |
| `-cache` | user cache dir | downloaded videos |
| `-cache-gb` | 3 | cache size limit |
| `-kiosk` | | serve and open the fullscreen browser |
| `-shortcut` | | add Little Reel to the application menu and desktop (Linux) and exit |
| `-no-update` | | do not download updates |
| `-version` | | print the build time and exit |

`LITTLE_REEL_BROWSER` sets the browser for `-kiosk`.

## How it works

One Go binary serves the embedded React app, a small REST API and live state over server-sent events; playlists are in SQLite. yt-dlp downloads the videos and a video starts playing while it is still downloading. Played videos are cached and the next one is fetched in advance. Black bars baked into a video are detected and cropped in the player.

Downloading YouTube videos is against YouTube's terms; this is meant for personal, local use. If downloads stop working, restart the app so it updates yt-dlp.

## License

MIT, see [LICENSE](LICENSE). The script font (Yellowtail) is Apache 2.0, licence in `web/src/fonts`. yt-dlp, ffmpeg and deno are downloaded at run time under their own licences.
