// Package hid is the mouse and keyboard module. It gives two apps for a
// surface with a touchscreen:
//
//   - "hid.trackpad": the pointer of a computer. A tap is a left click, a
//     hold a right click. The Back key closes it.
//   - "hid.keyboard": the keys of a computer. The arrows, OK, Back and Play
//     type too, so only Exit closes it.
//
// The driver is in Options: Uinput moves the pointer of this computer
// (Linux). LogOnly only writes the log. With no driver the apps do not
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
)

// Target is the mouse and the keyboard of a computer.
type Target interface {
	Move(x, y, wheel int)
	// Button presses or releases a mouse button: 0 is left, 1 is right.
	Button(button int, down bool)
	// Type presses and releases a key, by its Linux key code.
	Type(code uint16, shift bool)
	Close()
}

// Options are the driver. The module opens the target with the first app,
// and closes it at its stop. nil is no target.
type Options struct {
	Open func(log func(string)) (Target, error)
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
		return errors.New("this tally moves no pointer and types no keys")
	}
	t, err := m.o.Open(log)
	if err != nil {
		return err
	}
	m.target = t
	return nil
}

// LogOnly gives a target that only writes the log.
func LogOnly() Options {
	return Options{Open: func(log func(string)) (Target, error) { return &logTarget{log: log}, nil }}
}

type logTarget struct {
	log  func(string)
	x, y int // moved, but not in the log yet
}

// logMove is how far the pointer moves for a line in the log.
const logMove = 100

func (t *logTarget) Move(x, y, wheel int) {
	t.x, t.y = t.x+x, t.y+y
	if wheel != 0 || max(t.x, -t.x)+max(t.y, -t.y) >= logMove {
		t.log(fmt.Sprintf("hid: move %d %d, wheel %d", t.x, t.y, wheel))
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
