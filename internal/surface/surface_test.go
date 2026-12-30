package surface

import (
	"bytes"
	"context"
	"errors"
	"hash/fnv"
	"image"
	"image/jpeg"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/streamdeck"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// measurer is a fake Measurer: every code point is half the size wide.
type measurer struct{}

func (measurer) Width(text string, size float64, weight int, ls float64) float64 {
	n := float64(len([]rune(text)))
	return n*size*0.5 + max(n-1, 0)*ls*size
}

// fakeRaster is a fake Rasterizer: an image of the SVG's size, of one colour.
type fakeRaster struct {
	mu   sync.Mutex
	svgs []string
	fail bool
}

var size = regexp.MustCompile(`width="(\d+)" height="(\d+)"`)

func (r *fakeRaster) Rasterize(svg string, scale float64) (*image.NRGBA, error) {
	r.mu.Lock()
	r.svgs = append(r.svgs, svg)
	fail := r.fail
	r.mu.Unlock()
	if fail {
		return nil, errors.New("bad svg")
	}
	m := size.FindStringSubmatch(svg)
	w, _ := strconv.Atoi(m[1])
	h, _ := strconv.Atoi(m[2])
	// The colour comes from the SVG, so two views give two images.
	f := fnv.New32a()
	f.Write([]byte(svg))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(f.Sum32())
	}
	return img, nil
}

// write is one image that a fake deck got.
type write struct {
	key  int // -1 for the strip
	rect image.Rectangle
	jpeg []byte
}

// deck is a fake deck.
type deck struct {
	info   streamdeck.Info
	events chan streamdeck.Event
	writes chan write
	calls  chan string // "clear", "brightness 70", "close"

	mu       sync.Mutex
	err      error // the error of Err, after the events close
	writeErr error
	block    chan struct{} // a write waits for it, if not nil
	closed   bool
}

func newDeck(path string) *deck {
	return &deck{
		info:   streamdeck.Info{Model: streamdeck.Plus(), Path: path, Serial: "A1B2"},
		events: make(chan streamdeck.Event, 16),
		writes: make(chan write, 64),
		calls:  make(chan string, 64),
	}
}

func (d *deck) Info() streamdeck.Info           { return d.info }
func (d *deck) Events() <-chan streamdeck.Event { return d.events }
func (d *deck) Err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}
func (d *deck) wait() error {
	d.mu.Lock()
	b, err, closed := d.block, d.writeErr, d.closed
	d.mu.Unlock()
	if closed {
		return streamdeck.ErrClosed
	}
	if b != nil {
		<-b
	}
	return err
}
func (d *deck) SetKeyJPEG(key int, j []byte) error {
	err := d.wait()
	if err == nil {
		d.writes <- write{key: key, jpeg: j}
	}
	return err
}
func (d *deck) SetStripJPEG(r image.Rectangle, j []byte) error {
	err := d.wait()
	if err == nil {
		d.writes <- write{key: -1, rect: r, jpeg: j}
	}
	return err
}
func (d *deck) SetBrightness(p int) error {
	d.calls <- "brightness " + strconv.Itoa(p)
	return nil
}
func (d *deck) Clear() error {
	d.calls <- "clear"
	return nil
}
func (d *deck) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.closed = true
		close(d.events)
		d.calls <- "close"
	}
	return nil
}

// unplug ends the events with an error, as a read error does.
func (d *deck) unplug(err error) {
	d.mu.Lock()
	d.err = err
	d.mu.Unlock()
	d.Close()
}

// opener is a fake Opener.
type opener struct {
	mu      sync.Mutex
	list    []streamdeck.Info
	listErr error
	decks   map[string]*deck
	openErr error
	lists   int
}

func (o *opener) List() ([]streamdeck.Info, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lists++
	return slices.Clone(o.list), o.listErr
}

func (o *opener) Open(path string) (Deck, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.openErr != nil {
		return nil, o.openErr
	}
	return o.decks[path], nil
}

func (o *opener) plug(d *deck) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.decks == nil {
		o.decks = map[string]*deck{}
	}
	o.decks[d.info.Path] = d
	o.list = append(o.list, d.info)
}

