// Package playertest has a player in Go for tests, as the program on the
// remote is one in Zig, and a net with faults between it and tally.
package playertest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
)

const (
	helloEvery = time.Second
	// tick is the time between two looks at what to send again.
	tick = 5 * time.Millisecond
	// again is the time before a Want or an Event goes again.
	again = 45 * time.Millisecond
	// eventWindow is how many events are on their way at once.
	eventWindow = 4
	// maxEvents is how many events wait at most: less than half a round of
	// the Seq, so that an old Ack is never read as a new one.
	maxEvents = 100
	// settled is how many times the last Pointer goes again.
	settled = 10
	// guess is how many parts of a block of unknown size a Want asks for.
	guess = 8
)

// Player is a player with no screen. A clock.Fake moves it.
type Player struct {
	clk     clock.Clock
	carrier link.Carrier
	session byte

	mu       sync.Mutex
	timer    clock.Timer
	stopped  bool
	helloAt  time.Time
	tally    byte // the session of tally, with hasTally
	hasTally bool
	oldTally byte
	root     wire.Root // the newest one; Gen 0 is none
	unknown  bool      // tally does not know a block of root: wait for the next Root
	shown    wire.Root
	turn     byte
	page     int
	blocks   map[wire.ID][]byte
	loads    map[wire.ID]*load
	ref      byte     // of the last load
	events   []*event // those that tally did not acknowledge
	first    byte     // the Seq of events[0], or of the next event
	pointer  wire.Pointer
	tilts    byte // the Seq of the last Tilt
	repeats  int
	pointAt  time.Time
	history  []wire.ID
	feedback byte // the Seq of the last Feedback of tally, or 0
	buzzes   []wire.Buzz
	battery  byte
}

type load struct {
	ref   byte
	bytes []byte // nil while the size is not known
	have  []bool
	asked []time.Time // of each part
}

type event struct {
	wire.Event
	at, sent time.Time
}

// New makes a player with a session id. A player that starts again is a
// new Player with another id.
func New(c link.Carrier, clk clock.Clock, session byte) *Player {
	return &Player{clk: clk, carrier: c, session: session, first: 1, battery: 255, blocks: map[wire.ID][]byte{}, loads: map[wire.ID]*load{}}
}

// Run plays until ctx or the carrier ends.
func (p *Player) Run(ctx context.Context) {
	p.mu.Lock()
	p.work()
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.stopped = true
		p.timer.Stop()
		p.mu.Unlock()
		_ = p.carrier.Close()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case f, ok := <-p.carrier.Receive():
			if !ok {
				return
			}
			if session, m, err := wire.Decode(f); err == nil {
				p.mu.Lock()
				p.take(session, m)
				p.mu.Unlock()
			}
		}
	}
}

// Shown gives the pages of the book that shows, and the one of them that
// is open. It is nil while no book shows.
func (p *Player) Shown() (pages []wire.Page, open int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shown.Gen == 0 {
		return nil, 0
	}
	b, _ := wire.ParseBook(p.blocks[p.shown.Book])
	for _, id := range b.Pages {
		v, _ := wire.ParsePage(p.blocks[id])
		pages = append(pages, v)
	}
	return pages, p.page
}

// Book gives the id of the book that shows, or 0.
func (p *Player) Book() wire.ID {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shown.Book
}

// Keys gives the table of the hard keys, or nil while it did not come.
func (p *Player) Keys() wire.Keys {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, err := wire.ParseBook(p.blocks[p.shown.Book])
	if err != nil {
		return nil
	}
	k, _ := wire.ParseKeys(p.blocks[b.Keys])
	return k
}

// History gives the ids of the books that showed, in order.
func (p *Player) History() []wire.ID {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.history)
}

// Buzzes gives what the player buzzed, in order.
func (p *Player) Buzzes() []wire.Buzz {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.buzzes)
}

// SetBattery changes the charge that the next Hello tells, in percent.
func (p *Player) SetBattery(percent byte) {
	p.mu.Lock()
	p.battery = percent
	p.mu.Unlock()
}

// Waiting gives the number of events that tally did not acknowledge.
func (p *Player) Waiting() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events)
}

// Open turns to a page.
func (p *Player) Open(page int) {
	p.mu.Lock()
	p.page = page
	p.mu.Unlock()
}

// Touch sends a tap or a hold of an item of the open page.
func (p *Player) Touch(kind wire.Kind, item byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, err := wire.ParseBook(p.blocks[p.shown.Book]); err == nil {
		p.add(wire.Event{Kind: kind, Page: b.Pages[p.page], Touch: item})
	}
}

