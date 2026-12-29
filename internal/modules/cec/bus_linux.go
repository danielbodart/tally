package cec

// The adapter of the module: a Bus over driver/cec, the kernel CEC API.
// It is the only file of the module that imports the driver. It opens
// the adapter, claims a recording logical address with the OSD name of
// the section, becomes a follower, answers the messages to it, and
// turns the messages of the devices into Reports. When the adapter goes
// away, or another program takes it, it tells Down and opens again
// with backoff (the retry package).

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"github.com/danielbodart/tally/clock"
	wire "github.com/danielbodart/tally/driver/cec"
	"github.com/danielbodart/tally/retry"
)

// port is the part of *wire.Adapter that the bus uses.
type port interface {
	Path() string
	Info() (wire.Info, error)
	Claim(osdName string) (wire.LogAddr, error)
	Follow() error
	Transmit(ctx context.Context, m wire.Message) error
	Messages() <-chan wire.Message
	Events() <-chan wire.Event
	Done() <-chan struct{}
	Close() error
}

// Kernel gives the driver of the module: on Linux, the kernel CEC API.
// See kernel_other.go for the other systems.
func Kernel() Options { return Options{Open: openKernel} }

// openKernel opens the bus over the kernel CEC API.
func openKernel(s Setup, log func(string), tell func(Report)) Bus {
	return newBus(s, log, tell, clock.Real(), func(path string) (port, error) {
		a, err := wire.Open(path)
		if err != nil {
			return nil, err
		}
		return a, nil
	}, func() []string {
		l, _ := filepath.Glob("/dev/cec[0-9]*")
		sort.Strings(l)
		return l
	})
}

