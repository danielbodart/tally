package camera

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/camuse"
)

// Linux gives the driver of Linux: the use of a camera over PipeWire and
// /proc (see internal/driver/camuse). It is the only file of the module
// that imports the driver.
func Linux(log func(string)) Options { return Options{Uses: linuxUses{c: &camuse.Cameras{Log: log}}} }

type linuxUses struct{ c *camuse.Cameras }

func (l linuxUses) Changes(ctx context.Context, device string) <-chan Use {
	in := l.c.Changes(ctx, device)
	out := make(chan Use, 1)
	go func() {
		defer close(out)
		for u := range in {
			v := Use{On: u.On, App: u.App}
			// Values that the reader did not take yet merge into the
			// newest, as the driver's do.
			select {
			case <-out:
			default:
			}
			out <- v
		}
	}()
	return out
}
