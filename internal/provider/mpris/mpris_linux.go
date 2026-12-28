// Package mpris reads the last active media player over D-Bus, with
// github.com/godbus/dbus/v5: playerctld's PlayerNames picks the player,
// and its MPRIS properties give the track.
//
// The TS asked `playerctl --player playerctld metadata` for the track and
// busctl for the player's name, and followed two `playerctl --follow`
// processes for changes. This package asks the same D-Bus objects that
// they asked. The package also pauses and plays the active player, for
// the headset.
package mpris

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// The D-Bus names that the package uses.
const (
	Playerctld      = "org.mpris.MediaPlayer2.playerctld"
	PlayerctldIface = "com.github.altdesktop.playerctld"
	PlayerIface     = "org.mpris.MediaPlayer2.Player"
	Path            = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	busPrefix       = "org.mpris.MediaPlayer2."
	propsIface      = "org.freedesktop.DBus.Properties"
)

// Media is the Media of the user's session bus. The zero Media is ready
// to use. It keeps one connection for Now, and opens one for each call
// of Changes.
type Media struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the waits between connects. Nil is the system clock.
	Clock clock.Clock

	// connect opens a bus connection; nil is the session bus. Tests
	// change it.
	connect func() (*dbus.Conn, error)

	mu   sync.Mutex
	conn *dbus.Conn
}

func (m *Media) open() (*dbus.Conn, error) {
	if m.connect != nil {
		return m.connect()
	}
	return dbus.ConnectSessionBus()
}

// bus gives the connection of Now, and opens it if needed.
func (m *Media) bus() (*dbus.Conn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != nil && m.conn.Connected() {
		return m.conn, nil
	}
	if m.conn != nil {
		m.conn.Close()
		m.conn = nil
	}
	c, err := m.open()
	if err != nil {
		return nil, err
	}
	m.conn = c
	return c, nil
}

// Close closes the connection of Now. A later Now opens a new one.
func (m *Media) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil {
		return nil
	}
	err := m.conn.Close()
	m.conn = nil
	return err
}

// Now gives the active player's track: the first player of playerctld's
// PlayerNames. ok is false when playerctld or the player is not there,
// or playerctld has no player.
func (m *Media) Now(ctx context.Context) (provider.MediaTrack, bool, error) {
	conn, err := m.bus()
	if err != nil {
		return provider.MediaTrack{}, false, err
	}
	var names []string
	err = conn.Object(Playerctld, Path).CallWithContext(ctx, propsIface+".Get", 0, PlayerctldIface, "PlayerNames").Store(&names)
	if err != nil {
		return provider.MediaTrack{}, false, absent(err)
	}
	if len(names) == 0 {
		return provider.MediaTrack{}, false, nil
	}
	var props map[string]dbus.Variant
	err = conn.Object(names[0], Path).CallWithContext(ctx, propsIface+".GetAll", 0, PlayerIface).Store(&props)
	if err != nil {
		return provider.MediaTrack{}, false, absent(err)
	}
	if !Plays(props) {
		return provider.MediaTrack{}, false, nil
	}
	return Track(PlayerName(names[0]), props), true, nil
}

// Active gives the first player of playerctld's PlayerNames, and its
// PlaybackStatus. ok is false when playerctld or the player is not
// there, or playerctld has no player.
func (m *Media) Active(ctx context.Context) (bus, status string, ok bool, err error) {
	conn, err := m.bus()
	if err != nil {
		return "", "", false, err
	}
	var names []string
	err = conn.Object(Playerctld, Path).CallWithContext(ctx, propsIface+".Get", 0, PlayerctldIface, "PlayerNames").Store(&names)
	if err != nil {
		return "", "", false, absent(err)
	}
	if len(names) == 0 {
		return "", "", false, nil
	}
	var v dbus.Variant
	err = conn.Object(names[0], Path).CallWithContext(ctx, propsIface+".Get", 0, PlayerIface, "PlaybackStatus").Store(&v)
	if err != nil {
		return "", "", false, absent(err)
	}
	status, _ = v.Value().(string)
	return names[0], status, true, nil
}

