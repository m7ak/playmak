//go:build windows

// Native desktop window: a skinned (borderless, resizable) WebView2 window.

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
)

func init() { runtime.LockOSThread() } // the native window must live on the main thread

const webview2Setup = "https://go.microsoft.com/fwlink/p/?LinkId=2124703" // official Microsoft WebView2 bootstrapper

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	pSetDpiCtx       = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetDPIAware     = user32.NewProc("SetProcessDPIAware")
	pGetDpiForSystem = user32.NewProc("GetDpiForSystem")
	pFindWindow      = user32.NewProc("FindWindowW")
	pShowWindow      = user32.NewProc("ShowWindow")
	pSetForeground   = user32.NewProc("SetForegroundWindow")
	pSysParams       = user32.NewProc("SystemParametersInfoW")
	pMessageBox      = user32.NewProc("MessageBoxW")
	pSetWindowLong   = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pPostMessage     = user32.NewProc("PostMessageW")
	pReleaseCapture  = user32.NewProc("ReleaseCapture")
	pGetWindowRect   = user32.NewProc("GetWindowRect")
	dwmapi           = syscall.NewLazyDLL("dwmapi.dll")
	pDwmSetAttr      = dwmapi.NewProc("DwmSetWindowAttribute")
)

var minW, minH int32

const (
	swpNoSize, swpNoMove, swpNoZOrder, swpFrameChanged = 0x1, 0x2, 0x4, 0x20
)

// skinned window: remove the Windows title bar/borders, keep taskbar + minimize behaviour
func makeSkinned(hwnd uintptr, cw, ch int) {
	const wsPopup, wsVisible, wsClipChildren, wsSysMenu, wsMinimizeBox = 0x80000000, 0x10000000, 0x02000000, 0x00080000, 0x00020000
	gwlStyle := ^uintptr(15) // -16
	const wsThickFrame = 0x00040000
	webview2.WndProcHook = func(h, msg, wp, lp uintptr) (uintptr, bool) {
		switch msg {
		case 0x0083: // WM_NCCALCSIZE: client area = whole window (no visible frame)
			if wp != 0 {
				return 0, true
			}
		case 0x0024: // WM_GETMINMAXINFO: minimum size
			mmi := (*[10]int32)(*(*unsafe.Pointer)(unsafe.Pointer(&lp))) // MINMAXINFO from lParam
			mmi[6], mmi[7] = minW, minH
			return 0, true
		}
		return 0, false
	}
	pSetWindowLong.Call(hwnd, gwlStyle, uintptr(wsPopup|wsVisible|wsClipChildren|wsSysMenu|wsMinimizeBox|wsThickFrame))
	var rc [4]int32
	pSysParams.Call(0x0030, 0, uintptr(unsafe.Pointer(&rc)), 0)
	x := int(rc[0]) + (int(rc[2]-rc[0])-cw)/2
	y := int(rc[1]) + (int(rc[3]-rc[1])-ch)/2
	pSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), swpNoZOrder|swpFrameChanged)
	if pDwmSetAttr.Find() == nil { // Windows 11: small rounded corners
		pref := int32(3)
		pDwmSetAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4)
	}
}

func msgBox(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("PLAYMAK")
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return int(r)
}

func findMain() uintptr {
	t, _ := syscall.UTF16PtrFromString("PLAYMAK")
	h, _, _ := pFindWindow.Call(0, uintptr(unsafe.Pointer(t)))
	return h
}

// bring an already-running PLAYMAK window to the front
func focusExisting() bool {
	h := findMain()
	if h == 0 {
		return false
	}
	pShowWindow.Call(h, 9) // SW_RESTORE
	pSetForeground.Call(h)
	return true
}

// an older PLAYMAK (without its own window) is still holding the port: close it
func killOthers() {
	exe, _ := os.Executable()
	cmd := exec.Command("taskkill", "/F", "/IM", filepath.Base(exe), "/FI", "PID ne "+strconv.Itoa(os.Getpid()))
	hideWindow(cmd)
	cmd.Run()
	cmd = exec.Command("taskkill", "/F", "/IM", "PLAYMAK.exe", "/FI", "PID ne "+strconv.Itoa(os.Getpid()))
	hideWindow(cmd)
	cmd.Run()
	time.Sleep(700 * time.Millisecond)
}

