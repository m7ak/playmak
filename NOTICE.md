# Third-party notices

PLAYMAK itself is MIT licensed (see `LICENSE`). It includes or uses the following components.

## Included in the source tree and the exe

| Component | License | Location |
|---|---|---|
| [go-webview2](https://github.com/jchv/go-webview2) by John Chadwick | MIT | `third_party/go-webview2` (with small patches, see `third_party/README.md`) |
| Microsoft WebView2 SDK loader (`WebView2Loader.dll`, embedded by go-webview2) | BSD 3-Clause | `third_party/go-webview2/webviewloader/sdk/LICENSE.txt` |
| [go-winloader](https://github.com/jchv/go-winloader) by John Chadwick | ISC | `third_party/go-winloader` |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) by The Go Authors (windows package only) | BSD 3-Clause | `third_party/sys` |

The full license text of each component is in its folder.

## Downloaded at runtime (not included)

On first use PLAYMAK downloads these official binaries from their GitHub releases into `%LOCALAPPDATA%\PLAYMAK\bin`:

| Tool | License |
|---|---|
| [yt-dlp](https://github.com/yt-dlp/yt-dlp) | The Unlicense |
| [Deno](https://github.com/denoland/deno) | MIT |

If the WebView2 Runtime is missing, PLAYMAK can start Microsoft's official installer (with your permission).
