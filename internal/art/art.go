// Package art loads album covers for the media key: kept in memory (16)
// and on disk (200), and given as data URIs. Only https:// and file://
// URLs, and only JPEG or PNG of at most 2 MiB. Port of src/art.ts.
//
// The bytes come from the network, so only a JPEG or a PNG of at most
// MaxBytes is taken, as its first bytes show.
package art

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The limits of a cover.
const (
	MaxBytes     = 2 * 1024 * 1024
	FetchTimeout = 10 * time.Second
	// MemoryEntries is the number of covers (and failures) in memory.
	MemoryEntries = 16
	// DiskEntries is the number of covers on disk; the oldest go first.
	DiskEntries = 200
)

// Cache is the cover cache. It is the ArtCache of package engine. Its
// methods are safe for use from more than one goroutine.
type Cache struct {
	dir    string
	log    func(string)
	client *http.Client

	mu      sync.Mutex
	memory  []entry // the oldest first
	pending map[string][]func(string)
}

// entry is one cover in memory. uri is "" for a failure.
type entry struct {
	url, uri string
}

// Option changes a Cache.
type Option func(*Cache)

// WithHTTPClient sets the HTTP client of the fetches. The default is
// http.DefaultClient, which follows redirects as fetch did.
func WithHTTPClient(c *http.Client) Option { return func(a *Cache) { a.client = c } }

// New makes a cache with its files in dir. log writes one line.
func New(dir string, log func(string), opts ...Option) *Cache {
	if log == nil {
		log = func(string) {}
	}
	c := &Cache{dir: dir, log: log, client: http.DefaultClient, pending: map[string][]func(string){}}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Dir gives the cache directory: $XDG_CACHE_HOME/tally/art, or
// ~/.cache/tally/art when XDG_CACHE_HOME is not set or empty.
func Dir() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "tally", "art")
}

// Peek gives a cover in memory. ok is false when there is none yet, or
// the URL failed.
func (c *Cache) Peek(url string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := c.find(url); i >= 0 && c.memory[i].uri != "" {
		return c.memory[i].uri, true
	}
	return "", false
}

// Get gives the cover from memory, disk or the network to done, or ""
// if there is none to use. done runs in the goroutine of the load, or at
// once for a cover in memory. A URL that failed is not tried again while
// it stays in memory. Two Gets of one URL share one load.
func (c *Cache) Get(url string, done func(uri string)) {
	c.mu.Lock()
	if i := c.find(url); i >= 0 {
		e := c.memory[i]
		c.remember(e) // the newest place
		c.mu.Unlock()
		done(e.uri)
		return
	}
	waiting, loading := c.pending[url]
	c.pending[url] = append(waiting, done)
	c.mu.Unlock()
	if loading {
		return
	}
	go func() {
		uri, err := c.load(url)
		if err != nil {
			c.log("cover " + url + ": " + err.Error())
			uri = ""
		}
		c.mu.Lock()
		c.remember(entry{url, uri})
		dones := c.pending[url]
		delete(c.pending, url)
		c.mu.Unlock()
		for _, d := range dones {
			d(uri)
		}
	}()
}

// find gives the index of a URL in memory, or -1. The caller holds mu.
func (c *Cache) find(url string) int {
	return slices.IndexFunc(c.memory, func(e entry) bool { return e.url == url })
}

// remember puts an entry in the newest place and forgets the oldest
// beyond MemoryEntries. The caller holds mu.
func (c *Cache) remember(e entry) {
	if i := c.find(e.url); i >= 0 {
		c.memory = slices.Delete(c.memory, i, i+1)
	}
	c.memory = append(c.memory, e)
	if n := len(c.memory) - MemoryEntries; n > 0 {
		c.memory = slices.Delete(c.memory, 0, n)
	}
}

func (c *Cache) load(u string) (string, error) {
	if strings.HasPrefix(u, "file://") {
		path, err := filePath(u)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if info.Size() > MaxBytes {
			return "", errors.New("too large")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return checked(b)
	}
	if !strings.HasPrefix(u, "https://") {
		return "", errors.New("not an https:// or file:// URL")
	}
	file := filepath.Join(c.dir, Key(u))
	if b, err := os.ReadFile(file); err == nil {
		if uri, ok := DataURI(b); ok {
			return uri, nil
		}
	}
	b, err := c.fetch(u)
	if err != nil {
		return "", err
	}
	uri, err := checked(b)
	if err != nil {
		return "", err
	}
	if err := c.store(file, b); err != nil {
		c.log("cover cache: " + err.Error())
	}
	return uri, nil
}

// fetch gets at most MaxBytes of a URL, in at most FetchTimeout for the
// headers and the body.
func (c *Cache) fetch(u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), FetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return readLimited(resp, MaxBytes)
}

// readLimited reads at most limit bytes of the body, or fails: first by
// the Content-Length header, then while it reads.
func readLimited(resp *http.Response, limit int64) ([]byte, error) {
	if n, err := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64); err == nil && n > limit {
		return nil, fmt.Errorf("%d bytes is more than %d", n, limit)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("more than %d bytes", limit)
	}
	return b, nil
}

// store writes a cover to the disk cache, and then keeps only the
// DiskEntries newest files.
func (c *Cache) store(file string, b []byte) error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(file+".tmp", file); err != nil {
		return err
	}
	return c.prune()
}

func (c *Cache) prune() error {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	type file struct {
		path string
		time time.Time
	}
	var files []file
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return err
		}
		files = append(files, file{filepath.Join(c.dir, e.Name()), info.ModTime()})
	}
	// The newest first; equal times keep the directory order, as the
	// stable sort of the TS did.
	slices.SortStableFunc(files, func(a, b file) int { return b.time.Compare(a.time) })
	for _, f := range files[min(DiskEntries, len(files)):] {
		if err := os.RemoveAll(f.path); err != nil {
			return err
		}
	}
	return nil
}

// Key gives the file name of a URL in the disk cache: the SHA-256 of the
// URL in hex, with no extension.
func Key(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:])
}

// filePath gives the path of a file:// URL, as Node's fileURLToPath does
// on Linux: the host must be empty or "localhost", and the path has no
// escaped "/".
func filePath(u string) (string, error) {
	p, err := url.Parse(u)
	if err != nil {
		return "", err
	}
	if p.Host != "" && p.Host != "localhost" {
		return "", errors.New(`File URL host must be "localhost" or empty on linux`)
	}
	if strings.Contains(strings.ToLower(p.EscapedPath()), "%2f") {
		return "", errors.New("File URL path must not include encoded / characters")
	}
	return p.Path, nil
}

// ImageType gives the MIME type of an image by its first bytes, if it is
// a JPEG or a PNG.
func ImageType(b []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg", true
	case bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png", true
	}
	return "", false
}

// DataURI gives a JPEG or PNG of at most MaxBytes as a data URI.
func DataURI(b []byte) (string, bool) {
	t, ok := ImageType(b)
	if !ok || len(b) > MaxBytes {
		return "", false
	}
	return "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(b), true
}

func checked(b []byte) (string, error) {
	uri, ok := DataURI(b)
	if !ok {
		return "", errors.New("not a JPEG or PNG of at most 2 MB")
	}
	return uri, nil
}
