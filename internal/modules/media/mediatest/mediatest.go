// Package mediatest holds the fake media and player of the media
// module, for the tests of the wiring. They write to a testkit.Tape.
package mediatest

import (
	"context"
	"sync"

	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/testkit"
)

// Media is a fake media provider: the track that the test sets.
type Media struct {
	mu    sync.Mutex
	track media.Track
	ok    bool
	tape  *testkit.Tape
}

// NewMedia gives a Media with no player.
func NewMedia(tape *testkit.Tape) *Media { return &Media{tape: tape} }

// Set sets the track, or no player with ok false.
func (m *Media) Set(t media.Track, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.track, m.ok = t, ok
}

// Changes never sends: the test fires the media topic.
func (m *Media) Changes(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}

func (m *Media) Now(context.Context) (media.Track, bool, error) {
	m.tape.Write("media now")
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.track, m.ok, nil
}

// Player is a fake player control. A pause or a play changes the status
// that Active gives.
type Player struct {
	mu     sync.Mutex
	bus    string
	status string
	tape   *testkit.Tape
}

// NewPlayer gives a Player with no active player.
func NewPlayer(tape *testkit.Tape) *Player { return &Player{tape: tape} }

// Set sets the active player, or none with bus "".
func (p *Player) Set(bus, status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bus, p.status = bus, status
}

func (p *Player) Active(context.Context) (string, string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bus, p.status, p.bus != "", nil
}

func (p *Player) Pause(_ context.Context, bus string) error {
	p.tape.Write("player pause " + bus)
	p.mu.Lock()
	defer p.mu.Unlock()
	if bus == p.bus {
		p.status = "Paused"
	}
	return nil
}

func (p *Player) Play(_ context.Context, bus string) error {
	p.tape.Write("player play " + bus)
	p.mu.Lock()
	defer p.mu.Unlock()
	if bus == p.bus {
		p.status = "Playing"
	}
	return nil
}
