# Rekordbox USB Shuffle

Shuffle the track order of a playlist on a rekordbox-exported USB drive.

Open **https://tewarts.github.io/Rbshuffle/** in Chrome (Android or desktop), pick
`PIONEER/rekordbox/export.pdb` on the USB, choose a playlist and tap Shuffle.
The new order is written straight back to the drive.

- Only the track order inside existing playlist rows is changed; nothing else in the database is touched.
- Works with players that read `export.pdb`. Players that read only `exportLibrary.db` (OPUS-QUAD, OMNIS-DUO, XDJ-AZ) are not supported.
- Keep a backup copy of `export.pdb` before first use.
