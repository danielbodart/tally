package cli

import (
	"context"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/udp"
	remoteupdate "github.com/danielbodart/tally/internal/player/update"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/radio"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// listenEvery is the time between two tries to listen for a remote. The
// address of tally is there only while the cable is.
const listenEvery = 2 * time.Second

// listenUDP opens the carrier of a remote.
func listenUDP(addr, remote string, radio bool) (secure.Below, error) {
	c, err := udp.Listen(addr, remote, radio)
	if err != nil {
		return nil, err // not c: a nil *Carrier is not a nil Carrier
	}
	return c, nil
}

// keyFile gives the file with the key of a remote, in the state directory.
func (e *env) keyFile(surface string) secure.File {
	return secure.File(filepath.Join(filepath.Dir(e.stateFile()), "remote-"+url.PathEscape(surface)+".key"))
}

// remote joins a surface of the config to the engine. A remote that is not
// there is no error: it can sleep, or its cable can be out.
type remote struct {
	cfg  config.Surface
	env  *env
	v    player.Vectors
	feed func(ev any)
	// program is for a remote that has another one, or nil.
	program *remoteupdate.Program

	mu     sync.Mutex
	r      render.Renderer
	book   view.Book
	player *player.Player // nil until tally listens
}

var _ engine.Player = (*remote)(nil)

// remotes makes the remotes of the config. start is false for a tally that
// must not start them: it only logs them. program is the one of this tally
// for a remote, or nil.
func (e *env) remotes(cfg *config.Config, start bool, program []byte, r render.Renderer, feed func(name string, ev any)) (map[string]*remote, error) {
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
		m := &remote{cfg: s, env: e, r: r, v: v, feed: func(ev any) { feed(s.Name, ev) }}
		if s.Update && program != nil {
			if m.program, err = remoteupdate.Pack(program); err != nil {
				return nil, err
			}
		}
		out[s.Name] = m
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

// SetLayout keeps the look for the next player, and gives it to this one.
func (m *remote) SetLayout(l theme.Layout) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.r.Layout = l
	if m.player != nil {
		m.player.SetLayout(l)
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

// Find starts or stops the alert of the player.
func (m *remote) Find(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.player != nil {
		m.player.Find(on)
	}
}

// Sticks shows the state of a gamepad page on the player.
func (m *remote) Sticks(s module.Sticks) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.player != nil {
		m.player.Sticks(s)
	}
}

func (m *remote) Buzz(times int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.player != nil {
		m.player.Buzz(times)
	}
}

// run listens and plays until ctx ends.
func (m *remote) run(ctx context.Context) {
	told := false
	for ctx.Err() == nil {
		c, err := m.open()
		if err != nil {
			if !told {
				m.log("cannot listen on " + m.cfg.Listen + " yet: " + err.Error() + "; waiting for the cable")
			}
			told = true
			clock.Sleep(ctx, m.env.clock, listenEvery)
			continue
		}
		told = false
		if m.cfg.Radio == "" {
			m.log("waits for the remote on " + m.cfg.Listen)
		} else {
			m.log("waits for the remote on " + m.cfg.Listen + " and the radio")
		}
		m.mu.Lock()
		sealed := secure.New(c, m.env.keyFile(m.cfg.Name), m.env.clock, m.log)
		p := player.New(m.r, m.v, remoteupdate.Over(sealed, m.program, m.log), m.env.clock, m.input, m.log)
		m.player = p
		p.Show(m.book)
		m.mu.Unlock()
		p.Run(ctx)
	}
}

// open opens the carrier. With a radio, the cable can come later.
func (m *remote) open() (secure.Below, error) {
	cable := func() (secure.Below, error) { return m.env.listen(m.cfg.Listen, m.cfg.Remote, m.cfg.Radio != "") }
	if m.cfg.Radio == "" {
		return cable()
	}
	return radio.NewBoth(cable, m.env.radio(m.cfg.Radio, m.env.clock, m.log), m.env.clock), nil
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
		m.log(engine.NoLink)
		m.feed(engine.PlayerLost{})
	case player.Found:
		m.feed(engine.PlayerFound{})
	case link.WrongVersion:
		m.log("the program on the remote uses version " + strconv.Itoa(int(in.Version)) + " of the messages, and tally version " +
			strconv.Itoa(wire.Version) + ": install the program of this tally")
	case link.Dropped:
		m.log("dropped a key or a touch that came too late")
	default:
		m.feed(in)
	}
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