// Pause calls Pause of the player with this bus name.
func (m *Media) Pause(ctx context.Context, bus string) error { return m.call(ctx, bus, "Pause") }

// Play calls Play of the player with this bus name.
func (m *Media) Play(ctx context.Context, bus string) error { return m.call(ctx, bus, "Play") }

func (m *Media) call(ctx context.Context, bus, method string) error {
	conn, err := m.bus()
	if err != nil {
		return err
	}
	return conn.Object(bus, Path).CallWithContext(ctx, PlayerIface+"."+method, 0).Err
}

// Plays tells if playerctl's metadata command takes a player: CanPlay is
// true and the metadata has at least one entry. playerctl skips other
// players with "No player could handle this command", and the TS then
// showed no player.
func Plays(props map[string]dbus.Variant) bool {
	if v, ok := props["CanPlay"]; !ok || v.Value() != true {
		return false
	}
	meta, _ := props["Metadata"].Value().(map[string]dbus.Variant)
	return len(meta) > 0
}

// absent gives nil for the errors that mean "no such player", so that
// Now tells "no player" as playerctl did. Other errors stay.
func absent(err error) error {
	var e dbus.Error
	if errors.As(err, &e) {
		switch e.Name {
		case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner",
			"org.freedesktop.DBus.Error.UnknownObject", "org.freedesktop.DBus.Error.UnknownMethod",
			"org.freedesktop.DBus.Error.UnknownInterface":
			return nil
		}
	}
	return err
}

var instance = regexp.MustCompile(`\.instance[_0-9]+$`)

// PlayerName gives a player's name as playerctl gives it:
// "org.mpris.MediaPlayer2.firefox.instance_1_42" gives "firefox".
func PlayerName(bus string) string {
	return instance.ReplaceAllString(strings.TrimPrefix(bus, busPrefix), "")
}

// Track makes a track from the properties of org.mpris.MediaPlayer2.Player,
// with the values as playerctl 2.4's format printed them. playerctl adds
// the time since GetAll to the position of a playing player; that is a
// few microseconds, and is left out.
func Track(player string, props map[string]dbus.Variant) provider.MediaTrack {
	var meta map[string]dbus.Variant
	if v, ok := props["Metadata"]; ok {
		meta, _ = v.Value().(map[string]dbus.Variant)
	}
	field := func(key string) string {
		if v, ok := meta[key]; ok {
			return Format(v.Value())
		}
		return ""
	}
	t := provider.MediaTrack{
		Player: player,
		URL:    field("xesam:url"),
		Title:  field("xesam:title"),
		Artist: field("xesam:artist"),
		ArtURL: field("mpris:artUrl"),
		Length: -1,
	}
	if v, ok := props["PlaybackStatus"]; ok {
		t.Status = Format(v.Value())
	}
	// playerctl takes the Position of GetAll, as an int64, or 0. It
	// gives 0 when the player is stopped.
	if p, ok := props["Position"].Value().(int64); ok && t.Status != "Stopped" {
		t.Position = max(p, -1)
	}
	if v, ok := meta["mpris:length"]; ok {
		t.Length = micros(v.Value())
	}
	return t
}

// micros gives a whole number of microseconds, or -1 for a value that
// playerctl would not print as digits only (the TS parser drops those).
func micros(v any) int64 {
	switch n := v.(type) {
	case int64:
		return max(n, -1)
	case uint64:
		if n > 1<<63-1 {
			return -1
		}
		return int64(n)
	case int32:
		return max(int64(n), -1)
	case uint32:
		return int64(n)
	case int16:
		return max(int64(n), -1)
	case uint16:
		return int64(n)
	case byte:
		return int64(n)
	}
	return -1
}