func (o *opener) unplug(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.list = slices.DeleteFunc(o.list, func(i streamdeck.Info) bool { return i.Path == path })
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

type feed struct {
	ch chan input.Event
}

func (f *feed) feed(e input.Event) { f.ch <- e }

type harness struct {
	t    *testing.T
	o    *opener
	r    *fakeRaster
	clk  *clock.Fake
	logs *logs
	in   *feed
	s    *Surface
	stop context.CancelFunc
	done chan struct{}
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, o: &opener{}, r: &fakeRaster{}, clk: clock.NewFake(t0), logs: &logs{}, in: &feed{ch: make(chan input.Event, 64)}}
	h.s = New(h.o, render.Renderer{M: measurer{}}, h.r, 70, h.in.feed, h.logs.log, WithClock(h.clk))
	return h
}

// run starts Run and waits for its first poll.
func (h *harness) run() {
	ctx, cancel := context.WithCancel(context.Background())
	h.stop, h.done = cancel, make(chan struct{})
	go func() {
		defer close(h.done)
		h.s.Run(ctx)
	}()
	h.waitTimer()
}

// waitTimer waits until Run waits for its next poll. Run starts the
// timer only after a poll and the looks that a loss in it asks for, so
// the work of the poll is done when the timer is pending.
func (h *harness) waitTimer() {
	h.t.Helper()
	waitFor(h.t, func() bool { return h.clk.Pending() == 1 })
}

// tick moves to the next poll and waits for it to end.
func (h *harness) tick() {
	h.t.Helper()
	h.clk.Advance(PollEvery)
	h.waitTimer()
}

func (h *harness) end() {
	h.stop()
	<-h.done
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		runtime.Gosched()
	}
}

func next[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came")
	}
	var zero T
	return zero
}

func none[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("got %v", v)
	default:
	}
}

func key(label string) view.Key {
	return view.Key{Kind: view.KeyFace, Face: view.Face{Label: label, Tone: "idle"}}
}

func TestWaitsAndLogsOnce(t *testing.T) {
	h := newHarness(t)
	h.run()
	h.tick()
	h.tick()
	h.o.mu.Lock()
	h.o.list = []streamdeck.Info{{Model: streamdeck.Model{ID: "xl"}, Path: "/dev/hidraw9"}, {Model: streamdeck.Model{ID: "mini"}, Path: "/dev/hidraw8"}}
	h.o.mu.Unlock()
	h.tick()
	h.end()
	if got := h.logs.get(); !slices.Equal(got, []string{"no Stream Deck + yet; waiting"}) {
		t.Errorf("logs %q", got)
	}
}

func TestOtherModelsAreNamed(t *testing.T) {
	h := newHarness(t)
	h.o.list = []streamdeck.Info{{Model: streamdeck.Model{ID: "xl"}}, {Model: streamdeck.Model{ID: "mini"}}}
	h.run()
	h.tick()
	h.end()
	if got := h.logs.get(); !slices.Equal(got, []string{"no Stream Deck +; found xl, mini"}) {
		t.Errorf("logs %q", got)
	}
}

func TestListErrorIsLoggedEachTime(t *testing.T) {
	h := newHarness(t)
	h.o.listErr = errors.New("no /sys")
	h.run()
	h.tick()
	h.end()
	if got := h.logs.get(); !slices.Equal(got, []string{"cannot list decks: no /sys", "cannot list decks: no /sys"}) {
		t.Errorf("logs %q", got)
	}
}

func TestBusyIsLoggedOnceThenOpens(t *testing.T) {
	h := newHarness(t)
	d := newDeck("/dev/hidraw3")
	h.o.plug(d)
	h.o.openErr = streamdeck.ErrBusy
	h.run()
	h.tick()
	h.o.mu.Lock()
	h.o.openErr = nil
	h.o.mu.Unlock()
	h.tick()
	h.end()
	want := []string{
		"cannot open the deck at /dev/hidraw3: " + streamdeck.ErrBusy.Error() + ". Is another program using it?",
		"deck A1B2 at /dev/hidraw3",
	}
	if got := h.logs.get(); !slices.Equal(got, want) {
		t.Errorf("logs %q", got)
	}
}

