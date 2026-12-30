// Package harmonyrf talks to the RF dongle of Harmony-NG: an nRF52840
// Dongle that acts as the radio of a Logitech Harmony Hub, for a remote
// such as the Harmony Ultimate One. The dongle is a USB HID device: one
// report for each command and each frame. docs/harmony-remote.md ("The
// radio") gives the facts and their sources. Nothing here was measured
// with a real dongle yet.
//
// The dongle cannot start to talk to a remote. It keeps the frames for a
// remote in a queue, and one goes out in the acknowledgement of each frame
// that the remote sends. So a frame that waits too long is dropped here.
package harmonyrf

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
)

// The USB IDs of the dongle. The firmware calls them a placeholder, so a
// later firmware can have other ones.
const (
	VendorID  = 0xcafe
	ProductID = 0x4012
)

const (
	// Slots is how many remotes the dongle can keep, as slots 1 to Slots.
	Slots = 6
	// FrameSize is the size of a frame: the header, the type, the flags
	// and 25 bytes in the words of Logitech.
	FrameSize = 28

	// radioVersion is what every firmware of the dongle says it is.
	radioVersion = 0x27
	// window is how many frames wait in the dongle at most. It has room
	// for 31, but it cannot forget one.
	window = 8
	// queued is how many frames wait here for each slot.
	queued = 64
	// stale is how long a frame waits here at most.
	stale = 500 * time.Millisecond
	// answerIn is the time for an answer of the dongle.
	answerIn = time.Second
	// received is how many frames wait for Frames. A later one gets lost.
	received = 256
)

// The report ids. Each one has its own size.
const (
	reportShort = 0x10 // 7 bytes
	reportLong  = 0x11 // 20 bytes
	reportFrame = 0x12 // 30 bytes: id, slot, frame
	reportRadio = 0x20 // 32 bytes
)

// The sub ids, as in HID++.
const (
	subLink    = 0x41
	subSent    = 0x42
	subPairing = 0x4a
	subWrite   = 0x80
	subRead    = 0x81
	subTable   = 0x83
	subError   = 0x8f
	regInit    = 0x00
	regPairing = 0xb2
	regTable   = 0xb5
	regVersion = 0xf1
	errFull    = 0x05
)

var (
	// ErrNotFound tells that no dongle is in a USB port.
	ErrNotFound = errors.New("harmonyrf: no dongle")
	// ErrBusy tells that another program uses the dongle.
	ErrBusy = errors.New("harmonyrf: another program uses the dongle")
	// ErrNoAnswer tells that the dongle did not answer a command.
	ErrNoAnswer = errors.New("harmonyrf: the dongle does not answer")
	// ErrFull tells that too many frames wait for the remote.
	ErrFull = errors.New("harmonyrf: too many frames wait")
	// ErrNotPaired tells that no remote paired in the given time.
	ErrNotPaired = errors.New("harmonyrf: no remote paired")
	errClosed    = errors.New("harmonyrf: closed")
)

// Port takes and gives whole reports, with the report id first.
type Port interface {
	Read() ([]byte, error)
	Write(report []byte) error
	Close() error // a blocked Read returns
}

// Frame is a frame of the remote in a slot.
type Frame struct {
	Slot byte
	Data [FrameSize]byte
}

// Remote is a remote that the dongle keeps.
type Remote struct {
	Slot    byte
	Address [4]byte
	Name    string
}

// Stats counts what went through a Dongle.
type Stats struct {
	Received int // frames of the remotes
	Lost     int // frames of the remotes that nobody took
	Sent     int // frames that went to the dongle
	Fetched  int // frames that a remote took
	Stale    int // frames that waited too long
	Full     int // frames that the dongle or this package had no room for
}

// Dongle is an open dongle. It ends when its port fails.
type Dongle struct {
	port    Port
	clk     clock.Clock
	frames  chan Frame
	answers chan []byte
	done    chan struct{}
	running sync.WaitGroup

	ask sync.Mutex // one command at a time

	mu    sync.Mutex
	wake  *sync.Cond // there is work for write
	urged [][]byte   // commands
	slots [Slots + 1]slot
	stats Stats
	err   error
}

// slot has the frames to one remote.
type slot struct {
	waiting []waiting
	inside  int // the frames in the dongle
	heard   int // the frames of the remote since the dongle last told what it sent
}

type waiting struct {
	report []byte
	at     time.Time
}

