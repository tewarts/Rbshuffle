package main

// Editing an encrypted rekordbox database: decrypt to a private temporary file, let SQLite
// work on it, then encrypt the result. The temporary file is removed afterwards.

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type plainDB struct {
	db   *sql.DB
	dir  string
	path string
	keys *cipherKeys
}

// openEncrypted refuses a database with a pending write-ahead log: that means the program
// that owns it (rekordbox) is running or did not shut down cleanly, and the main file alone
// is not the whole truth.
func openEncrypted(pass, path string) (*plainDB, []byte, error) {
	for _, ext := range []string{"-wal", "-journal"} {
		if st, err := os.Stat(path + ext); err == nil && st.Size() > 0 {
			return nil, nil, errors.New("rekordbox has unfinished changes in this library (it is open, or was not closed cleanly). Quit rekordbox and try again")
		}
	}
	enc, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	plain, keys, err := decryptDB(pass, enc)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "rbshuffle-")
	if err != nil {
		return nil, nil, err
	}
	p := &plainDB{dir: dir, path: filepath.Join(dir, "work.db"), keys: keys}
	if err := os.WriteFile(p.path, plain, 0o600); err != nil {
		p.Close()
		return nil, nil, err
	}
	p.db, err = sql.Open("sqlite", "file:"+filepath.ToSlash(p.path)+"?_pragma=busy_timeout(5000)")
	if err == nil {
		p.db.SetMaxOpenConns(1)
		err = p.check()
	}
	if err != nil {
		p.Close()
		return nil, nil, err
	}
	return p, enc, nil
}

func (p *plainDB) check() error {
	var res string
	if err := p.db.QueryRow("PRAGMA integrity_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("database integrity check failed: %s", res)
	}
	return nil
}

// encrypted returns the current state as an encrypted file image, proven readable: it is
// decrypted and integrity-checked again before being returned.
func (p *plainDB) encrypted(pass string) ([]byte, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	// Fold any write-ahead log back into the main file so the file alone is complete.
	p.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	if err := p.db.Close(); err != nil {
		return nil, err
	}
	p.db = nil
	for _, ext := range []string{"-wal", "-journal"} {
		if st, err := os.Stat(p.path + ext); err == nil && st.Size() > 0 {
			return nil, errors.New("changes were not fully written to the working copy")
		}
	}
	plain, err := os.ReadFile(p.path)
	if err != nil {
		return nil, err
	}
	enc, err := encryptDB(p.keys, plain)
	if err != nil {
		return nil, err
	}
	back, _, err := decryptDB(pass, enc)
	if err != nil {
		return nil, fmt.Errorf("self-check failed: %w", err)
	}
	verify := filepath.Join(p.dir, "verify.db")
	if err := os.WriteFile(verify, back, 0o600); err != nil {
		return nil, err
	}
	vdb, err := sql.Open("sqlite", "file:"+filepath.ToSlash(verify)+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer vdb.Close()
	var res string
	if err := vdb.QueryRow("PRAGMA integrity_check").Scan(&res); err != nil || res != "ok" {
		return nil, fmt.Errorf("self-check failed: %v %s", err, res)
	}
	return enc, nil
}

func (p *plainDB) Close() {
	if p.db != nil {
		p.db.Close()
		p.db = nil
	}
	os.RemoveAll(p.dir)
}

// replaceFile writes data next to path, reads it back, and only then swaps it into place,
// so the real file is never left half written.
func replaceFile(path string, data []byte) error {
	tmp := path + ".rbshuffle-tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		var back []byte
		if back, err = os.ReadFile(tmp); err == nil && string(back) != string(data) {
			err = errors.New("the copy on disk does not match what was written")
		}
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if st, serr := os.Stat(path); serr == nil {
		os.Chmod(tmp, st.Mode())
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
