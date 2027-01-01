package hid

import "github.com/danielbodart/tally/driver/uinput"

// Uinput gives a mouse, a keyboard and a gamepad on this computer, with
// /dev/uinput.
// Your user needs write access to it. They are three devices: a program
// that takes keyboards for itself, such as keyd, would also take the
// mouse, and the pointer would not move.
func Uinput() Options {
	return Options{Open: func(log func(string)) (Target, error) {
		m, err := uinput.OpenMouse("Harmony remote mouse")
		if err != nil {
			return nil, err
		}
		k, err := uinput.OpenKeyboard("Harmony remote keyboard", codes())
		if err != nil {
			_ = m.Close()
			return nil, err
		}
		return &uinputTarget{mouse: m, keyboard: k, teller: teller{log: log}}, nil
	}, Gamepad: func(func(string)) (Pad, error) {
		p, err := uinput.OpenGamepad("Harmony remote gamepad", padButtons, padReach)
		if err != nil {
			return nil, err
		}
		return uinputPad{p}, nil
	}}
}

type uinputTarget struct {
	mouse    *uinput.Mouse
	keyboard *uinput.Keyboard
	teller
}

func (t *uinputTarget) Move(x, y, wheel, pan int) { t.told(t.mouse.Move(x, y, wheel, pan)) }

func (t *uinputTarget) Button(button int, down bool) {
	t.told(t.mouse.Button([]uint16{uinput.ButtonLeft, uinput.ButtonRight}[button], down))
}

func (t *uinputTarget) Type(code uint16, shift bool) {
	if shift {
		t.told(t.keyboard.Key(codeShift, true))
		defer func() { t.told(t.keyboard.Key(codeShift, false)) }()
	}
	t.told(t.keyboard.Key(code, true))
	t.told(t.keyboard.Key(code, false))
}

func (t *uinputTarget) Close() { _, _ = t.mouse.Close(), t.keyboard.Close() }

type uinputPad struct{ *uinput.Gamepad }

func (p uinputPad) Set(s PadState) error { return p.Gamepad.Set(uinput.PadState(s)) }