// Key sends an event of a hard key. It does not read the key table.
func (p *Player) Key(kind wire.Kind, code uint16) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := wire.Event{Kind: kind, Code: code}
	if b, err := wire.ParseBook(p.blocks[p.shown.Book]); err == nil {
		e.Page = b.Pages[p.page]
	}
	p.add(e)
}

// Point changes the totals of the pad and sends them.
func (p *Player) Point(change func(*wire.Pointer)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(&p.pointer)
	p.repeats = settled
	p.point()
}

// Tilt sends the state of a gamepad.
func (p *Player) Tilt(m wire.Tilt) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tilts++
	m.Seq, m.Millis = p.tilts, uint16(p.clk.Now().UnixMilli())
	p.send(m)
}

func (p *Player) add(e wire.Event) {
	if len(p.events) == maxEvents {
		return
	}
	e.Seq = p.first
	if n := len(p.events); n > 0 {
		e.Seq = next(p.events[n-1].Seq)
	}
	p.events = append(p.events, &event{Event: e, at: p.clk.Now()})
	p.sendEvents()
}

func next(seq byte) byte { return seq%255 + 1 }

// steps gives how many numbers b is after a, on the way 1 to 255.
func steps(a, b byte) int { return (int(b) - int(a) + 255) % 255 }

func (p *Player) send(m wire.Message) { _ = p.carrier.Send(wire.Encode(p.session, m)) }

func (p *Player) hello() {
	p.helloAt = p.clk.Now()
	p.send(wire.Hello{Version: wire.Version, Caps: wire.CapTouch | wire.CapHardKeys, Width: Width, Height: Height,
		Battery: p.battery, OnPower: true, Shown: p.shown.Gen, First: p.first, Millis: uint16(p.helloAt.UnixMilli())})
}

// work sends what is due, again and again.
func (p *Player) work() {
	if p.stopped {
		return
	}
	now := p.clk.Now()
	if now.Sub(p.helloAt) >= helloEvery {
		p.hello()
	}
	p.sendEvents()
	if p.repeats > 0 && now.Sub(p.pointAt) >= again {
		p.repeats--
		p.point()
	}
	p.pull()
	p.timer = p.clk.AfterFunc(tick, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.work()
	})
}

func (p *Player) point() {
	p.pointAt = p.clk.Now()
	p.pointer.Seq++
	p.pointer.Millis = uint16(p.pointAt.UnixMilli())
	p.send(p.pointer)
}

func (p *Player) sendEvents() {
	now := p.clk.Now()
	for i, e := range p.events {
		if i == eventWindow {
			break
		}
		if e.sent.IsZero() || now.Sub(e.sent) >= again {
			e.sent = now
			e.Age = byte(min(255, now.Sub(e.at)/(10*time.Millisecond)))
			e.Millis = uint16(now.UnixMilli())
			p.send(e.Event)
		}
	}
}

func (p *Player) take(session byte, m wire.Message) {
	if m, ok := m.(wire.Part); ok { // it has no session
		p.part(m)
		return
	}
	if !p.hasTally || session != p.tally {
		if p.hasTally && session == p.oldTally {
			return // it was late on its way
		}
		p.oldTally, p.tally, p.hasTally = p.tally, session, true
		p.root = wire.Root{}
		p.feedback = 0
	}
	switch m := m.(type) {
	case wire.Root:
		p.acked(m.Next)
		p.unknown = false
		if d := steps(p.root.Gen, m.Gen); p.root.Gen == 0 || d > 0 && d < 128 {
			p.root = m
			clear(p.loads)
			p.pull()
		}
	case wire.Ack:
		p.acked(m.Next)
	case wire.Feedback:
		if d := steps(p.feedback, m.Seq); p.feedback == 0 || d > 0 && d < 128 {
			if p.feedback != 0 {
				p.buzzes = append(p.buzzes, m.Buzz)
			}
			p.feedback = m.Seq
		}
	}
}

func (p *Player) acked(nextSeq byte) {
	n := steps(p.first, nextSeq)
	if nextSeq == 0 || n == 0 || n > len(p.events) {
		return
	}
	p.events, p.first = p.events[n:], nextSeq
	p.sendEvents()
}

