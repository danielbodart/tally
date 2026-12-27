// Package art loads album covers for the media key: kept in memory (16)
// and on disk (200), and given as data URIs. Only https:// and file://
// URLs, and only JPEG or PNG of at most 2 MiB. Port of src/art.ts.
package art

// Cache is the cover cache. It is the ArtCache of package engine.
type Cache struct{}

// New makes a cache with its files in dir. post runs a function on the
// engine loop; log writes one line.
func New(dir string, post func(func()), log func(string)) *Cache {
	panic("art.New: not implemented yet (unit U5)")
}

// Dir gives the cache directory: $XDG_CACHE_HOME/tally/art, or
// ~/.cache/tally/art when XDG_CACHE_HOME is not set or empty.
func Dir() string { panic("art.Dir: not implemented yet (unit U5)") }

// Peek gives a cover in memory.
func (c *Cache) Peek(url string) (string, bool) { panic("art: not implemented yet (unit U5)") }

// Get loads a cover in the background; done runs on the engine loop.
func (c *Cache) Get(url string, done func(uri string)) { panic("art: not implemented yet (unit U5)") }
