package main

import (
	"fmt"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/look/view"
)

// buttons are the keys of the keyboard, as a person sees them: what each
// one shows, and the code that a tap on it types.
var buttons = tapAll()

// shiftKey is the index of the Shift key in buttons.
const shiftKey = 27

type button struct {
	cap  string
	code uint16
}

func tapAll() []button {
	c := &fakeComputer{}
	var items []view.Item
	s := hid.OpenKeyboard(c, func(b view.Book) { items = b.Pages[0].Items })
	defer s.Close()
	var out []button
	for _, i := range items {
		b := button{cap: i.Cap}
		c.did = nil
		s.Input(module.Touch{Page: 1, Item: i.ID})
		if len(c.did) == 1 {
			_, _ = fmt.Sscanf(c.did[0], "type %d", &b.code)
		}
		out = append(out, b)
	}
	return out
}

// typeKey does a tap on a key of the keyboard.
func (d *demo) typeKey(id byte) {
	d.openApp(pageKeyboard, hid.OpenKeyboard)
	d.toApp(module.Touch{Page: 1, Item: id})
}