func (p *Player) part(m wire.Part) {
	var id wire.ID
	for k, l := range p.loads {
		if l.ref == m.Ref {
			id = k
		}
	}
	l := p.loads[id]
	switch {
	case l == nil:
		return
	case len(m.Bytes) == 0:
		p.unknown = true
		return
	case l.have == nil:
		n := int(m.Last) + 1
		l.bytes = make([]byte, n*wire.PartSize)
		l.have = make([]bool, n)
		l.asked = append(l.asked, make([]time.Time, n)...)[:n]
	}
	i, last := int(m.Index), len(l.have)-1
	if int(m.Last) != last || i > last || i < last && len(m.Bytes) != wire.PartSize {
		return
	}
	at := i * wire.PartSize
	copy(l.bytes[at:], m.Bytes)
	if i == last {
		l.bytes = l.bytes[:at+len(m.Bytes)]
	}
	l.have[i] = true
	if !slices.Contains(l.have, false) {
		delete(p.loads, id)
		if wire.IDOf(l.bytes) == id {
			p.blocks[id] = l.bytes
		}
	}
	p.pull()
}

// pull asks for parts of the newest book, at most wire.Window at once, and
// shows it when it is complete.
func (p *Player) pull() {
	if p.root.Gen == 0 || p.unknown {
		return
	}
	missing, keys := p.missing(p.root.Book)
	if len(missing) == 0 && p.shown != (wire.Root{Gen: p.root.Gen, Book: p.root.Book}) {
		p.show()
	}
	if keys != 0 {
		missing = append(missing, keys)
	}
	now := p.clk.Now()
	free := wire.Window
	for _, l := range p.loads {
		for i, at := range l.asked {
			if now.Sub(at) < again && !(l.have != nil && l.have[i]) {
				free--
			}
		}
	}
	for _, id := range missing {
		l := p.loads[id]
		if l == nil {
			p.ref++
			l = &load{ref: p.ref, asked: make([]time.Time, guess)}
			p.loads[id] = l
		}
		for i := 0; i < len(l.asked) && free > 0; i++ {
			first := i
			for i < len(l.asked) && free > 0 && now.Sub(l.asked[i]) >= again && !(l.have != nil && l.have[i]) {
				l.asked[i] = now
				free--
				i++
			}
			if i > first {
				p.send(wire.Want{Ref: l.ref, ID: id, First: byte(first), Count: byte(i - first)})
			}
		}
	}
}

// missing gives the blocks of a book that the player must still get before
// it shows, as far as it knows them, and the key table if it is missing.
func (p *Player) missing(id wire.ID) (ids []wire.ID, keys wire.ID) {
	keys = p.walk(id, func(id wire.ID) {
		if p.blocks[id] == nil && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	})
	if p.blocks[keys] != nil {
		keys = 0
	}
	return ids, keys
}

// walk visits each block of a book that the player can reach, and gives
// the id of the key table.
func (p *Player) walk(id wire.ID, visit func(wire.ID)) (keys wire.ID) {
	see := func(id wire.ID) []byte {
		if id != 0 {
			visit(id)
		}
		return p.blocks[id]
	}
	book, err := wire.ParseBook(see(id))
	if err != nil {
		return 0
	}
	face := func(id wire.ID) {
		if f, err := wire.ParseFace(see(id)); err == nil {
			for _, s := range f.Shapes {
				see(s.Shape)
			}
		}
	}
	for _, id := range book.Pages {
		if pg, err := wire.ParsePage(see(id)); err == nil {
			face(pg.Title)
			for _, i := range pg.Items {
				face(i.Face)
				face(i.Alt)
				face(i.Track)
			}
		}
	}
	return book.Keys
}

func (p *Player) show() {
	name := func(b wire.Book, i int) int {
		if i >= len(b.Pages) {
			return -1
		}
		v, _ := wire.ParsePage(p.blocks[b.Pages[i]])
		return int(v.Name)
	}
	old, _ := wire.ParseBook(p.blocks[p.shown.Book])
	b, _ := wire.ParseBook(p.blocks[p.root.Book])
	at := int(b.Open)
	if p.shown.Gen != 0 && b.Turn == p.turn {
		for i := range b.Pages {
			if name(b, i) == name(old, p.page) {
				at = i
			}
		}
	}
	p.shown, p.turn, p.page = wire.Root{Gen: p.root.Gen, Book: p.root.Book}, b.Turn, at
	p.history = append(p.history, p.root.Book)
	kept := map[wire.ID][]byte{}
	keep := func(id wire.ID) {
		if b := p.blocks[id]; b != nil {
			kept[id] = b
		}
	}
	keep(p.walk(p.root.Book, keep))
	p.blocks = kept
	p.hello()
}
