// PLAYMAK - a tiny retro cassette-deck music player for Windows.
//
// Paste a YouTube link -> the audio is saved locally -> play it anytime, offline.
// The Go side is a small local HTTP server (library, downloads, audio streaming)
// plus a native WebView2 window; the whole player UI lives in ui.html.
//
// SPDX-License-Identifier: MIT
package main

import (
	"archive/zip"
	"bufio"
	"crypto/md5"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui.html
var uiHTML []byte

// version is set at build time: -ldflags "-X main.version=1.0.0"
var version = "dev"

const (
	addr    = "127.0.0.1:8765"
	ytdlURL = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"
	denoURL = "https://github.com/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip"
)

var audioExt = map[string]string{".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".mp4": "audio/mp4", ".aac": "audio/aac",
	".webm": "audio/webm", ".opus": "audio/ogg", ".ogg": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac"}

var (
	musicDir, dataDir, binDir string
	libFile                   string
	libMu                     sync.Mutex
	jobsMu                    sync.Mutex
	jobs                      = map[string]*Job{}
	jobOrder                  []string
	jobSeq                    int64
	lastPing                  atomic.Int64
	toolsMu                   sync.Mutex
	toolState                 atomic.Value // string
	dlSlots                   = make(chan struct{}, 2)
	running                   sync.Map // *exec.Cmd
)

type Track struct {
	ID       string  `json:"id"`
	YTID     string  `json:"ytid,omitempty"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Duration float64 `json:"duration"`
	File     string  `json:"file"`
	Added    float64 `json:"added"`
	Source   string  `json:"source"`
	Codec    string  `json:"codec,omitempty"`
	Kbps     int     `json:"kbps,omitempty"`
	URL      string  `json:"url,omitempty"`
}

type Job struct {
	ID       string  `json:"id"`
	URL      string  `json:"url"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	Title    string  `json:"title"`
	Error    string  `json:"error"`
	TrackID  string  `json:"trackId"`
	Note     string  `json:"note"`
}

// ------------------------------------------------------------------ paths
func setupPaths() {
	home, _ := os.UserHomeDir()
	musicDir = filepath.Join(home, "Music", "PLAYMAK")
	if d := os.Getenv("PLAYMAK_MUSIC"); d != "" {
		musicDir = d
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	dataDir = filepath.Join(base, "PLAYMAK")
	binDir = filepath.Join(dataDir, "bin")
	os.MkdirAll(musicDir, 0o755)
	os.MkdirAll(binDir, 0o755)
	libFile = filepath.Join(musicDir, "library.json")
}

// ------------------------------------------------------------------ library
func loadLib() []Track {
	var lib []Track
	b, err := os.ReadFile(libFile)
	if err == nil {
		json.Unmarshal(b, &lib)
	}
	return lib
}

func saveLib(lib []Track) {
	if lib == nil {
		lib = []Track{}
	}
	b, _ := json.MarshalIndent(lib, "", " ")
	tmp := libFile + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, libFile)
	}
}

var junkRe = regexp.MustCompile(`(?i)\s*[\(\[](official|lyrics?|audio|video|hd|hq|4k|music video|visualizer)[^\)\]]*[\)\]]`)
var idTailRe = regexp.MustCompile(`\s*\[[A-Za-z0-9_-]{11}\]$`)

func splitTitle(title, uploader string) (string, string) {
	t := strings.TrimSpace(junkRe.ReplaceAllString(title, ""))
	if i := strings.Index(t, " - "); i > 0 {
		return strings.TrimSpace(t[:i]), strings.TrimSpace(t[i+3:])
	}
	up := strings.TrimSpace(strings.TrimSuffix(uploader, " - Topic"))
	return up, t
}

func scanLibrary() []Track {
	libMu.Lock()
	defer libMu.Unlock()
	lib := loadLib()
	entries, _ := os.ReadDir(musicDir)
	files := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			if _, ok := audioExt[strings.ToLower(filepath.Ext(e.Name()))]; ok {
				files[e.Name()] = true
			}
		}
	}
	changed := false
	kept := lib[:0]
	known := map[string]bool{}
	for _, t := range lib {
		if files[t.File] {
			kept = append(kept, t)
			known[t.File] = true
		} else {
			changed = true
		}
	}
	lib = kept
	var newFiles []string
	for f := range files {
		if !known[f] {
			newFiles = append(newFiles, f)
		}
	}
	sort.Strings(newFiles)
	for _, f := range newFiles {
		name := idTailRe.ReplaceAllString(strings.TrimSuffix(f, filepath.Ext(f)), "")
		a, t := splitTitle(name, "")
		h := md5.Sum([]byte(f))
		lib = append(lib, Track{ID: "local-" + hex.EncodeToString(h[:])[:10], Title: t, Artist: a, File: f,
			Added: float64(time.Now().Unix()), Source: "local"})
		changed = true
	}
	if changed {
		saveLib(lib)
	}
	if lib == nil {
		lib = []Track{}
	}
	return lib
}

