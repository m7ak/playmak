# Vendored dependencies

These Go modules are vendored (copied) here and wired in with `replace` directives in the root `go.mod`, so PLAYMAK builds offline with no module downloads.

| Folder | Upstream | Version |
|---|---|---|
| `go-webview2` | github.com/jchv/go-webview2 | master @ Feb 2026 |
| `go-winloader` | github.com/jchv/go-winloader | v0.0.0-20250406163304-c1995be93bd1 |
| `sys` | golang.org/x/sys | v0.30.0 (only the `windows` package is kept) |

Demo programs (`cmd/`), tests and unused packages were removed to keep the repository small.

## Patches applied to go-webview2

1. **`webview.go`**: added `WndProcHook`, an exported hook that lets the app handle window messages first. PLAYMAK uses it for the borderless, resizable skinned frame (`WM_NCCALCSIZE`, `WM_GETMINMAXINFO`).
2. **`pkg/edge/chromium.go`**: when the WebView2 environment or controller cannot be created, the library now reports failure (`Embed` returns `false`, new `Failed` field) instead of calling `log.Fatalf` and killing the process. PLAYMAK then shows a message and falls back to a browser window.
