package mpris

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/status"
)

// playerctld fakes playerctld: its PlayerNames, the active player first.
func playerctld(t *testing.T, addr string, names ...string) (*props, *dbus.Conn) {
	t.Helper()
	p := &props{values: map[string]map[string]dbus.Variant{PlayerctldIface: {"PlayerNames": dbus.MakeVariant(names)}}}
	return p, export(t, addr, Playerctld, p)
}

func media(addr string) *Media {
	return &Media{connect: func() (*dbus.Conn, error) { return dbus.Connect(addr) }}
}

// TestNowIsWhatPlayerctlPrinted gives each fixture to Now and compares
// the media line with what playerctl printed for it.
func TestNowIsWhatPlayerctlPrinted(t *testing.T) {
	data, err := os.ReadFile(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	var want []recorded
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	fs := fixtures()
	if len(want) != len(fs) {
		t.Fatalf("%d recorded, %d fixtures: record again", len(want), len(fs))
	}
	addr := privateBus(t)
	m := media(addr)
	defer m.Close()
	for i, f := range fs {
		c := export(t, addr, busPrefix+f.bus, f.props())
		_, d := playerctld(t, addr, busPrefix+f.bus)
		track, ok, err := m.Now(context.Background())
		c.Close()
		d.Close()
		if err != nil {
			t.Errorf("%s: %v", f.bus, err)
			continue
		}
		w := want[i]
		if w.Code != 0 {
			if ok {
				t.Errorf("%s: a track, but playerctl had none: %+v", f.bus, track)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: no track, playerctl printed %q", f.bus, w.Stdout)
			continue
		}
		got := status.MediaLine(track)
		wantLine := w.Stdout
		// A tab in a field breaks playerctl's line; MediaLine keeps the
		// fields in place (a planned difference).
		wantLine = strings.Replace(wantLine, "Tab\there", "Tab here", 1)
		if !sameLine(got, wantLine) {
			t.Errorf("%s:\n got %q\nwant %q", f.bus, got, wantLine)
		}
	}
}

// sameLine tells if two media lines give the same track to the TS
// parser. The text can differ where the parser drops both values: a
// length of "150000000.0" or "-1" is no length, as an empty field is.
// playerctl adds the time since its GetAll to the position of a playing
// player, so a position may differ by some microseconds.
func sameLine(got, want string) bool {
	hosts := map[string]string{"youtube.com": "YouTube"}
	g, gok := status.ParseTrack(got, hosts)
	w, wok := status.ParseTrack(want, hosts)
	if gok != wok {
		return false
	}
	if math.Abs(g.Position-w.Position) < 0.001 {
		g.Position, g.HasPosition = w.Position, w.HasPosition
	}
	return g == w
}

func TestNowWithoutPlayers(t *testing.T) {
	addr := privateBus(t)
	m := media(addr)
	defer m.Close()
	// No playerctld at all.
	if _, ok, err := m.Now(context.Background()); ok || err != nil {
		t.Errorf("no playerctld: %v %v", ok, err)
	}
	// playerctld with no players.
	_, d := playerctld(t, addr)
	if _, ok, err := m.Now(context.Background()); ok || err != nil {
		t.Errorf("no players: %v %v", ok, err)
	}
	d.Close()
	// playerctld names a player that is gone.
	_, d = playerctld(t, addr, busPrefix+"gone")
	defer d.Close()
	if _, ok, err := m.Now(context.Background()); ok || err != nil {
		t.Errorf("a gone player: %v %v", ok, err)
	}
}

func TestNowTakesTheFirstPlayer(t *testing.T) {
	addr := privateBus(t)
	meta := map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("B")}
	export(t, addr, busPrefix+"b", player("Paused", meta, int64(1)))
	export(t, addr, busPrefix+"a", player("Playing", map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("A")}, int64(1)))
	playerctld(t, addr, busPrefix+"b", busPrefix+"a")
	m := media(addr)
	defer m.Close()
	track, ok, err := m.Now(context.Background())
	want := provider.MediaTrack{Status: "Paused", Player: "b", Title: "B", Position: 1, Length: -1}
	if err != nil || !ok || track != want {
		t.Errorf("got %+v %v %v", track, ok, err)
	}
}

func TestNowConnectsAgain(t *testing.T) {
	addr := privateBus(t)
	export(t, addr, busPrefix+"x", player("Playing", map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("X")}, int64(1)))
	playerctld(t, addr, busPrefix+"x")
	m := media(addr)
	defer m.Close()
	if _, ok, _ := m.Now(context.Background()); !ok {
		t.Fatal("no track")
	}
	m.conn.Close()
	if _, ok, err := m.Now(context.Background()); !ok || err != nil {
		t.Fatalf("after a lost connection: %v %v", ok, err)
	}
}

