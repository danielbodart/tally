// Package harmonyrftest is a model of the RF dongle, of the air, and of
// the radio of a Harmony remote. It comes from the sources of Harmony-NG
// (docs/harmony-remote.md, "The radio") and not from a measurement. Where
// the sources say nothing, a field of Air holds the guess.
//
// It uses the time of the system, so tests run it in testing/synctest.
package harmonyrftest

import (
	"io"
	"math/rand/v2"
	"sync"
	"time"
)

// Air is what happens between the two radios.
type Air struct {
	// Loss is the part of the packets that gets lost, 0 to 1. A frame and
	// its acknowledgement are one packet each.
	Loss float64
	// Retries is how often the radio of the remote sends a frame again
	// that gets no acknowledgement. The sources do not tell the number.
	Retries int
	// Repeat is the part of the frames that comes twice, after the radios.
	Repeat float64
	// Exchange is the time for a frame and its acknowledgement, and in the
	// transfer mode also the time from one question to the next one.
	Exchange time.Duration
	// Relink is the most time to find each other after a silence. The
	// dongle tries 24 channels for 40 ms each; what the remote does is not
	// in the sources.
	Relink time.Duration
	Seed   uint64
}

// Usual is the air for a remote like the Ultimate.
func Usual() Air {
	return Air{Exchange: 4 * time.Millisecond, Relink: 24 * 40 * time.Millisecond, Seed: 1}
}

const (
	retransmit = 1212 * time.Microsecond
	silence    = 1500 * time.Millisecond // then the dongle looks for the remote
	usbReport  = time.Millisecond        // one report in each direction
	usbQueue   = 16
	dongleRoom = 31 // frames for each slot
	ringSize   = 1024
	writeRoom  = 4
	pairing    = 1500 * time.Millisecond

	normal   = 0x20
	transfer = 0x30
)

// Address is the address of the dongle as a Hub, and Serial the one of the
// remote.
var (
	Address = [4]byte{0xd4, 0x11, 0x22, 0x33}
	Serial  = [4]byte{0x0a, 0x0b, 0x0c, 0x0d}
)

// Radio is the dongle, the air and the radio of one remote.
type Radio struct {
	mu   sync.Mutex
	cond *sync.Cond
	air  Air
	rng  *rand.Rand

	dongle, remote *End

	// The dongle.
	taken   [7]bool // the slots
	names   [7]string
	queue   [][]byte // to the remote
	heard   time.Time
	opened  time.Time // the end of the time to pair
	linkUp  bool
	version byte

	// The radio of the remote.
	slot    byte    // 0 is not paired
	hub     [4]byte // the Hub that it knows
	mode    byte
	uplink  [][]byte
	pairs   bool // it looks for a Hub
	unlock  bool
	stopped bool
	ended   chan struct{} // run is over
	counts  Counts
}

// Counts is what went over the air.
type Counts struct {
	Exchanges, Lost, Up, Down int
	Transfer                  int // the exchanges that the radio did by itself
}

// New starts the model. With paired, the dongle has the remote in slot 1.
func New(a Air, paired bool) *Radio {
	r := &Radio{air: a, rng: rand.New(rand.NewPCG(a.Seed, 7)), mode: normal, version: 0x27, ended: make(chan struct{})}
	r.cond = sync.NewCond(&r.mu)
	if paired {
		r.taken[1], r.names[1], r.slot, r.hub = true, "Juniper", 1, Address
	}
	go r.run()
	return r
}

// Stop ends the model and its ends.
func (r *Radio) Stop() {
	r.mu.Lock()
	r.stopped = true
	ends := []*End{r.dongle, r.remote}
	r.cond.Broadcast()
	r.mu.Unlock()
	for _, e := range ends {
		if e != nil {
			_ = e.Close()
		}
	}
	<-r.ended
}

// SetAir changes the air.
func (r *Radio) SetAir(a Air) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.air = a
}

// Counts gives the counts.
func (r *Radio) Counts() Counts {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counts
}

// PairWithHub gives the remote the pairing of another Hub.
func (r *Radio) PairWithHub(hub [4]byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.slot, r.hub = 1, hub
}

// SetVersion changes the version that the dongle tells.
func (r *Radio) SetVersion(v byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.version = v
}

// End is one end of the model: the reports of the dongle, or the frames of
// /dev/rfspi.
type End struct {
	out  chan []byte
	done chan struct{}
	once sync.Once
	take func([]byte)
	pace time.Duration
}

// Dongle puts the dongle in the USB port. It takes the place of the last one.
func (r *Radio) Dongle() *End {
	e := &End{out: make(chan []byte, usbQueue), done: make(chan struct{}), take: r.report, pace: usbReport}
	r.mu.Lock()
	r.dongle = e
	r.mu.Unlock()
	return e
}

