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