func TestCachesWhileAbsentThenSendsAll(t *testing.T) {
	h := newHarness(t)
	for i := range config.KeyCount {
		h.s.DrawKey(i, key("k"+strconv.Itoa(i)))
	}
	for i := range config.DialCount {
		h.s.DrawPanel(i, view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "p" + strconv.Itoa(i)}})
	}
	h.s.DrawKey(3, key("newer"))
	h.run()
	d := newDeck("/dev/hidraw3")
	h.o.plug(d)
	h.tick()

	if c := next(t, d.calls); c != "clear" {
		t.Fatalf("first %q", c)
	}
	if c := next(t, d.calls); c != "brightness 70" {
		t.Fatalf("then %q", c)
	}
	// The keys one by one, and the four panels as one image.
	keys, rects := map[int]bool{}, map[image.Rectangle]bool{}
	for range config.KeyCount + 1 {
		w := next(t, d.writes)
		img, err := jpeg.Decode(bytes.NewReader(w.jpeg))
		if err != nil {
			t.Fatal(err)
		}
		if w.key >= 0 {
			keys[w.key] = true
			if img.Bounds() != image.Rect(0, 0, 120, 120) {
				t.Errorf("key %d: %v", w.key, img.Bounds())
			}
		} else {
			rects[w.rect] = true
			if img.Bounds().Size() != w.rect.Size() {
				t.Errorf("strip %v: %v", w.rect, img.Bounds())
			}
		}
	}
	for i := range config.KeyCount {
		if !keys[i] {
			t.Errorf("key %d not sent", i)
		}
	}
	if r := image.Rect(0, 0, 800, 100); !rects[r] {
		t.Errorf("the panels: writes %v", rects)
	}
	h.end()
	none(t, d.writes)
	if c := next(t, d.calls); c != "clear" {
		t.Errorf("stop: %q", c)
	}
	if c := next(t, d.calls); c != "close" {
		t.Errorf("stop: %q", c)
	}
	// Only the newest view of key 3 was drawn.
	for _, svg := range h.r.svgs {
		if regexp.MustCompile(`>K3<`).MatchString(svg) {
			t.Error("the old view of key 3 was drawn")
		}
	}
}

// connected gives a harness with an open deck that has sent nothing.
func connected(t *testing.T) (*harness, *deck) {
	h := newHarness(t)
	d := newDeck("/dev/hidraw3")
	h.o.plug(d)
	h.run()
	next(t, d.calls)
	next(t, d.calls)
	return h, d
}

func TestSameImageIsNotSentAgain(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.s.DrawKey(0, key("a"))
	if w := next(t, d.writes); w.key != 0 {
		t.Fatalf("got key %d", w.key)
	}
	h.s.DrawKey(0, key("a")) // the same view
	h.s.DrawKey(1, key("b"))
	if w := next(t, d.writes); w.key != 1 {
		t.Fatalf("got key %d, want 1", w.key)
	}
	h.s.DrawKey(0, key("c"))
	if w := next(t, d.writes); w.key != 0 {
		t.Fatalf("got key %d", w.key)
	}
	none(t, d.writes)
}

func TestNewestWinsWhileAWriteIsSlow(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	block := make(chan struct{})
	d.mu.Lock()
	d.block = block
	d.mu.Unlock()
	h.s.DrawKey(0, key("v1"))
	waitFor(t, func() bool { h.r.mu.Lock(); defer h.r.mu.Unlock(); return len(h.r.svgs) == 1 })
	// The write of v1 waits. The engine is not blocked meanwhile.
	for i := 2; i <= 50; i++ {
		h.s.DrawKey(0, key("v"+strconv.Itoa(i)))
	}
	d.mu.Lock()
	d.block = nil
	d.mu.Unlock()
	close(block)
	next(t, d.writes) // v1
	next(t, d.writes) // v50
	none(t, d.writes)
	h.r.mu.Lock()
	defer h.r.mu.Unlock()
	if len(h.r.svgs) != 2 || !regexp.MustCompile(`>V50<`).MatchString(h.r.svgs[1]) {
		t.Errorf("drew %d images", len(h.r.svgs))
	}
}

func TestEventMapping(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	at := t0.Add(time.Second)
	d.events <- streamdeck.Event{Kind: streamdeck.KeyDown, Index: 5, At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.KeyUp, Index: 5, At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.DialDown, Index: 2, At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.DialUp, Index: 2, At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 1, Ticks: -3, At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.LongTap, Pos: image.Pt(10, 10), At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.Swipe, Pos: image.Pt(10, 10), End: image.Pt(300, 10), At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.Tap, Pos: image.Pt(0, 50), At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.Tap, Pos: image.Pt(399, 50), At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.Tap, Pos: image.Pt(799, 50), At: at}
	d.events <- streamdeck.Event{Kind: streamdeck.Tap, Pos: image.Pt(800, 50), At: at}
	want := []input.Event{
		{Kind: input.KeyDown, Index: 5, At: at},
		{Kind: input.KeyUp, Index: 5, At: at},
		{Kind: input.DialDown, Index: 2, At: at},
		{Kind: input.DialUp, Index: 2, At: at},
		{Kind: input.DialTurn, Index: 1, Ticks: -3, At: at},
		// A long tap and a swipe do not act, but they wake the deck.
		{Kind: input.Touch, Index: -1, At: at},
		{Kind: input.Touch, Index: -1, At: at},
		{Kind: input.StripTap, Index: 0, X: 0, At: at},
		{Kind: input.StripTap, Index: 1, X: 399, At: at},
		{Kind: input.StripTap, Index: 3, X: 799, At: at},
		// A tap outside the four segments.
		{Kind: input.Touch, Index: -1, At: at},
	}
	for _, w := range want {
		if got := next(t, h.in.ch); got != w {
			t.Errorf("got %+v, want %+v", got, w)
		}
	}
}

