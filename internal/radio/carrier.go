package radio

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/harmonyrf"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
)

const (
	// again is the time between two tries to open the dongle or the cable.
	again = 2 * time.Second
	// cableFor is how long the cable stays the first choice after its last
	// frame. The remote uses the same time (remote/src/radio.zig).
	cableFor = 2500 * time.Millisecond
	// queued is how many frames wait for Receive. A frame after that gets lost.
	queued = 256
)

// ErrNoRemote tells that no remote spoke yet, or that no dongle is there.
var ErrNoRemote = errors.New("radio: no remote yet")

// base has what both carriers need.
type base struct {
	frames  chan secure.Frame
	stop    context.CancelFunc
	running sync.WaitGroup
}

func (b *base) start(run func(ctx context.Context)) {
	b.frames = make(chan secure.Frame, queued)
	ctx, stop := context.WithCancel(context.Background())
	b.stop = stop
	b.running.Go(func() {
		defer close(b.frames)
		run(ctx)
	})
}

// Receive gives the frames of the remote.
func (b *base) Receive() <-chan secure.Frame { return b.frames }

// Close ends the carrier.
func (b *base) Close() error {
	b.stop()
	b.running.Wait()
	return nil
}

func (b *base) give(frame secure.Frame) {
	select {
	case b.frames <- frame:
	default:
	}
}

// Carrier is a secure.Below over a dongle. It answers to the slot of the
// newest frame, and does not read the frames. When the dongle goes, it waits for the next one.
type Carrier struct {
	base
	clk clock.Clock
	log func(string)

	mu     sync.Mutex
	dongle *harmonyrf.Dongle // nil while none is there
	slot   byte              // 0 while no remote spoke
}

// Opener opens the port of the dongle.
type Opener func() (harmonyrf.Port, error)

// Listen makes a carrier. It opens the dongle in the background.
func Listen(open Opener, clk clock.Clock, log func(string)) *Carrier {
	c := &Carrier{clk: clk, log: log}
	c.start(func(ctx context.Context) { c.run(ctx, open) })
	return c
}

// Dongle makes a carrier over the dongle at a device node, or with "auto"
// over the first one.
func Dongle(node string, clk clock.Clock, log func(string)) secure.Below {
	return Listen(func() (harmonyrf.Port, error) { return harmonyrf.Open(portOf(node)) }, clk, log)
}

func portOf(node string) string {
	if node == "auto" {
		return ""
	}
	return node
}

// Send sends a frame to the remote. The remote gets it when it speaks.
func (c *Carrier) Send(frame []byte) error {
	c.mu.Lock()
	d, slot := c.dongle, c.slot
	c.mu.Unlock()
	if d == nil || slot == 0 {
		return ErrNoRemote
	}
	return sendTo(d, slot, frame)
}

// MaxAge gives the limit of a radio.
func (c *Carrier) MaxAge() time.Duration { return link.RadioMaxAge }

func sendTo(d *harmonyrf.Dongle, slot byte, frame []byte) error {
	f, err := pack(frame, false)
	if err != nil {
		return err
	}
	return d.Send(slot, f)
}

func (c *Carrier) run(ctx context.Context, open Opener) {
	last := ""
	for ctx.Err() == nil {
		err := c.play(ctx, open)
		if ctx.Err() != nil {
			return
		}
		if s := err.Error(); s != last {
			last = s
			c.log("the radio does not work: " + s + "; trying again")
		}
		clock.Sleep(ctx, c.clk, again)
	}
}

// play uses a dongle until it goes.
func (c *Carrier) play(ctx context.Context, open Opener) error {
	p, err := open()
	if err != nil {
		return err
	}
	d, err := harmonyrf.Start(p, c.clk)
	if err != nil {
		return err
	}
	defer d.Close()
	defer context.AfterFunc(ctx, func() { d.Close() })()
	remotes, err := d.Remotes()
	if err != nil {
		return err
	}
	if len(remotes) == 0 {
		c.log("the radio is ready, but it has no remote: run `tally radio`")
	} else {
		c.log("the radio is ready")
	}
	c.use(d, 0)
	defer c.use(nil, 0)
	for f := range d.Frames() {
		if frame, tool := unpack(f.Data); len(frame) > 0 && !tool {
			c.use(d, f.Slot)
			// No Cable: a radio never gives a key.
			c.give(secure.Frame{Bytes: frame, Reply: func(b []byte) error { return sendTo(d, f.Slot, b) }})
		}
	}
	if err := d.Err(); err != nil {
		return err
	}
	return errors.New("the dongle went away")
}

func (c *Carrier) use(d *harmonyrf.Dongle, slot byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dongle, c.slot = d, slot
}

// Both is a secure.Below over the cable and the radio. The cable is the
// first choice: tally answers only there while the newest frame came there.
// Each frame keeps its own way, so only the cable can give a key.
type Both struct {
	base
	clk   clock.Clock
	radio secure.Below

	mu    sync.Mutex
	cable secure.Below // nil while it does not listen
	heard time.Time    // the last frame of the cable
	air   bool         // a frame of the radio came after it
}

// NewBoth joins a cable that open opens, now or later, and a radio.
func NewBoth(open func() (secure.Below, error), radio secure.Below, clk clock.Clock) *Both {
	b := &Both{clk: clk, radio: radio}
	b.start(func(ctx context.Context) {
		defer radio.Close()
		var cable sync.WaitGroup
		defer cable.Wait()
		cable.Go(func() {
			for ctx.Err() == nil {
				if c, err := open(); err == nil {
					b.use(c)
					b.play(ctx, c, func() { b.heard, b.air = clk.Now(), false })
					b.use(nil)
					_ = c.Close()
				}
				clock.Sleep(ctx, clk, again)
			}
		})
		b.play(ctx, radio, func() { b.air = true })
		<-ctx.Done()
	})
	return b
}

func (b *Both) use(cable secure.Below) {
	b.mu.Lock()
	b.cable = cable
	b.mu.Unlock()
}

// play takes the frames of one way until it ends.
func (b *Both) play(ctx context.Context, c secure.Below, came func()) {
	for {
		select {
		case f, ok := <-c.Receive():
			if !ok {
				return
			}
			if f.Bytes == nil {
				continue
			}
			b.mu.Lock()
			came()
			b.mu.Unlock()
			b.give(f)
		case <-ctx.Done():
			return
		}
	}
}

// Send sends a frame over the cable, and over the radio if it is not sure
// that the cable still works. The remote takes a frame only once.
func (b *Both) Send(frame []byte) error {
	b.mu.Lock()
	c, air := b.cable, b.air
	if b.clk.Now().Sub(b.heard) > cableFor {
		c = nil
	}
	b.mu.Unlock()
	if c == nil {
		return b.radio.Send(frame)
	}
	err := c.Send(frame)
	if air {
		err = b.radio.Send(frame)
	}
	return err
}

// MaxAge gives the limit of a radio: the cable can go at any time, and then
// a key waits until the radios find each other.
func (b *Both) MaxAge() time.Duration { return link.RadioMaxAge }
