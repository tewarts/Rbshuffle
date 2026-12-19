# Rekordbox USB Shuffle

Shuffle the track order of a playlist on a rekordbox-exported USB drive.

Open **https://tewarts.github.io/Rbshuffle/** in Chrome (Android or desktop), choose the
`PIONEER` folder on the USB, pick a playlist and tap Shuffle.
The new order is written straight back to the drive.

- Only the track order of the playlist you shuffle is changed.
- Shuffles both libraries on the USB with the same order: the Device Library (`export.pdb`) and OneLibrary (`exportLibrary.db`).
- `sql-wasm.js` and `sql-wasm.wasm` are [sql.js](https://github.com/sql-js/sql.js) (MIT), used to edit OneLibrary.
- The untouched files are backed up in the browser before the first shuffle; Revert restores them.

## On a computer

- Choose the USB drive itself (or drag it onto the page); the library on it is found automatically.
- To shuffle a playlist in rekordbox's own library: in rekordbox choose File > Export Collection in xml format, open that file on the page, shuffle a playlist, save the `.m3u8` file, then File > Import > Import Playlist in rekordbox. It arrives as a new playlist; nothing in rekordbox is changed before that.

## Desktop app (Windows and Mac)

Download from the page (it offers the build for your OS), or directly:
[Windows](https://tewarts.github.io/Rbshuffle/download/rbshuffle-windows.zip) ·
[Mac](https://tewarts.github.io/Rbshuffle/download/rbshuffle-mac.zip).

- Finds plugged-in rekordbox USBs and rekordbox's own library by itself and opens a page in your browser (served only to your own computer).
- Shuffles playlists on the USB (both libraries) or directly in rekordbox's collection. rekordbox must be closed while its collection is changed.
- Before the first change of a session it copies the library file into `rbshuffle/backups` in your user config folder (newest 5 kept), and it remembers each playlist's original order so Revert works later.
- Source is in `desktop/` (Go, no C compiler needed): `cd desktop && go build`.
