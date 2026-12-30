package playertest

import (
	"math/rand/v2"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
)

// Faults are what a Net does to the frames.
type Faults struct {
	Loss, Repeat float64 // the part of the frames, 0 to 1
	// Delay is the least time on the way. Jitter is the most time more. A
	// Jitter changes the order of the frames.
	Delay, Jitter time.Duration
}

// Net joins two carriers and has faults. The same seed gives the same
// faults. The frames move only when the fake clock moves.
type Net struct {
	clk *clock.Fake

	mu     sync.Mutex
	rng    *rand.Rand
	faults Faults
	ends   [2]*End
	// bytes counts the bytes of the frames to each side, with the lost ones.
	bytes [2]int
}

// NewNet makes a net with no carrier.
func NewNet(clk *clock.Fake, seed uint64, f Faults) *Net {
	return &Net{clk: clk, rng: rand.New(rand.NewPCG(seed, seed)), faults: f}
}

// Tally makes the carrier of tally. It takes the place of the last one.
func (n *Net) Tally() *End { return n.open(0) }

// Player makes the carrier of the player. It takes the place of the last one.
func (n *Net) Player() *End { return n.open(1) }

func (n *Net) open(side int) *End {
	e := &End{net: n, side: side, frames: make(chan []byte), done: make(chan struct{})}
	n.mu.Lock()
	n.ends[side] = e
	n.mu.Unlock()
	return e
}

// SetFaults changes the faults of the next frames.
func (n *Net) SetFaults(f Faults) {
	n.mu.Lock()
	n.faults = f
	n.mu.Unlock()
}

// ToPlayer gives the bytes that tally sent since the last call.
func (n *Net) ToPlayer() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.bytes[1]
	n.bytes[1] = 0
	return b
}

// End is one end of a Net: a link.Carrier. Something must read Receive
// until Close, because the fake clock waits for it.
type End struct {
	net    *Net
	side   int
	frames chan []byte
	done   chan struct{}
	once   sync.Once
}

// Send starts a frame on its way.
func (e *End) Send(frame []byte) error {
	n, to := e.net, 1-e.side
	n.mu.Lock()
	defer n.mu.Unlock()
	n.bytes[to] += len(frame)
	if n.rng.Float64() < n.faults.Loss {
		return nil
	}
	times := 1
	if n.rng.Float64() < n.faults.Repeat {
		times = 2
	}
	frame = append([]byte(nil), frame...)
	for range times {
		d := n.faults.Delay
		if n.faults.Jitter > 0 {
			d += time.Duration(n.rng.Int64N(int64(n.faults.Jitter)))
		}
		n.clk.AfterFunc(d, func() { n.arrive(to, frame) })
	}
	return nil
}

// arrive gives a frame to a side and waits until it is done with it. The
// side takes the empty frame only after that.
func (n *Net) arrive(side int, frame []byte) {
	n.mu.Lock()
	e := n.ends[side]
	n.mu.Unlock()
	if e == nil {
		return
	}
	for _, f := range [][]byte{frame, nil} {
		select {
		case e.frames <- f:
		case <-e.done:
			return
		}
	}
}

// Receive gives the frames that arrive.
func (e *End) Receive() <-chan []byte { return e.frames }

// Close ends the carrier. Frames to it get lost.
func (e *End) Close() error {
	e.once.Do(func() { close(e.done) })
	return nil
}
