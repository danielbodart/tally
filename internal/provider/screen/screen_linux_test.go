package screen

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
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
	if iface != Mutter || name != Property {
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
		err = m.conn.Emit(Path, propsIface+".PropertiesChanged", Mutter, map[string]dbus.Variant{}, []string{Property})
	} else {
		err = m.conn.Emit(Path, propsIface+".PropertiesChanged", Mutter,
			map[string]dbus.Variant{Property: dbus.MakeVariant(mode)}, []string{})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// other tells a change of another property, which does not count.
func (m *mutter) other(t *testing.T) {
	t.Helper()
	err := m.conn.Emit(Path, propsIface+".PropertiesChanged", Mutter,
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
	if err := c.Export(m, Path, propsIface); err != nil {
		t.Fatal(err)
	}
	reply, err := c.RequestName(Mutter, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("cannot own %s: %v %v", Mutter, reply, err)
	}
	return m
}

func display(addr string) *Display {
	return &Display{connect: func() (*dbus.Conn, error) { return dbus.Connect(addr) }}
}

func next(t *testing.T, ch <-chan bool) bool {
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
	return false
}

func none(t *testing.T, ch <-chan bool) {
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
	if !next(t, ch) {
		t.Fatal("the first value is not the mode of now (off)")
	}
	m.set(t, 0, false)
	if next(t, ch) {
		t.Error("mode 0 is not on")
	}
	// Another property, or the same state again, sends nothing.
	m.other(t)
	m.set(t, 0, false)
	none(t, ch)
	m.set(t, 1, false)
	if !next(t, ch) {
		t.Error("mode 1 is not off")
	}
	m.set(t, 2, false)
	none(t, ch)
	// A change without the value asks for it.
	m.set(t, 0, true)
	if next(t, ch) {
		t.Error("an invalidated 0 is not on")
	}
	cancel()
	for range ch {
	}
}

func TestMutterGoneIsOnAndBackIsRead(t *testing.T) {
	addr := privateBus(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := display(addr).Changes(ctx)
	// No Mutter: not GNOME, so the display is on.
	if next(t, ch) {
		t.Fatal("no Mutter is not on")
	}
	m := startMutter(t, addr, 1)
	if !next(t, ch) {
		t.Fatal("a new Mutter is not read")
	}
	m.conn.Close()
	if next(t, ch) {
		t.Error("a gone Mutter is not on")
	}
}

func TestOff(t *testing.T) {
	for _, c := range []struct {
		v   any
		off bool
	}{{int32(0), false}, {int32(1), true}, {int32(2), true}, {int32(3), true}, {int32(-1), false}, {"1", false}} {
		if got := Off(c.v); got != c.off {
			t.Errorf("Off(%v) = %v", c.v, got)
		}
	}
}
