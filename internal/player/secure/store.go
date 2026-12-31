package secure

import (
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Store keeps the key of a remote.
type Store interface {
	// Load gives nil if there is no key.
	Load() (*Key, error)
	Save(Key) error
}

// File is a Store: a file that only the user can read.
type File string

var errKey = errors.New("the file is no key")

// Load reads the key.
func (f File) Load() (*Key, error) {
	b, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(k) != len(Key{}) {
		return nil, errKey // the text of err has a part of the key
	}
	return new(Key(k)), nil
}

// Save writes the key as one atomic change.
func (f File) Save(k Key) error {
	dir := filepath.Dir(string(f))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".remote-*.key") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(hex.EncodeToString(k[:]) + "\n")
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), string(f))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	// Now the name is safe too. Not each system can do this.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