func TestAsleepSendsZeroAndKeepsTheBrightness(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.s.SetAsleep(true)
	if c := next(t, d.calls); c != "brightness 0" {
		t.Fatalf("got %q", c)
	}
	h.s.SetAsleep(true)
	none(t, d.calls)
	// A brightness while asleep is kept for the wake, and not sent.
	h.s.SetBrightness(40)
	none(t, d.calls)
	// The images still go to the deck.
	h.s.DrawKey(0, key("a"))
	next(t, d.writes)
	// A new deck while asleep gets 0, not the kept brightness.
	h.o.unplug(d.info.Path)
	h.tick()
	d2 := newDeck("/dev/hidraw4")
	h.o.plug(d2)
	h.tick()
	if c := next(t, d2.calls); c != "clear" {
		t.Fatalf("got %q", c)
	}
	if c := next(t, d2.calls); c != "brightness 0" {
		t.Errorf("got %q", c)
	}
	h.s.SetAsleep(false)
	if c := next(t, d2.calls); c != "brightness 40" {
		t.Errorf("wake: got %q", c)
	}
}

func TestUnplugByPollAndResend(t *testing.T) {
	h, d := connected(t)
	h.s.DrawKey(2, key("a"))
	h.s.DrawPanel(1, view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "x"}})
	next(t, d.writes)
	next(t, d.writes)

	h.o.unplug("/dev/hidraw3")
	h.tick()
	if c := next(t, d.calls); c != "close" {
		t.Fatalf("got %q", c)
	}
	if e := next(t, h.in.ch); e.Kind != input.Lost {
		t.Fatalf("got %+v", e)
	}
	// The views go on while the deck is away.
	h.s.DrawKey(2, key("b"))

	d2 := newDeck("/dev/hidraw4")
	h.o.plug(d2)
	h.tick()
	next(t, d2.calls)
	next(t, d2.calls)
	got := map[int]bool{next(t, d2.writes).key: true, next(t, d2.writes).key: true}
	if !got[2] || !got[-1] {
		t.Errorf("resent %v", got)
	}
	none(t, d.writes)
	h.end()
	// The loss wakes the loop at once, and the deck is not there yet.
	want := []string{"deck A1B2 at /dev/hidraw3", "deck lost: unplugged", "no Stream Deck + yet; waiting", "deck A1B2 at /dev/hidraw4"}
	if got := h.logs.get(); !slices.Equal(got, want) {
		t.Errorf("logs %q", got)
	}
}

func TestReadErrorLosesTheDeckAndLooksAtOnce(t *testing.T) {
	h, d := connected(t)
	lists := func() int { h.o.mu.Lock(); defer h.o.mu.Unlock(); return h.o.lists }
	before := lists()
	h.o.unplug("/dev/hidraw3")
	d.unplug(errors.New("read /dev/hidraw3: input/output error"))
	if e := next(t, h.in.ch); e.Kind != input.Lost {
		t.Fatalf("got %+v", e)
	}
	// The loop looks again without waiting for the poll.
	waitFor(t, func() bool { return lists() > before })
	h.end()
	if got := h.logs.get(); len(got) < 2 || got[1] != "deck lost: read /dev/hidraw3: input/output error" {
		t.Errorf("logs %q", got)
	}
}

func TestWriteErrorLosesTheDeck(t *testing.T) {
	h, d := connected(t)
	d.mu.Lock()
	d.writeErr = errors.New("write /dev/hidraw3: no such device")
	d.mu.Unlock()
	h.o.unplug("/dev/hidraw3")
	h.s.DrawKey(0, key("a"))
	if e := next(t, h.in.ch); e.Kind != input.Lost {
		t.Fatalf("got %+v", e)
	}
	h.end()
	if got := h.logs.get(); len(got) < 2 || got[1] != "deck lost: write /dev/hidraw3: no such device" {
		t.Errorf("logs %q", got)
	}
}

