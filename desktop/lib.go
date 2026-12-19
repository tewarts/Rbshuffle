package main

import (
	"crypto/rand"
	"encoding/binary"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Playlist and Track are what the screen shows; ids are opaque strings.
type Playlist struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  bool   `json:"folder"`
	Depth   int    `json:"depth"`
	Count   int    `json:"count"`
	Changed bool   `json:"changed"`
}

type Track struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Audio  bool   `json:"audio"`
	file   string
}

// Library is one place playlists live: a rekordbox USB, or rekordbox's own collection.
type Library interface {
	Key() string  // stable name for this library in the originals/backup store
	Note() string // one line for the screen about what will be changed
	Playlists() []Playlist
	Order(pid string) []string
	Track(id string) Track
	// SetOrder puts the playlist in the given order and saves it to disk, verified.
	SetOrder(pid string, ids []string) (note string, err error)
}

func randInt(n int) int {
	var b [8]byte
	lim := (^uint64(0) / uint64(n)) * uint64(n)
	for {
		rand.Read(b[:])
		if v := binary.LittleEndian.Uint64(b[:]); v < lim {
			return int(v % uint64(n))
		}
	}
}

// shuffled returns a random order that differs from the input whenever that is possible.
func shuffled(ids []string) []string {
	out := append([]string(nil), ids...)
	distinct := map[string]bool{}
	for _, id := range ids {
		distinct[id] = true
	}
	for tries := 0; tries < 8; tries++ {
		for i := len(out) - 1; i > 0; i-- {
			j := randInt(i + 1)
			out[i], out[j] = out[j], out[i]
		}
		if len(distinct) < 2 || !sameOrder(out, ids) {
			break
		}
	}
	return out
}

// normPath makes file paths from the two USB libraries comparable.
func normPath(p string) string {
	p = strings.TrimLeft(strings.ReplaceAll(p, "\\", "/"), "/")
	return strings.ToLower(norm.NFC.String(p))
}

type treeNode struct {
	id, parent, name string
	folder           bool
	count            int
}

// flatten turns parent links into the indented list the screen shows.
func flatten(nodes []treeNode, rootIDs map[string]bool) []Playlist {
	known := map[string]bool{}
	for _, n := range nodes {
		known[n.id] = true
	}
	kids := map[string][]treeNode{}
	for _, n := range nodes {
		p := n.parent
		if rootIDs[p] || !known[p] {
			p = ""
		}
		kids[p] = append(kids[p], n)
	}
	var out []Playlist
	seen := map[string]bool{}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, n := range kids[parent] {
			if seen[n.id] || depth > 20 {
				continue
			}
			seen[n.id] = true
			folder := len(kids[n.id]) > 0 || (n.folder && n.count == 0)
			out = append(out, Playlist{ID: n.id, Name: n.name, Folder: folder, Depth: depth, Count: n.count})
			walk(n.id, depth+1)
		}
	}
	walk("", 0)
	return out
}

// chainName is "Folder/Sub/Playlist", used to match playlists between the two USB libraries.
func chainName(nodes []treeNode, id string) string {
	by := map[string]treeNode{}
	for _, n := range nodes {
		by[n.id] = n
	}
	var names []string
	for i := 0; i < 20; i++ {
		n, ok := by[id]
		if !ok {
			break
		}
		names = append([]string{n.name}, names...)
		id = n.parent
	}
	return strings.Join(names, "/")
}