func TestPlayerName(t *testing.T) {
	cases := map[string]string{
		"org.mpris.MediaPlayer2.spotify":                 "spotify",
		"org.mpris.MediaPlayer2.firefox.instance_1_42":   "firefox",
		"org.mpris.MediaPlayer2.chromium.instance12345":  "chromium",
		"org.mpris.MediaPlayer2.vlc.instance":            "vlc.instance",
		"org.mpris.MediaPlayer2.kdeconnect.mpris_000001": "kdeconnect.mpris_000001",
	}
	for in, want := range cases {
		if got := PlayerName(in); got != want {
			t.Errorf("PlayerName(%q) = %q, want %q", in, got, want)
		}
		// The same rule as status.FirstPlayer on busctl's answer.
		if got, _ := status.FirstPlayer(`as 1 "` + in + `"`); got != want {
			t.Errorf("FirstPlayer differs for %q: %q", in, got)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{"s", "s"},
		{[]string{"a", "b"}, "a, b"},
		{[]string{}, ""},
		{int64(-3), "-3"},
		{uint64(3), "3"},
		{int32(7), "7"},
		{true, "true"},
		{1.5e8, "150000000.0"},
		{0.25, "0.25"},
		{dbus.ObjectPath("/a"), "/a"},
		{dbus.MakeVariant("v"), "v"},
	}
	for _, c := range cases {
		if got := Format(c.in); got != c.want {
			t.Errorf("Format(%#v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCounts(t *testing.T) {
	sig := func(iface string, changed map[string]dbus.Variant, invalidated []string) *dbus.Signal {
		return &dbus.Signal{Path: Path, Name: propsIface + ".PropertiesChanged", Body: []any{iface, changed, invalidated}}
	}
	v := dbus.MakeVariant("x")
	cases := []struct {
		s    *dbus.Signal
		want bool
	}{
		{sig(PlayerIface, map[string]dbus.Variant{"PlaybackStatus": v}, nil), true},
		{sig(PlayerIface, map[string]dbus.Variant{"Metadata": v}, nil), true},
		{sig(PlayerIface, nil, []string{"Metadata"}), true},
		{sig(PlayerIface, map[string]dbus.Variant{"Volume": v, "Position": v}, nil), false},
		{sig(PlayerIface, map[string]dbus.Variant{"CanGoNext": v}, nil), false},
		{sig(PlayerctldIface, map[string]dbus.Variant{"PlayerNames": v}, nil), true},
		{sig("org.mpris.MediaPlayer2", map[string]dbus.Variant{"Identity": v}, nil), false},
		{&dbus.Signal{Path: Path, Name: PlayerIface + ".Seeked", Body: []any{int64(5)}}, false},
	}
	for i, c := range cases {
		if got := Counts(c.s); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}

func expect(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case _, ok := <-ch:
		if !ok {
			t.Fatal("closed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no value")
	}
}

func emit(t *testing.T, c *dbus.Conn, iface string, changed map[string]dbus.Variant) {
	t.Helper()
	if err := c.Emit(Path, propsIface+".PropertiesChanged", iface, changed, []string{}); err != nil {
		t.Fatal(err)
	}
}

func TestChanges(t *testing.T) {
	addr := privateBus(t)
	_, d := playerctld(t, addr, busPrefix+"spotify")
	m := media(addr)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.Changes(ctx)
	expect(t, ch) // the connect

	// The watcher has its match rules before the first value, so the
	// signals below reach it.
	emit(t, d, PlayerIface, map[string]dbus.Variant{"Metadata": dbus.MakeVariant(map[string]dbus.Variant{})})
	expect(t, ch)
	emit(t, d, PlayerIface, map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Paused")})
	expect(t, ch)
	emit(t, d, PlayerctldIface, map[string]dbus.Variant{"PlayerNames": dbus.MakeVariant([]string{})})
	expect(t, ch)

	// TestCounts shows which signals do not count. Values merge, so this
	// test cannot show that one did not come.

	// playerctld ends and starts again: one value each time.
	d.Close()
	expect(t, ch)
	_, d = playerctld(t, addr)
	expect(t, ch)
	emit(t, d, PlayerIface, map[string]dbus.Variant{"Metadata": dbus.MakeVariant(map[string]dbus.Variant{})})
	expect(t, ch)

	cancel()
	for range ch {
	}
}

func TestChangesConnectsAgain(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
	addr := privateBus(t)
	var lines []string
	logs := make(chan string, 10)
	var conns []*dbus.Conn
	connects := make(chan struct{}, 10)
	m := &Media{Clock: clk, Log: func(s string) { logs <- s }, connect: func() (*dbus.Conn, error) {
		c, err := dbus.Connect(addr)
		if err == nil {
			conns = append(conns, c)
		}
		connects <- struct{}{}
		return c, err
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := m.Changes(ctx)
	<-connects
	expect(t, ch)
	conns[0].Close() // the bus goes for this client
	lines = append(lines, <-logs)
	for clk.Pending() == 0 {
		runtime.Gosched()
	}
	clk.Advance(time.Second)
	<-connects
	expect(t, ch)
	if want := []string{"mpris: the session bus went; connecting again"}; !slices.Equal(lines, want) {
		t.Errorf("logs %q", lines)
	}
}
