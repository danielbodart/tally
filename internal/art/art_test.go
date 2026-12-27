package art

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	jpeg = []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}
	png  = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0}
)

func TestImageType(t *testing.T) {
	cases := []struct {
		in   []byte
		want string
	}{
		{jpeg, "image/jpeg"},
		{png, "image/png"},
		{[]byte("<html>"), ""},
		{[]byte("<svg xmlns="), ""},
		{[]byte{0xff, 0xd8}, ""},
		{png[:7], ""},
		{nil, ""},
	}
	for _, c := range cases {
		if got, _ := ImageType(c.in); got != c.want {
			t.Errorf("ImageType(%x) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDataURI(t *testing.T) {
	big := make([]byte, MaxBytes+1)
	copy(big, jpeg)
	if _, ok := DataURI(big); ok {
		t.Error("more than MaxBytes is taken")
	}
	if uri, ok := DataURI(big[:MaxBytes]); !ok || !strings.HasPrefix(uri, "data:image/jpeg;base64,") {
		t.Error("MaxBytes is refused")
	}
	if uri, _ := DataURI(jpeg); uri != "data:image/jpeg;base64,/9j/4AECAw==" {
		t.Errorf("got %q", uri)
	}
}

func TestDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/c")
	if got := Dir(); got != "/c/tally/art" {
		t.Errorf("got %q", got)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "/home/x")
	if got := Dir(); got != "/home/x/.cache/tally/art" {
		t.Errorf("got %q", got)
	}
}

func TestKey(t *testing.T) {
	// sha256("https://x/a") in hex, as the TS named the file.
	if got := Key("https://x/a"); got != "13a94853b4559cff9061a7936b84135453e9405c0ec8c420f41f1478bc988acd" {
		t.Errorf("got %s", got)
	}
}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) log(s string) { l.mu.Lock(); l.lines = append(l.lines, s); l.mu.Unlock() }
func (l *logs) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

// get waits for the answer of Get.
func get(t *testing.T, c *Cache, u string) string {
	t.Helper()
	ch := make(chan string, 1)
	c.Get(u, func(uri string) { ch <- uri })
	select {
	case uri := <-ch:
		return uri
	case <-time.After(30 * time.Second):
		t.Fatal("no answer")
	}
	return ""
}

func server(t *testing.T, h http.HandlerFunc) (*httptest.Server, string) {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	return s, s.URL
}

func TestFetchesOnceAndKeepsInMemoryAndOnDisk(t *testing.T) {
	var fetches atomic.Int32
	release := make(chan struct{})
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		<-release
		w.Write(jpeg)
	})
	d := t.TempDir()
	c := New(d, nil, WithHTTPClient(s.Client()))
	u := base + "/a"
	if _, ok := c.Peek(u); ok {
		t.Fatal("in memory at the start")
	}
	a, b := make(chan string, 1), make(chan string, 1)
	c.Get(u, func(s string) { a <- s })
	c.Get(u, func(s string) { b <- s })
	close(release)
	ua, ub := <-a, <-b
	if !strings.HasPrefix(ua, "data:image/jpeg") || ub != ua {
		t.Fatalf("got %q and %q", ua, ub)
	}
	if p, ok := c.Peek(u); !ok || p != ua {
		t.Fatal("not in memory")
	}
	if fetches.Load() != 1 {
		t.Errorf("%d fetches", fetches.Load())
	}
	files, _ := os.ReadDir(d)
	if len(files) != 1 || files[0].Name() != Key(u) {
		t.Fatalf("files %v", files)
	}
	// A new cache finds it on disk.
	s.Close()
	again := New(d, nil, WithHTTPClient(s.Client()))
	if got := get(t, again, u); got != ua {
		t.Errorf("from disk: %q", got)
	}
}

