// Package screen tells when the GNOME display sleeps, over D-Bus, with
// github.com/godbus/dbus/v5. It follows the property PowerSaveMode of
// org.gnome.Mutter.DisplayConfig on the session bus: 0 is on; 1, 2 and
// 3 are the monitors off (standby, suspend, off). It does not poll.
//
// On a session without Mutter (not GNOME on Wayland), the display is
// always on, so the deck never sleeps.
package screen

import (
	"context"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// The D-Bus names that the package uses.
const (
	Mutter     = "org.gnome.Mutter.DisplayConfig"
	Path       = dbus.ObjectPath("/org/gnome/Mutter/DisplayConfig")
	Property   = "PowerSaveMode"
	propsIface = "org.freedesktop.DBus.Properties"
)

// Display is the Display of the user's session bus. The zero Display is
// ready to use. Each call of Changes opens its own connection.
type Display struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the waits between connects. Nil is the system clock.
	Clock clock.Clock

	// connect opens a bus connection; nil is the session bus. Tests
	// change it.
	connect func() (*dbus.Conn, error)
}

func (d *Display) open() (*dbus.Conn, error) {
	if d.connect != nil {
		return d.connect()
	}
	return dbus.ConnectSessionBus()
}

// Changes sends true when the monitors go off and false when they come
// on. It sends the state at each connect to the bus, and false when
// Mutter goes. It connects again after a loss, after 1 s, doubling to
// 30 s. A value that the reader did not take yet is replaced by the
// newest. The channel closes when ctx ends.
func (d *Display) Changes(ctx context.Context) <-chan bool {
	out := make(chan bool, 1)
	log := d.Log
	if log == nil {
		log = func(string) {}
	}
	clk := d.Clock
	if clk == nil {
		clk = clock.Real()
	}
	// Only this goroutine sends, so after the drain there is room.
	send := func(off bool) {
		select {
		case <-out:
		default:
		}
		out <- off
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			conn, err := d.open()
			if err != nil {
				log("screen: cannot connect to the session bus: " + err.Error())
			} else if lost, err := watch(ctx, conn, send); err != nil {
				log("screen: cannot follow Mutter: " + err.Error())
			} else if lost {
				log("screen: the session bus went; connecting again")
			} else {
				return false
			}
			return true
		})
	}()
	return out
}

// watch follows Mutter on one connection until ctx ends (false) or the
// connection goes (true). It closes the connection.
func watch(ctx context.Context, conn *dbus.Conn, send func(bool)) (bool, error) {
	defer conn.Close()
	sigs := make(chan *dbus.Signal, 16)
	conn.Signal(sigs)
	err := conn.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(Mutter),
		dbus.WithMatchObjectPath(Path),
		dbus.WithMatchInterface(propsIface),
		dbus.WithMatchMember("PropertiesChanged"))
	if err == nil {
		err = conn.AddMatchSignalContext(ctx,
			dbus.WithMatchSender("org.freedesktop.DBus"),
			dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, Mutter))
	}
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		return !conn.Connected(), err
	}
	var owner string
	_ = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, Mutter).Store(&owner)
	// last is the value sent on this connection. The first value always
	// goes: the state may have changed while there was no connection.
	last, sent := false, false
	tell := func(off bool) {
		if !sent || off != last {
			send(off)
		}
		last, sent = off, true
	}
	tell(owner != "" && get(ctx, conn))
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
				// No owner is no Mutter: the display is on.
				tell(owner != "" && get(ctx, conn))
			} else if s.Sender == owner && owner != "" {
				if off, ok := changed(s); ok {
					tell(off)
				} else if invalidated(s) {
					tell(get(ctx, conn))
				}
			}
		}
	}
}

// get asks Mutter for PowerSaveMode. An error is the display on.
func get(ctx context.Context, conn *dbus.Conn) bool {
	var v dbus.Variant
	err := conn.Object(Mutter, Path).CallWithContext(ctx, propsIface+".Get", 0, Mutter, Property).Store(&v)
	if err != nil {
		return false
	}
	return Off(v.Value())
}

// Off tells if a value of PowerSaveMode is the monitors off: 1, 2 or 3.
// 0 is on, and -1 (not known) counts as on.
func Off(v any) bool {
	n, ok := v.(int32)
	return ok && n > 0
}

// ownerChange reads a NameOwnerChanged of Mutter: its new owner.
func ownerChange(s *dbus.Signal) (string, bool) {
	if s.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(s.Body) != 3 {
		return "", false
	}
	name, _ := s.Body[0].(string)
	owner, _ := s.Body[2].(string)
	return owner, name == Mutter
}

// props gives the interface and the changed values of a
// PropertiesChanged signal of Mutter's DisplayConfig.
func props(s *dbus.Signal) (map[string]dbus.Variant, []string, bool) {
	if s.Name != propsIface+".PropertiesChanged" || s.Path != Path || len(s.Body) < 2 {
		return nil, nil, false
	}
	if iface, _ := s.Body[0].(string); iface != Mutter {
		return nil, nil, false
	}
	values, _ := s.Body[1].(map[string]dbus.Variant)
	var inv []string
	if len(s.Body) > 2 {
		inv, _ = s.Body[2].([]string)
	}
	return values, inv, true
}

// changed gives the new PowerSaveMode of a signal that has its value.
func changed(s *dbus.Signal) (bool, bool) {
	values, _, ok := props(s)
	if !ok {
		return false, false
	}
	v, ok := values[Property]
	if !ok {
		return false, false
	}
	return Off(v.Value()), true
}

// invalidated tells if a signal says that PowerSaveMode changed, without
// its value.
func invalidated(s *dbus.Signal) bool {
	_, inv, ok := props(s)
	if !ok {
		return false
	}
	for _, name := range inv {
		if name == Property {
			return true
		}
	}
	return false
}

var _ provider.Display = (*Display)(nil)
