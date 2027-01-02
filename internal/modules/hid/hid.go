// Package hid is the mouse, keyboard and gamepad module. It gives three
// apps for a surface with a touchscreen:
//
//   - "hid.trackpad": the pointer of a computer. A tap is a left click, a
//     hold a right click. The Back key closes it.
//   - "hid.keyboard": the keys of a computer. The arrows, OK, Back and Play
//     type too, so only Exit closes it.
//   - "hid.gamepad": a gamepad, for a surface that also has a motion
//     sensor. The Back key closes it.
//
// The driver is in Options: Uinput is this computer (Linux). LogOnly only writes the log. With no driver the apps do not
// open.
package hid

import (
	"errors"
	"fmt"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// The names of the module.
const (
	Name     = "hid"
	Trackpad = "hid.trackpad"
	Keyboard = "hid.keyboard"
	Gamepad  = "hid.gamepad"
)

// Target is the mouse and the keyboard of a computer.
type Target interface {
	// Move moves the pointer, and turns the wheels: up and right are above 0.
	Move(x, y, wheel, pan int)
	// Button presses or releases a mouse button: 0 is left, 1 is right.
	Button(button int, down bool)
	// Type presses and releases a key, by its Linux key code.
	Type(code uint16, shift bool)
	Close()
}

// Pad is a gamepad of a computer.
type Pad interface {
	Set(PadState) error
	Close() error
}

// Options are the driver. nil is no target.
type Options struct {
	// Open opens the mouse and the keyboard. The module opens them with the
	// first of their apps, and closes them at its stop.
	Open func(log func(string)) (Target, error)
	// Gamepad opens a gamepad. It is there only while its app is open: a
	// game counts the gamepads.
	Gamepad func(log func(string)) (Pad, error)
}

// New gives the hid module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct {
	o      Options
	target Target // nil until the first app opens
}

func (m *mod) Name() string            { return Name }
func (m *mod) Section() module.Section { return module.Section{} }

func (m *mod) Provides() module.Provides {
	app := func(name string, needs core.Caps, open func(Target, func(view.Book)) module.Session) module.App {
		return module.App{Name: name, Needs: needs, Open: func(h module.Host, show func(view.Book)) (module.Session, error) {
			if err := m.open(h.Log); err != nil {
				return nil, err
			}
			return open(m.target, show), nil
		}}
	}
	return module.Provides{Apps: []module.App{
		app(Trackpad, core.Caps{Touch: true}, OpenTrackpad),
		app(Keyboard, core.Caps{Touch: true}, OpenKeyboard),
		{Name: Gamepad, Needs: core.Caps{Touch: true, Tilt: true}, Open: func(h module.Host, show func(view.Book)) (module.Session, error) {
			if m.o.Gamepad == nil {
				return nil, errNone
			}
			p, err := m.o.Gamepad(h.Log)
			if err != nil {
				return nil, err
			}
			return OpenGamepad(p, h.Log, show), nil
		}},
	}}
}

func (m *mod) Mount(module.Host, any) (stop func()) {
	return func() {
		if m.target != nil {
			m.target.Close()
			m.target = nil
		}
	}
}

func (m *mod) open(log func(string)) error {
	if m.target != nil {
		return nil
	}
	if m.o.Open == nil {
		return errNone
	}
	t, err := m.o.Open(log)
	if err != nil {
		return err
	}
	m.target = t
	return nil
}

var errNone = errors.New("the virtual mouse, keyboard and gamepad are off: start tally with --virtual-inputs")

// LogOnly gives a target that only writes the log.
func LogOnly() Options {
	return Options{
		Open:    func(log func(string)) (Target, error) { return &logTarget{log: log}, nil },
		Gamepad: func(log func(string)) (Pad, error) { return &logPad{log: log}, nil },
	}
}

type logTarget struct {
	log  func(string)
	x, y int // moved, but not in the log yet
}

// logMove is how far the pointer moves for a line in the log.
const logMove = 100

func (t *logTarget) Move(x, y, wheel, pan int) {
	t.x, t.y = t.x+x, t.y+y
	if wheel != 0 || pan != 0 || max(t.x, -t.x)+max(t.y, -t.y) >= logMove {
		t.log(fmt.Sprintf("hid: move %d %d, wheel %d %d", t.x, t.y, wheel, pan))
		t.x, t.y = 0, 0
	}
}

func (t *logTarget) Button(b int, down bool) {
	t.log(fmt.Sprintf("hid: button %d, down %v", b, down))
}

func (t *logTarget) Type(code uint16, shift bool) {
	t.log(fmt.Sprintf("hid: key %d, shift %v", code, shift))
}

func (*logTarget) Close() {}

type logPad struct {
	log  func(string)
	last PadState // the state in the log
}

// Set logs each button and arrow, and the sticks in steps of a quarter.
func (p *logPad) Set(s PadState) error {
	const step = padReach / 4
	s.X, s.Y, s.RX, s.RY = s.X/step, s.Y/step, s.RX/step, s.RY/step
	if s != p.last {
		p.log(fmt.Sprintf("hid: gamepad buttons %#x, arrows %d %d, stick %d/4 %d/4, right %d/4 %d/4", s.Buttons, s.HatX, s.HatY, s.X, s.Y, s.RX, s.RY))
		p.last = s
	}
	return nil
}

func (*logPad) Close() error { return nil }

// teller logs the first error of a row of errors.
type teller struct {
	log    func(string)
	failed bool
}

func (t *teller) told(err error) {
	if err != nil && !t.failed {
		t.log("hid: " + err.Error())
	}
	t.failed = err != nil
}