// ------------------------------------------------------------------ engine (yt-dlp + deno)
func ytdlPath() string {
	if runtime.GOOS != "windows" {
		if p, err := exec.LookPath("yt-dlp"); err == nil {
			return p
		}
		return filepath.Join(binDir, "yt-dlp")
	}
	return filepath.Join(binDir, "yt-dlp.exe")
}

func denoPath() string {
	if runtime.GOOS != "windows" {
		if p, err := exec.LookPath("deno"); err == nil {
			return p
		}
		return filepath.Join(binDir, "deno")
	}
	return filepath.Join(binDir, "deno.exe")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func fetch(u, dst string) error {
	c := &http.Client{Timeout: 10 * time.Minute}
	resp, err := c.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d for %s", resp.StatusCode, u)
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func ensureTools() error {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	if exists(ytdlPath()) && exists(denoPath()) {
		toolState.Store("ready")
		return nil
	}
	if runtime.GOOS != "windows" {
		if exists(ytdlPath()) {
			toolState.Store("ready")
			return nil
		}
		toolState.Store("error")
		return errors.New("yt-dlp not found")
	}
	toolState.Store("installing")
	if !exists(ytdlPath()) {
		if err := fetch(ytdlURL, ytdlPath()); err != nil {
			toolState.Store("error")
			return fmt.Errorf("could not download the engine (yt-dlp): %v", err)
		}
	}
	if !exists(denoPath()) {
		zp := filepath.Join(binDir, "deno.zip")
		if err := fetch(denoURL, zp); err != nil {
			toolState.Store("error")
			return fmt.Errorf("could not download Deno: %v", err)
		}
		if err := unzipOne(zp, "deno.exe", denoPath()); err != nil {
			toolState.Store("error")
			return fmt.Errorf("could not unpack Deno: %v", err)
		}
		os.Remove(zp)
	}
	toolState.Store("ready")
	return nil
}

func unzipOne(zp, name, dst string) error {
	r, err := zip.OpenReader(zp)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.EqualFold(filepath.Base(f.Name), name) {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			out, err := os.Create(dst + ".part")
			if err != nil {
				rc.Close()
				return err
			}
			_, err = io.Copy(out, rc)
			rc.Close()
			out.Close()
			if err != nil {
				return err
			}
			return os.Rename(dst+".part", dst)
		}
	}
	return errors.New(name + " not in archive")
}

// keep yt-dlp fresh (YouTube changes often)
func autoUpdate() {
	p := ytdlPath()
	st, err := os.Stat(p)
	if err != nil || runtime.GOOS != "windows" || time.Since(st.ModTime()) < 72*time.Hour {
		return
	}
	cmd := exec.Command(p, "-U")
	hideWindow(cmd)
	cmd.Run()
	now := time.Now()
	os.Chtimes(p, now, now)
}

// ------------------------------------------------------------------ downloads
var ytIDRe = regexp.MustCompile(`(?:v=|youtu\.be/|shorts/|embed/|live/)([A-Za-z0-9_-]{11})`)

func setJob(j *Job, f func(*Job)) {
	jobsMu.Lock()
	f(j)
	jobsMu.Unlock()
}

func downloadJob(j *Job) {
	dlSlots <- struct{}{}
	defer func() { <-dlSlots }()

	if m := ytIDRe.FindStringSubmatch(j.URL); m != nil {
		libMu.Lock()
		for _, t := range loadLib() {
			if t.YTID == m[1] && exists(filepath.Join(musicDir, t.File)) {
				libMu.Unlock()
				setJob(j, func(j *Job) {
					j.Status, j.Progress, j.TrackID, j.Note, j.Title = "done", 100, t.ID, "already in library", t.Title
				})
				return
			}
		}
		libMu.Unlock()
	}
	if toolState.Load() != "ready" {
		setJob(j, func(j *Job) { j.Status = "installing" })
	}
	if err := ensureTools(); err != nil {
		setJob(j, func(j *Job) { j.Status, j.Error = "error", err.Error() })
		return
	}
	setJob(j, func(j *Job) { j.Status = "starting" })

	args := []string{
		"-f", "bestaudio/best", // original best audio stream (usually Opus ~160k) - no re-encoding
		"--no-playlist", "--newline", "--progress", "--windows-filenames", "--no-mtime", "--no-part",
		"-o", filepath.Join(musicDir, "%(title).120B [%(id)s].%(ext)s"),
		"--progress-template", "download:PMPROG %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"--print", "before_dl:PMTITLE %(title)s",
		"--print", "after_move:PMJSON %(.{id,title,uploader,artist,track,duration,acodec,abr,webpage_url,filepath})j",
	}
	if exists(denoPath()) {
		args = append(args, "--js-runtimes", "deno:"+denoPath())
	}
	args = append(args, "--", j.URL)
	cmd := exec.Command(ytdlPath(), args...)
	hideWindow(cmd)
	stdout, _ := cmd.StdoutPipe()
	stderrP, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		setJob(j, func(j *Job) { j.Status, j.Error = "error", "engine failed to start: "+err.Error() })
		return
	}
	running.Store(cmd, true)
	defer running.Delete(cmd)

	var info map[string]any
	var infoMu sync.Mutex
	var errLines []string
	handle := func(line string, isErr bool) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "PMPROG "):
			f := strings.Fields(line[7:])
			if len(f) == 3 {
				done, _ := strconv.ParseFloat(f[0], 64)
				tot, _ := strconv.ParseFloat(f[1], 64)
				if tot <= 0 {
					tot, _ = strconv.ParseFloat(f[2], 64)
				}
				if tot > 0 {
					setJob(j, func(j *Job) { j.Status, j.Progress = "downloading", done*100/tot })
				}
			}
		case strings.HasPrefix(line, "PMTITLE "):
			t := line[8:]
			setJob(j, func(j *Job) { j.Title, j.Status = t, "downloading" })
		case strings.HasPrefix(line, "PMJSON "):
			var m map[string]any
			if json.Unmarshal([]byte(line[7:]), &m) == nil {
				infoMu.Lock()
				info = m
				infoMu.Unlock()
			}
		case isErr && line != "":
			infoMu.Lock()
			errLines = append(errLines, line)
			if len(errLines) > 40 {
				errLines = errLines[1:]
			}
			infoMu.Unlock()
		}
	}
	scan := func(r io.Reader, isErr bool, wg *sync.WaitGroup) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 1<<20), 1<<22)
		for sc.Scan() {
			handle(sc.Text(), isErr)
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go scan(stdout, false, &wg)
	go scan(stderrP, true, &wg)
	wg.Wait()
	err := cmd.Wait()
	if info == nil {
		msg := lastErr(strings.Join(errLines, "\n"))
		if msg == "" && err != nil {
			msg = err.Error()
		}
		setJob(j, func(j *Job) { j.Status, j.Error = "error", msg })
		return
	}
	str := func(k string) string { s, _ := info[k].(string); return s }
	num := func(k string) float64 { f, _ := info[k].(float64); return f }
	path := str("filepath")
	if !exists(path) {
		entries, _ := os.ReadDir(musicDir)
		for _, e := range entries {
			if strings.Contains(e.Name(), "["+str("id")+"]") {
				path = filepath.Join(musicDir, e.Name())
			}
		}
	}
	if !exists(path) {
		setJob(j, func(j *Job) { j.Status, j.Error = "error", "downloaded file not found" })
		return
	}
	artist, title := splitTitle(str("title"), str("uploader"))
	if str("artist") != "" && str("track") != "" {
		artist, title = strings.Split(str("artist"), ",")[0], str("track")
	}
	codec := strings.Split(str("acodec"), ".")[0]
	tr := Track{ID: str("id"), YTID: str("id"), Title: title, Artist: artist, Duration: num("duration"),
		File: filepath.Base(path), Added: float64(time.Now().Unix()), Source: "youtube", Codec: codec,
		Kbps: int(num("abr") + 0.5), URL: str("webpage_url")}
	libMu.Lock()
	lib := loadLib()
	out := lib[:0]
	for _, t := range lib {
		if t.File != tr.File && t.ID != tr.ID {
			out = append(out, t)
		}
	}
	saveLib(append(out, tr))
	libMu.Unlock()
	setJob(j, func(j *Job) { j.Status, j.Progress, j.TrackID = "done", 100, tr.ID })
}

