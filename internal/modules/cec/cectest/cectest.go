// Package cectest holds a fake CEC bus for the tests of the cec module
// and of the wiring: a scripted bus with devices at logical addresses.
// A test moves the devices as real ones move: a device that wakes
// claims a logical address and tells its path, and a device in deep
// standby leaves the bus.
package cectest

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"

	"github.com/danielbodart/tally/internal/modules/cec"
)

// Device is a device on the fake bus.
type Device struct {
	Path, Name, Vendor, Type string
	// Power is "on", "standby", "warming" or "cooling".
	Power string
}

// Bus is a fake bus. Its methods are safe from any goroutine. The bus
// tells its reports at once, from the goroutine of the call, so a
// report of a Send is on the loop before the Send returns.
type Bus struct {
	mu      sync.Mutex
	tell    func(cec.Report)
	setup   cec.Setup
	opened  int
	up      bool
	closed  bool
	devices map[int]*Device
	sent    []string
	err     error
	// hold, when set, holds each Send until it closes. park counts the
	// held Send as parked, so a Settle does not wait for it.
	hold chan struct{}
	park func() func()
	// held are the messages that wait for the hold now, and unparks
	// the unparks of their Sends.
	held    []string
	unparks []func()
	// late holds the answers to the power polls until Flush, as a real
	// bus gives them after the poll.
	late    bool
	answers []cec.Report
	// stubborn devices ignore the power commands.
	stubborn bool
}

// Stubborn makes the devices ignore Standby, Image View On and the
// power-on key, or obey them again (the default). An obedient device
// changes its power at once, and tells nothing: the module sees the
// change at its next poll.
func (b *Bus) Stubborn(stubborn bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stubborn = stubborn
}

// obey changes the power of the devices that a command reaches.
func (b *Bus) obey(c cec.Command) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stubborn {
		return
	}
	power := ""
	switch {
	case c.Op == cec.SendStandby:
		power = "standby"
	case c.Op == cec.SendImageViewOn, c.Op == cec.SendKey && c.Key == "power-on":
		power = "on"
	default:
		return
	}
	for la, d := range b.devices {
		if c.To == 15 || c.To == la {
			d.Power = power
		}
	}
}

// New gives an empty bus.
func New() *Bus { return &Bus{devices: map[int]*Device{}} }

// Open is the Open of the cec module's Options. The bus stays down
// until Up.
func (b *Bus) Open(s cec.Setup, _ func(string), tell func(cec.Report)) cec.Bus {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tell, b.setup, b.closed = tell, s, false
	b.opened++
	return b
}

// Setup gives the setup of the last Open.
func (b *Bus) Setup() cec.Setup {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.setup
}

func (b *Bus) report(r cec.Report) {
	b.mu.Lock()
	tell, closed := b.tell, b.closed
	b.mu.Unlock()
	if tell != nil && !closed {
		tell(r)
	}
}

// Up tells that the adapter claimed the logical address self.
func (b *Bus) Up(self int) {
	b.mu.Lock()
	b.up = true
	b.mu.Unlock()
	b.report(cec.Report{Kind: cec.Up, Adapter: "/dev/cec0", Self: self, Path: "1.6.0.0"})
}

// Down tells that the adapter went away.
func (b *Bus) Down(reason string) {
	b.mu.Lock()
	b.up = false
	b.mu.Unlock()
	b.report(cec.Report{Kind: cec.Down, Reason: reason})
}

// Place puts a device at a logical address, with no report: it was
// there before.
func (b *Bus) Place(la int, d Device) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := d
	b.devices[la] = &c
}

// Wake puts a device at a logical address and tells its path, as a
// device that claims an address does.
func (b *Bus) Wake(la int, d Device) {
	b.Place(la, d)
	b.report(cec.Report{Kind: cec.PathReport, From: la, Path: d.Path, Type: d.Type})
}

// Leave takes the device at a logical address off the bus, with no
// report: deep standby.
func (b *Bus) Leave(la int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.devices, la)
}

