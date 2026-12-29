package atem_test

import (
	"context"
	"fmt"

	"github.com/danielbodart/tally/internal/driver/atem"
)

// This is how tally follows the fade to black of mix effect 1: offline
// until the switcher sent its whole state, then black, transition or live.
func Example() {
	c := atem.Dial(context.Background(), "atem.local")
	defer c.Close()
	connected := false
	for e := range c.Events() {
		switch e.Kind {
		case atem.Connected:
			connected = true
		case atem.Disconnected:
			connected = false
		case atem.Received:
			if !connected || e.Command.Name != "FtbS" {
				continue
			}
		}
		ftb := e.State.FadeToBlack[0]
		switch {
		case !connected || !ftb.Known:
			fmt.Println("offline")
		case ftb.InTransition:
			fmt.Println("transition")
		case ftb.FullyBlack:
			fmt.Println("black")
		default:
			fmt.Println("live")
		}
	}
	// A key press toggles the fade:
	_ = c.Send(context.Background(), atem.FadeAuto(0))
}
