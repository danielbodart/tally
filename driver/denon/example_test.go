package denon_test

import (
	"context"
	"fmt"

	"github.com/danielbodart/tally/driver/denon"
)

// This is how a program follows the input of the receiver and selects
// another one.
func Example() {
	c := denon.Dial(context.Background(), "playroom-avr.lan")
	defer c.Close()
	for e := range c.Events() {
		switch m := e.Message.(type) {
		case denon.Input:
			fmt.Println("input", m.Code, e.State.Name(m.Code))
		case denon.Volume:
			fmt.Println("volume", m.Level-80, "dB")
		}
		if e.Kind == denon.Disconnected {
			fmt.Println("offline")
		}
	}
	// A key press selects the Sky input:
	_ = c.Send(context.Background(), "SISAT/CBL")
}
