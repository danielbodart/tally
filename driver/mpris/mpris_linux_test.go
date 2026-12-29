package mpris

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/clock"
)

// playerctld fakes playerctld: its PlayerNames, the active player first.
func playerctld(t *testing.T, addr string, names ...string) (*props, *dbus.Conn) {
	t.Helper()
	p := &props{values: map[string]map[string]dbus.Variant{playerctldIface: {"PlayerNames": dbus.MakeVariant(names)}}}
	return p, export(t, addr, playerctldName, p)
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
		got := line(track)
		wantLine := w.Stdout
		// A tab in a field breaks playerctl's line; MediaLine keeps the
		// fields in place (a planned difference).
		wantLine = strings.Replace(wantLine, "Tab\there", "Tab here", 1)
		if !sameLine(got, wantLine) {
			t.Errorf("%s:\n got %q\nwant %q", f.bus, got, wantLine)
		}
	}
}

// line gives a track as the tab line of playerctl's format: status,
// player, URL, title, artist, position (µs), length (µs), cover URL. A
// tab or a line end in a field becomes a space.
func line(t Track) string {
	us := func(v int64) string {
		if v < 0 {
			return ""
		}
		return strconv.FormatInt(v, 10)
	}
	f := []string{t.Status, t.Player, t.URL, t.Title, t.Artist, us(t.Position), us(t.Length), t.ArtURL}
	r := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	for i := range f {
		f[i] = r.Replace(f[i])
	}
	return strings.Join(f, "\t") + "\n"
}

// parsed is a media line as the TypeScript parser read it.
type parsed struct {
	status, player, url, title, artist, art string
	position, length                        float64
	hasPosition, hasLength                  bool
}

var digits = regexp.MustCompile(`^[0-9]+$`)

// parse reads a media line as the TypeScript parser did: an unknown
// status is no player, the player "playerctld" is none, and a time that
// is not all digits is not known.
func parse(l string) (parsed, bool) {
	var f [8]string
	for i, s := range strings.Split(strings.SplitN(strings.TrimLeft(l, "\n"), "\n", 2)[0], "\t") {
		if i < len(f) {
			f[i] = strings.TrimSpace(s)
		}
	}
	p := parsed{status: strings.ToLower(f[0]), player: f[1], url: f[2], title: f[3], artist: f[4], art: f[7]}
	if p.status != "playing" && p.status != "paused" && p.status != "stopped" {
		return parsed{}, false
	}
	if p.player == "playerctld" {
		p.player = ""
	}
	if digits.MatchString(f[5]) {
		v, _ := strconv.ParseFloat(f[5], 64)
		p.position, p.hasPosition = v/1e6, true
	}
	if digits.MatchString(f[6]) {
		if v, _ := strconv.ParseFloat(f[6], 64); v > 0 {
			p.length, p.hasLength = v/1e6, true
		}
	}
	return p, true
}

// sameLine tells if two media lines give the same track to the TS
// parser. The text can differ where the parser drops both values: a
// length of "150000000.0" or "-1" is no length, as an empty field is.
// playerctl adds the time since its GetAll to the position of a playing
// player, so a position may differ by some microseconds.
func sameLine(got, want string) bool {
	g, gok := parse(got)
	w, wok := parse(want)
	if gok != wok {
		return false
	}
	if math.Abs(g.position-w.position) < 0.001 {
		g.position, g.hasPosition = w.position, w.hasPosition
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
	want := Track{Status: "Paused", Player: "b", Title: "B", Position: 1, Length: -1}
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
		if got := playerName(in); got != want {
			t.Errorf("playerName(%q) = %q, want %q", in, got, want)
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
		if got := format(c.in); got != c.want {
			t.Errorf("format(%#v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCounts(t *testing.T) {
	sig := func(iface string, changed map[string]dbus.Variant, invalidated []string) *dbus.Signal {
		return &dbus.Signal{Path: objectPath, Name: propsIface + ".PropertiesChanged", Body: []any{iface, changed, invalidated}}
	}
	v := dbus.MakeVariant("x")
	cases := []struct {
		s    *dbus.Signal
		want bool
	}{
		{sig(playerIface, map[string]dbus.Variant{"PlaybackStatus": v}, nil), true},
		{sig(playerIface, map[string]dbus.Variant{"Metadata": v}, nil), true},
		{sig(playerIface, nil, []string{"Metadata"}), true},
		{sig(playerIface, map[string]dbus.Variant{"Volume": v, "Position": v}, nil), false},
		{sig(playerIface, map[string]dbus.Variant{"CanGoNext": v}, nil), false},
		{sig(playerctldIface, map[string]dbus.Variant{"PlayerNames": v}, nil), true},
		{sig("org.mpris.MediaPlayer2", map[string]dbus.Variant{"Identity": v}, nil), false},
		{&dbus.Signal{Path: objectPath, Name: playerIface + ".Seeked", Body: []any{int64(5)}}, false},
	}
	for i, c := range cases {
		if got := counts(c.s); got != c.want {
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
	if err := c.Emit(objectPath, propsIface+".PropertiesChanged", iface, changed, []string{}); err != nil {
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
	emit(t, d, playerIface, map[string]dbus.Variant{"Metadata": dbus.MakeVariant(map[string]dbus.Variant{})})
	expect(t, ch)
	emit(t, d, playerIface, map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Paused")})
	expect(t, ch)
	emit(t, d, playerctldIface, map[string]dbus.Variant{"PlayerNames": dbus.MakeVariant([]string{})})
	expect(t, ch)

	// TestCounts shows which signals do not count. Values merge, so this
	// test cannot show that one did not come.

	// playerctld ends and starts again: one value each time.
	d.Close()
	expect(t, ch)
	_, d = playerctld(t, addr)
	expect(t, ch)
	emit(t, d, playerIface, map[string]dbus.Variant{"Metadata": dbus.MakeVariant(map[string]dbus.Variant{})})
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
