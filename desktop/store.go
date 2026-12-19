package main

// What this program keeps on the computer (never on the USB): the original order of every
// playlist it has shuffled, so Revert works on any later day, and dated full copies of each
// library file taken before the first change of a session.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

const keepBackups = 5

var (
	storeMu  sync.Mutex
	unsafeFS = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

func dataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, "rbshuffle")
	os.MkdirAll(d, 0o700)
	return d
}

type originals map[string]map[string][]string // library key -> playlist id -> track ids

func loadOriginals() originals {
	o := originals{}
	if b, err := os.ReadFile(filepath.Join(dataDir(), "originals.json")); err == nil {
		json.Unmarshal(b, &o)
	}
	return o
}

func (o originals) save() {
	b, _ := json.MarshalIndent(o, "", " ")
	tmp := filepath.Join(dataDir(), "originals.json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, filepath.Join(dataDir(), "originals.json"))
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func sameOrder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// originalOf returns the remembered original order if it still describes the same tracks.
func originalOf(key, pid string, current []string) []string {
	storeMu.Lock()
	defer storeMu.Unlock()
	was := loadOriginals()[key][pid]
	if was == nil || !sameSet(was, current) {
		return nil
	}
	return was
}

// rememberOriginal records the order a playlist had before this program first changed it.
func rememberOriginal(key, pid string, current []string) {
	storeMu.Lock()
	defer storeMu.Unlock()
	o := loadOriginals()
	if was := o[key][pid]; was != nil && sameSet(was, current) {
		return
	}
	if o[key] == nil {
		o[key] = map[string][]string{}
	}
	o[key][pid] = append([]string(nil), current...)
	o.save()
}

// backupFiles copies the given files into a dated folder and prunes old ones.
func backupFiles(key string, files map[string][]byte) (string, error) {
	root := filepath.Join(dataDir(), "backups", unsafeFS.ReplaceAllString(key, "_"))
	dir := filepath.Join(root, time.Now().Format("2006-01-02_15-04-05"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return "", err
		}
	}
	if list, err := os.ReadDir(root); err == nil && len(list) > keepBackups {
		for _, old := range list[:len(list)-keepBackups] {
			os.RemoveAll(filepath.Join(root, old.Name()))
		}
	}
	return dir, nil
}

// One full backup per library per run of the program is enough: it holds the state from
// before this session's first change.
var backedUp = map[string]bool{}

func backedUpThisSession(key string) bool {
	storeMu.Lock()
	defer storeMu.Unlock()
	return backedUp[key]
}

func markBackedUp(key string) {
	storeMu.Lock()
	defer storeMu.Unlock()
	backedUp[key] = true
}
