package main

// rekordbox's own collection (master.db). Changing a playlist's order means renumbering
// TrackNo on its rows; like rekordbox itself, every changed row is stamped with the next
// local update number and the counter in agentRegistry is moved on, so rekordbox (and its
// cloud sync) see the change as an ordinary edit.

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"time"
)

type masterRow struct {
	id, content string
	trackNo     int64
}

type masterLib struct {
	path   string
	nodes  []treeNode
	rows   map[string][]masterRow // playlist id -> rows in play order
	byRow  map[string]string      // row id -> content id
	tracks map[string]Track       // content id -> track
}

func openMaster(path string) (*masterLib, error) {
	if rekordboxRunning() {
		return nil, errors.New("rekordbox is open. Quit rekordbox, then press Refresh")
	}
	p, _, err := openEncrypted(masterKey, path)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	m := &masterLib{path: path, rows: map[string][]masterRow{}, byRow: map[string]string{}, tracks: map[string]Track{}}
	str := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	rs, err := p.db.Query("SELECT ID, Name, ParentID, Attribute FROM djmdPlaylist WHERE COALESCE(rb_local_deleted, 0) = 0 ORDER BY Seq")
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var id string
		var name, parent *string
		var attr *int64
		if err := rs.Scan(&id, &name, &parent, &attr); err != nil {
			rs.Close()
			return nil, err
		}
		// Attribute: 0 = playlist, 1 = folder, 4 = smart playlist (its order is computed, so it is skipped)
		if attr != nil && *attr != 0 && *attr != 1 {
			continue
		}
		m.nodes = append(m.nodes, treeNode{id: id, parent: str(parent), name: str(name), folder: attr != nil && *attr == 1})
	}
	rs.Close()
	rs, err = p.db.Query("SELECT ID, PlaylistID, ContentID, TrackNo FROM djmdSongPlaylist WHERE COALESCE(rb_local_deleted, 0) = 0 ORDER BY PlaylistID, TrackNo, ID")
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var id string
		var pid, cid *string
		var no *int64
		if err := rs.Scan(&id, &pid, &cid, &no); err != nil {
			rs.Close()
			return nil, err
		}
		r := masterRow{id: id, content: str(cid)}
		if no != nil {
			r.trackNo = *no
		}
		m.rows[str(pid)] = append(m.rows[str(pid)], r)
		m.byRow[id] = r.content
	}
	rs.Close()
	for i := range m.nodes {
		m.nodes[i].count = len(m.rows[m.nodes[i].id])
	}
	rs, err = p.db.Query("SELECT c.ID, c.Title, a.Name, c.FolderPath FROM djmdContent c LEFT JOIN djmdArtist a ON a.ID = c.ArtistID")
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var id string
		var title, artist, file *string
		if err := rs.Scan(&id, &title, &artist, &file); err != nil {
			return nil, err
		}
		m.tracks[id] = Track{Title: str(title), Artist: str(artist), file: str(file)}
	}
	return m, rs.Err()
}

func (m *masterLib) Key() string { return "rekordbox-" + m.path }

func (m *masterLib) Note() string {
	return "This is rekordbox’s own collection on this computer. Keep rekordbox closed while you shuffle; open it afterwards to see the new order."
}

func (m *masterLib) Playlists() []Playlist {
	return flatten(m.nodes, map[string]bool{"root": true, "": true})
}

func (m *masterLib) Order(pid string) []string {
	out := make([]string, len(m.rows[pid]))
	for i, r := range m.rows[pid] {
		out[i] = r.id
	}
	return out
}

func (m *masterLib) Track(rowID string) Track {
	t, ok := m.tracks[m.byRow[rowID]]
	if !ok {
		return Track{ID: rowID, Title: "(missing track)"}
	}
	t.ID = rowID
	if st, err := os.Stat(t.file); err == nil && !st.IsDir() {
		t.Audio = true
	} else {
		t.file = ""
	}
	return t
}

