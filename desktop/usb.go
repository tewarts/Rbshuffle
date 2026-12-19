package main

// A rekordbox USB carries two copies of the playlists: OneLibrary (exportLibrary.db, read by
// newer players and by rekordbox) and the older Device Library (export.pdb). OneLibrary is
// the one shown whenever it can be read; every change is copied to the other one, matching
// playlists by name and tracks by file path, so both always hold the same order.

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

type olEntry struct {
	id   int64
	path string
	seq  int64
}

type usbLib struct {
	root, dir       string
	pdbPath, olPath string
	pdb             *pdbFile
	pdbNodes        []treeNode
	olOK            bool
	olErr           error
	olNodes         []treeNode
	olEntries       map[string][]olEntry
	olTracks        map[string]Track
	key             string
}

func findUSBLibrary(root string) string {
	dir := filepath.Join(root, "PIONEER", "rekordbox")
	for _, f := range []string{"exportLibrary.db", "export.pdb"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err == nil && !st.IsDir() {
			return dir
		}
	}
	return ""
}

func openUSB(root string) (*usbLib, error) {
	u := &usbLib{root: root, dir: findUSBLibrary(root)}
	if u.dir == "" {
		return nil, errors.New("no rekordbox library on this drive")
	}
	u.pdbPath, u.olPath = filepath.Join(u.dir, "export.pdb"), filepath.Join(u.dir, "exportLibrary.db")
	if data, err := os.ReadFile(u.pdbPath); err == nil {
		if p, err := parsePDB(data); err == nil {
			u.pdb = p
			sort.SliceStable(p.playlists, func(a, b int) bool { return p.playlists[a].sortKey < p.playlists[b].sortKey })
			for _, pl := range p.playlists {
				u.pdbNodes = append(u.pdbNodes, treeNode{id: fmt.Sprint(pl.id), parent: fmt.Sprint(pl.parent), name: pl.name, folder: pl.folder, count: len(p.entries[pl.id])})
			}
		}
	}
	if _, err := os.Stat(u.olPath); err == nil {
		u.olErr = u.loadOL()
		u.olOK = u.olErr == nil
	}
	if !u.olOK && u.pdb == nil {
		if u.olErr != nil {
			return nil, fmt.Errorf("OneLibrary could not be read (%v)", u.olErr)
		}
		return nil, errors.New("the library on this drive could not be read")
	}
	if !u.olOK {
		u.key = fmt.Sprintf("usb-pdb-%s-%d", filepath.Base(root), len(u.pdb.data))
	}
	return u, nil
}

func (u *usbLib) loadOL() error {
	p, enc, err := openEncrypted(oneLibKey, u.olPath)
	if err != nil {
		return err
	}
	defer p.Close()
	u.key = "usb-" + hex.EncodeToString(enc[:16])
	u.olNodes, u.olEntries, u.olTracks = nil, map[string][]olEntry{}, map[string]Track{}
	rows, err := p.db.Query("SELECT playlist_id, playlist_id_parent, name, attribute FROM playlist ORDER BY sequenceNo")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var parent, attr *int64
		var name *string
		if err := rows.Scan(&id, &parent, &name, &attr); err != nil {
			rows.Close()
			return err
		}
		n := treeNode{id: strconv.FormatInt(id, 10), parent: "0", folder: attr != nil && *attr == 1}
		if parent != nil {
			n.parent = strconv.FormatInt(*parent, 10)
		}
		if name != nil {
			n.name = *name
		}
		u.olNodes = append(u.olNodes, n)
	}
	rows.Close()
	rows, err = p.db.Query("SELECT pc.playlist_id, pc.content_id, pc.sequenceNo, c.path FROM playlist_content pc LEFT JOIN content c ON c.content_id = pc.content_id ORDER BY pc.playlist_id, pc.sequenceNo, pc.content_id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid, cid int64
		var seq *int64
		var path *string
		if err := rows.Scan(&pid, &cid, &seq, &path); err != nil {
			rows.Close()
			return err
		}
		e := olEntry{id: cid}
		if seq != nil {
			e.seq = *seq
		}
		if path != nil {
			e.path = *path
		}
		k := strconv.FormatInt(pid, 10)
		u.olEntries[k] = append(u.olEntries[k], e)
	}
	rows.Close()
	for i := range u.olNodes {
		u.olNodes[i].count = len(u.olEntries[u.olNodes[i].id])
	}
	rows, err = p.db.Query("SELECT c.content_id, c.title, c.path, a.name FROM content c LEFT JOIN artist a ON a.artist_id = c.artist_id_artist")
	if err != nil {
		rows, err = p.db.Query("SELECT content_id, title, path, NULL FROM content")
		if err != nil {
			return err
		}
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var title, path, artist *string
		if err := rows.Scan(&id, &title, &path, &artist); err != nil {
			return err
		}
		t := Track{ID: strconv.FormatInt(id, 10)}
		if title != nil {
			t.Title = *title
		}
		if artist != nil {
			t.Artist = *artist
		}
		if path != nil {
			t.file = *path
		}
		u.olTracks[t.ID] = t
	}
	return rows.Err()
}