func TestDrawErrorIsLoggedAndTheDeckStays(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.r.mu.Lock()
	h.r.fail = true
	h.r.mu.Unlock()
	h.s.DrawKey(0, key("a"))
	waitFor(t, func() bool { return len(h.logs.get()) == 2 })
	h.r.mu.Lock()
	h.r.fail = false
	h.r.mu.Unlock()
	h.s.DrawKey(1, key("b"))
	if w := next(t, d.writes); w.key != 1 {
		t.Errorf("got key %d", w.key)
	}
	if got := h.logs.get()[1]; got != "cannot draw key 0: bad svg" {
		t.Errorf("log %q", got)
	}
}

func TestSetupFailureClosesAndTriesAgain(t *testing.T) {
	h := newHarness(t)
	h.o.plug(newDeck("/dev/hidraw3"))
	o := &failOpener{opener: h.o}
	h.s.o = o
	h.run()
	h.tick()
	h.end()
	want := []string{"deck A1B2 at /dev/hidraw3", "deck setup failed: no brightness",
		"deck A1B2 at /dev/hidraw3", "deck setup failed: no brightness"}
	if got := h.logs.get(); !slices.Equal(got, want) {
		t.Errorf("logs %q", got)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, d := range o.opened {
		d.mu.Lock()
		closed := d.closed
		d.mu.Unlock()
		if !closed {
			t.Error("a deck that failed its setup is open")
		}
	}
}

type failDeck struct{ *deck }

func (failDeck) SetBrightness(int) error { return errors.New("no brightness") }

// failOpener opens decks whose brightness fails.
type failOpener struct {
	*opener
	opened []*deck
}

func (o *failOpener) Open(path string) (Deck, error) {
	d := newDeck(path)
	o.mu.Lock()
	o.opened = append(o.opened, d)
	o.mu.Unlock()
	return failDeck{d}, nil
}

func TestBadIndexesAreIgnored(t *testing.T) {
	s := New(&opener{}, render.Renderer{M: measurer{}}, &fakeRaster{}, 50, nil, nil)
	s.DrawKey(-1, key("a"))
	s.DrawKey(config.KeyCount, key("a"))
	s.DrawPanel(config.DialCount, view.Panel{})
	for _, sl := range s.slots {
		if sl.has {
			t.Error("a slot was set")
		}
	}
}

func TestSetLayoutDrawsAgainAndSendsOnlyWhatChanged(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.s.DrawKey(0, key("a"))
	h.s.DrawPanel(0, view.Panel{Kind: view.PanelBlank})
	got := map[int]bool{}
	for range 2 {
		got[next(t, d.writes).key] = true
	}
	if !got[0] || !got[-1] {
		t.Fatalf("writes %v", got)
	}
	// A new corner radius changes the key, not the blank panel.
	l := theme.Defaults()
	l.Key.Radius = 3
	h.s.SetLayout(l)
	if w := next(t, d.writes); w.key != 0 {
		t.Fatalf("got key %d", w.key)
	}
	none(t, d.writes)
	h.s.SetLayout(l) // the same layout
	none(t, d.writes)
	// A view drawn after the change uses the new layout.
	h.s.DrawKey(1, key("b"))
	next(t, d.writes)
	h.r.mu.Lock()
	last := h.r.svgs[len(h.r.svgs)-1]
	h.r.mu.Unlock()
	if !strings.Contains(last, `rx="3"`) {
		t.Errorf("the old layout: %s", last)
	}
}

func TestSetBrightness(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.s.SetBrightness(40)
	if c := next(t, d.calls); c != "brightness 40" {
		t.Fatalf("got %q", c)
	}
	h.s.SetBrightness(40)
	none(t, d.calls)
	// A new deck gets the brightness of now.
	h.s.SetBrightness(55)
	next(t, d.calls)
	h.o.unplug(d.info.Path)
	h.tick()
	d2 := newDeck("/dev/hidraw4")
	h.o.plug(d2)
	h.tick()
	if c := next(t, d2.calls); c != "clear" {
		t.Fatalf("got %q", c)
	}
	if c := next(t, d2.calls); c != "brightness 55" {
		t.Errorf("got %q", c)
	}
}

// strip is a frame of the strip: level panels with a label each.
func strip(labels ...string) view.Frame {
	var f view.Frame
	for i, l := range labels {
		f.Panels[i] = view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: l}}
	}
	return f
}

