package mpris

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

// control is the Player methods of a fake player: it keeps the calls and
// sets PlaybackStatus, as a player does.
type control struct {
	p     *props
	mu    sync.Mutex
	calls []string
}

func (c *control) do(method, status string) *dbus.Error {
	c.mu.Lock()
	c.calls = append(c.calls, method)
	c.mu.Unlock()
	c.p.set(playerIface, "PlaybackStatus", dbus.MakeVariant(status))
	return nil
}

func (c *control) Pause() *dbus.Error { return c.do("Pause", "Paused") }
func (c *control) Play() *dbus.Error  { return c.do("Play", "Playing") }

func (c *control) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.calls)
}

func TestActivePauseAndPlay(t *testing.T) {
	addr := privateBus(t)
	const bus = "org.mpris.MediaPlayer2.spotify"
	p := player("Playing", map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("x")}, nil)
	conn := export(t, addr, bus, p)
	ctl := &control{p: p}
	if err := conn.Export(ctl, objectPath, playerIface); err != nil {
		t.Fatal(err)
	}
	playerctld(t, addr, bus, "org.mpris.MediaPlayer2.firefox.instance_1_2")
	m := media(addr)
	defer m.Close()
	ctx := context.Background()
	got, status, ok, err := m.Active(ctx)
	if err != nil || !ok || got != bus || status != "Playing" {
		t.Fatalf("Active = %q %q %v %v", got, status, ok, err)
	}
	if err := m.Pause(ctx, bus); err != nil {
		t.Fatal(err)
	}
	if _, status, _, _ = m.Active(ctx); status != "Paused" {
		t.Errorf("after Pause: %q", status)
	}
	if err := m.Play(ctx, bus); err != nil {
		t.Fatal(err)
	}
	if c := ctl.got(); !slices.Equal(c, []string{"Pause", "Play"}) {
		t.Errorf("calls %v", c)
	}
}

func TestActiveWithoutPlayers(t *testing.T) {
	addr := privateBus(t)
	m := media(addr)
	defer m.Close()
	if _, _, ok, err := m.Active(context.Background()); ok || err != nil {
		t.Errorf("no playerctld: ok %v, err %v", ok, err)
	}
	playerctld(t, addr)
	if _, _, ok, err := m.Active(context.Background()); ok || err != nil {
		t.Errorf("no player: ok %v, err %v", ok, err)
	}
}
