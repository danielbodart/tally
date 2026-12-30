// Package surface connects the engine to a Stream Deck +: it finds and
// opens the deck, renders and sends each view, and gives input events to
// the engine. It keeps the newest image of each key and panel while no
// deck is there, and sends all of them when one comes. Port of
// src/deck.ts.
//
// DrawKey, DrawPanel and DrawStrip only keep the newest view of the slot
// and wake the sender. One sender goroutine renders, rasterizes, encodes
// and writes, one image at a time. So a slow write never blocks the
// engine, and a view that a newer one replaced before it was sent is
// never sent.
//
// The panels of the strip go to the deck together: the sender puts all
// the panels that changed into one image, from the first to the last,
// and sends it as one region. So the panels of one DrawStrip frame
// always change at the same time. A frame of a slide costs no new
// rasterize: the sender keeps the pixels of the views and only moves
// them (see slide).
package surface

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/streamdeck"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/look/jpeg444"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// PollEvery is the time between two looks for the deck.
const PollEvery = 2 * time.Second

// Deck is the part of *streamdeck.Deck that the surface uses.
type Deck interface {
	Info() streamdeck.Info
	Events() <-chan streamdeck.Event
	Err() error
	SetKeyJPEG(key int, jpeg []byte) error
	SetStripJPEG(r image.Rectangle, jpeg []byte) error
	SetBrightness(percent int) error
	// Clear makes the keys and the strip black.
	Clear() error
	Close() error
}

// Opener finds and opens decks.
type Opener interface {
	List() ([]streamdeck.Info, error)
	Open(path string) (Deck, error)
}

// HID is the Opener of the decks on this system, over package streamdeck.
type HID struct{}

// List gives the Elgato decks on the system. A system with no HID device
// at all has none.
func (HID) List() ([]streamdeck.Info, error) {
	l, err := streamdeck.List()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return l, err
}

// Open opens a deck for this process only.
func (HID) Open(path string) (Deck, error) {
	d, err := streamdeck.Open(path)
	if err != nil {
		return nil, err
	}
	return d, nil
}

// None is the Opener of a tally with no deck.
type None struct{}

// List gives no deck.
func (None) List() ([]streamdeck.Info, error) { return nil, nil }

// Open opens nothing.
func (None) Open(string) (Deck, error) { return nil, errors.New("no deck") }

// Surface is the engine's Surface on a deck.
type Surface struct {
	o          Opener
	r          render.Renderer
	rs         render.Rasterizer
	brightness int
	feed       func(input.Event)
	log        func(string)
	clk        clock.Clock

	dirty chan struct{} // the sender has work
	wake  chan struct{} // the loop looks for the deck now

	mu sync.Mutex
	// r and brightness may change at run time (SetLayout, SetBrightness),
	// so they are read under mu. setBrightness tells the sender to send
	// the brightness to the deck. asleep sends 0 in place of brightness,
	// and keeps brightness for the wake.
	setBrightness bool
	asleep        bool
	slots         [config.KeyCount + config.DialCount]slot // the keys, then the panels
	next          int                                      // the slot the sender looks at first
	// pix keeps the pixels of each panel for the sender. Only the
	// sender goroutine uses it.
	pix  [config.DialCount]panelPixels
	deck Deck // nil while there is none
	path string
	// told is true when "waiting" or "busy" is in the log since the last
	// success. Only the Run goroutine uses it.
	told bool
}

// slot is one key or panel: the newest view, and what the deck shows.
// A panel in a slide also has the view that goes out (from), and the
// place of the slide (shift and dir): see view.Frame.
type slot struct {
	has   bool
	key   view.Key
	panel view.Panel
	slide panelSlide
	gen   uint64 // counts the views
	sent  uint64 // the gen that the deck shows, or that the sender skipped
	svg   string // the SVG (with the slide) that the deck shows; "" for none
}

// panelSlide is the slide of one panel. The zero value is no slide.
type panelSlide struct {
	on    bool
	from  view.Panel
	shift float64
	dir   int
}

