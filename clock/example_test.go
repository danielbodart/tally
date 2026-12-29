package clock_test

import (
	"fmt"
	"time"

	"github.com/danielbodart/tally/clock"
)

// A test gives a Fake to the code that it tests, and moves the time by
// hand. A timer fires in the goroutine that calls Advance.
func ExampleFake() {
	clk := clock.NewFake(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	t := clock.Every(clk, time.Second, func() { fmt.Println("tick") })
	defer t.Stop()
	clk.Advance(2500 * time.Millisecond)
	fmt.Println(clk.Now().Format(time.TimeOnly))
	// Output:
	// tick
	// tick
	// 10:00:02
}
