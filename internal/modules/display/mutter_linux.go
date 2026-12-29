package display

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/mutter"
)

// Linux gives the driver of Linux: GNOME's Mutter on the session bus.
// The driver's log lines start with "display: ". It connects only when
// the module mounts.
func Linux(log func(string)) Options {
	return Options{Watcher: linux{&mutter.Display{Log: func(s string) { log("display: " + s) }}}}
}

type linux struct{ d *mutter.Display }

func (l linux) Watch(ctx context.Context, tell func(Power)) {
	ch := l.d.Changes(ctx)
	go func() {
		for m := range ch {
			tell(powerOf(m))
		}
	}()
}

// powerOf gives the power of a mode of Mutter.
func powerOf(m mutter.Mode) Power {
	switch m {
	case mutter.On:
		return On
	case mutter.Off:
		return Off
	}
	return None
}