// Option changes a Surface.
type Option func(*Surface)

// WithClock sets the clock of the poll. The default is the system clock.
func WithClock(c clock.Clock) Option { return func(s *Surface) { s.clk = c } }

// New makes a surface. feed gets every input event; log writes one line.
// brightness is in percent; the caller cuts a fraction, as the TS did.
func New(o Opener, r render.Renderer, rs render.Rasterizer, brightness int, feed func(input.Event), log func(string), opts ...Option) *Surface {
	if feed == nil {
		feed = func(input.Event) {}
	}
	if log == nil {
		log = func(string) {}
	}
	s := &Surface{o: o, r: r, rs: rs, brightness: brightness, feed: feed, log: log, clk: clock.Real(),
		dirty: make(chan struct{}, 1), wake: make(chan struct{}, 1)}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// DrawKey keeps the newest view of a key and sends it. It never blocks.
func (s *Surface) DrawKey(i int, k view.Key) {
	if i < 0 || i >= config.KeyCount {
		return
	}
	s.mu.Lock()
	sl := &s.slots[i]
	if sl.has && sl.key == k {
		s.mu.Unlock()
		return
	}
	sl.has, sl.key = true, k
	sl.gen++
	s.mu.Unlock()
	signal(s.dirty)
}

// DrawPanel keeps the newest view of a panel and sends it. It never blocks.
func (s *Surface) DrawPanel(i int, p view.Panel) {
	if i < 0 || i >= config.DialCount {
		return
	}
	s.mu.Lock()
	changed := s.setPanel(i, p, panelSlide{})
	s.mu.Unlock()
	if changed {
		signal(s.dirty)
	}
}

// DrawStrip keeps the newest view of each panel, as one frame: the
// sender sends the panels of the frame that changed in one image. It
// never blocks.
func (s *Surface) DrawStrip(f view.Frame) {
	changed := false
	s.mu.Lock()
	for i := range config.DialCount {
		sl := panelSlide{}
		if f.Moving[i] {
			sl = panelSlide{on: true, from: f.From[i], shift: f.Shift, dir: f.Dir}
		}
		if s.setPanel(i, f.Panels[i], sl) {
			changed = true
		}
	}
	s.mu.Unlock()
	if changed {
		signal(s.dirty)
	}
}

// setPanel keeps the view of panel i. It tells if the view changed.
// Call it with mu held.
func (s *Surface) setPanel(i int, p view.Panel, sl panelSlide) bool {
	slot := &s.slots[config.KeyCount+i]
	if slot.has && slot.panel == p && slot.slide == sl {
		return false
	}
	slot.has, slot.panel, slot.slide = true, p, sl
	slot.gen++
	return true
}

// SetLayout changes the layout that the views are drawn with, and draws
// every view again. A view whose SVG does not change is not sent again.
// It never blocks.
func (s *Surface) SetLayout(l theme.Layout) {
	s.mu.Lock()
	if s.r.Layout == l {
		s.mu.Unlock()
		return
	}
	s.r.Layout = l
	for i := range s.slots {
		if s.slots[i].has {
			s.slots[i].gen++
		}
	}
	s.mu.Unlock()
	signal(s.dirty)
}

// SetBrightness changes the brightness of the deck, in percent. The
// sender sends it before the next image. It never blocks.
func (s *Surface) SetBrightness(percent int) {
	s.mu.Lock()
	if s.brightness == percent {
		s.mu.Unlock()
		return
	}
	s.brightness = percent
	if !s.asleep {
		s.setBrightness = true
	}
	s.mu.Unlock()
	signal(s.dirty)
}

// SetAsleep turns the deck off (brightness 0) or on again with the
// brightness of SetBrightness. The images still go to the deck while it
// sleeps, so it is up to date at the wake. It never blocks.
func (s *Surface) SetAsleep(asleep bool) {
	s.mu.Lock()
	if s.asleep == asleep {
		s.mu.Unlock()
		return
	}
	s.asleep, s.setBrightness = asleep, true
	s.mu.Unlock()
	signal(s.dirty)
}

// shownBrightness is the brightness that the deck gets: 0 while it
// sleeps. Call it with mu held.
func (s *Surface) shownBrightness() int {
	if s.asleep {
		return 0
	}
	return s.brightness
}

// Run finds decks until ctx ends, then clears the deck and closes it.
// It looks for the deck every PollEvery, and at once after a loss.
func (s *Surface) Run(ctx context.Context) {
	sendCtx, stopSend := context.WithCancel(context.Background())
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		s.send(sendCtx)
	}()
	for ctx.Err() == nil {
		s.poll()
		// A loss in the poll asks for a look at once: look again before
		// a timer starts. So a pending timer always means the poll ended,
		// and a test that waits for the timer then sees the end state.
		select {
		case <-s.wake:
			continue
		default:
		}
		t := s.clk.AfterFunc(PollEvery, func() { signal(s.wake) })
		select {
		case <-ctx.Done():
		case <-s.wake:
		}
		t.Stop()
	}
	// The sender ends its write first, so nothing comes after the clear.
	stopSend()
	<-sent
	s.mu.Lock()
	d := s.deck
	s.deck = nil
	s.mu.Unlock()
	if d != nil {
		_ = d.Clear() // it may be gone already
		_ = d.Close()
	}
}

