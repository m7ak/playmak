<p align="center">
  <img src="docs/social-preview.png" alt="PLAYMAK - retro cassette-deck music player">
</p>

<p align="center">
  <b>A tiny retro cassette-deck music player for Windows.</b><br>
  Paste a YouTube link → the audio is saved on your PC → play it anytime, offline.<br>
  Skinned like an 80s car stereo, in the spirit of Winamp / WACUP.
</p>

<p align="center">
  <a href="../../releases/latest"><b>⬇ Download PLAYMAK.exe</b></a>
</p>

---

## Screenshot

<p align="center"><img src="docs/player.png" width="380" alt="PLAYMAK player"></p>

## Features

**Player**
- One small `.exe`, no installer. Its own skinned window (WACUP-style title bar, shade mode, always-on-top, resizable from any edge).
- Paste a YouTube link and press **● REC**: the best original audio stream (usually Opus ~160 kbps) is saved to `Music\PLAYMAK` **without re-encoding**.
- Drop your own `.mp3 / .m4a / .opus / .ogg / .wav / .flac` files into the same folder and they show up in the playlist.
- Playlist with search, rename, delete, shuffle, repeat (all / one), A-B loop, intro scan, sleep timer.

**Sound**
- 10-band graphic EQ + preamp with 6 presets (hold a preset button to store your own).
- Bass, treble, balance, stereo width, loudness, X-BASS (deep 52 Hz boost), mono.
- **Automatic headroom:** whenever the EQ boosts, the input is lowered by exactly the right amount, so the sound never clips. There is no compressor or limiter colouring the music.
- Optional **VNTG** mode: tape wow & flutter, hiss and warm highs.
- Media keys work (play/pause/next/previous).

**Looks**
- Glowing VFD display: 5×7 dot-matrix text, 7-segment clock, spectrum, L/R level meters, oscilloscope mode.
- A real cassette deck: the smoked glass door tilts open, the cassette slides in and seats, the heads and pinch roller rise when you press play, the motor spins up (you hear the pitch glide), the reels turn and the tape pack moves from one reel to the other. Fast-wind, eject, and a rolling mechanical tape counter.
- Synthesized mechanical sounds (key latches, door spring, cassette seating, motor). They can be switched off (**SFX**).
- 5 music visualizers: spectrum, analog VU needles, phosphor scope, radial pulse, 3D landscape.
- 9 colour themes (Matrix, Cyber Blue, Ice, Amber, Blood Red, Violet, Hot Pink, Toxic, Ghost). Everything follows the theme.
- Hacker boot screen, Matrix rain, CRT scanlines.

## Download & run

1. Download `PLAYMAK.exe` from the [Releases](../../releases) page.
2. Double-click it. On first start Windows SmartScreen may say *"Windows protected your PC"* because the exe is not code-signed: click **More info → Run anyway**.
3. On the first download PLAYMAK fetches its two helper tools into `%LOCALAPPDATA%\PLAYMAK\bin` (one time, automatic):
   - [yt-dlp](https://github.com/yt-dlp/yt-dlp): downloads the audio. It updates itself every few days.
   - [Deno](https://deno.com): the JavaScript runtime yt-dlp needs for YouTube.

**Requirements:** Windows 10 or 11 (64-bit) with the Microsoft WebView2 Runtime. It is preinstalled on Windows 11 and on almost every Windows 10. If it is missing, PLAYMAK offers to install it.

## Controls

| Control | Action |
|---|---|
| Drag the title bar / double-click it | move the window / shade mode |
| ◐ ◆ ▬ _ x (title bar) | theme · always on top · shade · minimize · close |
| VOLUME, BASS, TREBLE, BALANCE, STEREO WIDTH | drag up/down or use the mouse wheel · double-click = reset |
| TUNE | turn it like a radio dial to pick a track |
| \|◀◀ AMS / AMS ▶▶\| | previous / next track |
| 1 – 6 | EQ presets · hold 1 s = store · right-click = restore default |
| ◀◀ ▶▶ | click = ±10 s · hold = fast wind |
| ⏏ | eject the cassette |
| tape counter | click = reset to 000 |
| display | click = elapsed / remaining / clock / track · click the bottom scale to seek |
| visualizer | click = next visual |

**Keyboard:** `Space` play/pause · `←` `→` seek · `↑` `↓` volume · `1`–`6` presets · `E` eject · `T` next theme · `M` mute · `Z X C V B` like Winamp.

## Where things are stored

| What | Where |
|---|---|
| Your music + `library.json` | `%USERPROFILE%\Music\PLAYMAK` (override with the `PLAYMAK_MUSIC` env var) |
| yt-dlp, Deno, window data, log | `%LOCALAPPDATA%\PLAYMAK` |
| Settings (EQ, theme, volume…) | inside the app's WebView2 profile |

To uninstall, delete `PLAYMAK.exe` and the `%LOCALAPPDATA%\PLAYMAK` folder. Your music folder is yours to keep.

## Build from source

You only need [Go 1.24+](https://go.dev/dl/). All Go dependencies are vendored in `third_party/`, so the build works offline.

**Windows**
```bat
build.bat
```

**Linux / macOS (cross-compile the Windows exe)**
```sh
./build.sh
```

Both produce `dist/PLAYMAK.exe`. To set the version shown on the boot screen:
```sh
VERSION=1.0.0 ./build.sh          # or:  build.bat 1.0.0
```

Pushing a tag like `v1.0.0` makes GitHub Actions build the exe and attach it to a new release automatically (see `.github/workflows/build.yml`).

**Development:** the player can also run in a normal browser for quick UI work:
```sh
go run . --no-window          # then open http://127.0.0.1:8765
```
On Linux/macOS this uses `yt-dlp` from your `PATH`.

## How it works

```
PLAYMAK.exe
├── Go HTTP server on 127.0.0.1:8765 (local only)
│   ├── /api/*      library, downloads (runs yt-dlp), status
│   └── /music/*    streams your files with HTTP range support (seeking)
├── native window: borderless WebView2 window, skinned title bar, resizable
└── ui.html (embedded): the whole player
    └── Web Audio graph: fade → preamp/headroom → 10-band EQ → tone → loudness
                         → X-BASS → vintage LP → stereo width → balance → volume
```

| File | What it does |
|---|---|
| `main.go` | server, library, downloads, engine (yt-dlp/Deno) setup & auto-update |
| `window_windows.go` | native skinned window, resize/drag/shade, WebView2 runtime check |
| `ui.html` | the entire user interface, audio engine, animations and sound effects |
| `rsrc_windows_amd64.syso` | the exe icon (generated by `tools/mkicon.py`) |
| `third_party/` | vendored Go dependencies (see [third_party/README.md](third_party/README.md)) |

To regenerate the icon: `python3 tools/mkicon.py rsrc_windows_amd64.syso assets/icon.png` (needs Pillow).

## Legal

PLAYMAK is a player and a front-end for yt-dlp. Download only content you have the right to download, and respect YouTube's Terms of Service and the copyright laws of your country. The authors are not responsible for how the software is used.

## License

[MIT](LICENSE). Third-party components and their licenses are listed in [NOTICE.md](NOTICE.md).
