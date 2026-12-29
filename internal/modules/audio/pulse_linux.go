package audio

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/pulse"
)

// Linux gives the drivers of Linux: the sound server over the
// PulseAudio protocol (PipeWire's pulse server too).
func Linux(log func(string)) Options {
	return Options{Server: linuxServer{
		events: pulse.Events{Log: log}, recorders: pulse.Recorders{Log: log}, sources: pulse.Sources{Log: log},
	}}
}

type linuxServer struct {
	events    pulse.Events
	recorders pulse.Recorders
	sources   pulse.Sources
	mute      pulse.Mute
}

func (l linuxServer) Changes(ctx context.Context, changed func()) {
	ch := l.events.Changes(ctx)
	go func() {
		for range ch {
			changed()
		}
	}()
}

func (l linuxServer) Recording(ctx context.Context, tell func(Recording)) {
	ch := l.recorders.Changes(ctx)
	go func() {
		for r := range ch {
			tell(Recording(r))
		}
	}()
}

func (l linuxServer) Inputs(ctx context.Context, tell func(Inputs)) {
	ch := l.sources.Changes(ctx)
	go func() {
		for in := range ch {
			tell(Inputs(in))
		}
	}()
}

func (l linuxServer) SetInputMute(ctx context.Context, muted bool) error {
	return l.mute.SetSourceMute(ctx, muted)
}
