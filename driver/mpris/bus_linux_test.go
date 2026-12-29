package mpris

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a dbus-daemon of its own for the test, so that the
// test never sees the user's players. It skips the test when there is no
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

func dial(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// props is an exported object with the D-Bus properties interface.
type props struct {
	mu     sync.Mutex
	values map[string]map[string]dbus.Variant // interface, name
	// noGetAll lists the properties that GetAll leaves out, as some
	// players do with Position.
	noGetAll map[string]bool
}

func (p *props) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.values[iface][name]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"no property " + name})
	}
	return v, nil
}

func (p *props) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]dbus.Variant{}
	for k, v := range p.values[iface] {
		if !p.noGetAll[k] {
			out[k] = v
		}
	}
	return out, nil
}

func (p *props) set(iface, name string, v dbus.Variant) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.values[iface] == nil {
		p.values[iface] = map[string]dbus.Variant{}
	}
	p.values[iface][name] = v
}

// export puts a props object on a new connection that owns name.
func export(t *testing.T, addr, name string, p *props) *dbus.Conn {
	t.Helper()
	c := dial(t, addr)
	if p.values == nil {
		p.values = map[string]map[string]dbus.Variant{}
	}
	if err := c.Export(p, objectPath, propsIface); err != nil {
		t.Fatal(err)
	}
	reply, err := c.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("cannot own %s: %v %v", name, reply, err)
	}
	return c
}

// player gives the Player properties of a fake player.
func player(status string, meta map[string]dbus.Variant, position any) *props {
	p := &props{values: map[string]map[string]dbus.Variant{playerIface: {
		"PlaybackStatus": dbus.MakeVariant(status),
		"CanControl":     dbus.MakeVariant(true),
		"CanPlay":        dbus.MakeVariant(true),
		"Metadata":       dbus.MakeVariant(meta),
	}}}
	if position != nil {
		p.values[playerIface]["Position"] = dbus.MakeVariant(position)
	}
	return p
}