func lastErr(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "ERROR") {
			m := strings.TrimSpace(lines[i])
			if len(m) > 300 {
				m = m[:300]
			}
			return m
		}
	}
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		m := lines[len(lines)-1]
		if len(m) > 300 {
			m = m[:300]
		}
		return m
	}
	return ""
}

// ------------------------------------------------------------------ http
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func readBody(r *http.Request) map[string]any {
	m := map[string]any{}
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&m)
	return m
}

func sval(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(uiHTML)
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("/api/library", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, scanLibrary()) })
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		st, _ := toolState.Load().(string)
		writeJSON(w, map[string]any{"engine": st, "music": musicDir, "version": version})
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		jobsMu.Lock()
		out := []Job{}
		for _, id := range jobOrder {
			if j, ok := jobs[id]; ok {
				out = append(out, *j)
			}
		}
		jobsMu.Unlock()
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/download", func(w http.ResponseWriter, r *http.Request) {
		u := strings.TrimSpace(sval(readBody(r), "url"))
		pu, err := url.Parse(u)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
			w.WriteHeader(400)
			writeJSON(w, map[string]string{"error": "Invalid link"})
			return
		}
		jobsMu.Lock()
		jobSeq++
		j := &Job{ID: fmt.Sprintf("j%d", jobSeq), URL: u, Status: "queued"}
		jobs[j.ID] = j
		jobOrder = append(jobOrder, j.ID)
		for len(jobOrder) > 30 {
			delete(jobs, jobOrder[0])
			jobOrder = jobOrder[1:]
		}
		cp := *j
		jobsMu.Unlock()
		go downloadJob(j)
		writeJSON(w, cp)
	})
	mux.HandleFunc("/api/dismiss", func(w http.ResponseWriter, r *http.Request) {
		id := sval(readBody(r), "id")
		jobsMu.Lock()
		delete(jobs, id)
		for i, x := range jobOrder {
			if x == id {
				jobOrder = append(jobOrder[:i], jobOrder[i+1:]...)
				break
			}
		}
		jobsMu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/delete", func(w http.ResponseWriter, r *http.Request) {
		id := sval(readBody(r), "id")
		libMu.Lock()
		lib := loadLib()
		out := lib[:0]
		for _, t := range lib {
			if t.ID == id {
				os.Remove(filepath.Join(musicDir, t.File))
			} else {
				out = append(out, t)
			}
		}
		saveLib(out)
		libMu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/rename", func(w http.ResponseWriter, r *http.Request) {
		b := readBody(r)
		libMu.Lock()
		lib := loadLib()
		for i := range lib {
			if lib[i].ID == sval(b, "id") {
				lib[i].Title, lib[i].Artist = sval(b, "title"), sval(b, "artist")
			}
		}
		saveLib(lib)
		libMu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/duration", func(w http.ResponseWriter, r *http.Request) {
		b := readBody(r)
		d, _ := b["duration"].(float64)
		libMu.Lock()
		lib := loadLib()
		for i := range lib {
			if lib[i].ID == sval(b, "id") && lib[i].Duration == 0 {
				lib[i].Duration = float64(int(d + 0.5))
			}
		}
		saveLib(lib)
		libMu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		openPath(musicDir)
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/music/", func(w http.ResponseWriter, r *http.Request) {
		name, err := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/music/"))
		if err != nil || name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(musicDir, name)
		f, err := os.Open(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		if ct, ok := audioExt[strings.ToLower(filepath.Ext(name))]; ok {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeContent(w, r, name, st.ModTime(), f) // handles Range requests (seeking)
	})
	return mux
}

// ------------------------------------------------------------------ window
func findBrowser() string {
	var c []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if root := os.Getenv(env); root != "" {
				c = append(c, filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(root, `Google\Chrome\Application\chrome.exe`))
			}
		}
	case "darwin":
		c = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"}
	default:
		for _, n := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				c = append(c, p)
			}
		}
	}
	for _, p := range c {
		if exists(p) {
			return p
		}
	}
	return ""
}