// SetPower changes the power of the device at a logical address, with
// no report: many devices tell no change.
func (b *Bus) SetPower(la int, power string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.devices[la]; d != nil {
		d.Power = power
	}
}

// Late holds the answers to the power polls until Flush, or tells them
// at once again.
func (b *Bus) Late(late bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.late = late
}

// Flush tells the answers that Late held.
func (b *Bus) Flush() {
	b.mu.Lock()
	out := b.answers
	b.answers = nil
	b.mu.Unlock()
	for _, r := range out {
		b.report(r)
	}
}

// Tell tells a report, such as an Active Source.
func (b *Bus) Tell(r cec.Report) { b.report(r) }

// Fail makes each Send fail with msg, or work again with "".
func (b *Bus) Fail(msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = nil
	if msg != "" {
		b.err = errors.New(msg)
	}
}

// Hold holds each Send until release. park is the Park of the host.
func (b *Bus) Hold(park func() func()) (release func()) {
	ch := make(chan struct{})
	b.mu.Lock()
	b.hold, b.park = ch, park
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.hold = nil
			unparks := b.unparks
			b.unparks = nil
			b.mu.Unlock()
			for _, unpark := range unparks {
				unpark()
			}
			close(ch)
		})
	}
}

// Holding tells if a Send of the message waits for the hold now.
func (b *Bus) Holding(line string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.held, line)
}

// Sent gives the messages that the module sent, in order, and forgets
// them: "path? 4", "power? 4", "name? 4", "standby 0",
// "image-view-on 0", "key 4 play", "raw 1f:36".
func (b *Bus) Sent() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.sent
	b.sent = nil
	return out
}

// Closed tells if the module closed the bus.
func (b *Bus) Closed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *Bus) Send(_ context.Context, c cec.Command) (bool, error) {
	to := strconv.Itoa(c.To)
	var line string
	switch c.Op {
	case cec.AskPath:
		line = "path? " + to
	case cec.AskPower:
		line = "power? " + to
	case cec.AskName:
		line = "name? " + to
	case cec.SendStandby:
		line = "standby " + to
	case cec.SendImageViewOn:
		line = "image-view-on " + to
	case cec.SendKey:
		line = "key " + to + " " + c.Key
	case cec.SendRaw:
		line = "raw " + c.Raw
	}
	b.mu.Lock()
	hold := b.hold
	if hold != nil {
		// In one lock with the read of the hold: the release that
		// closes this hold unparks this Send.
		b.held = append(b.held, line)
		b.unparks = append(b.unparks, b.park())
	}
	b.mu.Unlock()
	if hold != nil {
		// The release unparks this Send before it frees it, so a Settle
		// after the release waits for this Send to end.
		<-hold
		b.mu.Lock()
		if i := slices.Index(b.held, line); i >= 0 {
			b.held = slices.Delete(b.held, i, i+1)
		}
		b.mu.Unlock()
	}
	b.mu.Lock()
	b.sent = append(b.sent, line)
	up, err := b.up, b.err
	var d *Device
	if x := b.devices[c.To]; x != nil {
		cp := *x
		d = &cp
	}
	b.mu.Unlock()
	switch {
	case !up:
		return false, errors.New("the CEC adapter is offline")
	case err != nil:
		return false, err
	case c.Op == cec.SendRaw:
		return true, nil
	case c.To == 15:
		b.obey(c)
		return true, nil
	case d == nil:
		return false, nil
	}
	b.obey(c)
	switch c.Op {
	case cec.AskPath:
		b.report(cec.Report{Kind: cec.PathReport, From: c.To, Path: d.Path, Type: d.Type})
	case cec.AskPower:
		r := cec.Report{Kind: cec.PowerReport, From: c.To, Power: d.Power}
		b.mu.Lock()
		late := b.late
		if late {
			b.answers = append(b.answers, r)
		}
		b.mu.Unlock()
		if !late {
			b.report(r)
		}
	case cec.AskName:
		if d.Name != "" {
			b.report(cec.Report{Kind: cec.NameReport, From: c.To, Name: d.Name})
		}
	}
	return true, nil
}

func (b *Bus) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return nil
}