// poll looks for the deck once: it connects when there is none, and
// checks that the open one is still there.
func (s *Surface) poll() {
	s.mu.Lock()
	d, path := s.deck, s.path
	s.mu.Unlock()
	if d == nil {
		s.connect()
		return
	}
	// An unplugged deck does not always say so: look for it.
	found, err := s.o.List()
	if err != nil {
		return // try again next time
	}
	for _, f := range found {
		if f.Path == path {
			return
		}
	}
	s.lost(d, "unplugged")
}

func (s *Surface) connect() {
	found, err := s.o.List()
	if err != nil {
		s.log("cannot list decks: " + err.Error())
		return
	}
	var info streamdeck.Info
	ok := false
	for _, f := range found {
		if f.Model.ID == streamdeck.Plus().ID {
			info, ok = f, true
			break
		}
	}
	if !ok {
		if !s.told {
			if len(found) > 0 {
				models := make([]string, len(found))
				for i, f := range found {
					models[i] = f.Model.ID
				}
				s.log("no Stream Deck +; found " + strings.Join(models, ", "))
			} else {
				s.log("no Stream Deck + yet; waiting")
			}
		}
		s.told = true
		return
	}
	d, err := s.o.Open(info.Path)
	if err != nil {
		// Busy: another program, StreamController or Companion, holds it.
		if !s.told {
			s.log("cannot open the deck at " + info.Path + ": " + err.Error() + ". Is another program using it?")
		}
		s.told = true
		return
	}
	s.told = false
	s.log("deck " + info.Serial + " at " + info.Path)
	s.mu.Lock()
	brightness := s.shownBrightness()
	s.mu.Unlock()
	err = d.Clear()
	if err == nil {
		err = d.SetBrightness(brightness)
	}
	if err != nil {
		s.log("deck setup failed: " + err.Error())
		_ = d.Close()
		return
	}
	s.mu.Lock()
	s.deck, s.path = d, info.Path
	// The deck shows nothing yet: send every image again.
	for i := range s.slots {
		s.slots[i].sent, s.slots[i].svg = 0, ""
	}
	s.mu.Unlock()
	go s.events(d)
	signal(s.dirty)
}

// events gives the deck's input to the engine until the deck closes.
func (s *Surface) events(d Deck) {
	for e := range d.Events() {
		if ev, ok := Map(e); ok {
			s.feed(ev)
		}
	}
	if err := d.Err(); err != nil {
		s.lost(d, err.Error())
	}
}

