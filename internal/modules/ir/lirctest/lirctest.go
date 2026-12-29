// Package lirctest is a fake LIRC device for the tests of the ir module.
// A Device is the hardware: it records what was sent (the carrier, the
// duty cycle, the mask and the pulses) and plays received pulses to each
// open handle, as the kernel gives each open file its own copy. Open
// gives a handle: an ir.Device.
package lirctest

import (
	"errors"
	"sync"

	"github.com/danielbodart/tally/internal/modules/ir"
)

// MCE gives what the MCE USB unit can do (mceusb): send, the carrier,
// the mask of its two ports, and receive.
func MCE() ir.Can { return ir.Can{Send: true, Carrier: true, Ports: true, Receive: true} }

// Sent is one frame that a device sent, with the settings at the time.
type Sent struct {
	Carrier, Duty int
	Mask          uint32
	Pulses        []uint32
}

// ErrMissing is the error of Open on an unplugged device.
var ErrMissing = errors.New("no such file or directory")

// Device is a fake LIRC device. Make it with New.
type Device struct {
	path string
	can  ir.Can

	mu            sync.Mutex
	carrier, duty int
	mask          uint32
	sent          []Sent
	active, most  int
	gated         bool
	gate          chan struct{}
	started       chan Sent
	handles       map[*handle]bool
	unplugged     bool
	fail          error
	recvErr       error
	opens         int
}

// New gives a plugged device at path that can do what can tells.
func New(path string, can ir.Can) *Device {
	return &Device{path: path, can: can, gate: make(chan struct{}), started: make(chan Sent, 256),
		handles: map[*handle]bool{}}
}

// Open opens a handle of the device, as ir.Options.Open does. An
// unplugged device fails with "open <path>: no such file or directory".
func (d *Device) Open() (ir.Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.unplugged {
		return nil, errors.New("open " + d.path + ": " + ErrMissing.Error())
	}
	h := &handle{d: d, rx: make(chan rx, 1024), closed: make(chan struct{}), gone: make(chan struct{})}
	d.handles[h] = true
	d.opens++
	return h, nil
}

// Opens gives the number of opens so far.
func (d *Device) Opens() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.opens
}

// Gate makes each later send wait in its first frame until Pass. A
// send that waits counts as active.
func (d *Device) Gate() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gated = true
}

// Pass lets one send that waits at the gate go on. It blocks until one
// waits.
func (d *Device) Pass() { d.gate <- struct{}{} }

// Started gives each frame when its send starts, before the gate.
func (d *Device) Started() <-chan Sent { return d.started }

// Sent gives the frames sent so far, in order.
func (d *Device) Sent() []Sent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Sent(nil), d.sent...)
}

// MostActive gives the most frames that were in a send at one time.
func (d *Device) MostActive() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.most
}

// Fail makes each later write fail with err; nil makes them work again.
func (d *Device) Fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fail = err
}

// FailReceive makes each later Receive fail at once with err.
func (d *Device) FailReceive(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.recvErr = err
}

// Unplug takes the device away: the open handles fail with ir.ErrGone,
// and Open fails until Plug.
func (d *Device) Unplug() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unplugged = true
	for h := range d.handles {
		h.goneOnce.Do(func() { close(h.gone) })
	}
}

// Plug puts the device back.
func (d *Device) Plug() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unplugged = false
}

// Play sends received pulses (+ mark, - space, in µs) to each open
// handle that receives, and a timeout at the end, as the end of one
// press.
func (d *Device) Play(pulses ...int) {
	d.mu.Lock()
	hs := make([]*handle, 0, len(d.handles))
	for h := range d.handles {
		hs = append(hs, h)
	}
	d.mu.Unlock()
	// The sends wait while a buffer is full, without the lock. A closed
	// handle takes no more.
	for _, h := range hs {
		for _, r := range append(toRx(pulses), rx{d: -100000, timeout: true}) {
			select {
			case h.rx <- r:
			case <-h.closed:
			}
		}
	}
}

