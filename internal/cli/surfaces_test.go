package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/theme"
)

const sofaConfig = `{"version": 2, "keys": [{"id": "TV", "label": "TV", "press": ["watch-tv"]}],
	"surfaces": {"sofa": {"kind": "harmony", "listen": "127.0.0.1:1", "remote": "127.0.0.1:2", "hard": {"play": {"press": ["play"]}}}}}`

func writeConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

// The daemon starts a surface only when it is told to.
func TestSurfacesNeedTheFlag(t *testing.T) {
	f := newFixture(t)
	f.env.listen = func(string, string, bool) (secure.Below, error) {
		t.Error("the daemon listens for a remote")
		return nil, errors.New("no")
	}
	code := make(chan int)
	go func() { code <- f.run("--config", writeConfig(t, sofaConfig)) }()
	f.stderr.wait(t, "sofa: this surface does not start without --surfaces")
	f.sigs <- syscall.SIGTERM
	if c := <-code; c != 0 {
		t.Errorf("code %d: %s", c, f.stderr.text())
	}
}

// A remote works with no deck, also when its cable comes later. Its touch
// and its hard key run their commands.
func TestARemoteOfTheDaemon(t *testing.T) {
	f := newFixture(t)
	clk := f.env.clock.(*clock.Fake)
	net := playertest.NewNet(clk, 1, playertest.Faults{Delay: time.Millisecond})
	tries := 0
	f.env.listen = func(string, string, bool) (secure.Below, error) {
		if tries++; tries < 3 {
			return nil, errors.New("no cable")
		}
		return playertest.Cable(net.Tally(), "the cable"), nil
	}
	code := make(chan int)
	go func() { code <- f.run("--config", writeConfig(t, sofaConfig), "--surfaces") }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); runtime.Gosched() {
			clk.Advance(time.Millisecond)
			if time.Now().After(end) {
				t.Fatalf("never: %s; log:\n%s", what, f.stderr.text())
			}
		}
	}
	logged := func(line string) {
		t.Helper()
		until(line, func() bool { return strings.Contains(f.stderr.text(), line+"\n") })
	}
	ran := func(argv ...string) {
		t.Helper()
		until(core.Show(argv), func() bool {
			f.runner.mu.Lock()
			defer f.runner.mu.Unlock()
			return slices.Contains(f.runner.runs, core.Show(argv))
		})
	}
	logged("sofa: cannot listen on 127.0.0.1:1 yet: no cable; waiting for the cable")
	logged("sofa: waits for the remote on 127.0.0.1:1")
	remote := playertest.New(playertest.NewSecure(net.Player(), clk, &playertest.Flash{}, true), clk, 1)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); remote.Run(ctx) }()
	logged("sofa: paired with the remote over the cable: it has a new key")
	logged("sofa: the remote is there, on power")
	if s, err := os.Stat(string(f.env.keyFile("sofa"))); err != nil || s.Mode().Perm() != 0o600 {
		t.Errorf("the file of the key: %v, %v", s, err)
	}
	until("the page", func() bool { pages, _ := remote.Shown(); return len(pages) == 1 && len(pages[0].Items) == 1 })
	remote.Touch(wire.Tap, 1)
	ran("watch-tv")
	remote.Key(wire.KeyPress, core.KeyPlay)
	ran("play")
	remote.SetBattery(40)
	logged("sofa: the remote is awake, battery 40%, on power")
	stop()
	<-done
	logged("sofa: no link: the remote sleeps, is off or is out of reach")
	f.sigs <- syscall.SIGTERM
	if c := <-code; c != 0 {
		t.Errorf("code %d: %s", c, f.stderr.text())
	}
	if n := strings.Count(f.stderr.text(), "cannot listen"); n != 1 {
		t.Errorf("%d lines for the cable, want 1", n)
	}
}

// A layout that comes before tally listens is for the player that it makes
// then.
func TestRemoteKeepsTheLayout(t *testing.T) {
	m := &remote{}
	l := theme.Defaults()
	l.Colors.Active = "#00FF00"
	m.SetLayout(l)
	if m.r.Layout != l {
		t.Errorf("layout %+v", m.r.Layout)
	}
}