// opens the player in its own small app window; returns the process (or nil)
func openWindow(u string) *exec.Cmd {
	if b := findBrowser(); b != "" {
		cmd := exec.Command(b, "--app="+u, "--user-data-dir="+filepath.Join(dataDir, "window"),
			"--window-size=392,812", "--no-first-run", "--no-default-browser-check", "--disable-features=Translate,msEdgeSidebarV2",
			"--autoplay-policy=no-user-gesture-required", "--disable-background-timer-throttling",
			"--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows")
		if cmd.Start() == nil {
			return cmd
		}
	}
	openPath(u)
	return nil
}

func main() {
	setupPaths()
	toolState.Store("unknown")
	noWindow := len(os.Args) > 1 && os.Args[1] == "--no-window"
	u := "http://" + addr + "/"

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if noWindow || focusExisting() { // already running with its window -> just bring it up
			return
		}
		killOthers() // an old copy is holding the port without a window: replace it
		for i := 0; i < 20 && err != nil; i++ {
			time.Sleep(250 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
		}
		if err != nil {
			openWindow(u)
			return
		}
	}
	go func() {
		if ensureTools() == nil {
			autoUpdate()
		}
	}()
	go http.Serve(ln, routes())
	if noWindow {
		select {}
	}
	quit := func() {
		running.Range(func(k, _ any) bool { k.(*exec.Cmd).Process.Kill(); return true })
		os.Exit(0)
	}
	// native desktop window (WebView2). Blocks until the user closes it.
	if runNative(u) {
		quit()
	}

	// fallback (no WebView2 runtime): app-style browser window + heartbeat
	start := time.Now()
	proc := openWindow(u)
	procDone := make(chan struct{})
	if proc != nil {
		go func() { proc.Wait(); close(procDone) }()
	}
	for range time.Tick(2 * time.Second) {
		exited := proc == nil
		select {
		case <-procDone:
			exited = true
		default:
		}
		lp := lastPing.Load()
		if proc != nil && exited && time.Since(start) > 8*time.Second && (lp == 0 || time.Since(time.Unix(lp, 0)) > 6*time.Second) {
			quit()
		}
		if exited {
			if lp == 0 && time.Since(start) > 120*time.Second {
				quit()
			}
			if lp != 0 && time.Since(time.Unix(lp, 0)) > 150*time.Second {
				quit()
			}
		}
	}
}