// Remote opens the device of the remote. It takes the place of the last one.
func (r *Radio) Remote() *End {
	e := &End{out: make(chan []byte, ringSize), done: make(chan struct{}), take: r.write}
	r.mu.Lock()
	r.remote, r.mode, r.uplink = e, normal, nil
	r.mu.Unlock()
	return e
}

// Read gives the next report or frame.
func (e *End) Read() ([]byte, error) {
	time.Sleep(e.pace)
	select {
	case b := <-e.out:
		return b, nil
	case <-e.done:
		return nil, io.EOF
	}
}

// Write takes a report or a frame.
func (e *End) Write(b []byte) error {
	select {
	case <-e.done:
		return io.ErrClosedPipe
	default:
	}
	time.Sleep(e.pace)
	e.take(append([]byte(nil), b...))
	return nil
}

// Close pulls the end out.
func (e *End) Close() error {
	e.once.Do(func() { close(e.done) })
	return nil
}

func (e *End) give(b []byte, size int) {
	if e == nil {
		return
	}
	select {
	case e.out <- append(b, make([]byte, size-len(b))...):
	default: // no room
	}
}

// report is a report of the PC.
func (r *Radio) report(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	short := func(b ...byte) { r.dongle.give(b, 7) }
	switch {
	case b[0] == 0x12 && len(b) == 30:
		if b[1] < 1 || b[1] > 6 {
			short(0x10, b[1], 0x8f, 0x12, 0, 3)
		} else if b[1] != r.slot {
			return // the queue of nobody
		} else if len(r.queue) == dongleRoom {
			short(0x10, b[1], 0x8f, 0x12, b[3], 5)
		} else {
			r.queue = append(r.queue, b[2:])
		}
	case b[0] != 0x10 || len(b) != 7:
	case b[2] == 0x80 && b[3] == 0:
		short(0x10, 0xff, 0x80)
	case b[2] == 0x81 && b[3] == 0xf1:
		short(0x10, 0xff, 0x81, 0xf1, 1, r.version)
	case b[2] == 0x83 && b[3] == 0xb5:
		a := []byte{0x11, 0xff, 0x83, 0xb5, b[4]}
		if n := b[4]&15 + 1; b[4] == 3 {
			a = append(a, Address[:]...)
		} else if b[4] >= 0x20 && b[4] < 0x50 && n <= 6 {
			if r.taken[n] {
				switch b[4] >> 4 {
				case 2:
					a = append(a, 0x1e+n, 0x28, 0x40, 0x21)
				case 3:
					a = append(a, Serial[:]...)
				case 4:
					a = append(append(a, byte(len(r.names[n]))), r.names[n]...)
				}
			}
		} else {
			short(0x10, 0xff, 0x8f, 0x83, 0xb5, 3)
			return
		}
		r.dongle.give(a, 20)
	case b[2] == 0x80 && b[3] == 0xb2 && b[4] == 1:
		short(0x10, 1, 0x4a, 1)
		end := time.Now().Add(time.Duration(b[6]) * time.Second)
		r.opened = end
		time.AfterFunc(time.Until(end), func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.opened == end {
				r.opened = time.Time{}
				short(0x10, 0xff, 0x4a)
			}
		})
		r.meet()
	case b[2] == 0x80 && b[3] == 0xb2 && b[4] == 2:
		if !r.opened.IsZero() {
			r.opened = time.Time{}
			short(0x10, 0xff, 0x4a)
		}
	case b[2] == 0x80 && b[3] == 0xb2 && b[4] == 3 && b[5] >= 1 && b[5] <= 6:
		r.taken[b[5]] = false
	default:
		short(0x10, 0xff, 0x8f, b[2], b[3], 2)
	}
}

// meet pairs, when both sides look for each other.
func (r *Radio) meet() {
	if !r.pairs || r.opened.IsZero() {
		return
	}
	time.AfterFunc(pairing, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.pairs || r.opened.IsZero() {
			return
		}
		for n := byte(1); n <= 6; n++ {
			if r.taken[n] {
				continue
			}
			r.taken[n], r.names[n], r.slot, r.hub = true, "Juniper", n, Address
			r.pairs, r.opened, r.queue = false, time.Time{}, nil
			r.dongle.give([]byte{0x10, n, 0x4a}, 7)
			r.dongle.give([]byte{0x10, n, 0x41, 4, 0x87, 0x21, 0x40}, 7)
			r.dongle.give([]byte{0x10, 0xff, 0x4a}, 7)
			r.remote.give([]byte{0x10, 1, 0x4a}, 7)
			return
		}
	})
}

