package hid

import "github.com/danielbodart/tally/driver/uinput"

// Uinput gives the mouse and the keyboard of this computer, with
// /dev/uinput. Your user needs write access to it.
func Uinput() Options {
	return Options{Open: func(log func(string)) (Target, error) {
		d, err := uinput.Open("Harmony remote", append(codes(), uinput.ButtonLeft, uinput.ButtonRight))
		if err != nil {
			return nil, err
		}
		return &uinputTarget{d: d, log: log}, nil
	}}
}

type uinputTarget struct {
	d      *uinput.Device
	log    func(string)
	failed bool
}

// told logs the first error of a row of errors.
func (t *uinputTarget) told(err error) {
	if err != nil && !t.failed {
		t.log("hid: " + err.Error())
	}
	t.failed = err != nil
}

func (t *uinputTarget) Move(x, y, wheel int) { t.told(t.d.Move(x, y, wheel)) }

func (t *uinputTarget) Button(button int, down bool) {
	t.told(t.d.Key([]uint16{uinput.ButtonLeft, uinput.ButtonRight}[button], down))
}

func (t *uinputTarget) Type(code uint16, shift bool) {
	if shift {
		t.told(t.d.Key(codeShift, true))
		defer func() { t.told(t.d.Key(codeShift, false)) }()
	}
	t.told(t.d.Key(code, true))
	t.told(t.d.Key(code, false))
}

func (t *uinputTarget) Close() { _ = t.d.Close() }
