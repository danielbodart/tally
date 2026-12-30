package main

import "github.com/danielbodart/tally/look/view"

// computer is the mouse and the keyboard of a computer.
type computer interface {
	Move(x, y, wheel int)
	// Button presses or releases a mouse button: 0 is left, 1 is right.
	Button(button int, down bool)
	// Type presses and releases a key, by its Linux key code.
	Type(code uint16, shift bool)
	Close()
}

// noComputer does nothing: the demo then only writes its log.
type noComputer struct{}

func (noComputer) Move(int, int, int) {}
func (noComputer) Button(int, bool)   {}
func (noComputer) Type(uint16, bool)  {}
func (noComputer) Close()             {}

// The Linux key codes of a computer keyboard.
const (
	codeBackspace, codeEnter, codeShift, codeSpace = 14, 28, 42, 57
	codeUp, codeLeft, codeRight, codeDown          = 103, 105, 106, 108
)

// button is one key of the keyboard on the screen.
type button struct {
	cap    string
	code   uint16
	shift  bool // the character needs Shift
	letter bool
	dim    bool
}

// buttons are the keys of the keyboard, from the top left. The codes are
// those of a US keyboard. A UK one gives the same characters, but for @.
var buttons = makeButtons()

// shiftKey is the index of the Shift key in buttons.
const shiftKey = 27

func makeButtons() []button {
	var out []button
	for i, code := range []uint16{30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45, 21, 44} {
		out = append(out, button{cap: string(rune('A' + i)), code: code, letter: true})
	}
	out = append(out, button{cap: "Space", code: codeSpace, dim: true}, button{cap: "Shift", dim: true},
		button{cap: "Delete", code: codeBackspace, dim: true}, button{cap: "Enter", code: codeEnter, dim: true})
	for i := range uint16(10) { // 1 to 9, then 0
		out = append(out, button{cap: string(rune('0' + (i+1)%10)), code: 2 + i})
	}
	for _, b := range []button{
		{cap: ".", code: 52}, {cap: ",", code: 51}, {cap: "?", code: 53, shift: true}, {cap: "!", code: 2, shift: true},
		{cap: "'", code: 40}, {cap: "-", code: 12}, {cap: "/", code: 53}, {cap: "@", code: 3, shift: true},
		{cap: ":", code: 39, shift: true}, {cap: ";", code: 39}, {cap: "(", code: 10, shift: true}, {cap: ")", code: 11, shift: true},
		{cap: "&", code: 8, shift: true}, {cap: "_", code: 12, shift: true}, {cap: "+", code: 13, shift: true}, {cap: "=", code: 13},
	} {
		out = append(out, b)
	}
	return out
}

// keyboardItems gives four keys in a row. The page scrolls. The Shift key
// is bright while it is on.
func keyboardItems(shift bool) []view.Item {
	const across, w, h = 4, 60, 58
	var out []view.Item
	for i, b := range buttons {
		out = append(out, view.Item{ID: byte(i + 1), X: i % across * w, Y: i / across * h, W: w, H: h,
			Cap: b.cap, Dim: b.dim && !(i == shiftKey && shift)})
	}
	return out
}

// typed gives what the hard keys type while the keyboard is open.
var typed = map[uint16]uint16{
	keyUp: codeUp, keyDown: codeDown, keyLeft: codeLeft, keyRight: codeRight,
	keyOK: codeEnter, keyBack: codeBackspace, keyPlay: codeSpace,
}

// keyboardKeys gives the use of the hard keys while the keyboard is open.
// Back deletes, so only Exit closes the keyboard.
func keyboardKeys() []view.HardKey {
	out := []view.HardKey{{Code: keyExit, Short: true}, {Code: keyOK, Short: true}, {Code: keyPlay, Short: true}}
	for _, c := range []uint16{keyUp, keyDown, keyLeft, keyRight, keyBack} {
		out = append(out, view.HardKey{Code: c, Short: true, Repeats: true})
	}
	return out
}

// typeKey does a touch of a key of the keyboard. Shift acts for the next
// letter only.
func (d *demo) typeKey(id byte) {
	i := int(id) - 1
	switch {
	case i < 0 || i >= len(buttons):
	case i == shiftKey:
		d.shift = !d.shift
	default:
		b := buttons[i]
		d.pc.Type(b.code, b.shift || b.letter && d.shift)
		if b.letter {
			d.shift = false
		}
	}
}
