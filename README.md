# Rekordbox USB Shuffle

Shuffle the track order of a playlist on a rekordbox-exported USB drive.

Open **https://tewarts.github.io/Rbshuffle/** in Chrome (Android or desktop), pick
`PIONEER/rekordbox/export.pdb` on the USB, choose a playlist and tap Shuffle.
The new order is written straight back to the drive.

- Only the track order of the playlist you shuffle is changed.
- Shuffles both libraries on the USB with the same order: the Device Library (`export.pdb`) and OneLibrary (`exportLibrary.db`). OneLibrary needs the drive or the `PIONEER` folder to be chosen, not the single file.
- `sql-wasm.js` and `sql-wasm.wasm` are [sql.js](https://github.com/sql-js/sql.js) (MIT), used to edit OneLibrary.
- The untouched files are backed up in the browser before the first shuffle; Revert restores them.