func (h *harness) rasterized() int {
	h.r.mu.Lock()
	defer h.r.mu.Unlock()
	return len(h.r.svgs)
}

// The panels of a frame go to the deck as one image, from the first
// panel that changed to the last. So they change at the same time. A
// panel between them that did not change shows its pixels again, with
// no new rasterize.
func TestAFrameIsOneImage(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	h.s.DrawStrip(strip("a", "b", "c", "d"))
	if w := next(t, d.writes); w.rect != image.Rect(0, 0, 800, 100) {
		t.Fatalf("first frame at %v", w.rect)
	}
	before := h.rasterized()
	h.s.DrawStrip(strip("a", "b2", "c", "d2"))
	if w := next(t, d.writes); w.rect != image.Rect(200, 0, 800, 100) {
		t.Errorf("panels 2 and 4 changed: write at %v", w.rect)
	}
	if n := h.rasterized() - before; n != 2 {
		t.Errorf("%d rasterizes for 2 new panels", n)
	}
	h.s.DrawStrip(strip("a", "b2", "c", "d2")) // the same frame
	h.s.DrawPanel(0, view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "a2"}})
	if w := next(t, d.writes); w.rect != image.Rect(0, 0, 200, 100) {
		t.Errorf("one panel: write at %v", w.rect)
	}
	none(t, d.writes)
}

// A slide moves the panels with Moving set by the same amount, in one
// image. The frames after the first only move the pixels of the two
// views: no rasterize. A panel that does not move is not sent again.
func TestASlideMovesThePanelsAsOne(t *testing.T) {
	h, d := connected(t)
	defer h.end()
	old := strip("ctl", "x", "y", "z")
	h.s.DrawStrip(old)
	next(t, d.writes)
	frame := func(shift float64) view.Frame {
		f := strip("ctl 2", "x2", "y2", "z2")
		f.From, f.Moving, f.Shift, f.Dir = old.Panels, [4]bool{false, true, true, true}, shift, 1
		return f
	}
	h.s.DrawStrip(frame(0.25))
	if w := next(t, d.writes); w.rect != image.Rect(0, 0, 800, 100) {
		t.Fatalf("the first frame at %v", w.rect)
	}
	before := h.rasterized()
	var last []byte
	for _, shift := range []float64{0.5, 0.75, 1} {
		h.s.DrawStrip(frame(shift))
		w := next(t, d.writes)
		if w.rect != image.Rect(200, 0, 800, 100) {
			t.Errorf("shift %v: write at %v", shift, w.rect)
		}
		if bytes.Equal(w.jpeg, last) {
			t.Errorf("shift %v: the same image", shift)
		}
		last = w.jpeg
	}
	if n := h.rasterized() - before; n != 0 {
		t.Errorf("%d rasterizes after the first frame", n)
	}
	// The end of the slide: the new views, in place.
	end := strip("ctl 2", "x2", "y2", "z2")
	h.s.DrawStrip(end)
	if w := next(t, d.writes); w.rect != image.Rect(200, 0, 800, 100) {
		t.Errorf("the end at %v", w.rect)
	}
	none(t, d.writes)
}

// The pixels of a slide: the old view goes up and the new view comes in
// from below (Dir 1), each by the same number of pixels; Dir -1 is the
// other way.
func TestSlidePixels(t *testing.T) {
	solid := func(v byte) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
		for i := range img.Pix {
			img.Pix[i] = v
		}
		return img
	}
	at := func(img *image.NRGBA, y int) byte { return img.Pix[img.PixOffset(10, y)] }
	for _, c := range []struct {
		dir            int
		top, bottom    byte
		edge, edgeWant int
	}{{1, 1, 2, 70, 2}, {-1, 2, 1, 30, 1}} {
		img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
		off := 30
		paste(img, 0, -off*c.dir, 200, solid(1))
		paste(img, 0, (100-off)*c.dir, 200, solid(2))
		if at(img, 0) != c.top || at(img, 99) != c.bottom || at(img, c.edge) != byte(c.edgeWant) {
			t.Errorf("dir %d: top %d, bottom %d, at %d %d", c.dir, at(img, 0), at(img, 99), c.edge, at(img, c.edge))
		}
	}
}
