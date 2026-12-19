package main

// rekordbox "Device Library" (export.pdb) reader. Changing a playlist's order only rewrites
// the 4-byte track id inside existing playlist-entry rows, so the file's size, page layout
// and every other table stay byte-identical.

import (
	"encoding/binary"
	"errors"
	"sort"
	"unicode/utf16"
)

type pdbPlaylist struct {
	id, parent, sortKey uint32
	folder              bool
	name                string
}

type pdbTrack struct{ title, artist, path string }

type pdbEntry struct {
	off int
	idx uint32
}

type pdbFile struct {
	data      []byte
	playlists []pdbPlaylist
	entries   map[uint32][]pdbEntry
	tracks    map[uint32]pdbTrack
}

func (p *pdbFile) u32(o int) uint32 { return binary.LittleEndian.Uint32(p.data[o:]) }
func (p *pdbFile) u16(o int) int    { return int(binary.LittleEndian.Uint16(p.data[o:])) }

func (p *pdbFile) str(o int) (s string) {
	defer func() {
		if recover() != nil {
			s = ""
		}
	}()
	k := p.data[o]
	if k&1 == 1 {
		n := int(k>>1) - 1
		return latin1(p.data[o+1 : o+1+n])
	}
	n := p.u16(o+1) - 4
	switch k {
	case 0x40:
		return latin1(p.data[o+4 : o+4+n])
	case 0x90:
		u := make([]uint16, n/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(p.data[o+4+2*i:])
		}
		return string(utf16.Decode(u))
	}
	return ""
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

type pdbTable struct{ typ, first, last uint32 }

func (p *pdbFile) rows(pageLen int, t pdbTable, fn func(row int)) {
	seen := map[uint32]bool{}
	for pg := t.first; pg != 0 && !seen[pg] && (int(pg)+1)*pageLen <= len(p.data); {
		seen[pg] = true
		base := int(pg) * pageLen
		typ, next, flags := p.u32(base+8), p.u32(base+12), p.data[base+0x1b]
		if typ == t.typ && flags&0x40 == 0 {
			packed := int(p.data[base+0x18]) | int(p.data[base+0x19])<<8 | int(p.data[base+0x1a])<<16
			nOffsets := packed & 0x1fff
			groups := 0
			if nOffsets > 0 {
				groups = (nOffsets-1)/16 + 1
			}
			for g := 0; g < groups; g++ {
				end := base + pageLen - g*0x24
				present := p.u16(end - 4)
				for i := 0; i < 16; i++ {
					if present>>i&1 == 0 {
						continue
					}
					row := base + 0x28 + p.u16(end-6-2*i)
					if row+12 <= base+pageLen {
						fn(row)
					}
				}
			}
		}
		if pg == t.last {
			break
		}
		pg = next
	}
}

func parsePDB(data []byte) (pf *pdbFile, err error) {
	defer func() {
		if recover() != nil {
			pf, err = nil, errors.New("export.pdb could not be read")
		}
	}()
	p := &pdbFile{data: data, entries: map[uint32][]pdbEntry{}, tracks: map[uint32]pdbTrack{}}
	if len(data) < 0x1c {
		return nil, errors.New("export.pdb is too small")
	}
	pageLen, nTables := int(p.u32(4)), int(p.u32(8))
	if p.u32(0) != 0 || pageLen < 512 || pageLen > 65536 || nTables < 1 || nTables > 64 || len(data)%pageLen != 0 {
		return nil, errors.New("export.pdb is not a rekordbox database")
	}
	tables := map[uint32]pdbTable{}
	for i := 0; i < nTables; i++ {
		o := 0x1c + i*16
		typ := p.u32(o)
		if _, ok := tables[typ]; !ok {
			tables[typ] = pdbTable{typ, p.u32(o + 8), p.u32(o + 12)}
		}
	}
	if t, ok := tables[7]; ok {
		p.rows(pageLen, t, func(r int) {
			p.playlists = append(p.playlists, pdbPlaylist{parent: p.u32(r), sortKey: p.u32(r + 8), id: p.u32(r + 12), folder: p.u32(r+16) != 0, name: p.str(r + 20)})
		})
	}
	if t, ok := tables[8]; ok {
		p.rows(pageLen, t, func(r int) {
			pid := p.u32(r + 8)
			p.entries[pid] = append(p.entries[pid], pdbEntry{off: r, idx: p.u32(r)})
		})
	}
	for _, l := range p.entries {
		sort.SliceStable(l, func(a, b int) bool { return l[a].idx < l[b].idx })
	}
	artists := map[uint32]string{}
	if t, ok := tables[2]; ok {
		p.rows(pageLen, t, func(r int) {
			o := int(p.data[r+9])
			if p.u16(r)&4 != 0 {
				o = p.u16(r + 10)
			}
			artists[p.u32(r+4)] = p.str(r + o)
		})
	}
	if t, ok := tables[0]; ok {
		p.rows(pageLen, t, func(r int) {
			if r+0x5e+42 > len(p.data) {
				return
			}
			p.tracks[p.u32(r+0x48)] = pdbTrack{title: p.str(r + p.u16(r+0x5e+2*17)), path: p.str(r + p.u16(r+0x5e+2*20)), artist: artists[p.u32(r+0x44)]}
		})
	}
	return p, nil
}

func (p *pdbFile) order(pid uint32) []uint32 {
	l := p.entries[pid]
	out := make([]uint32, len(l))
	for i, e := range l {
		out[i] = p.u32(e.off + 4)
	}
	return out
}

func (p *pdbFile) setOrder(pid uint32, ids []uint32) error {
	l := p.entries[pid]
	if len(ids) != len(l) {
		return errors.New("track count changed")
	}
	for i, e := range l {
		binary.LittleEndian.PutUint32(p.data[e.off+4:], ids[i])
	}
	return nil
}