// write is a frame that the program on the remote writes. It waits for
// room, as the driver does.
func (r *Radio) write(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case len(b) == 32 && b[0] == 0x20 && b[2] == 0x12:
		for len(r.uplink) >= writeRoom && !r.stopped {
			r.cond.Wait()
		}
		r.uplink = append(r.uplink, b)
	case len(b) == 7 && b[0] == 0x20:
		r.mode = b[1]
	case len(b) == 7 && b[0] == 0x10 && b[2] == 0x83 && b[3] == 0xb5:
		a := []byte{0x11, 0xff, 0x83, 0xb5, b[4], 0, 0, 0, 0, 0, 0, 0}
		if b[4] == 0x20 && r.slot != 0 {
			a[5] = 0x1f
			a = append(a, r.hub[:]...)
		} else if b[4] == 3 {
			copy(a[5:], Serial[:])
		} else { // what the chip of a Harmony Ultimate One gives for a row that is empty
			r.remote.give([]byte{0x10, 0xff, 0x8f, 0x83, 0xb5, 3}, 7)
			break
		}
		r.remote.give(a, 20)
	case len(b) == 7 && b[0] == 0x10 && b[2] == 0x80 && b[3] == 0xd0:
		r.unlock = b[4] == 1
		r.remote.give([]byte{0x10, 0xff, 0x80, 0xd0, b[4]}, 7)
	case len(b) == 20 && b[2] == 0x82 && b[3] == 0xb5 && b[4] == 0x20 && r.unlock:
		r.slot, r.hub = 0, [4]byte{}
	case len(b) == 7 && b[0] == 0x10 && b[2] == 0x80 && b[3] == 0xb2 && b[4] == 1:
		if r.slot != 0 {
			r.remote.give([]byte{0x10, 0xff, 0x8f, 0x80, 0xb2, 4}, 7)
		} else if !r.pairs {
			r.pairs = true
			r.meet()
		}
	case len(b) == 7 && b[0] == 0x10 && b[2] == 0x80 && b[3] == 0xb2 && b[4] == 2:
		r.pairs = false
	}
	r.cond.Broadcast()
}

// run does one exchange after the other.
func (r *Radio) run() {
	defer close(r.ended)
	r.mu.Lock()
	defer r.mu.Unlock()
	next := time.Now()
	for {
		for !r.stopped && len(r.uplink) == 0 && r.mode != transfer {
			r.cond.Wait()
		}
		if r.stopped {
			return
		}
		if now := time.Now(); next.Before(now.Add(-r.air.Exchange)) {
			next = now // it had nothing to do
		}
		next = next.Add(r.air.Exchange)
		r.exchange()
		r.sleep(time.Until(next))
	}
}

func (r *Radio) sleep(d time.Duration) {
	r.mu.Unlock()
	time.Sleep(d)
	r.mu.Lock()
}

// exchange sends a frame, or only asks, and takes one frame of the dongle
// in the acknowledgement. This is the only way to the remote.
func (r *Radio) exchange() {
	var f []byte
	if len(r.uplink) > 0 {
		f, r.uplink = r.uplink[0], r.uplink[1:]
		r.cond.Broadcast()
		r.counts.Up++
	} else {
		r.counts.Transfer++
	}
	r.counts.Exchanges++
	near := r.slot != 0 && r.taken[r.slot] && r.hub == Address && r.dongle != nil
	if near && r.air.Relink > 0 && time.Since(r.heard) > silence {
		r.sleep(time.Duration(r.rng.Int64N(int64(r.air.Relink))))
	}
	var down []byte
	took, arrived := false, false
	for try := 0; near && try <= r.air.Retries && !arrived; try++ {
		if try > 0 {
			r.sleep(retransmit)
		}
		if r.lost() {
			continue
		}
		r.heard = time.Now()
		if !took { // later ones are copies: the same acknowledgement again
			took = true
			down = r.arrive(f)
		}
		arrived = !r.lost()
	}
	if arrived && down != nil {
		r.counts.Down++
		in := append([]byte{0x20, r.slot, 0x13, 0x48}, down...)
		r.twice(func() { r.remote.give(in, 32) })
	}
	if f != nil || arrived != r.linkUp {
		status := byte(1)
		if arrived {
			status = 0
		}
		r.remote.give([]byte{0x20, r.slot, 0x42, status}, 32)
	}
	r.linkUp = arrived
}

// arrive is a frame that the dongle gets for the first time.
func (r *Radio) arrive(f []byte) (down []byte) {
	if len(r.queue) > 0 {
		down, r.queue = r.queue[0], r.queue[1:]
	}
	if f != nil {
		in := append([]byte{0x12, r.slot}, f[4:]...)
		r.twice(func() { r.dongle.give(in, 30) })
	}
	if down != nil {
		r.dongle.give([]byte{0x20, r.slot, 0x42, 0, 1}, 32)
	}
	return down
}

func (r *Radio) lost() bool {
	if r.rng.Float64() < r.air.Loss {
		r.counts.Lost++
		return true
	}
	return false
}

func (r *Radio) twice(give func()) {
	give()
	if r.rng.Float64() < r.air.Repeat {
		give()
	}
}
