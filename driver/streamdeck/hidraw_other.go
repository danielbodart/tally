//go:build !linux

package streamdeck

// List gives ErrNotSupported: this system has no transport yet. New
// works on any Transport.
func List() ([]Info, error) { return nil, ErrNotSupported }

// Open gives ErrNotSupported: this system has no transport yet.
func Open(path string) (*Deck, error) { return nil, ErrNotSupported }
