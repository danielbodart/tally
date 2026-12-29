// Package mutter tells when the GNOME display sleeps, over D-Bus, with
// github.com/godbus/dbus/v5. It follows the property PowerSaveMode of
// org.gnome.Mutter.DisplayConfig on the session bus: 0 is on; 1, 2 and
// 3 are the monitors off (standby, suspend, off). It does not poll.
//
// With no session bus, or no Mutter on it (not GNOME on Wayland), the
// mode is None. That is a state, not a failure: the package logs the
// first failure to connect once, and tries again quietly.
package mutter

import (
	"context"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/retry"
)

// The D-Bus names that the package uses.
const (
	service    = "org.gnome.Mutter.DisplayConfig"
	objectPath = dbus.ObjectPath("/org/gnome/Mutter/DisplayConfig")
	property   = "PowerSaveMode"
	propsIface = "org.freedesktop.DBus.Properties"
)

// Mode is the power of the display.
type Mode int

const (
	// None is no session bus, or no Mutter on it.
	None Mode = iota
	// On is the monitors on.
	On
	// Off is the monitors off.
	Off
)

// Display is the Display of the user's session bus. The zero Display is
// ready to use. Each call of Changes opens its own connection.
type Display struct {
	// Log writes one line to the log. The lines have no prefix.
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

// Changes sends the mode at the first connect and at each change. A
// failed connect, and the loss of Mutter or of the bus, is None. It
// connects again after a loss, after 1 s, doubling to 30 s. It logs a
// failure only when it differs from the last one, so a session with no
// bus logs once. A value that the reader did not take yet is replaced
// by the newest. The channel closes when ctx ends.
func (d *Display) Changes(ctx context.Context) <-chan Mode {
	out := make(chan Mode, 1)
	log := d.Log
	if log == nil {
		log = func(string) {}
	}
	clk := d.Clock
	if clk == nil {
		clk = clock.Real()
	}
	// Only this goroutine sends, so after the drain there is room. The
	// reader gets changes only.
	last, sent := None, false
	send := func(m Mode) {
		if sent && m == last {
			return
		}
		last, sent = m, true
		select {
		case <-out:
		default:
		}
		out <- m
	}
	// failed is the last failure that went to the log.
	failed := ""
	fail := func(msg string) {
		if msg != failed {
			log(msg)
		}
		failed = msg
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			conn, err := d.open()
			if err != nil {
				fail("cannot connect to the session bus: " + err.Error())
				send(None)
				return true
			}
			lost, err := watch(ctx, conn, func(m Mode) {
				failed = ""
				send(m)
			})
			switch {
			case err != nil:
				fail("cannot follow Mutter: " + err.Error())
				send(None)
			case lost:
				log("the session bus went; connecting again")
				failed = ""
				send(None)
			default:
				return false
			}
			return true
		})
	}()
	return out
}

// watch follows Mutter on one connection until ctx ends (false) or the
// connection goes (true). It closes the connection.
func watch(ctx context.Context, conn *dbus.Conn, send func(Mode)) (bool, error) {
	defer conn.Close()
	sigs := make(chan *dbus.Signal, 16)
	conn.Signal(sigs)
	err := conn.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(service),
		dbus.WithMatchObjectPath(objectPath),
		dbus.WithMatchInterface(propsIface),
		dbus.WithMatchMember("PropertiesChanged"))
	if err == nil {
		err = conn.AddMatchSignalContext(ctx,
			dbus.WithMatchSender("org.freedesktop.DBus"),
			dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, service))
	}
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		return !conn.Connected(), err
	}
	var owner string
	_ = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, service).Store(&owner)
	// mode gives the mode now: None with no owner.
	mode := func() Mode {
		if owner == "" {
			return None
		}
		return get(ctx, conn)
	}
	send(mode())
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
				send(mode())
			} else if s.Sender == owner && owner != "" {
				if m, ok := changed(s); ok {
					send(m)
				} else if invalidated(s) {
					send(get(ctx, conn))
				}
			}
		}
	}
}

// get asks Mutter for PowerSaveMode. An error is the display on: Mutter
// is there.
func get(ctx context.Context, conn *dbus.Conn) Mode {
	var v dbus.Variant
	err := conn.Object(service, objectPath).CallWithContext(ctx, propsIface+".Get", 0, service, property).Store(&v)
	if err != nil {
		return On
	}
	return modeOf(v.Value())
}

// modeOf gives the mode of a value of PowerSaveMode: 1, 2 and 3 are the
// monitors off. 0 is on, and -1 (not known) counts as on.
func modeOf(v any) Mode {
	if n, ok := v.(int32); ok && n > 0 {
		return Off
	}
	return On
}

// ownerChange reads a NameOwnerChanged of Mutter: its new owner.
func ownerChange(s *dbus.Signal) (string, bool) {
	if s.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(s.Body) != 3 {
		return "", false
	}
	name, _ := s.Body[0].(string)
	owner, _ := s.Body[2].(string)
	return owner, name == service
}

// props gives the interface and the changed values of a
// PropertiesChanged signal of Mutter's DisplayConfig.
func props(s *dbus.Signal) (map[string]dbus.Variant, []string, bool) {
	if s.Name != propsIface+".PropertiesChanged" || s.Path != objectPath || len(s.Body) < 2 {
		return nil, nil, false
	}
	if iface, _ := s.Body[0].(string); iface != service {
		return nil, nil, false
	}
	values, _ := s.Body[1].(map[string]dbus.Variant)
	var inv []string
	if len(s.Body) > 2 {
		inv, _ = s.Body[2].([]string)
	}
	return values, inv, true
}

// changed gives the new mode of a signal that has its value.
func changed(s *dbus.Signal) (Mode, bool) {
	values, _, ok := props(s)
	if !ok {
		return None, false
	}
	v, ok := values[property]
	if !ok {
		return None, false
	}
	return modeOf(v.Value()), true
}

// invalidated tells if a signal says that PowerSaveMode changed, without
// its value.
func invalidated(s *dbus.Signal) bool {
	_, inv, ok := props(s)
	if !ok {
		return false
	}
	for _, name := range inv {
		if name == property {
			return true
		}
	}
	return false
}