// Map gives the engine's event of a deck event, as src/deck.ts mapped
// them. A tap is on the panel x / theme.LCD().Segment, 0..3 only: write
// uses the same width. Long taps, swipes and taps outside the four
// segments give a Touch: it does not act, but it wakes a sleeping deck.
// A tap also keeps its x, for the controls of the strip.
func Map(e streamdeck.Event) (input.Event, bool) {
	out := input.Event{Index: e.Index, At: e.At}
	switch e.Kind {
	case streamdeck.KeyDown:
		out.Kind = input.KeyDown
	case streamdeck.KeyUp:
		out.Kind = input.KeyUp
	case streamdeck.DialDown:
		out.Kind = input.DialDown
	case streamdeck.DialUp:
		out.Kind = input.DialUp
	case streamdeck.DialTurn:
		out.Kind, out.Ticks = input.DialTurn, e.Ticks
	case streamdeck.Tap:
		i := e.Pos.X / theme.LCD().Segment
		if e.Pos.X < 0 || i >= config.DialCount {
			out.Kind, out.Index = input.Touch, -1
			break
		}
		out.Kind, out.Index, out.X = input.StripTap, i, e.Pos.X
	case streamdeck.LongTap, streamdeck.Swipe:
		out.Kind, out.Index = input.Touch, -1
	default:
		return input.Event{}, false
	}
	return out, true
}

// lost forgets the deck, if it is still the open one, closes it and
// looks for it again at once.
func (s *Surface) lost(d Deck, why string) {
	s.mu.Lock()
	if s.deck != d {
		s.mu.Unlock()
		return
	}
	s.deck = nil
	s.mu.Unlock()
	s.log("deck lost: " + why)
	_ = d.Close()
	s.feed(input.Event{Kind: input.Lost, At: s.clk.Now()})
	signal(s.wake)
}

// send writes the newest view of each slot to the deck until ctx ends.
func (s *Surface) send(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.dirty:
		}
		for ctx.Err() == nil && s.sendOne() {
		}
	}
}

// sendOne sends one slot that the deck does not show yet. It is false
// when there is nothing to send, or no deck.
func (s *Surface) sendOne() bool {
	s.mu.Lock()
	d := s.deck
	if d != nil && s.setBrightness {
		s.setBrightness = false
		b := s.shownBrightness()
		s.mu.Unlock()
		if err := d.SetBrightness(b); err != nil {
			s.lost(d, err.Error())
		}
		return true
	}
	i := -1
	for n := range len(s.slots) {
		j := (s.next + n) % len(s.slots)
		if sl := s.slots[j]; sl.has && sl.gen != sl.sent {
			i = j
			break
		}
	}
	if d == nil || i < 0 {
		s.mu.Unlock()
		return false
	}
	if i >= config.KeyCount {
		// The panels go together; the keys come next.
		s.next = 0
		s.mu.Unlock()
		if err := s.sendStrip(d); err != nil {
			s.lost(d, err.Error())
		}
		return true
	}
	s.next = (i + 1) % len(s.slots)
	sl := s.slots[i]
	r := s.r
	s.mu.Unlock()

	svg := r.Key(sl.key)
	shown := sl.svg
	if svg != shown {
		var err error
		shown, err = s.write(d, i, svg)
		if err != nil {
			s.lost(d, err.Error())
			return true
		}
	}
	s.mu.Lock()
	if s.deck == d {
		s.slots[i].sent, s.slots[i].svg = sl.gen, shown
	}
	s.mu.Unlock()
	return true
}

// write draws the SVG of key i. It gives the SVG that the deck shows
// after it. A drawing error is logged and the deck keeps its image; a
// write error is the error.
func (s *Surface) write(d Deck, i int, svg string) (string, error) {
	img, err := s.rs.Rasterize(svg, 1)
	var b bytes.Buffer
	if err == nil {
		err = jpeg444.Encode(&b, img)
	}
	if err != nil {
		s.log("cannot draw " + name(i) + ": " + err.Error())
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.slots[i].svg, nil
	}
	return svg, d.SetKeyJPEG(i, b.Bytes())
}

func name(i int) string {
	if i < config.KeyCount {
		return "key " + strconv.Itoa(i)
	}
	return "panel " + strconv.Itoa(i-config.KeyCount)
}
