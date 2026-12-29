package ir_test

import (
	"fmt"

	"github.com/danielbodart/tally/driver/ir"
)

// The Power key of the Sky Stream puck: RC6 mode 6, 28 bits. The puck
// needs 5 frames to turn on.
func Example() {
	c, err := ir.ParseCode("rc6-6-28", "0x0081A0C")
	if err != nil {
		panic(err)
	}
	s, _ := c.Signal(5)
	fmt.Println(s.Carrier, len(s.Frames), s.Frames[0].Pulses[:4], s.Frames[0].Gap)

	// What a receiver gives: + is a mark, - is a space, in µs.
	d, _ := ir.ParseDurations("+2750 -750 +550 -350 +500 -400 +500 -800 +550 -800 +950 -350 +550 -350 +500 " +
		"-400 +500 -350 +550 -350 +500 -400 +500 -350 +500 -400 +950 -800 +500 -400 +500 -400 +500 -400 +450 -400 " +
		"+500 -400 +950 -350 +500 -850 +950 -800 +500 -400 +500 -400 +500 -350 +500 -400 +950 -400 +450 -850 +500 " +
		"-400 +500 -100000")
	for _, r := range ir.Runs(ir.Split(d)) {
		fmt.Println(r)
	}
	// Output:
	// 36000 5 [2664 888 444 444] 100ms
	// rc6-6-28 0x0081A0C x1
}
