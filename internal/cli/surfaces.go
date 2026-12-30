package cli

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/udp"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/view"
)

// listenEvery is the time between two tries to listen for a remote. The
// address of tally is there only while the cable is.
const listenEvery = 2 * time.Second

// listenUDP opens the carrier of a remote.
func listenUDP(addr, remote string) (link.Carrier, error) {
	c, err := udp.Listen(addr, remote)
	if err != nil {
		return nil, err // not c: a nil *Carrier is not a nil Carrier
	}
	return c, nil
}

// remote joins a surface of the config to the engine. A remote that is not
// there is no error: it can sleep, or its cable can be out.
type remote struct {
	cfg  config.Surface
	env  *env
	r    render.Renderer
	v    player.Vectors
	feed func(ev any)

	mu     sync.Mutex
	book   view.Book
	player *player.Player // nil until tally listens
}

var _ engine.Player = (*remote)(nil)

// remotes makes the remotes of the config. start is false for a tally that
// must not start them: it only logs them.
func (e *env) remotes(cfg *config.Config, start bool, r render.Renderer, feed func(name string, ev any)) (map[string]*remote, error) {
	out := map[string]*remote{}
	for _, s := range cfg.Surfaces {
		if !start {
			e.log(s.Name + ": this surface does not start without --surfaces")
			continue
		}
		v, err := raster.New() // the sender of the deck uses its own
		if err != nil {
			return nil, err
		}
		out[s.Name] = &remote{cfg: s, env: e, r: r, v: v, feed: func(ev any) { feed(s.Name, ev) }}
	}
	return out, nil
}

func (m *remote) log(s string) { m.env.log(m.cfg.Name + ": " + s) }

// Show keeps the newest book, and gives it to the player.
func (m *remote) Show(b view.Book) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.book = b
	if m.player != nil {
		m.player.Show(b)
	}
}

// Fail makes the player buzz.
func (m *remote) Fail() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.player != nil {
		m.player.Fail()
	}
}

// run listens and plays until ctx ends.
func (m *remote) run(ctx context.Context) {
	told := false
	for ctx.Err() == nil {
		c, err := m.env.listen(m.cfg.Listen, m.cfg.Remote)
		if err != nil {
			if !told {
				m.log("cannot listen on " + m.cfg.Listen + " yet: " + err.Error() + "; waiting for the cable")
			}
			told = true
			clock.Sleep(ctx, m.env.clock, listenEvery)
			continue
		}
		told = false
		m.log("waits for the remote on " + m.cfg.Listen)
		p := player.New(m.r, m.v, c, m.env.clock, m.input, m.log)
		m.mu.Lock()
		m.player = p
		p.Show(m.book)
		m.mu.Unlock()
		p.Run(ctx)
	}
}

// input gives the engine an event of the player.
func (m *remote) input(in player.Input) {
	switch in := in.(type) {
	case link.Connected:
		m.log("the remote is there" + battery(in.Battery, in.OnPower))
		m.feed(engine.PlayerConnected{})
	case link.Battery:
		m.log("the remote is awake" + battery(in.Percent, in.OnPower))
	case link.Lost:
		m.log("the remote is silent: it sleeps, or its cable is out")
		m.feed(engine.PlayerLost{})
	case link.WrongVersion:
		m.log("the program on the remote uses version " + strconv.Itoa(int(in.Version)) + " of the messages, and tally version " +
			strconv.Itoa(wire.Version) + ": install the program of this tally")
	case link.Dropped:
		m.log("dropped a key or a touch that came too late")
	case link.Pointer:
		m.feed(module.Pointer{X: in.X, Y: in.Y, Wheel: in.Wheel, Taps: in.Taps, Holds: in.Holds, Buttons: in.Buttons})
	case player.Touch:
		m.feed(module.Touch{Page: in.Page, Item: in.Item, Hold: in.Hold})
	case player.Key:
		if k, ok := keyKinds[in.Kind]; ok {
			m.feed(module.Key{Code: in.Code, Kind: k})
		}
	}
}

var keyKinds = map[wire.Kind]module.KeyKind{
	wire.KeyPress: module.KeyPress, wire.KeyHold: module.KeyHold,
	wire.KeyRepeat: module.KeyRepeat, wire.KeyRelease: module.KeyRelease,
}

// battery gives the charge for the log. 255 is not known.
func battery(percent byte, onPower bool) string {
	s := ""
	if percent != 255 {
		s = ", battery " + strconv.Itoa(int(percent)) + "%"
	}
	if onPower {
		s += ", on power"
	}
	return s
}