func TestRefuses(t *testing.T) {
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Write([]byte("<html>"))
		case "/big":
			w.Write(make([]byte, MaxBytes+10))
		case "/declared":
			w.Header().Set("Content-Length", strconv.Itoa(MaxBytes+1))
			w.WriteHeader(200)
		case "/stream":
			// No Content-Length: the body is cut while it reads.
			f := w.(http.Flusher)
			w.Write(jpeg)
			f.Flush()
			w.Write(make([]byte, MaxBytes))
		case "/404":
			http.Error(w, "no", 404)
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			w.Write(jpeg)
		}
	})
	l := &logs{}
	c := New(t.TempDir(), l.log, WithHTTPClient(s.Client()))
	for _, u := range []string{base + "/html", base + "/big", base + "/declared", base + "/stream", base + "/404",
		"http://x/plain", "data:image/jpeg;base64,AAAA"} {
		if got := get(t, c, u); got != "" {
			t.Errorf("%s: got %q", u, got)
		}
	}
	if got := get(t, c, base+"/redirect"); !strings.HasPrefix(got, "data:image/jpeg") {
		t.Errorf("redirect: got %q", got)
	}
	want := []string{
		"cover " + base + "/html: not a JPEG or PNG of at most 2 MB",
		"cover " + base + "/big: more than 2097152 bytes",
		"cover " + base + "/declared: 2097153 bytes is more than 2097152",
		"cover " + base + "/stream: more than 2097152 bytes",
		"cover " + base + "/404: HTTP 404",
		"cover http://x/plain: not an https:// or file:// URL",
		"cover data:image/jpeg;base64,AAAA: not an https:// or file:// URL",
	}
	if got := l.get(); !slices.Equal(got, want) {
		t.Errorf("logs:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAFailureIsRemembered(t *testing.T) {
	var fetches atomic.Int32
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		http.Error(w, "no", 500)
	})
	c := New(t.TempDir(), nil, WithHTTPClient(s.Client()))
	get(t, c, base+"/x")
	get(t, c, base+"/x")
	if _, ok := c.Peek(base + "/x"); ok {
		t.Error("a failure peeks")
	}
	if fetches.Load() != 1 {
		t.Errorf("%d fetches", fetches.Load())
	}
}

func TestFileURLs(t *testing.T) {
	d := t.TempDir()
	file := filepath.Join(d, "a cover.png")
	os.WriteFile(file, png, 0o644)
	big := filepath.Join(d, "big.jpg")
	os.WriteFile(big, make([]byte, MaxBytes+1), 0o644)
	cache := t.TempDir()
	l := &logs{}
	c := New(cache, l.log)
	u := (&url.URL{Scheme: "file", Path: file}).String()
	if got := get(t, c, u); !strings.HasPrefix(got, "data:image/png") {
		t.Errorf("got %q", got)
	}
	if got := get(t, c, "file://localhost"+(&url.URL{Path: file}).EscapedPath()); !strings.HasPrefix(got, "data:image/png") {
		t.Errorf("localhost: got %q", got)
	}
	for _, bad := range []string{"file://" + big, "file://other/x.png", "file:///a%2Fb.png", "file://" + d + "/none.png"} {
		if got := get(t, c, bad); got != "" {
			t.Errorf("%s: got %q", bad, got)
		}
	}
	// file:// covers are not kept on disk.
	if files, _ := os.ReadDir(cache); len(files) != 0 {
		t.Errorf("files %v", files)
	}
	if got := l.get(); len(got) != 4 || !strings.HasSuffix(got[0], ": too large") {
		t.Errorf("logs %q", got)
	}
}

func TestMemoryKeeps16(t *testing.T) {
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) { w.Write(jpeg) })
	c := New(t.TempDir(), nil, WithHTTPClient(s.Client()))
	for i := range 20 {
		get(t, c, base+"/"+strconv.Itoa(i))
	}
	if _, ok := c.Peek(base + "/0"); ok {
		t.Error("the oldest is still in memory")
	}
	if _, ok := c.Peek(base + "/4"); !ok {
		t.Error("the 16th newest is not in memory")
	}
	// A Get moves an entry to the newest place.
	get(t, c, base+"/4")
	get(t, c, base+"/20")
	if _, ok := c.Peek(base + "/4"); !ok {
		t.Error("a touched entry went")
	}
	if _, ok := c.Peek(base + "/5"); ok {
		t.Error("the oldest did not go")
	}
}

func TestDiskKeeps200(t *testing.T) {
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) { w.Write(jpeg) })
	d := t.TempDir()
	c := New(d, nil, WithHTTPClient(s.Client()))
	old := filepath.Join(d, Key(base+"/old"))
	for i := range DiskEntries + 5 {
		get(t, c, base+"/"+strconv.Itoa(i))
		if i == 0 {
			// The first file is the oldest by far.
			os.Rename(filepath.Join(d, Key(base+"/0")), old)
			os.Chtimes(old, time.Unix(1, 0), time.Unix(1, 0))
		}
	}
	files, _ := os.ReadDir(d)
	if len(files) != DiskEntries {
		t.Errorf("%d files", len(files))
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the oldest file is still there")
	}
}

func TestCacheWriteErrorStillGivesTheCover(t *testing.T) {
	s, base := server(t, func(w http.ResponseWriter, r *http.Request) { w.Write(jpeg) })
	d := filepath.Join(t.TempDir(), "file")
	os.WriteFile(d, nil, 0o644) // the cache dir is a file
	l := &logs{}
	c := New(d, l.log, WithHTTPClient(s.Client()))
	if got := get(t, c, base+"/x"); !strings.HasPrefix(got, "data:image/jpeg") {
		t.Errorf("got %q", got)
	}
	if got := l.get(); len(got) != 1 || !strings.HasPrefix(got[0], "cover cache: ") {
		t.Errorf("logs %q", got)
	}
}
