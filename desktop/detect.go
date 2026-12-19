package main

// Finding things on this computer: which operating system this is, where rekordbox keeps its
// library, which plugged-in drives are rekordbox USBs, and whether rekordbox is running.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func osName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	}
	return runtime.GOOS
}

// usbRoots lists every mounted drive that has PIONEER/rekordbox on it.
func usbRoots() []string {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		for c := 'A'; c <= 'Z'; c++ {
			candidates = append(candidates, string(c)+`:\`)
		}
	case "darwin":
		m, _ := filepath.Glob("/Volumes/*")
		candidates = m
	default:
		for _, pat := range []string{"/media/*", "/media/*/*", "/run/media/*/*", "/mnt/*"} {
			m, _ := filepath.Glob(pat)
			candidates = append(candidates, m...)
		}
	}
	candidates = append(candidates, filepath.SplitList(os.Getenv("RBSHUFFLE_USB"))...)
	var out []string
	seen := map[string]bool{}
	for _, c := range candidates {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if findUSBLibrary(c) != "" {
			out = append(out, c)
		}
	}
	return out
}

// rekordboxDB returns where rekordbox's collection lives, or "" if rekordbox isn't set up
// here. rekordbox records the location in its agent's options.json; the default folder is
// the fallback.
func rekordboxDB() string {
	if p := os.Getenv("RBSHUFFLE_MASTER"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	var appData, fallback string
	switch runtime.GOOS {
	case "windows":
		appData = os.Getenv("APPDATA")
		fallback = filepath.Join(appData, "Pioneer", "rekordbox", "master.db")
	case "darwin":
		appData = filepath.Join(home, "Library", "Application Support")
		fallback = filepath.Join(home, "Library", "Pioneer", "rekordbox", "master.db")
	default:
		return ""
	}
	if b, err := os.ReadFile(filepath.Join(appData, "Pioneer", "rekordboxAgent", "storage", "options.json")); err == nil {
		var opts struct {
			Options [][]any `json:"options"`
		}
		if json.Unmarshal(b, &opts) == nil {
			for _, o := range opts.Options {
				if len(o) == 2 && o[0] == "db-path" {
					if p, ok := o[1].(string); ok && fileExists(p) {
						return p
					}
				}
			}
		}
	}
	if fileExists(fallback) {
		return fallback
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func rekordboxRunning() bool {
	if os.Getenv("RBSHUFFLE_FAKE_RUNNING") != "" {
		return true
	}
	switch runtime.GOOS {
	case "windows":
		out, err := hidden(exec.Command("tasklist", "/FI", "IMAGENAME eq rekordbox.exe", "/NH", "/FO", "CSV")).Output()
		return err == nil && strings.Contains(strings.ToLower(string(out)), "rekordbox.exe")
	case "darwin":
		return exec.Command("pgrep", "-x", "rekordbox").Run() == nil
	}
	return false
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		hidden(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
	case "darwin":
		exec.Command("open", url).Start()
	default:
		exec.Command("xdg-open", url).Start()
	}
}
