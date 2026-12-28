package camera

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
)

// fakeSys makes a /sys/class/video4linux with the names given.
func fakeSys(t *testing.T, names map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for node, name := range names {
		if err := os.MkdirAll(filepath.Join(dir, node), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, node, "name"), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// process adds a process to a fake /proc: its comm and its fd links.
func process(t *testing.T, proc string, pid int, comm string, fds ...string) {
	t.Helper()
	dir := filepath.Join(proc, strconv.Itoa(pid))
	if err := os.MkdirAll(filepath.Join(dir, "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, target := range fds {
		if err := os.Symlink(target, filepath.Join(dir, "fd", strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDevices(t *testing.T) {
	sys := fakeSys(t, map[string]string{
		"video0": "ATEM Mini Pro: Blackmagic Desig", "video1": "ATEM Mini Pro: Blackmagic Desig", "video2": "Integrated Camera",
	})
	if got := Devices(sys, "atem mini pro"); !slices.Equal(got, []string{"/dev/video0", "/dev/video1"}) {
		t.Errorf("got %q", got)
	}
	if got := Devices(sys, "Logitech"); len(got) != 0 {
		t.Errorf("got %q", got)
	}
	if got := Devices(filepath.Join(sys, "none"), "ATEM"); len(got) != 0 {
		t.Errorf("no sysfs: %q", got)
	}
}

// A process that opens the camera uses it; PipeWire and WirePlumber do
// not count, and other devices do not count.
func TestScanProc(t *testing.T) {
	proc := t.TempDir()
	devs := []string{"/dev/video0", "/dev/video1"}
	process(t, proc, 10, "pipewire", "/dev/video0", "/dev/snd/pcmC0D0c")
	process(t, proc, 11, "wireplumber", "/dev/video1")
	process(t, proc, 12, "firefox", "/dev/null", "/dev/video2")
	if u := ScanProc(proc, devs, os.Getuid()); u.On {
		t.Errorf("in use with only the daemons: %+v", u)
	}
	process(t, proc, 40, "chrome", "/dev/null", "/dev/video1")
	process(t, proc, 30, "zoom", "/dev/video0")
	if u := ScanProc(proc, devs, os.Getuid()); u != (provider.CameraUse{On: true, App: "zoom"}) {
		t.Errorf("got %+v", u)
	}
	// Processes of other users do not count.
	if u := ScanProc(proc, devs, os.Getuid()+1); u.On {
		t.Errorf("another user: %+v", u)
	}
}

// The graph follows the arrays of pw-dump: a link to the camera node
// with a consumer, then the link and the consumer going.
func TestGraphUse(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "pw-dump.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g := Graph{}
	var steps []provider.CameraUse
	err = g.Follow(f, func() { steps = append(steps, g.Use("ATEM Mini Pro")) })
	if err == nil || !strings.Contains(err.Error(), "EOF") {
		t.Errorf("end %v", err)
	}
	want := []provider.CameraUse{{}, {On: true, App: "Firefox"}, {}}
	if !slices.Equal(steps, want) {
		t.Errorf("steps %+v, want %+v", steps, want)
	}
	// A partial change kept the props of the node.
	if n := g[230]; n.prop("node.nick") != "ATEM Mini Pro" || n.State != "suspended" {
		t.Errorf("node %+v", n)
	}
	// The audio source with the same name is not the camera.
	if u := g.Use("Logitech"); u.On {
		t.Errorf("another camera %+v", u)
	}
}

// The name comes from the consumer node, then its client, then the
// node's own names.
func TestGraphAppNames(t *testing.T) {
	g := Graph{
		1: {Type: "PipeWire:Interface:Node", State: "running", Props: map[string]any{"media.class": "Video/Source", "node.nick": "ATEM Mini Pro"}},
		2: {Type: "PipeWire:Interface:Node", Props: map[string]any{"node.name": "obs-input"}},
		3: {Type: "PipeWire:Interface:Link", State: "paused", Out: 1, In: 2},
	}
	if u := g.Use("ATEM"); u != (provider.CameraUse{On: true, App: "obs-input"}) {
		t.Errorf("node name: %+v", u)
	}
	g[2].Props["node.description"] = "OBS"
	if u := g.Use("ATEM"); u.App != "OBS" {
		t.Errorf("description: %+v", u)
	}
	g[2].Props["client.id"] = float64(9)
	g[9] = &Object{Type: "PipeWire:Interface:Client", Props: map[string]any{"application.name": "OBS Studio"}}
	if u := g.Use("ATEM"); u.App != "OBS Studio" {
		t.Errorf("client: %+v", u)
	}
	g[2].Props["application.name"] = "obs"
	if u := g.Use("ATEM"); u.App != "obs" {
		t.Errorf("node app: %+v", u)
	}
	// Suspended and the link paused: not in use, and no name.
	g[1].State = "suspended"
	if u := g.Use("ATEM"); u != (provider.CameraUse{}) {
		t.Errorf("idle: %+v", u)
	}
}

func TestCombine(t *testing.T) {
	pw := provider.CameraUse{On: true, App: "Firefox"}
	v := provider.CameraUse{On: true, App: "chrome"}
	for _, c := range []struct {
		pw, v, want provider.CameraUse
	}{
		{provider.CameraUse{}, provider.CameraUse{}, provider.CameraUse{}},
		{pw, provider.CameraUse{}, pw},
		{provider.CameraUse{}, v, v},
		{pw, v, pw},
		{provider.CameraUse{On: true}, v, provider.CameraUse{On: true, App: "chrome"}},
	} {
		if got := Combine(c.pw, c.v); got != c.want {
			t.Errorf("%+v %+v: %+v", c.pw, c.v, got)
		}
	}
}

// Changes sends the use from both places, and polls /proc only while the
// camera is there.
func TestChanges(t *testing.T) {
	sys := fakeSys(t, map[string]string{"video0": "ATEM Mini Pro: Blackmagic Desig"})
	proc := t.TempDir()
	clk := clock.NewFake(time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC))
	// A pw-dump that gives one array with nothing in use, and then waits.
	fixture := filepath.Join(t.TempDir(), "idle.json")
	if err := os.WriteFile(fixture, []byte(`[{"id": 5, "type": "PipeWire:Interface:Node", "info": {"state": "suspended",
		"props": {"media.class": "Video/Source", "node.nick": "ATEM Mini Pro"}}}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &Cameras{Clock: clk, Sys: sys, Proc: proc, PwDump: []string{"sh", "-c", `cat "$0"; exec sleep 60`, fixture}}
	ch := c.Changes(ctx, "ATEM Mini Pro")
	if u := <-ch; u.On {
		t.Fatalf("first %+v", u)
	}
	process(t, proc, 50, "zoom", "/dev/video0")
	// The next scan sees zoom.
	for u := (provider.CameraUse{}); u != (provider.CameraUse{On: true, App: "zoom"}); {
		clk.Advance(PollEvery)
		select {
		case u = <-ch:
		case <-time.After(10 * time.Millisecond):
		}
	}
	// The camera goes: the scan stops, and the use ends.
	if err := os.RemoveAll(filepath.Join(sys, "video0")); err != nil {
		t.Fatal(err)
	}
	for u := (provider.CameraUse{On: true}); u.On; {
		clk.Advance(PollEvery)
		select {
		case u = <-ch:
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	for range ch {
	}
}
