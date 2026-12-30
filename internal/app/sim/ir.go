package sim

import (
	"errors"
	"strconv"
	"time"

	driverir "github.com/danielbodart/tally/driver/ir"
	"github.com/danielbodart/tally/internal/modules/ir"
)

// skyPower is the Sky puck's IR power code (docs/av-control.md): it
// wakes the puck from light or deep standby, and it is a toggle.
const skyPower = 0x0081A0C

// skyKeys gives the names of the keys of the Sky remote, by their
// RC6-6-28 value.
func skyKeys() map[uint32]string {
	return map[uint32]string{
		skyPower: "power", 0x0081ACC: "home", 0x0081683: "back", 0x008162F: "colours", 0x008162C: "dots",
		0x0081630: "plus", 0x008163E: "play-pause", 0x008162B: "mic", 0x0081658: "up", 0x0081659: "down",
		0x008165A: "left", 0x008165B: "right", 0x008165C: "ok", 0x0081600: "0", 0x0081601: "1",
		0x0081602: "2", 0x0081603: "3", 0x0081604: "4", 0x0081605: "5", 0x0081606: "6", 0x0081607: "7",
		0x0081608: "8", 0x0081609: "9",
	}
}

// pressGap: a frame of the same code within this time of the last one
// is part of the same press, as a real receiver sees a held key.
const pressGap = 300 * time.Millisecond

// irPress is the press that the IR unit sends now.
type irPress struct {
	code   driverir.Code
	known  bool
	last   time.Time
	frames int
}

// openIR is the Open of the ir module's Options: an MCE unit with two
// ports, at any path.
func (r *Room) openIR(string) (ir.Device, error) { return irDevice{r}, nil }

// irDevice is one open handle of the IR unit of the room.
type irDevice struct{ r *Room }

func (irDevice) Can() ir.Can                { return ir.Can{Send: true, Carrier: true, Ports: true} }
func (irDevice) SetCarrier(int) error       { return nil }
func (irDevice) SetDuty(int) error          { return nil }
func (irDevice) SetPorts(uint32) error      { return nil }
func (irDevice) Transmitters() (int, error) { return 2, nil }
func (irDevice) Close() error               { return nil }

func (irDevice) Receive(func(int, bool)) error {
	return errors.New("the simulated IR unit does not receive")
}

func (d irDevice) Send(pulses []uint32) error {
	d.r.irFrame(pulses)
	return nil
}

// irFrame takes one frame from the IR unit. The first frame of a press
// acts; the next frames of the same code are the same press.
func (r *Room) irFrame(pulses []uint32) {
	r.lock()
	defer r.unlock()
	now := r.clk.Now()
	c, ok := driverir.Decode(pulses)
	p := &r.ir
	if p.frames > 0 && ok == p.known && c == p.code && now.Sub(p.last) <= pressGap {
		p.last = now
		p.frames++
		return
	}
	*p = irPress{code: c, known: ok, last: now, frames: 1}
	if !ok {
		r.log("ir <- a frame of no known protocol (" + strconv.Itoa(len(pulses)) + " pulses)")
		return
	}
	name, sky := "", c.Protocol.String() == "rc6-6-28"
	if sky {
		name, sky = skyKeys()[c.Value]
	}
	if !sky {
		r.log("ir <- " + c.String() + ": no device takes it")
		return
	}
	r.log("ir <- sky " + name)
	d := r.dev("sky")
	switch {
	case c.Value == skyPower && d.power == on:
		r.skyLight(d)
	case c.Value == skyPower:
		r.skyWake(d)
	case d.power != on:
		r.log("sky: ignores " + name + " (not on)")
	default:
		r.log("sky: " + name)
	}
}
