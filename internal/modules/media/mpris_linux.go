package media

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/mpris"
)

// Linux gives the drivers of Linux over one MPRIS driver: the media of
// playerctld, and its player control.
func Linux(m *mpris.Media) Options { return Options{Media: linuxMedia{m}, Player: m} }

type linuxMedia struct{ m *mpris.Media }

func (l linuxMedia) Changes(ctx context.Context) <-chan struct{} { return l.m.Changes(ctx) }

func (l linuxMedia) Now(ctx context.Context) (Track, bool, error) {
	t, ok, err := l.m.Now(ctx)
	return Track(t), ok, err
}