func toRx(pulses []int) []rx {
	out := make([]rx, len(pulses))
	for i, p := range pulses {
		out[i] = rx{d: p}
	}
	return out
}

// Receivers gives the number of open handles in a Receive.
func (d *Device) Receivers() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for h := range d.handles {
		if h.receiving {
			n++
		}
	}
	return n
}

type rx struct {
	d       int
	timeout bool
}

// handle is one open file of the device.
type handle struct {
	d         *Device
	rx        chan rx
	closed    chan struct{}
	gone      chan struct{}
	once      sync.Once
	goneOnce  sync.Once
	receiving bool // d.mu's
}

func (h *handle) Can() ir.Can { return h.d.can }

// Transmitters gives 2, as the MCE unit, when the device can choose its
// ports.
func (h *handle) Transmitters() (int, error) {
	if !h.d.can.Ports {
		return 0, errors.New("cannot choose a transmitter")
	}
	return 2, nil
}

func (h *handle) set(f func(d *Device)) error {
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	select {
	case <-h.gone:
		return ir.ErrGone
	default:
	}
	f(h.d)
	return nil
}

func (h *handle) SetCarrier(hz int) error    { return h.set(func(d *Device) { d.carrier = hz }) }
func (h *handle) SetDuty(percent int) error  { return h.set(func(d *Device) { d.duty = percent }) }
func (h *handle) SetPorts(mask uint32) error { return h.set(func(d *Device) { d.mask = mask }) }

func (h *handle) Send(pulses []uint32) error {
	d := h.d
	d.mu.Lock()
	if d.fail != nil {
		err := d.fail
		d.mu.Unlock()
		return err
	}
	select {
	case <-h.gone:
		d.mu.Unlock()
		return ir.ErrGone
	default:
	}
	s := Sent{Carrier: d.carrier, Duty: d.duty, Mask: d.mask, Pulses: append([]uint32(nil), pulses...)}
	d.active++
	d.most = max(d.most, d.active)
	gated := d.gated
	d.mu.Unlock()
	d.started <- s
	var err error
	if gated {
		select {
		case <-d.gate:
		case <-h.closed:
			err = errors.New("closed")
		case <-h.gone:
			err = ir.ErrGone
		}
	}
	d.mu.Lock()
	d.active--
	if err == nil {
		d.sent = append(d.sent, s)
	}
	d.mu.Unlock()
	return err
}

func (h *handle) Receive(each func(d int, timeout bool)) error {
	h.d.mu.Lock()
	if err := h.d.recvErr; err != nil {
		h.d.mu.Unlock()
		return err
	}
	h.receiving = true
	h.d.mu.Unlock()
	defer func() {
		h.d.mu.Lock()
		h.receiving = false
		h.d.mu.Unlock()
	}()
	for {
		select {
		case r := <-h.rx:
			each(r.d, r.timeout)
		case <-h.closed:
			return nil
		case <-h.gone:
			return ir.ErrGone
		}
	}
}

func (h *handle) Close() error {
	h.once.Do(func() {
		close(h.closed)
		h.d.mu.Lock()
		delete(h.d.handles, h)
		h.d.mu.Unlock()
	})
	return nil
}

// Bus is a set of fake devices by path: its Open is ir.Options.Open.
type Bus struct {
	mu   sync.Mutex
	devs map[string]*Device
}

// NewBus gives a bus with the devices.
func NewBus(devs ...*Device) *Bus {
	b := &Bus{devs: map[string]*Device{}}
	for _, d := range devs {
		b.devs[d.path] = d
	}
	return b
}

// Open opens the device at path.
func (b *Bus) Open(path string) (ir.Device, error) {
	b.mu.Lock()
	d := b.devs[path]
	b.mu.Unlock()
	if d == nil {
		return nil, errors.New("open " + path + ": " + ErrMissing.Error())
	}
	return d.Open()
}