func (u *usbLib) Key() string { return u.key }

func (u *usbLib) Note() string {
	switch {
	case u.olOK && u.pdb != nil:
		return "Showing OneLibrary. Shuffles are also copied to the older Device Library where it has the same playlist."
	case u.olOK:
		return "Showing OneLibrary."
	case u.olErr != nil:
		return fmt.Sprintf("OneLibrary couldn’t be read (%v), so it is left untouched. Only the older Device Library is shuffled.", u.olErr)
	}
	return "No OneLibrary on this USB: only the Device Library is shuffled."
}

func (u *usbLib) Playlists() []Playlist {
	if u.olOK {
		return flatten(u.olNodes, map[string]bool{"0": true})
	}
	return flatten(u.pdbNodes, map[string]bool{"0": true})
}

func (u *usbLib) Order(pid string) []string {
	var out []string
	if u.olOK {
		for _, e := range u.olEntries[pid] {
			out = append(out, strconv.FormatInt(e.id, 10))
		}
		return out
	}
	n, _ := strconv.ParseUint(pid, 10, 32)
	for _, id := range u.pdb.order(uint32(n)) {
		out = append(out, fmt.Sprint(id))
	}
	return out
}

func (u *usbLib) audio(t Track) Track {
	if t.file != "" {
		full := filepath.Join(u.root, filepath.FromSlash(t.file))
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			t.file, t.Audio = full, true
			return t
		}
	}
	t.file = ""
	return t
}

func (u *usbLib) Track(id string) Track {
	if u.olOK {
		t, ok := u.olTracks[id]
		if !ok {
			return Track{ID: id, Title: "Track " + id}
		}
		return u.audio(t)
	}
	n, _ := strconv.ParseUint(id, 10, 32)
	t, ok := u.pdb.tracks[uint32(n)]
	if !ok {
		return Track{ID: id, Title: "Track " + id}
	}
	return u.audio(Track{ID: id, Title: t.title, Artist: t.artist, file: t.path})
}

// twin finds the same playlist in the other library: by name, then by folder path.
func twin(from []treeNode, id string, to []treeNode, isList func(treeNode) bool) *treeNode {
	var me *treeNode
	for i := range from {
		if from[i].id == id {
			me = &from[i]
		}
	}
	if me == nil {
		return nil
	}
	var named []*treeNode
	for i := range to {
		if to[i].name == me.name && isList(to[i]) {
			named = append(named, &to[i])
		}
	}
	if len(named) == 0 {
		return nil
	}
	want := chainName(from, id)
	for _, n := range named {
		if chainName(to, n.id) == want {
			return n
		}
	}
	return named[0]
}

// follow orders the other library's entries after the paths just set in the shown one.
// The second result is false when fewer than half the tracks could be matched.
func follow[T any](entries []T, pathOf func(T) string, paths []string) ([]T, bool) {
	pos := map[string]int{}
	for i, p := range paths {
		if k := normPath(p); k != "" {
			if _, dup := pos[k]; !dup {
				pos[k] = i
			}
		}
	}
	type ranked struct {
		e T
		k int
	}
	list, hit := make([]ranked, len(entries)), 0
	for i, e := range entries {
		k, ok := pos[normPath(pathOf(e))]
		if ok {
			hit++
		} else {
			k = 1<<30 + i
		}
		list[i] = ranked{e, k}
	}
	if hit == 0 || hit*2 < len(entries) {
		return nil, false
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].k < list[b].k })
	out := make([]T, len(list))
	for i, r := range list {
		out[i] = r.e
	}
	return out, true
}

