package sim

import (
	"context"
	"errors"
	"strconv"

	"github.com/danielbodart/tally/internal/modules/cec"
)

// openBus is the Open of the cec module's Options: the bus of the room.
// The adapter comes up at once, unless the HDMI link is down.
func (r *Room) openBus(_ cec.Setup, _ func(string), tell func(cec.Report)) cec.Bus {
	r.lock()
	r.open, r.tell = true, tell
	r.unlock()
	r.clk.AfterFunc(0, func() {
		r.lock()
		defer r.unlock()
		if r.link {
			r.report(up())
		}
	})
	return bus{r}
}

// bus is the cec.Bus of the room.
type bus struct{ r *Room }

func (b bus) Close() error {
	b.r.lock()
	defer b.r.unlock()
	b.r.open, b.r.tell = false, nil
	return nil
}

func (b bus) Send(_ context.Context, c cec.Command) (bool, error) {
	r := b.r
	r.lock()
	defer r.unlock()
	switch {
	case !r.open:
		return false, errors.New("the CEC bus is closed")
	case !r.link:
		return false, errors.New("the CEC adapter is offline")
	case c.Op == cec.SendRaw:
		r.log("cec <- raw " + c.Raw)
		return true, nil
	case c.To == broadcast:
		if c.Op == cec.SendStandby {
			r.log("cec <- standby all")
			for _, d := range r.devs {
				if d.la >= 0 && d.name != "denon" {
					r.turnOff(d)
				}
			}
		}
		return true, nil
	}
	d := r.at(c.To)
	if d == nil {
		if c.Op != cec.AskPath && c.Op != cec.AskPower && c.Op != cec.AskName {
			r.log("cec <- " + op(c) + " to logical address " + strconv.Itoa(c.To) + ": no device takes it")
		}
		return false, nil
	}
	switch c.Op {
	case cec.AskPath:
		r.report(cec.Report{Kind: cec.PathReport, From: d.la, Path: d.path, Type: d.typ})
	case cec.AskPower:
		r.report(cec.Report{Kind: cec.PowerReport, From: d.la, Power: d.power})
	case cec.AskName:
		if d.osd != "" {
			r.report(cec.Report{Kind: cec.NameReport, From: d.la, Name: d.osd})
		}
	case cec.SendStandby:
		r.log("cec <- standby " + d.name)
		r.turnOff(d)
	case cec.SendImageViewOn:
		r.log("cec <- image-view-on " + d.name)
		if d.name == "projector" {
			r.turnOn(d)
		}
	case cec.SendKey:
		r.log("cec <- key " + d.name + " " + c.Key)
		r.key(d, c.Key)
	}
	return true, nil
}

// key takes a remote key over CEC. The caller has mu.
func (r *Room) key(d *device, key string) {
	switch {
	case d.name == "sky":
		// Tested: the Sky puck ignores the CEC keys.
		r.log("sky: ignores the CEC key " + key)
	case key == "power-on":
		r.turnOn(d)
	case key == "power-off":
		r.turnOff(d)
	case key == "power":
		if d.power == on || d.power == warming {
			r.turnOff(d)
		} else {
			r.turnOn(d)
		}
	case d.power != on:
		r.log(d.name + ": ignores " + key + " (" + d.power + ")")
	default:
		r.log(d.name + ": " + key)
	}
}

// op gives the name of a command for the log.
func op(c cec.Command) string {
	switch c.Op {
	case cec.SendStandby:
		return "standby"
	case cec.SendImageViewOn:
		return "image-view-on"
	case cec.SendKey:
		return "key " + c.Key
	}
	return "a message"
}