func newBus(s Setup, log func(string), tell func(Report), clk clock.Clock, open func(string) (port, error),
	list func() []string) *bus {
	if log == nil {
		log = func(string) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &bus{setup: s, log: log, tell: tell, open: open, list: list, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(b.done)
		retry.Loop(ctx, clk, b.run)
	}()
	return b
}

type bus struct {
	setup  Setup
	log    func(string)
	tell   func(Report)
	open   func(string) (port, error)
	list   func() []string
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	// reason is the last reason of Down: it logs once.
	reason string

	mu  sync.Mutex
	cur port
	// lost ends the serve of cur.
	lost chan struct{}
}

// run opens the adapter and serves it until it goes away. It is always
// true: Loop runs it again after the backoff.
func (b *bus) run() bool {
	p, self, pa, err := b.connect()
	if err != nil {
		b.down(err.Error())
		return true
	}
	lost := make(chan struct{})
	b.mu.Lock()
	b.cur, b.lost = p, lost
	b.mu.Unlock()
	b.reason = ""
	b.log("cec: " + p.Path() + ": logical address " + strconv.Itoa(int(self)) + " at " + pa.String())
	b.tell(Report{Kind: Up, Adapter: p.Path(), Self: int(self), Path: pa.String()})
	why := b.serve(p, self, lost)
	b.mu.Lock()
	b.cur = nil
	b.mu.Unlock()
	_ = p.Close()
	if b.ctx.Err() == nil {
		b.down(why)
	}
	return true
}

// down tells Down, and logs a new reason.
func (b *bus) down(why string) {
	if why != b.reason {
		b.reason = why
		b.log("cec: " + why)
	}
	b.tell(Report{Kind: Down, Reason: why})
}

// connect opens the adapter of the setup, claims an address and
// follows.
func (b *bus) connect() (port, wire.LogAddr, wire.PhysAddr, error) {
	p, info, err := b.pick()
	if err != nil {
		return nil, 0, 0, err
	}
	self, err := p.Claim(b.setup.OSDName)
	if err == nil {
		err = p.Follow()
	}
	if err != nil {
		_ = p.Close()
		return nil, 0, 0, errors.New(p.Path() + ": " + err.Error())
	}
	return p, self, info.PhysAddr, nil
}

// pick opens the adapter of the setup. "auto" is the first adapter with
// an HDMI link: a valid physical address.
func (b *bus) pick() (port, wire.Info, error) {
	paths := []string{b.setup.Adapter}
	if b.setup.Adapter == "auto" {
		paths = b.list()
		if len(paths) == 0 {
			return nil, wire.Info{}, errors.New("no CEC adapter (/dev/cec*)")
		}
	}
	var last error
	for _, path := range paths {
		p, err := b.open(path)
		if err != nil {
			last = err
			continue
		}
		info, err := p.Info()
		if err == nil && info.PhysAddr == wire.InvalidPhysAddr {
			err = errors.New(path + " has no HDMI link")
		}
		if err != nil {
			_ = p.Close()
			last = err
			continue
		}
		return p, info, nil
	}
	if b.setup.Adapter == "auto" && len(paths) > 1 {
		return nil, wire.Info{}, errors.New("no CEC adapter with an HDMI link")
	}
	return nil, wire.Info{}, last
}

// serve answers and reports the messages of p until p goes away, the
// bus closes, or lost closes. It gives the reason.
func (b *bus) serve(p port, self wire.LogAddr, lost chan struct{}) string {
	msgs, events := p.Messages(), p.Events()
	for {
		select {
		case <-b.ctx.Done():
			return "closed"
		case <-lost:
			return p.Path() + ": another program took the logical address"
		case m, ok := <-msgs:
			if !ok {
				return p.Path() + " went away"
			}
			if a, ok := wire.Answer(m, self); ok {
				_ = p.Transmit(b.ctx, a)
			}
			if r, ok := reportOf(m); ok {
				b.tell(r)
			}
		case e, ok := <-events:
			if !ok {
				return p.Path() + " went away"
			}
			switch {
			case e.Kind != wire.EventState || e.Initial:
				// An EventLost fails the transmits that wait in the
				// driver; the polls ask again.
			case e.PhysAddr == wire.InvalidPhysAddr:
				return p.Path() + " lost its HDMI link"
			case e.LogAddrMask&(1<<self) == 0:
				return p.Path() + ": another program took the logical address"
			}
		}
	}
}

// reportOf gives the report of a message of a device.
func reportOf(m wire.Message) (Report, bool) {
	r := Report{From: int(m.From)}
	if p, t, ok := m.PhysicalAddress(); ok {
		r.Kind, r.Path, r.Type = PathReport, p.String(), t.String()
		return r, true
	}
	if p, ok := m.PowerStatus(); ok && p <= wire.PowerCooling {
		r.Kind, r.Power = PowerReport, p.String()
		return r, true
	}
	if n, ok := m.OSDName(); ok {
		r.Kind, r.Name = NameReport, n
		return r, true
	}
	if v, ok := m.VendorID(); ok {
		const hex = "0123456789abcdef"
		b := make([]byte, 6)
		for i := range b {
			b[i] = hex[v>>(20-4*uint(i))&0xf]
		}
		r.Kind, r.Vendor = VendorReport, string(b)
		return r, true
	}
	if _, to, ok := m.RoutingChange(); ok {
		r.Kind, r.Path = ActiveReport, to.String()
		return r, true
	}
	if p, ok := m.Path(); ok {
		r.Kind, r.Path = ActiveReport, p.String()
		if o, _ := m.Opcode(); o == wire.OpInactiveSource {
			r.Kind = InactiveReport
		}
		return r, true
	}
	return Report{}, false
}

// message gives the message of a command.
func message(c Command) ([]wire.Message, error) {
	to := wire.LogAddr(c.To)
	switch c.Op {
	case AskPath:
		return []wire.Message{wire.GivePhysicalAddress(to)}, nil
	case AskPower:
		return []wire.Message{wire.GiveDevicePowerStatus(to)}, nil
	case AskName:
		return []wire.Message{wire.GiveOSDName(to)}, nil
	case SendStandby:
		return []wire.Message{wire.Standby(to)}, nil
	case SendImageViewOn:
		return []wire.Message{wire.ImageViewOn(to)}, nil
	case SendKey:
		k, err := wire.ParseKey(c.Key)
		if err != nil {
			return nil, err
		}
		return []wire.Message{wire.UserControlPressed(to, k), wire.UserControlReleased(to)}, nil
	case SendRaw:
		m, err := wire.ParseHex(c.Raw)
		if err != nil {
			return nil, err
		}
		return []wire.Message{m}, nil
	}
	return nil, errors.New("cec: unknown command")
}

// Send sends the messages of c, one after the other.
func (b *bus) Send(ctx context.Context, c Command) (bool, error) {
	ms, err := message(c)
	if err != nil {
		return false, errors.New(trim(err.Error()))
	}
	b.mu.Lock()
	p, lost := b.cur, b.lost
	b.mu.Unlock()
	if p == nil {
		return false, errOffline
	}
	for _, m := range ms {
		err := p.Transmit(ctx, m)
		switch {
		case errors.Is(err, wire.ErrNoAck):
			return false, nil
		case errors.Is(err, wire.ErrNotClaimed):
			b.mu.Lock()
			if b.lost == lost {
				close(lost)
				b.lost = nil
			}
			b.mu.Unlock()
			return false, errOffline
		case err != nil:
			return false, errors.New(trim(err.Error()))
		}
	}
	return true, nil
}

// trim drops the "cec: " of a driver error: the log adds its own.
func trim(s string) string {
	if len(s) > 5 && s[:5] == "cec: " {
		return s[5:]
	}
	return s
}

// Close ends the bus: it releases the address and closes the adapter.
func (b *bus) Close() error {
	b.cancel()
	<-b.done
	return nil
}
