package cec_test

import (
	"context"
	"fmt"

	"github.com/danielbodart/tally/driver/cec"
)

// This is how tally reads the power of a device by its HDMI path: claim
// a recording address, ask each logical address for its path, and ask
// the device at the path for its power.
func Example() {
	a, err := cec.Open("/dev/cec0")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer a.Close() // Close releases the address.
	if _, err := a.Claim("tally"); err != nil {
		fmt.Println(err)
		return
	}
	if err := a.Follow(); err != nil {
		fmt.Println(err)
		return
	}
	ctx := context.Background()
	for la := cec.LogAddr(0); la < cec.Broadcast; la++ {
		_ = a.Transmit(ctx, cec.GivePhysicalAddress(la)) // cec.ErrNoAck: no device at la
	}
	for m := range a.Messages() {
		if p, _, ok := m.PhysicalAddress(); ok && p.String() == "1.1.0.0" {
			_ = a.Transmit(ctx, cec.GiveDevicePowerStatus(m.From))
		}
		if p, ok := m.PowerStatus(); ok {
			fmt.Println(m.From, p)
			return
		}
	}
}