func (u *usbLib) SetOrder(pid string, ids []string) (string, error) {
	cur := u.Order(pid)
	if !sameSet(cur, ids) {
		return "", errors.New("the playlist's contents changed; reload and try again")
	}
	paths := make([]string, len(ids))
	for i, id := range ids {
		if u.olOK {
			paths[i] = u.olTracks[id].file
		} else {
			n, _ := strconv.ParseUint(id, 10, 32)
			paths[i] = u.pdb.tracks[uint32(n)].path
		}
	}
	// Work out both files' new contents first; nothing is written until both are ready.
	var olBytes, pdbBytes []byte
	var olNew []olEntry
	note := ""
	newPDB := func(target uint32, order []uint32) error {
		data := append([]byte(nil), u.pdb.data...)
		cp := *u.pdb
		cp.data = data
		if err := cp.setOrder(target, order); err != nil {
			return err
		}
		pdbBytes = data
		return nil
	}
	if u.olOK {
		byID := map[string]olEntry{}
		for _, e := range u.olEntries[pid] {
			byID[strconv.FormatInt(e.id, 10)] = e
		}
		for _, id := range ids {
			olNew = append(olNew, byID[id])
		}
		enc, err := u.rewriteOL(pid, olNew)
		if err != nil {
			return "", fmt.Errorf("OneLibrary: %w", err)
		}
		olBytes = enc
		note = " OneLibrary updated."
		if u.pdb != nil {
			if m := twin(u.olNodes, pid, u.pdbNodes, func(n treeNode) bool { return !n.folder }); m != nil {
				n, _ := strconv.ParseUint(m.id, 10, 32)
				have := u.pdb.order(uint32(n))
				if order, ok := follow(have, func(id uint32) string { return u.pdb.tracks[id].path }, paths); ok {
					if err := newPDB(uint32(n), order); err != nil {
						return "", err
					}
					note = " Both libraries updated."
				} else if len(have) > 1 {
					note = " OneLibrary updated (the older Device Library holds different tracks for this playlist and was left alone)."
				}
			} else {
				note = " OneLibrary updated (the older Device Library has no copy of this playlist)."
			}
		}
	} else {
		n, _ := strconv.ParseUint(pid, 10, 32)
		order := make([]uint32, len(ids))
		for i, id := range ids {
			v, _ := strconv.ParseUint(id, 10, 32)
			order[i] = uint32(v)
		}
		if err := newPDB(uint32(n), order); err != nil {
			return "", err
		}
		note = " Only the older Device Library changed."
	}
	if !backedUpThisSession(u.key) {
		files := map[string][]byte{}
		for name, path := range map[string]string{"export.pdb": u.pdbPath, "exportLibrary.db": u.olPath} {
			if b, err := os.ReadFile(path); err == nil {
				files[name] = b
			}
		}
		if _, err := backupFiles(u.key, files); err != nil {
			return "", fmt.Errorf("could not make a backup first (%w), so nothing was changed", err)
		}
		markBackedUp(u.key)
	}
	if olBytes != nil {
		if err := replaceFile(u.olPath, olBytes); err != nil {
			return "", fmt.Errorf("saving OneLibrary to the USB failed (%w). The USB still has the previous order", err)
		}
		for i := range olNew {
			olNew[i].seq = u.olEntries[pid][i].seq
		}
		u.olEntries[pid] = olNew
	}
	if pdbBytes != nil {
		if err := replaceFile(u.pdbPath, pdbBytes); err != nil {
			return "", fmt.Errorf("saving the Device Library to the USB failed (%w)", err)
		}
		u.pdb.data = pdbBytes
	}
	return note, nil
}

// rewriteOL returns the encrypted OneLibrary with one playlist re-numbered. The sequence
// numbers already in the file are reused, just handed out in the new order.
func (u *usbLib) rewriteOL(pid string, order []olEntry) ([]byte, error) {
	p, _, err := openEncrypted(oneLibKey, u.olPath)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	rows, err := p.db.Query("SELECT content_id, sequenceNo FROM playlist_content WHERE playlist_id = ? ORDER BY sequenceNo, content_id", pid)
	if err != nil {
		return nil, err
	}
	var seqs []int64
	have := map[int64]bool{}
	for rows.Next() {
		var id, seq int64
		if err := rows.Scan(&id, &seq); err != nil {
			rows.Close()
			return nil, err
		}
		seqs, have[id] = append(seqs, seq), true
	}
	rows.Close()
	if len(seqs) != len(order) {
		return nil, errors.New("the playlist on the USB changed; reload and try again")
	}
	uniq := map[int64]bool{}
	for _, s := range seqs {
		uniq[s] = true
	}
	if len(uniq) != len(seqs) {
		for i := range seqs {
			seqs[i] = int64(i + 1)
		}
	}
	tx, err := p.db.Begin()
	if err != nil {
		return nil, err
	}
	for i, e := range order {
		if !have[e.id] {
			tx.Rollback()
			return nil, errors.New("the playlist on the USB changed; reload and try again")
		}
		if _, err := tx.Exec("UPDATE playlist_content SET sequenceNo = ? WHERE playlist_id = ? AND content_id = ?", seqs[i], pid, e.id); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return p.encrypted(oneLibKey)
}