func setupLog() {
	if f, err := os.OpenFile(filepath.Join(dataDir, "playmak.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		log.SetOutput(f)
	}
}

func webview2Installed() bool {
	v, err := webviewloader.GetInstalledVersion()
	log.Printf("WebView2 runtime version: %q err=%v", v, err)
	return err == nil && v != ""
}

func installWebView2() bool {
	dst := filepath.Join(os.TempDir(), "MicrosoftEdgeWebview2Setup.exe")
	if err := fetch(webview2Setup, dst); err != nil {
		log.Printf("WebView2 download failed: %v", err)
		msgBox("Could not download the WebView2 Runtime.\n\n"+err.Error(), 0x10)
		return false
	}
	cmd := exec.Command(dst, "/install")
	if err := cmd.Run(); err != nil {
		log.Printf("WebView2 setup: %v", err)
	}
	return webview2Installed()
}

// runNative opens PLAYMAK in its own native desktop window (WebView2) and blocks until it is closed.
func runNative(url string) bool {
	setupLog()
	if pSetDpiCtx.Find() == nil {
		pSetDpiCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	} else if pSetDPIAware.Find() == nil {
		pSetDPIAware.Call()
	}
	if !webview2Installed() {
		r := msgBox("PLAYMAK needs the free Microsoft WebView2 Runtime to show its window.\n"+
			"It is a small official Microsoft component (about 2 MB setup).\n\nDownload and install it now?", 0x24) // MB_YESNO|MB_ICONQUESTION
		if r != 6 || !installWebView2() { // 6 = IDYES
			return false
		}
	}
	scale := 1.0
	if pGetDpiForSystem.Find() == nil {
		if d, _, _ := pGetDpiForSystem.Call(); d > 0 {
			scale = float64(d) / 96.0
		}
	}
	// fit the height to the screen's work area (above the taskbar)
	w, h := 400.0, 860.0 // window size (logical px)
	var rc [4]int32
	if r, _, _ := pSysParams.Call(0x0030, 0, uintptr(unsafe.Pointer(&rc)), 0); r != 0 { // SPI_GETWORKAREA
		if avail := float64(rc[3]-rc[1])/scale - 24; avail < h {
			h = avail
		}
	}
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")
	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title:  "PLAYMAK",
			Width:  uint(w * scale),
			Height: uint(h * scale),
			IconId: 1, // icon group from rsrc_windows_amd64.syso
			Center: true,
		},
	})
	if wv == nil {
		if hw := findMain(); hw != 0 {
			pShowWindow.Call(hw, 0) // hide the empty window
		}
		log.Printf("WebView2 window could not be created")
		msgBox(fmt.Sprintf("The PLAYMAK window could not be started (WebView2 error).\nDetails: %s\n\nOpening in your browser instead.",
			filepath.Join(dataDir, "playmak.log")), 0x30)
		return false
	}
	defer wv.Destroy()
	hwnd := uintptr(wv.Window())
	cw, ch := int(w*scale), int(h*scale)
	makeSkinned(hwnd, cw, ch)

	// functions called from the skinned title bar
	wv.Bind("pmDrag", func() {
		pReleaseCapture.Call()
		pPostMessage.Call(hwnd, 0x00A1, 2, 0) // WM_NCLBUTTONDOWN, HTCAPTION -> native window move
	})
	wv.Bind("pmMin", func() { pShowWindow.Call(hwnd, 6) })               // SW_MINIMIZE
	wv.Bind("pmClose", func() { pPostMessage.Call(hwnd, 0x0010, 0, 0) }) // WM_CLOSE
	wv.Bind("pmTop", func(on bool) {
		after := ^uintptr(1) // HWND_NOTOPMOST (-2)
		if on {
			after = ^uintptr(0) // HWND_TOPMOST (-1)
		}
		pSetWindowPos.Call(hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize)
	})
	minW, minH = int32(300*scale), int32(260*scale)
	var normalH int32
	wv.Bind("pmShade", func(on bool) {
		var r [4]int32
		pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		w := r[2] - r[0]
		nh := normalH
		if on {
			normalH = r[3] - r[1]
			minH = int32(18 * scale)
			nh = minH
		} else {
			minH = int32(260 * scale)
			if nh < minH {
				nh = int32(ch)
			}
		}
		pSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(w), uintptr(nh), swpNoMove|swpNoZOrder)
	})
	// resize from the skinned edges: 10 left, 11 right, 12 top, 13 top-left, 14 top-right, 15 bottom, 16 bottom-left, 17 bottom-right
	wv.Bind("pmResize", func(ht int) {
		if ht < 10 || ht > 17 {
			return
		}
		pReleaseCapture.Call()
		pPostMessage.Call(hwnd, 0x00A1, uintptr(ht), 0)
	})
	wv.Navigate(url)
	wv.Run()
	return true
}