// Start starts a dongle and checks that it answers as one. It takes the port.
func Start(p Port, clk clock.Clock) (*Dongle, error) {
	d := &Dongle{port: p, clk: clk, frames: make(chan Frame, received), answers: make(chan []byte, 16), done: make(chan struct{})}
	d.wake = sync.NewCond(&d.mu)
	d.running.Go(d.read)
	d.running.Go(d.write)
	if _, err := d.command([]byte{reportShort, 0xff, subWrite, regInit, 0, 1, 0}, 4); err != nil {
		d.Close()
		return nil, err
	}
	v, err := d.command([]byte{reportShort, 0xff, subRead, regVersion, 1, 0, 0}, 5)
	if err != nil {
		d.Close()
		return nil, err
	}
	if v[5] != radioVersion {
		d.Close()
		return nil, fmt.Errorf("harmonyrf: the radio has version %d, not %d: it can be another device", v[5], radioVersion)
	}
	return d, nil
}

// Frames gives the frames of the remotes. It closes when the dongle ends.
func (d *Dongle) Frames() <-chan Frame { return d.frames }

// Err tells why the dongle ended, or nil.
func (d *Dongle) Err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == errClosed {
		return nil
	}
	return d.err
}

// Stats gives the counts since Start.
func (d *Dongle) Stats() Stats {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stats
}

// Close ends the dongle.
func (d *Dongle) Close() error {
	d.end(errClosed)
	d.running.Wait()
	return nil
}

func (d *Dongle) end(err error) {
	d.mu.Lock()
	first := d.err == nil
	if first {
		d.err = err
		close(d.done)
		d.wake.Broadcast()
	}
	d.mu.Unlock()
	if first {
		_ = d.port.Close()
	}
}