func (m *masterLib) SetOrder(pid string, ids []string) (string, error) {
	if rekordboxRunning() {
		return "", errors.New("rekordbox is open. Quit rekordbox first; nothing was changed")
	}
	if !sameSet(m.Order(pid), ids) {
		return "", errors.New("the playlist's contents changed; press Refresh and try again")
	}
	p, before, err := openEncrypted(masterKey, m.path)
	if err != nil {
		return "", err
	}
	defer p.Close()
	// The file may have changed since it was read: check this playlist's rows again.
	rs, err := p.db.Query("SELECT ID, TrackNo FROM djmdSongPlaylist WHERE PlaylistID = ? AND COALESCE(rb_local_deleted, 0) = 0 ORDER BY TrackNo, ID", pid)
	if err != nil {
		return "", err
	}
	now := map[string]int64{}
	var numbers []int64
	for rs.Next() {
		var id string
		var no *int64
		if err := rs.Scan(&id, &no); err != nil {
			rs.Close()
			return "", err
		}
		var v int64
		if no != nil {
			v = *no
		}
		now[id], numbers = v, append(numbers, v)
	}
	rs.Close()
	if len(now) != len(ids) {
		return "", errors.New("the playlist changed in rekordbox; press Refresh and try again")
	}
	sort.Slice(numbers, func(a, b int) bool { return numbers[a] < numbers[b] })
	for i := range numbers { // keep rekordbox's own numbering when it is clean, otherwise 1..n
		if numbers[i] <= 0 || (i > 0 && numbers[i] == numbers[i-1]) {
			for j := range numbers {
				numbers[j] = int64(j + 1)
			}
			break
		}
	}
	var usn int64
	if err := p.db.QueryRow("SELECT COALESCE(int_1, 0) FROM agentRegistry WHERE registry_id = 'localUpdateCount'").Scan(&usn); err != nil {
		return "", fmt.Errorf("this library has no update counter (%w); it was left untouched", err)
	}
	stamp := time.Now().UTC().Format("2006-01-02 15:04:05.000 +00:00")
	tx, err := p.db.Begin()
	if err != nil {
		return "", err
	}
	changed := 0
	for i, id := range ids {
		was, ok := now[id]
		if !ok {
			tx.Rollback()
			return "", errors.New("the playlist changed in rekordbox; press Refresh and try again")
		}
		if was == numbers[i] {
			continue
		}
		usn++
		changed++
		if _, err := tx.Exec("UPDATE djmdSongPlaylist SET TrackNo = ?, rb_local_usn = ?, updated_at = ? WHERE ID = ?", numbers[i], usn, stamp, id); err != nil {
			tx.Rollback()
			return "", err
		}
	}
	if changed > 0 {
		if _, err := tx.Exec("UPDATE agentRegistry SET int_1 = ?, updated_at = ? WHERE registry_id = 'localUpdateCount'", usn, stamp); err != nil {
			tx.Rollback()
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	enc, err := p.encrypted(masterKey)
	if err != nil {
		return "", err
	}
	if !backedUpThisSession(m.Key()) {
		if _, err := backupFiles(m.Key(), map[string][]byte{"master.db": before}); err != nil {
			return "", fmt.Errorf("could not make a backup first (%w), so nothing was changed", err)
		}
		markBackedUp(m.Key())
	}
	if rekordboxRunning() {
		return "", errors.New("rekordbox was opened meanwhile; nothing was changed")
	}
	if err := replaceFile(m.path, enc); err != nil {
		return "", fmt.Errorf("saving rekordbox’s library failed (%w). It still has the previous order", err)
	}
	byID := map[string]masterRow{}
	for _, r := range m.rows[pid] {
		byID[r.id] = r
	}
	rows := make([]masterRow, len(ids))
	for i, id := range ids {
		rows[i] = byID[id]
		rows[i].trackNo = numbers[i]
	}
	m.rows[pid] = rows
	return " Saved in rekordbox’s library. Open rekordbox to see it.", nil
}