// Format gives a D-Bus value as playerctl prints it in a format: a list
// of strings joined with ", ", numbers in decimal, a double as GVariant
// prints it.
func Format(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case dbus.ObjectPath:
		return string(x)
	case []string:
		return strings.Join(x, ", ")
	case bool:
		return strconv.FormatBool(x)
	case float64:
		// GVariant prints a double with %.17g and adds ".0" to a whole number.
		f := strconv.FormatFloat(x, 'g', 17, 64)
		if !strings.ContainsAny(f, ".en") {
			f += ".0"
		}
		return f
	case int64, int32, int16, uint64, uint32, uint16, byte:
		return fmt.Sprint(x)
	case dbus.Variant:
		return Format(x.Value())
	case []any:
		parts := make([]string, len(x))
		for i, p := range x {
			parts[i] = Format(p)
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

// Changes tells when playerctld's active player changes, or its playback
// status or metadata (not on seeks or the position), or when playerctld
// starts or ends. It sends one value at each connect to the bus, and
// connects again after a loss, after 1 s, doubling to 30 s. Values that
// the reader did not take yet merge into one. The channel closes when
// ctx ends.
func (m *Media) Changes(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	log := m.Log
	if log == nil {
		log = func(string) {}
	}
	clk := m.Clock
	if clk == nil {
		clk = clock.Real()
	}
	signal := func() {
		select {
		case out <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			conn, err := m.open()
			if err != nil {
				log("mpris: cannot connect to the session bus: " + err.Error())
			} else if lost, err := watch(ctx, conn, signal); err != nil {
				log("mpris: cannot follow playerctld: " + err.Error())
			} else if lost {
				log("mpris: the session bus went; connecting again")
			} else {
				return false
			}
			return true
		})
	}()
	return out
}

// watch follows playerctld on one connection until ctx ends (false) or
// the connection goes (true). It closes the connection.
func watch(ctx context.Context, conn *dbus.Conn, signal func()) (bool, error) {
	defer conn.Close()
	sigs := make(chan *dbus.Signal, 16)
	conn.Signal(sigs)
	err := conn.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(Playerctld),
		dbus.WithMatchObjectPath(Path),
		dbus.WithMatchInterface(propsIface),
		dbus.WithMatchMember("PropertiesChanged"))
	if err == nil {
		err = conn.AddMatchSignalContext(ctx,
			dbus.WithMatchSender("org.freedesktop.DBus"),
			dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, Playerctld))
	}
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		return !conn.Connected(), err
	}
	var owner string
	_ = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, Playerctld).Store(&owner)
	// Whatever changed while there was no connection.
	signal()
	for {
		select {
		case <-ctx.Done():
			return false, nil
		case s, ok := <-sigs:
			if !ok {
				return true, nil
			}
			if o, ok := ownerChange(s); ok {
				owner = o
				signal()
			} else if s.Sender == owner && owner != "" && Counts(s) {
				signal()
			}
		}
	}
}

// ownerChange reads a NameOwnerChanged of playerctld: its new owner.
func ownerChange(s *dbus.Signal) (string, bool) {
	if s.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(s.Body) != 3 {
		return "", false
	}
	name, _ := s.Body[0].(string)
	owner, _ := s.Body[2].(string)
	return owner, name == Playerctld
}

// Counts tells if a PropertiesChanged signal of playerctld is one that
// the player trigger counts: a change of the playback status or the
// metadata of the active player, or of the list of players.
func Counts(s *dbus.Signal) bool {
	if s.Name != propsIface+".PropertiesChanged" || s.Path != Path || len(s.Body) < 2 {
		return false
	}
	iface, _ := s.Body[0].(string)
	var keys []string
	if changed, ok := s.Body[1].(map[string]dbus.Variant); ok {
		for k := range changed {
			keys = append(keys, k)
		}
	}
	if len(s.Body) > 2 {
		if inv, ok := s.Body[2].([]string); ok {
			keys = append(keys, inv...)
		}
	}
	for _, k := range keys {
		switch {
		case iface == PlayerIface && (k == "PlaybackStatus" || k == "Metadata"):
			return true
		case iface == PlayerctldIface && k == "PlayerNames":
			return true
		}
	}
	return false
}

var (
	_ provider.Media  = (*Media)(nil)
	_ provider.Player = (*Media)(nil)
)