// Send queues a frame for the remote of a slot. It does not wait. The
// frame gets lost if the remote sends nothing for a time.
func (d *Dongle) Send(to byte, frame [FrameSize]byte) error {
	if to < 1 || to > Slots {
		return fmt.Errorf("harmonyrf: no slot %d", to)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	s := &d.slots[to]
	if len(s.waiting) >= queued && d.fresh(s) == 0 {
		// All are new: the last one is what the remote can ask for again.
		d.stats.Full++
		return ErrFull
	}
	s.waiting = append(s.waiting, waiting{append([]byte{reportFrame, to}, frame[:]...), d.clk.Now()})
	d.wake.Signal()
	return nil
}

// Forget drops the frames for a slot that are not in the dongle yet.
func (d *Dongle) Forget(slot byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if slot >= 1 && slot <= Slots {
		d.slots[slot].waiting = nil
	}
}

// fresh drops the frames of a slot that wait too long, and tells how many.
// Call it with mu held.
func (d *Dongle) fresh(s *slot) int {
	n, now := 0, d.clk.Now()
	for n < len(s.waiting) && now.Sub(s.waiting[n].at) > stale {
		n++
	}
	s.waiting = s.waiting[n:]
	d.stats.Stale += n
	return n
}

// next takes the next report to write. Call it with mu held.
func (d *Dongle) next() []byte {
	if len(d.urged) > 0 {
		r := d.urged[0]
		d.urged = d.urged[1:]
		return r
	}
	for i := range d.slots {
		s := &d.slots[i]
		d.fresh(s)
		if len(s.waiting) > 0 && s.inside < window {
			r := s.waiting[0].report
			s.waiting = s.waiting[1:]
			s.inside++
			d.stats.Sent++
			return r
		}
	}
	return nil
}

func (d *Dongle) write() {
	for {
		d.mu.Lock()
		var r []byte
		for d.err == nil {
			if r = d.next(); r != nil {
				break
			}
			d.wake.Wait()
		}
		ended := d.err != nil
		d.mu.Unlock()
		if ended {
			return
		}
		if err := d.port.Write(r); err != nil {
			d.end(err)
			return
		}
	}
}

func (d *Dongle) read() {
	defer close(d.frames)
	for {
		r, err := d.port.Read()
		if err != nil {
			d.end(err)
			return
		}
		if len(r) >= 5 {
			d.take(r)
		}
	}
}

func (d *Dongle) take(r []byte) {
	at := r[1]
	known := at >= 1 && at <= Slots
	switch {
	case r[0] == reportFrame && known && len(r) >= 2+FrameSize:
		f := Frame{Slot: at, Data: [FrameSize]byte(r[2:])}
		d.mu.Lock()
		d.stats.Received++
		s := &d.slots[at]
		s.heard++
		if s.heard > s.inside {
			// Each of those took a frame, so a report of the dongle got lost.
			s.inside, s.heard = 0, 0
			d.wake.Signal()
		}
		d.mu.Unlock()
		select {
		case d.frames <- f:
		default:
			d.mu.Lock()
			d.stats.Lost++
			d.mu.Unlock()
		}
	case r[0] == reportRadio && r[2] == subSent && known:
		d.mu.Lock()
		s := &d.slots[at]
		d.stats.Fetched += int(r[4])
		s.inside, s.heard = max(0, s.inside-int(r[4])), 0
		d.wake.Signal()
		d.mu.Unlock()
	case r[0] == reportShort && len(r) >= 6 && r[2] == subError && r[3] == reportFrame:
		if r[5] == errFull && known {
			d.mu.Lock()
			d.stats.Full++
			d.slots[at].inside = window
			d.mu.Unlock()
		}
	case r[0] == reportShort || r[0] == reportLong:
		select {
		case d.answers <- r:
		default: // nobody asked
		}
	}
}

// urge writes a report before all frames.
func (d *Dongle) urge(r []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.urged = append(d.urged, r)
	d.wake.Signal()
}

// answer waits for the first report that ok takes.
func (d *Dongle) answer(in time.Duration, ok func(r []byte) bool) ([]byte, error) {
	late := make(chan struct{})
	defer d.clk.AfterFunc(in, func() { close(late) }).Stop()
	for {
		select {
		case r := <-d.answers:
			if ok(r) {
				return r, nil
			}
		case <-late:
			return nil, ErrNoAnswer
		case <-d.done:
			if err := d.Err(); err != nil {
				return nil, err
			}
			return nil, errClosed
		}
	}
}

func (d *Dongle) clear() {
	for {
		select {
		case <-d.answers:
		default:
			return
		}
	}
}

// command writes a report and gives its answer: the one with the same
// first bytes.
func (d *Dongle) command(r []byte, same int) ([]byte, error) {
	d.ask.Lock()
	defer d.ask.Unlock()
	d.clear()
	d.urge(r)
	a, err := d.answer(answerIn, func(a []byte) bool {
		return a[2] == subError && a[3] == r[2] && a[4] == r[3] || bytes.Equal(a[1:same], r[1:same])
	})
	if err == nil && a[2] == subError {
		return nil, fmt.Errorf("harmonyrf: the dongle refuses % x with error %d", r, a[5])
	}
	return a, err
}

func (d *Dongle) table(row byte) ([]byte, error) {
	r, err := d.command([]byte{reportShort, 0xff, subTable, regTable, row, 0, 0}, 5)
	if err == nil && len(r) < 20 {
		err = fmt.Errorf("harmonyrf: a short answer for row %02x of the table", row)
	}
	return r, err
}

// Address gives the address that the dongle has as a Hub.
func (d *Dongle) Address() (a [4]byte, err error) {
	r, err := d.table(0x03)
	if err == nil {
		a = [4]byte(r[5:])
	}
	return a, err
}

// Remotes gives the remotes that the dongle keeps.
func (d *Dongle) Remotes() ([]Remote, error) {
	var out []Remote
	for i := range byte(Slots) {
		r, err := d.table(0x20 + i)
		if err != nil {
			return nil, err
		}
		if r[7] == 0 && r[8] == 0 {
			continue
		}
		m := Remote{Slot: i + 1}
		if r, err = d.table(0x30 + i); err != nil {
			return nil, err
		}
		m.Address = [4]byte(r[5:])
		if r, err = d.table(0x40 + i); err != nil {
			return nil, err
		}
		m.Name = string(r[6 : 6+min(int(r[5]), 14)])
		out = append(out, m)
	}
	return out, nil
}

// Pair waits for a remote that pairs, and gives its slot. The remote must
// start its own side at the same time. The dongle uses the first free slot.
func (d *Dongle) Pair(in time.Duration) (slot byte, err error) {
	d.ask.Lock()
	defer d.ask.Unlock()
	d.clear()
	seconds := byte(min(max(in/time.Second, 1), 255))
	d.urge([]byte{reportShort, 0xff, subWrite, regPairing, 1, 0, seconds})
	r, err := d.answer(in+2*time.Second, func(r []byte) bool {
		// 10 <slot> 4a 00 00 is the end of a pairing. 10 01 4a 01 is its
		// start, and 10 ff 4a 00 its end with no remote.
		return r[0] == reportShort && r[2] == subPairing && r[3] == 0
	})
	switch {
	case errors.Is(err, ErrNoAnswer), err == nil && r[1] == 0xff:
		return 0, ErrNotPaired
	case err != nil:
		return 0, err
	}
	return r[1], nil
}

// StopPairing ends the time in which a remote can pair.
func (d *Dongle) StopPairing() {
	d.urge([]byte{reportShort, 0xff, subWrite, regPairing, 2, 0, 0})
}

// Unpair forgets the remote of a slot. The remote does not get to know it.
func (d *Dongle) Unpair(slot byte) error {
	if slot < 1 || slot > Slots {
		return fmt.Errorf("harmonyrf: no slot %d", slot)
	}
	d.urge([]byte{reportShort, 0xff, subWrite, regPairing, 3, slot, 0})
	r, err := d.table(0x20 + slot - 1) // the dongle does not answer the command itself
	if err == nil && (r[7] != 0 || r[8] != 0) {
		err = fmt.Errorf("harmonyrf: the dongle still has the remote of slot %d", slot)
	}
	return err
}
