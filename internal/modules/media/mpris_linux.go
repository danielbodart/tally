package media

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/mpris"
)

// Linux gives the drivers of Linux over one MPRIS driver on the session
// bus: the media of playerctld, and its player control. It connects at
// the first use. closeBus ends the connection; call it once, at the end.
func Linux(log func(string)) (o Options, closeBus func()) {
	m := &mpris.Media{Log: log}
	return Options{Media: linuxMedia{m}, Player: m}, func() { _ = m.Close() }
}

type linuxMedia struct{ m *mpris.Media }

func (l linuxMedia) Changes(ctx context.Context) <-chan struct{} { return l.m.Changes(ctx) }

func (l linuxMedia) Now(ctx context.Context) (Track, bool, error) {
	t, ok, err := l.m.Now(ctx)
	return Track(t), ok, err
}
