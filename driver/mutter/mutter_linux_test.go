package mutter

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/retry"
)

// privateBus starts a dbus-daemon of its own for the test, so that the
// test never sees the user's GNOME. It skips the test when there is no
// dbus-daemon.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "bus.conf")
	err = os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:dir=`+dir+`</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(daemon, "--config-file="+conf, "--nofork", "--nopidfile", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	addr, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(addr)
}

// mutter fakes Mutter's DisplayConfig: its PowerSaveMode.
type mutter struct {
	mu   sync.Mutex
	mode int32
	conn *dbus.Conn
}

func (m *mutter) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if iface != service || name != property {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"no property " + name})
	}
	return dbus.MakeVariant(m.mode), nil
}

// set changes the mode and tells it, with the value or (invalidate)
// without it.
func (m *mutter) set(t *testing.T, mode int32, invalidate bool) {
	t.Helper()
	m.mu.Lock()
	m.mode = mode
	m.mu.Unlock()
	var err error
	if invalidate {
		err = m.conn.Emit(objectPath, propsIface+".PropertiesChanged", service, map[string]dbus.Variant{}, []string{property})
	} else {
		err = m.conn.Emit(objectPath, propsIface+".PropertiesChanged", service,
			map[string]dbus.Variant{property: dbus.MakeVariant(mode)}, []string{})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// other tells a change of another property, which does not count.
func (m *mutter) other(t *testing.T) {
	t.Helper()
	err := m.conn.Emit(objectPath, propsIface+".PropertiesChanged", service,
		map[string]dbus.Variant{"ApplyMonitorsConfigAllowed": dbus.MakeVariant(true)}, []string{})
	if err != nil {
		t.Fatal(err)
	}
}

// startMutter puts a fake Mutter with mode on a new connection.
func startMutter(t *testing.T, addr string, mode int32) *mutter {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	m := &mutter{mode: mode, conn: c}
	if err := c.Export(m, objectPath, propsIface); err != nil {
		t.Fatal(err)
	}
	reply, err := c.RequestName(service, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("cannot own %s: %v %v", service, reply, err)
	}
	return m
}

func display(addr string) *Display {
	return &Display{connect: func() (*dbus.Conn, error) { return dbus.Connect(addr) }}
}

func next(t *testing.T, ch <-chan Mode) Mode {
	t.Helper()
	select {
	case v, ok := <-ch:
		if !ok {
			t.Fatal("closed")
		}
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("no value")
	}
	return None
}

func none(t *testing.T, ch <-chan Mode) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("got %v", v)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestChangesFollowsPowerSaveMode(t *testing.T) {
	addr := privateBus(t)
	m := startMutter(t, addr, 3)
	ctx, cancel := context.WithCancel(context.Background())
	ch := display(addr).Changes(ctx)
	if got := next(t, ch); got != Off {
		t.Fatalf("the first value is not the mode of now (off): %v", got)
	}
	m.set(t, 0, false)
	if got := next(t, ch); got != On {
		t.Errorf("mode 0 is not on: %v", got)
	}
	// Another property, or the same state again, sends nothing.
	m.other(t)
	m.set(t, 0, false)
	none(t, ch)
	m.set(t, 1, false)
	if got := next(t, ch); got != Off {
		t.Errorf("mode 1 is not off: %v", got)
	}
	m.set(t, 2, false)
	none(t, ch)
	// A change without the value asks for it.
	m.set(t, 0, true)
	if got := next(t, ch); got != On {
		t.Errorf("an invalidated 0 is not on: %v", got)
	}
	cancel()
	for range ch {
	}
}

func TestMutterGoneIsNoneAndBackIsRead(t *testing.T) {
	addr := privateBus(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := display(addr).Changes(ctx)
	// No Mutter: not GNOME.
	if got := next(t, ch); got != None {
		t.Fatalf("no Mutter is not none: %v", got)
	}
	m := startMutter(t, addr, 1)
	if got := next(t, ch); got != Off {
		t.Fatalf("a new Mutter is not read: %v", got)
	}
	m.conn.Close()
	if got := next(t, ch); got != None {
		t.Errorf("a gone Mutter is not none: %v", got)
	}
}

// With no session bus, the mode is None, and the failure logs once,
// however often the connect fails again.
func TestNoSessionBusIsNoneAndLogsOnce(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	var mu sync.Mutex
	var logs []string
	tries := make(chan struct{}, 16)
	d := &Display{Clock: clk,
		Log: func(s string) {
			mu.Lock()
			defer mu.Unlock()
			logs = append(logs, s)
		},
		connect: func() (*dbus.Conn, error) {
			tries <- struct{}{}
			return nil, errors.New("no DBUS_SESSION_BUS_ADDRESS")
		}}
	ctx, cancel := context.WithCancel(context.Background())
	ch := d.Changes(ctx)
	<-tries
	if got := next(t, ch); got != None {
		t.Fatalf("no bus is not none: %v", got)
	}
	for range 4 {
		// The retry sleeps on the fake clock: wake it.
		for clk.Pending() == 0 {
			runtime.Gosched()
		}
		clk.Advance(retry.Max)
		<-tries
	}
	none(t, ch)
	cancel()
	for range ch {
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"cannot connect to the session bus: no DBUS_SESSION_BUS_ADDRESS"}
	if !slices.Equal(logs, want) {
		t.Errorf("logs %q, want %q", logs, want)
	}
}

func TestModeOf(t *testing.T) {
	for _, c := range []struct {
		v    any
		mode Mode
	}{{int32(0), On}, {int32(1), Off}, {int32(2), Off}, {int32(3), Off}, {int32(-1), On}, {"1", On}} {
		if got := modeOf(c.v); got != c.mode {
			t.Errorf("ModeOf(%v) = %v", c.v, got)
		}
	}
}
