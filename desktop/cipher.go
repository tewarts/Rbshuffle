package main

// SQLCipher 4 page encryption, as used by rekordbox for both its main library (master.db)
// and the OneLibrary on USB drives (exportLibrary.db): 4096-byte pages, AES-256-CBC, a
// 16-byte IV and a 64-byte HMAC-SHA512 at the end of every page, keys from
// PBKDF2-HMAC-SHA512 (256000 rounds) over a per-file salt held in the first 16 bytes.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	pageSize    = 4096
	reserveSize = 80
	bodySize    = pageSize - reserveSize
	oneLibKey   = "r8gddnr4k847830ar6cqzbkk0el6qytmb3trbbx805jm74vez64i5o8fnrqryqls"
	masterKey   = "402fd482c38817c35ffa8ffb8c7d93143b749e7d315df7a81732a1ff43608497"
)

var sqliteMagic = []byte("SQLite format 3\x00")

type cipherKeys struct {
	salt []byte
	aes  cipher.Block
	mac  []byte
}

func deriveKeys(pass string, salt []byte) (*cipherKeys, error) {
	raw, err := pbkdf2.Key(sha512.New, pass, salt, 256000, 32)
	if err != nil {
		return nil, err
	}
	macSalt := make([]byte, len(salt))
	for i, b := range salt {
		macSalt[i] = b ^ 0x3a
	}
	macKey, err := pbkdf2.Key(sha512.New, string(raw), macSalt, 2, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	return &cipherKeys{salt: append([]byte(nil), salt...), aes: block, mac: macKey}, nil
}

func (k *cipherKeys) pageMAC(page []byte, n int) []byte {
	start := 0
	if n == 1 {
		start = 16
	}
	h := hmac.New(sha512.New, k.mac)
	h.Write(page[start : bodySize+16])
	var num [4]byte
	binary.LittleEndian.PutUint32(num[:], uint32(n))
	h.Write(num[:])
	return h.Sum(nil)
}

// decryptDB returns the plain SQLite file. Every page's HMAC is checked first, so a wrong
// key, a damaged file or a format this code does not know is an error, never garbage.
func decryptDB(pass string, enc []byte) ([]byte, *cipherKeys, error) {
	if len(enc) < pageSize || len(enc)%pageSize != 0 {
		return nil, nil, fmt.Errorf("the file is %d bytes, which is not a whole database (it looks cut short)", len(enc))
	}
	keys, err := deriveKeys(pass, enc[:16])
	if err != nil {
		return nil, nil, err
	}
	plain := make([]byte, len(enc))
	for n := 1; n <= len(enc)/pageSize; n++ {
		page := enc[(n-1)*pageSize : n*pageSize]
		if !hmac.Equal(keys.pageMAC(page, n), page[bodySize+16:]) {
			return nil, nil, fmt.Errorf("page %d failed its integrity check", n)
		}
		start := 0
		if n == 1 {
			start = 16
		}
		out := plain[(n-1)*pageSize : n*pageSize]
		cipher.NewCBCDecrypter(keys.aes, page[bodySize:bodySize+16]).CryptBlocks(out[start:bodySize], page[start:bodySize])
		if n == 1 {
			copy(out, sqliteMagic)
		}
	}
	if plain[16] != 0x10 || plain[17] != 0 || plain[20] != reserveSize {
		return nil, nil, errors.New("unexpected page layout")
	}
	return plain, keys, nil
}

// encryptDB is the reverse: same salt and keys, a fresh random IV per page.
func encryptDB(keys *cipherKeys, plain []byte) ([]byte, error) {
	if len(plain) < pageSize || len(plain)%pageSize != 0 || !bytes.Equal(plain[:16], sqliteMagic) || plain[16] != 0x10 || plain[17] != 0 || plain[20] != reserveSize {
		return nil, errors.New("unexpected layout after editing")
	}
	enc := make([]byte, len(plain))
	for n := 1; n <= len(plain)/pageSize; n++ {
		in := plain[(n-1)*pageSize : n*pageSize]
		out := enc[(n-1)*pageSize : n*pageSize]
		start := 0
		if n == 1 {
			start = 16
			copy(out, keys.salt)
		}
		iv := out[bodySize : bodySize+16]
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		cipher.NewCBCEncrypter(keys.aes, iv).CryptBlocks(out[start:bodySize], in[start:bodySize])
		copy(out[bodySize+16:], keys.pageMAC(out, n))
	}
	return enc, nil
}
