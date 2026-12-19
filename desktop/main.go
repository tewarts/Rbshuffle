// rbshuffle: shuffle rekordbox playlists, on a rekordbox USB or in rekordbox's own
// collection. It runs a small page in your browser, served only to this computer.
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const version = "1.0"

//go:embed ui.html
var uiHTML []byte

type source struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "usb" or "rekordbox"
	Title  string `json:"title"`
	Detail string `json:"detail"`
	path   string
}

type loaded struct {
	lib Library
	sig string
}

var (
	mu       sync.Mutex // one request at a time: this is a single-user tool
	cache    = map[string]*loaded{}
	token    string
	lastPing = time.Now()
	pinged   bool
)

func sources() []source {
	var out []source
	for _, root := range usbRoots() {
		name := filepath.Base(root)
		if vol := filepath.VolumeName(root); vol != "" {
			name = vol
		}
		out = append(out, source{ID: "usb:" + root, Kind: "usb", Title: "USB " + name, Detail: root, path: root})
	}
	if db := rekordboxDB(); db != "" {
		out = append(out, source{ID: "rekordbox", Kind: "rekordbox", Title: "rekordbox on this computer", Detail: db, path: db})
	}
	return out
}

func signature(s source) string {
	files := []string{s.path, s.path + "-wal"}
	if s.Kind == "usb" {
		dir := findUSBLibrary(s.path)
		files = []string{filepath.Join(dir, "export.pdb"), filepath.Join(dir, "exportLibrary.db")}
	}
	sig := ""
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			sig += fmt.Sprintf("%d:%d;", st.Size(), st.ModTime().UnixNano())
		} else {
			sig += "-;"
		}
	}
	return sig
}

// library opens a source, or reuses the copy in memory while its files haven't changed.
func library(id string) (Library, source, error) {
	for _, s := range sources() {
		if s.ID != id {
			continue
		}
		sig := signature(s)
		if c := cache[id]; c != nil && c.sig == sig {
			if s.Kind == "rekordbox" && rekordboxRunning() {
				return nil, s, errors.New("rekordbox is open. Quit rekordbox, then press Refresh")
			}
			return c.lib, s, nil
		}
		var lib Library
		var err error
		if s.Kind == "usb" {
			lib, err = openUSB(s.path)
		} else {
			lib, err = openMaster(s.path)
		}
		if err != nil {
			delete(cache, id)
			return nil, s, err
		}
		cache[id] = &loaded{lib, sig}
		return lib, s, nil
	}
	delete(cache, id)
	return nil, source{}, errors.New("that library is no longer available. Press Refresh")
}

func isChanged(lib Library, pid string, cur []string) bool {
	was := originalOf(lib.Key(), pid, cur)
	return was != nil && !sameOrder(was, cur)
}

func tracksOf(lib Library, pid string) map[string]any {
	order := lib.Order(pid)
	list := make([]Track, len(order))
	for i, id := range order {
		list[i] = lib.Track(id)
	}
	return map[string]any{"tracks": list, "changed": isChanged(lib, pid, order)}
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

func api(mux *http.ServeMux, path string, post bool, fn func(r *http.Request) (any, error)) {
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if post != (r.Method == http.MethodPost) {
			http.Error(w, "wrong method", http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		v, err := fn(r)
		reply(w, v, err)
	})
}

func change(r *http.Request, pick func(lib Library, pid string, cur []string) ([]string, error)) (any, error) {
	lib, s, err := library(r.URL.Query().Get("src"))
	if err != nil {
		return nil, err
	}
	pid := r.URL.Query().Get("pid")
	cur := lib.Order(pid)
	if len(cur) < 2 {
		return nil, errors.New("this playlist has fewer than two tracks")
	}
	next, err := pick(lib, pid, cur)
	if err != nil {
		return nil, err
	}
	rememberOriginal(lib.Key(), pid, cur)
	note, err := lib.SetOrder(pid, next)
	if err != nil {
		delete(cache, s.ID) // read the files afresh next time
		return nil, err
	}
	cache[s.ID].sig = signature(s)
	out := tracksOf(lib, pid)
	out["note"] = note
	return out, nil
}

func main() {
	b := make([]byte, 16)
	rand.Read(b)
	token = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Println("Could not start:", err)
		os.Exit(1)
	}
	host := ln.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(uiHTML)
	})
	api(mux, "/api/state", false, func(r *http.Request) (any, error) {
		list := sources()
		if list == nil {
			list = []source{}
		}
		return map[string]any{"os": osName(), "version": version, "sources": list, "rekordboxRunning": rekordboxRunning()}, nil
	})
	api(mux, "/api/library", false, func(r *http.Request) (any, error) {
		lib, _, err := library(r.URL.Query().Get("src"))
		if err != nil {
			return nil, err
		}
		lists := lib.Playlists()
		for i := range lists {
			if !lists[i].Folder {
				lists[i].Changed = isChanged(lib, lists[i].ID, lib.Order(lists[i].ID))
			}
		}
		if lists == nil {
			lists = []Playlist{}
		}
		return map[string]any{"note": lib.Note(), "playlists": lists}, nil
	})
	api(mux, "/api/tracks", false, func(r *http.Request) (any, error) {
		lib, _, err := library(r.URL.Query().Get("src"))
		if err != nil {
			return nil, err
		}
		return tracksOf(lib, r.URL.Query().Get("pid")), nil
	})
	api(mux, "/api/shuffle", true, func(r *http.Request) (any, error) {
		return change(r, func(_ Library, _ string, cur []string) ([]string, error) { return shuffled(cur), nil })
	})
	api(mux, "/api/revert", true, func(r *http.Request) (any, error) {
		return change(r, func(lib Library, pid string, cur []string) ([]string, error) {
			was := originalOf(lib.Key(), pid, cur)
			if was == nil {
				return nil, errors.New("there is no remembered original order for this playlist")
			}
			return was, nil
		})
	})
	api(mux, "/api/ping", true, func(r *http.Request) (any, error) {
		lastPing, pinged = time.Now(), true
		return map[string]bool{"ok": true}, nil
	})
	api(mux, "/api/quit", true, func(r *http.Request) (any, error) {
		go func() { time.Sleep(200 * time.Millisecond); os.Exit(0) }()
		return map[string]bool{"ok": true}, nil
	})
	mux.HandleFunc("/api/audio", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lib, _, err := library(r.URL.Query().Get("src"))
		file := ""
		if err == nil {
			file = lib.Track(r.URL.Query().Get("id")).file
		}
		mu.Unlock()
		if file == "" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, file)
	})
	// Only this computer, only this page: requests must name our own address as host and
	// carry the token handed out in the page URL, so no other website can drive the tool.
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Host != host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Header.Get("X-Token") != token && r.URL.Query().Get("t") != token {
			http.Error(w, "Open rbshuffle from its own window; this address only works with the link it printed.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
	url := "http://" + host + "/?t=" + token
	fmt.Println("rbshuffle " + version + " is running on " + osName() + ".")
	fmt.Println("If your browser didn't open, go to: " + url)
	fmt.Println("Close the browser tab (or this window) to quit.")
	if os.Getenv("RBSHUFFLE_NO_BROWSER") == "" {
		openBrowser(url)
	}
	// Quit by itself once the page has gone away.
	go func() {
		for range time.Tick(5 * time.Second) {
			mu.Lock()
			gone := pinged && time.Since(lastPing) > 150*time.Second
			mu.Unlock()
			if gone {
				os.Exit(0)
			}
		}
	}()
	if err := http.Serve(ln, guarded); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
